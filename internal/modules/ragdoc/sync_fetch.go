package ragdoc

// 本文件实现数据源同步的「真实拉取」：解析 config、抓取外部内容、清洗为纯文本、逐条算指纹。
//
// config 存储约定
// ----------------
// biz_rag_sync_source.config 是 JSON 文本，形如 {"key":"value", ...}；每个 value 都是字符串
// （写入时经 core/secret 加密，读取时解密）。数组 / 对象类型的选项用 JSON 字符串承载，例如
// urls 写成 "[\"https://a\",\"https://b\"]"、headers 写成 "{\"X-Token\":\"t\"}"。
//
// kind=web：
//   {"urls":["https://a","https://b"], "selector":"article", "allowPrivate":"false"}
//   也允许 {"url":"https://a"}（单条）。对每个 URL GET，去 HTML 标签得到纯文本；每条 URL 产出一条。
// kind=api：
//   {"url":"https://api/x","method":"GET","headers":{"X-Token":"t"},"body":"",
//    "listPath":"data.items","contentPath":"content","namePath":"title"}
//   拉 JSON 后按 listPath（点分路径，空则取根）取列表，逐条按 contentPath / namePath 提取。
// kind=db：
//   {"driver":"mysql","dsn":"user:pass@tcp(host:3306)/db","query":"SELECT ...",
//    "contentColumn":"content","nameColumn":"title","maxRows":"500"}
//   {"driver":"platform","query":"SELECT ...","contentColumn":"content"}（直连平台自身库，无需 dsn）
//   driver ∈ {mysql, mariadb, postgres, platform}；query 必须是单条只读 SELECT / WITH（拒绝分号 /
//   多条语句 / DML）；contentColumn 必填；maxRows 默认 500、硬上限 2000，结果超出按上限截断并告警。
//   注意：driver=platform 复用平台自身的 *gorm.DB（同步本平台内其它表 / 演示用），不打开 / 关闭连接。
// 其它 kind：返回「暂不支持」错误。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	gormmysql "gorm.io/driver/mysql"
	gormpg "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"nextrag--git/internal/ragcrypto"
)

const (
	// syncMaxBodyBytes 是单个响应体的读取上限（4 MiB）。
	syncMaxBodyBytes = 4 << 20
	// syncMaxDBRows 是 db 数据源单次读取行数的默认上限（可用 config 的 maxRows 调低 / 调高）。
	syncMaxDBRows = 500
	// syncMaxDBRowsCap 是 db 数据源单次读取行数的硬上限（maxRows 再大也不会超过它）。
	syncMaxDBRowsCap = 2000
	// syncTimeout 是单次 HTTP 请求的整体超时。
	syncTimeout = 20 * time.Second
	// syncUserAgent 是同步请求使用的 UA。
	syncUserAgent = "nexRag-sync/1.0"
	// syncContentType 是同步写入文档的 MIME 类型。
	syncContentType = "text/plain"
	// syncNameMax 是同步条目写入标题 / 文件名时的最大字节数（列宽 500，留足余量）。
	syncNameMax = 200
)

// syncItem 是从外部源拉取到的一条内容；Name 用于去重 / 变更比对，Content 是纯文本。
type syncItem struct {
	Name    string
	Content string
}

// syncOptions 是一次拉取的选项。
type syncOptions struct {
	allowPrivate bool // 显式允许访问私网 / 回环地址（默认拒绝）
}

// syncChange 描述一条内容相对上次同步的变化情况。
type syncChange struct {
	Item    syncItem
	Hash    string
	Changed bool
}

// ---------- config 解析 ----------

// decodeSyncConfig 读取库里的 config 并解密每个值（无密文前缀的明文原样返回）。
func decodeSyncConfig(raw string) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	rawMap := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &rawMap); err != nil {
		return nil, fmt.Errorf("config 不是合法 JSON 对象: %w", err)
	}
	for k, v := range rawMap {
		plain, derr := ragcrypto.Decrypt(v)
		if derr != nil {
			return nil, fmt.Errorf("解密 config[%s] 失败: %w", k, derr)
		}
		out[k] = plain
	}
	return out, nil
}

func cfgGet(cfg map[string]string, key string) string {
	if cfg == nil {
		return ""
	}
	return strings.TrimSpace(cfg[key])
}

func cfgBool(cfg map[string]string, key string) bool {
	switch strings.ToLower(cfgGet(cfg, key)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// cfgList 把某个键解析成字符串列表：优先 JSON 数组，其次逗号 / 分号 / 换行分隔，否则视为单值。
func cfgList(cfg map[string]string, key string) []string {
	raw := cfgGet(cfg, key)
	if raw == "" {
		return nil
	}
	var arr []string
	if json.Unmarshal([]byte(raw), &arr) == nil {
		return trimAll(arr)
	}
	var anyArr []any
	if json.Unmarshal([]byte(raw), &anyArr) == nil {
		out := make([]string, 0, len(anyArr))
		for _, v := range anyArr {
			out = append(out, asString(v))
		}
		return trimAll(out)
	}
	return trimAll(strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	}))
}

// cfgHeaders 把某个键解析成请求头；非 JSON 对象时返回 nil。
func cfgHeaders(cfg map[string]string, key string) map[string]string {
	raw := cfgGet(cfg, key)
	if raw == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(raw), &m) == nil {
		return m
	}
	return nil
}

func trimAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// clipName 按字节裁剪名称并保证是合法 UTF-8，避免超出标题 / 文件名列宽。
func clipName(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= syncNameMax {
		return s
	}
	cut := syncNameMax
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	return s[:cut]
}

// ---------- 拉取入口 ----------

// fetchSyncItems 按数据源类型拉取内容。返回 (条目, 告警, 错误)：
// 单个 URL / 条目失败只进告警、不影响其它条目；只有配置非法或类型不支持才返回错误。
// platformDB 是平台自身的 *gorm.DB，供 kind=db 的 driver=platform 复用（其它 kind 忽略它）。
func fetchSyncItems(ctx context.Context, kind string, cfg map[string]string, platformDB *gorm.DB) ([]syncItem, []string, error) {
	opts := syncOptions{allowPrivate: cfgBool(cfg, "allowPrivate")}
	switch kind {
	case "web":
		return fetchWeb(ctx, cfg, opts)
	case "api":
		return fetchAPI(ctx, cfg, opts)
	case "db":
		return fetchDB(ctx, cfg, platformDB)
	case "confluence":
		return fetchConfluence(ctx, cfg, opts)
	case "jira":
		return fetchJira(ctx, cfg, opts)
	case "gitlab":
		return fetchGitLab(ctx, cfg, opts)
	case "gdrive":
		return fetchGDrive(ctx, cfg, opts)
	case "notion":
		return fetchNotion(ctx, cfg, opts)
	case "sharepoint":
		return fetchSharePoint(ctx, cfg, opts)
	case "feishu":
		return fetchFeishu(ctx, cfg, opts)
	case "dingtalk":
		return fetchDingtalk(ctx, cfg, opts)
	case "s3":
		return fetchS3(ctx, cfg, opts)
	default:
		return nil, nil, fmt.Errorf("数据源类型 %q 暂不支持（已支持: web, api, db, confluence, jira, gitlab, gdrive, notion, sharepoint, feishu, dingtalk, s3）", kind)
	}
}

// ---------- web ----------

func fetchWeb(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	urls := cfgList(cfg, "urls")
	if len(urls) == 0 {
		if single := cfgGet(cfg, "url"); single != "" {
			urls = []string{single}
		}
	}
	if len(urls) == 0 {
		return nil, nil, errors.New("web: urls 不能为空")
	}
	selector := cfgGet(cfg, "selector")
	client := newSyncHTTPClient(opts.allowPrivate)
	var items []syncItem
	var warns []string
	for _, raw := range urls {
		text, err := fetchWebOne(ctx, client, raw, selector, opts)
		if err != nil {
			warns = append(warns, fmt.Sprintf("%s: %v", raw, err))
			continue
		}
		if strings.TrimSpace(text) == "" {
			warns = append(warns, raw+": 未取到文本内容")
			continue
		}
		items = append(items, syncItem{Name: raw, Content: text})
	}
	return items, warns, nil
}

func fetchWebOne(ctx context.Context, client *http.Client, rawURL, selector string, opts syncOptions) (string, error) {
	if err := guardURL(ctx, rawURL, opts.allowPrivate); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", syncUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, syncMaxBodyBytes))
	if err != nil {
		return "", err
	}
	return htmlToText(extractBySelector(string(raw), selector)), nil
}

// ---------- api ----------

func fetchAPI(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	rawURL := cfgGet(cfg, "url")
	if rawURL == "" {
		return nil, nil, errors.New("api: url 不能为空")
	}
	if err := guardURL(ctx, rawURL, opts.allowPrivate); err != nil {
		return nil, nil, fmt.Errorf("api: %w", err)
	}
	method := strings.ToUpper(cfgGet(cfg, "method"))
	if method == "" {
		method = http.MethodGet
	}
	body := cfgGet(cfg, "body")
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range cfgHeaders(cfg, "headers") {
		req.Header.Set(k, v)
	}
	if reader != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", syncUserAgent)

	resp, err := newSyncHTTPClient(opts.allowPrivate).Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, syncMaxBodyBytes))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("api: HTTP %d", resp.StatusCode)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, nil, fmt.Errorf("api: 响应不是合法 JSON: %w", err)
	}
	node := root
	if listPath := cfgGet(cfg, "listPath"); listPath != "" {
		v, ok := lookupPath(root, listPath)
		if !ok {
			return nil, nil, fmt.Errorf("api: listPath %q 未命中", listPath)
		}
		node = v
	}
	contentPath := cfgGet(cfg, "contentPath")
	if contentPath == "" {
		contentPath = "content"
	}
	namePath := cfgGet(cfg, "namePath")
	if namePath == "" {
		namePath = "title"
	}
	var items []syncItem
	var warns []string
	for i, el := range toElements(node) {
		name, content := extractAPIItem(el, contentPath, namePath)
		content = strings.TrimSpace(content)
		if content == "" {
			warns = append(warns, fmt.Sprintf("api: 第 %d 条缺少内容（%s），已跳过", i+1, contentPath))
			continue
		}
		if name == "" {
			name = fmt.Sprintf("%s#%d", rawURL, i+1)
		}
		items = append(items, syncItem{Name: name, Content: content})
	}
	return items, warns, nil
}

// extractAPIItem 从一条 JSON 记录里按 contentPath / namePath 取值。
func extractAPIItem(el any, contentPath, namePath string) (name, content string) {
	if _, isMap := el.(map[string]any); !isMap {
		return "", asString(el)
	}
	if v, ok := lookupPath(el, contentPath); ok {
		content = asString(v)
	}
	if v, ok := lookupPath(el, namePath); ok {
		name = strings.TrimSpace(asString(v))
	}
	return name, content
}

// toElements 把 listPath 命中的节点规整成待遍历的元素列表。
func toElements(node any) []any {
	switch v := node.(type) {
	case nil:
		return nil
	case []any:
		return v
	default:
		return []any{v}
	}
}

// lookupPath 按点分路径取值，支持 map 的键与数组的下标（如 data.items.0.content）；空路径返回根。
func lookupPath(root any, path string) (any, bool) {
	cur := root
	for _, seg := range strings.Split(path, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// ---------- db ----------

// dbPlatformDriver 表示直连平台自身的 *gorm.DB：无需在配置里存 dsn / 口令，适合同步本平台内其它表或演示。
const dbPlatformDriver = "platform"

// dbSupportedDrivers 列出 db 数据源受支持的 driver，用于校验失败时给出明确提示。
const dbSupportedDrivers = "mysql / mariadb / postgres / platform"

// isSupportedDBDriver 判断 driver 是否在受支持集合内。
func isSupportedDBDriver(driver string) bool {
	switch driver {
	case dbPlatformDriver, "mysql", "mariadb", "postgres", "postgresql":
		return true
	default:
		return false
	}
}

// syncGormConfig 是 db 数据源打开临时连接时使用的 gorm 配置（静默日志、关闭默认事务）。
func syncGormConfig() *gorm.Config {
	return &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), SkipDefaultTransaction: true}
}

// resolveMaxRows 解析 maxRows 配置：缺省回落 syncMaxDBRows，非法值回落默认，超过硬上限则封顶 syncMaxDBRowsCap。
func resolveMaxRows(cfg map[string]string) int {
	raw := cfgGet(cfg, "maxRows")
	if raw == "" {
		return syncMaxDBRows
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return syncMaxDBRows
	}
	if n > syncMaxDBRowsCap {
		return syncMaxDBRowsCap
	}
	return n
}

func fetchDB(ctx context.Context, cfg map[string]string, platformDB *gorm.DB) ([]syncItem, []string, error) {
	driver := strings.ToLower(cfgGet(cfg, "driver"))
	// 先校验 driver 是否受支持：不受支持时直接列出受支持集合（避免误报 dsn / query 错误）。
	if !isSupportedDBDriver(driver) {
		return nil, nil, fmt.Errorf(
			"db: 不支持的驱动 %q（仅支持 %s）。DSN 示例：mysql/mariadb 为 \"user:password@tcp(host:3306)/dbname?timeout=5s\"，postgres 为 \"host=localhost port=5432 user=postgres password=****** dbname=mydb sslmode=disable\"",
			cfgGet(cfg, "driver"), dbSupportedDrivers,
		)
	}
	dsn := cfgGet(cfg, "dsn")
	if driver != dbPlatformDriver && dsn == "" {
		return nil, nil, errors.New("db: dsn 不能为空")
	}
	query := strings.TrimSpace(cfgGet(cfg, "query"))
	if query == "" {
		return nil, nil, errors.New("db: query 不能为空")
	}
	if err := validateReadOnlySelect(query); err != nil {
		return nil, nil, err
	}
	contentCol := strings.ToLower(cfgGet(cfg, "contentColumn"))
	if contentCol == "" {
		return nil, nil, errors.New("db: contentColumn 不能为空")
	}
	nameCol := strings.ToLower(cfgGet(cfg, "nameColumn"))
	maxRows := resolveMaxRows(cfg)

	var gdb *gorm.DB
	switch driver {
	case dbPlatformDriver:
		if platformDB == nil {
			return nil, nil, errors.New("db: platform 数据源缺少平台数据库句柄")
		}
		gdb = platformDB
	case "mysql", "mariadb":
		opened, err := gorm.Open(gormmysql.New(gormmysql.Config{DSN: dsn}), syncGormConfig())
		if err != nil {
			return nil, nil, fmt.Errorf("db: 打开连接失败: %w", err)
		}
		gdb = opened
	case "postgres", "postgresql":
		opened, err := gorm.Open(gormpg.Open(dsn), syncGormConfig())
		if err != nil {
			return nil, nil, fmt.Errorf("db: 打开连接失败: %w", err)
		}
		gdb = opened
	}

	// 外部连接（mysql / mariadb / postgres）用完即关；platform 复用平台句柄，绝不能关闭。
	if gdb != platformDB {
		if sqlDB, derr := gdb.DB(); derr == nil {
			sqlDB.SetMaxOpenConns(1)
			defer sqlDB.Close()
		}
	}
	rows, err := gdb.WithContext(ctx).Raw(query).Rows()
	if err != nil {
		return nil, nil, fmt.Errorf("db: 执行查询失败: %w", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	lower := make([]string, len(cols))
	for i, c := range cols {
		lower[i] = strings.ToLower(c)
	}
	contentIdx := indexOf(lower, contentCol)
	if contentIdx < 0 {
		return nil, nil, fmt.Errorf("db: 结果集里没有 contentColumn %q", contentCol)
	}
	nameIdx := -1
	if nameCol != "" {
		nameIdx = indexOf(lower, nameCol)
	}
	var items []syncItem
	var warns []string
	for scanned := 0; rows.Next(); {
		if len(items) >= maxRows {
			warns = append(warns, fmt.Sprintf("db: 超过 %d 行，已截断", maxRows))
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			warns = append(warns, "db: 读取一行失败: "+err.Error())
			continue
		}
		scanned++
		content := strings.TrimSpace(asString(vals[contentIdx]))
		if content == "" {
			continue
		}
		name := ""
		if nameIdx >= 0 {
			name = strings.TrimSpace(asString(vals[nameIdx]))
		}
		if name == "" {
			name = fmt.Sprintf("db#%d", scanned)
		}
		items = append(items, syncItem{Name: name, Content: content})
	}
	if err := rows.Err(); err != nil {
		return items, warns, fmt.Errorf("db: 读取结果集出错: %w", err)
	}
	return items, warns, nil
}

// validateReadOnlySelect 校验 query 是否为单条只读 SELECT / WITH；返回 nil 表示通过，否则给出具体原因。
// 规则（保守）：只接受单条语句（含分号即拒，含结尾分号），必须以 SELECT / WITH 开头，且不含任何写操作关键字。
func validateReadOnlySelect(q string) error {
	s := strings.TrimSpace(q)
	if s == "" {
		return errors.New("db: query 不能为空")
	}
	if strings.Contains(s, ";") {
		return errors.New("db: query 只能是单条语句（不能包含分号）")
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "select") && !strings.HasPrefix(lower, "with") {
		return errors.New("db: query 必须以 SELECT 或 WITH 开头，且仅支持单条只读查询")
	}
	for _, bad := range []string{
		"insert ", "update ", "delete ", "drop ", "alter ", "truncate ", "create ",
		"grant ", "revoke ", "call ", "replace into ", "into outfile", "into dumpfile", "load_file",
	} {
		if strings.Contains(lower, bad) {
			return fmt.Errorf("db: query 含写操作关键字 %q，仅允许只读查询", strings.TrimSpace(bad))
		}
	}
	return nil
}

// isReadOnlySelect 做保守的只读校验：必须是单条 SELECT / WITH 查询，且不含 DML / DDL 关键字。
func isReadOnlySelect(q string) bool { return validateReadOnlySelect(q) == nil }

func indexOf(list []string, want string) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return -1
}

// ---------- 清洗 / 指纹 ----------

var (
	reHTMLDrop     = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>.*?</\s*(script|style)\s*>`)
	reHTMLComment  = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLBreak    = regexp.MustCompile(`(?is)<\s*br\s*/?\s*>`)
	reHTMLBlockEnd = regexp.MustCompile(`(?is)<\s*/\s*(p|div|li|ul|ol|h[1-6]|tr|td|table|section|article|header|footer|blockquote|pre|dd|dt)\s*>`)
	reHTMLTag      = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaceRun     = regexp.MustCompile("[ \t\f\v\u00a0]+")
)

// extractBySelector 尽力按标签选择器（如 article）截取第一段内容；非纯标签名则原样返回。
func extractBySelector(raw, selector string) string {
	sel := strings.TrimSpace(selector)
	if sel == "" || !isPlainTagName(sel) {
		return raw
	}
	re := regexp.MustCompile(`(?is)<` + regexp.QuoteMeta(sel) + `\b[^>]*>(.*?)</\s*` + regexp.QuoteMeta(sel) + `\s*>`)
	if m := re.FindStringSubmatch(raw); m != nil {
		return m[1]
	}
	return raw
}

func isPlainTagName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// htmlToText 去掉 HTML 标签、脚本 / 样式 / 注释，反转义实体并规整空白，得到纯文本。
func htmlToText(raw string) string {
	s := reHTMLDrop.ReplaceAllString(raw, " ")
	s = reHTMLComment.ReplaceAllString(s, " ")
	s = reHTMLBlockEnd.ReplaceAllString(s, "\n")
	s = reHTMLBreak.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		if ln = strings.TrimSpace(reSpaceRun.ReplaceAllString(ln, " ")); ln != "" {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// sha256Hex 返回内容的十六进制 SHA-256 指纹。
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// diffSyncItems 逐条算指纹并与上次记录比对：指纹相同判为未变更。
// 返回每条的变化情况，以及本次用于持久化的 {名称: 指纹} 映射。
func diffSyncItems(items []syncItem, prev map[string]string) ([]syncChange, map[string]string) {
	changes := make([]syncChange, 0, len(items))
	next := make(map[string]string, len(items))
	for _, it := range items {
		h := sha256Hex(it.Content)
		ch := syncChange{Item: it, Hash: h}
		if old, ok := prev[it.Name]; !ok || old != h {
			ch.Changed = true
		}
		changes = append(changes, ch)
		next[it.Name] = h
	}
	return changes, next
}

// parseHashMap 解析库里的 last_hash JSON；空或非法返回空映射。
func parseHashMap(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		out = map[string]string{}
	}
	return out
}

// marshalHashMap 把 {名称: 指纹} 映射序列化成 JSON 文本；失败返回空串。
func marshalHashMap(m map[string]string) string {
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

// asString 把任意 JSON / 数据库值转成字符串。
func asString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(t, 10)
	case json.Number:
		return t.String()
	case time.Time:
		return t.Format(time.RFC3339)
	default:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprint(t)
	}
}

// ---------- SSRF 防护 ----------

// guardURL 校验目标：scheme 仅限 http/https，默认拒绝解析到私网 / 回环 / 链路本地地址的目标。
func guardURL(ctx context.Context, rawURL string, allowPrivate bool) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("URL 非法: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("只支持 http/https，收到 %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("URL 缺少主机名")
	}
	if allowPrivate {
		return nil
	}
	return checkPublicHost(ctx, host)
}

// checkPublicHost 报告主机是否可访问：IP 直接判定，域名解析后任一结果落在内网段即拦截。
func checkPublicHost(ctx context.Context, host string) error {
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return fmt.Errorf("目标地址 %s 属于私网/回环/链路本地，已拦截", host)
		}
		return nil
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return fmt.Errorf("不允许访问 %s", host)
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("域名解析失败: %w", err)
	}
	for _, ip := range ips {
		if !isBlockedIP(ip) {
			return nil
		}
	}
	return fmt.Errorf("%s 解析到的地址均属于私网/回环/链路本地，已拦截", host)
}

// resolvePublicIPs 解析主机名得到可连接的公网 IP；命中内网 / 回环 / 链路本地 / 元数据地址则报错。
func resolvePublicIPs(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("目标地址 %s 属于私网/回环/链路本地，已拦截", host)
		}
		return []net.IP{ip}, nil
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return nil, fmt.Errorf("不允许访问 %s", host)
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("域名解析失败: %w", err)
	}
	var out []net.IP
	for _, ip := range ips {
		if !isBlockedIP(ip) {
			out = append(out, ip)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 解析到的地址均属于私网/回环/链路本地，已拦截", host)
	}
	return out, nil
}

// isBlockedIP 判断 IP 是否属于禁止访问的地址段（含 169.254.169.254 云元数据）。
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 {
			return true
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 { // 100.64.0.0/10 CGNAT
			return true
		}
	}
	return false
}

// newSyncHTTPClient 构造同步专用客户端：拨号前拦截内网地址（重定向每一跳都会重新经过拨号检查），
// 不吃环境代理，限制重定向次数。allowPrivate=true 时放行（仅本地可信源 / 测试）。
func newSyncHTTPClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivate {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := resolvePublicIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			if lastErr == nil {
				lastErr = errors.New("无可用的外网地址")
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   syncTimeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("重定向次数过多")
			}
			return nil
		},
	}
}
