package ragdoc

// 本文件实现 SaaS / 对象存储类数据源的「真实拉取」：
// kind ∈ {confluence, jira, gitlab, gdrive, notion, sharepoint, feishu, dingtalk, s3}。
//
// 与 sync_fetch.go 的约定一致：config 是 map[string]string（值经 core/secret 加密存储），
// baseUrl 一律可覆盖（便于私有化部署与 httptest 单测），allowPrivate 控制是否允许私网 / 回环地址。
// 统一契约：条目级失败进 warns（不影响其它条目），只有配置非法才返回 error；
// 返回条目数受 config.maxItems 限制（默认 200、硬上限 1000），响应体受 syncMaxBodyBytes 限制。
//
// 配置示例（config 为 JSON 文本，值都是字符串）：
//   confluence: {"baseUrl":"https://wiki.corp","spaceKey":"ENG","token":"<PAT>","limit":"25"}
//   jira:       {"baseUrl":"https://jira.corp","jql":"project = ENG ORDER BY updated DESC","token":"<PAT>","limit":"50"}
//   gitlab:     {"baseUrl":"https://gitlab.corp","project":"group/repo","ref":"main","path":"docs","exts":[".md",".txt"],"token":"<PAT>"}
//   gdrive:     {"token":"<OAuth>","q":"'<folderId>' in parents and trashed = false"}
//   notion:     {"token":"<integration>","notionVersion":"2022-06-28","query":"roadmap"}
//   sharepoint: {"siteId":"contoso.sharepoint.com,<site>,<web>","token":"<Graph>","folder":"Shared Documents"}
//   feishu:     {"appId":"cli_x","appSecret":"<secret>","docIds":["doxcnXXXX"]}   或 {"token":"<tenant_access_token>",...}
//   dingtalk:   {"appKey":"<appKey>","appSecret":"<appSecret>","workspaceId":"<ws>","exts":[".md"]}
//                或 {"token":"<access_token>","docIds":["<dentryUuid>"]}；正文 / 列表路径可用 contentPathTemplate / listPathTemplate 覆盖
//   s3:         {"endpoint":"https://s3.<region>.amazonaws.com","region":"<region>","bucket":"<bucket>","accessKey":"<AK>","secretKey":"<SK>","prefix":"docs/","exts":[".md"]}
//                （内置 AWS SigV4 签名，path-style）；也可用预签名模式：{"listUrl":"<预签名 ListObjectsV2 URL>","objectUrlTemplate":"https://host/bucket/{key}"}
// 注意：config 的值都是字符串——列表类（如 exts）写成逗号分隔串 "exts":".md,.txt"，或 JSON 数组文本 "exts":"[\".md\",\".txt\"]"。
//
// s3 支持两种鉴权：① 提供 accessKey/secretKey（+region/bucket/endpoint）→ 内置 AWS SigV4 签名；② 预签名 listUrl + 对象 URL 模板。
// dingtalk：accessToken 走 POST /v1.0/oauth2/accessToken（appKey/appSecret），后续请求带 x-acs-dingtalk-access-token 头。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// saasMaxItems 是 SaaS 数据源单次拉取条目数的默认上限。
	saasMaxItems = 200
	// saasMaxItemsCap 是 SaaS 数据源单次拉取条目数的硬上限。
	saasMaxItemsCap = 1000
)

// saasTextExts 是默认允许同步的文本类扩展名（可用 config.exts 覆盖）。
var saasTextExts = map[string]bool{
	".md": true, ".markdown": true, ".txt": true, ".rst": true, ".adoc": true,
	".html": true, ".htm": true, ".json": true, ".csv": true, ".yaml": true, ".yml": true, ".xml": true,
}

// ---------- 公共小工具 ----------

func cfgInt(cfg map[string]string, key string, def int) int {
	if v := cfgGet(cfg, key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// saasMax 取条目上限（默认 saasMaxItems，硬顶 saasMaxItemsCap）。
func saasMax(cfg map[string]string) int {
	n := cfgInt(cfg, "maxItems", saasMaxItems)
	if n <= 0 {
		n = saasMaxItems
	}
	if n > saasMaxItemsCap {
		n = saasMaxItemsCap
	}
	return n
}

func saasBase(cfg map[string]string, def string) string {
	if b := cfgGet(cfg, "baseUrl"); b != "" {
		return strings.TrimRight(b, "/")
	}
	return strings.TrimRight(def, "/")
}

func joinURL(base, p string) string {
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(p, "/")
}

// saasHeaders 合并自定义请求头与鉴权头；authStyle ∈ {bearer, token, private-token}。
// 同时提供 token 与 username 时优先用 token。
func saasHeaders(cfg map[string]string, authStyle string) map[string]string {
	h := map[string]string{}
	for k, v := range cfgHeaders(cfg, "headers") {
		h[k] = v
	}
	token := cfgGet(cfg, "token")
	if token == "" {
		token = cfgGet(cfg, "apiToken")
	}
	user, pass := cfgGet(cfg, "username"), cfgGet(cfg, "password")
	switch {
	case token != "":
		switch authStyle {
		case "token":
			h["Authorization"] = "token " + token
		case "private-token":
			h["PRIVATE-TOKEN"] = token
		default:
			h["Authorization"] = "Bearer " + token
		}
	case user != "":
		h["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	}
	return h
}

func saasGET(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, opts syncOptions) ([]byte, error) {
	return saasDo(ctx, client, http.MethodGet, rawURL, headers, nil, opts)
}

func saasPOSTJSON(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, payload any, opts syncOptions) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	h := map[string]string{"Content-Type": "application/json"}
	for k, v := range headers {
		h[k] = v
	}
	return saasDo(ctx, client, http.MethodPost, rawURL, h, bytes.NewReader(body), opts)
}

func saasDo(ctx context.Context, client *http.Client, method, rawURL string, headers map[string]string, body io.Reader, opts syncOptions) ([]byte, error) {
	if err := guardURL(ctx, rawURL, opts.allowPrivate); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", syncUserAgent)
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, syncMaxBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, clipName(string(raw)))
	}
	return raw, nil
}

// saasDecode 解析 JSON（UseNumber，避免大整数精度丢失）。
func saasDecode(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("响应不是合法 JSON: %w", err)
	}
	return nil
}

// saasText 把 JSON 值转成文本：字符串原样，其它类型序列化。
func saasText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", t)
	}
}

// saasItem 按扩展名过滤 + 清洗内容后追加条目；内容为空只进 warns。
func saasItem(items []syncItem, warns []string, cfg map[string]string, name, content string, max int) ([]syncItem, []string) {
	if len(items) >= max {
		return items, warns
	}
	content = strings.TrimSpace(content)
	if content == "" {
		warns = append(warns, "跳过空内容: "+clipName(name))
		return items, warns
	}
	name = clipName(name)
	if name == "" {
		warns = append(warns, "跳过无名称条目")
		return items, warns
	}
	if !saasExtAllowed(cfg, name) {
		return items, warns
	}
	return append(items, syncItem{Name: name, Content: content}), warns
}

func saasExtAllowed(cfg map[string]string, name string) bool {
	exts := cfgList(cfg, "exts")
	ext := strings.ToLower(path.Ext(name))
	if len(exts) == 0 {
		// 无扩展名（如 Confluence / Jira 的标题）默认放行。
		return ext == "" || saasTextExts[ext]
	}
	for _, e := range exts {
		if e = strings.ToLower(strings.TrimSpace(e)); e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if e == ext {
			return true
		}
	}
	return false
}

// ---------- Confluence ----------

func fetchConfluence(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "")
	if base == "" {
		return nil, nil, errors.New("confluence: baseUrl 不能为空")
	}
	space := cfgGet(cfg, "spaceKey")
	if space == "" {
		space = cfgGet(cfg, "space")
	}
	if space == "" {
		return nil, nil, errors.New("confluence: spaceKey 不能为空")
	}
	limit := cfgInt(cfg, "limit", 25)
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := saasHeaders(cfg, "bearer")

	q := url.Values{}
	q.Set("spaceKey", space)
	q.Set("type", "page")
	q.Set("limit", strconv.Itoa(limit))
	q.Set("expand", "body.storage")
	next := "/rest/api/content?" + q.Encode()

	var items []syncItem
	var warns []string
	for next != "" && len(items) < max {
		raw, err := saasGET(ctx, client, joinURL(base, next), headers, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("confluence: %w", err)
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			return nil, nil, fmt.Errorf("confluence: %w", err)
		}
		els := toElements(nodeAt(root, "results"))
		if len(els) == 0 {
			break
		}
		for _, el := range els {
			title := strings.TrimSpace(asString(nodeAt(el, "title")))
			body := htmlToText(asString(nodeAt(el, "body.storage.value")))
			items, warns = saasItem(items, warns, cfg, title, body, max)
		}
		next = strings.TrimSpace(asString(nodeAt(root, "_links.next")))
	}
	return items, warns, nil
}

// ---------- Jira ----------

func fetchJira(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "")
	if base == "" {
		return nil, nil, errors.New("jira: baseUrl 不能为空")
	}
	jql := cfgGet(cfg, "jql")
	if jql == "" {
		jql = "order by updated DESC"
	}
	limit := cfgInt(cfg, "limit", 50)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := saasHeaders(cfg, "bearer")

	var items []syncItem
	var warns []string
	startAt := 0
	for len(items) < max {
		q := url.Values{}
		q.Set("jql", jql)
		q.Set("maxResults", strconv.Itoa(limit))
		q.Set("startAt", strconv.Itoa(startAt))
		q.Set("fields", "summary,description")
		raw, err := saasGET(ctx, client, joinURL(base, "/rest/api/2/search")+"?"+q.Encode(), headers, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("jira: %w", err)
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			return nil, nil, fmt.Errorf("jira: %w", err)
		}
		els := toElements(nodeAt(root, "issues"))
		if len(els) == 0 {
			break
		}
		for _, el := range els {
			key := strings.TrimSpace(asString(nodeAt(el, "key")))
			summary := strings.TrimSpace(asString(nodeAt(el, "fields.summary")))
			desc := strings.TrimSpace(saasText(nodeAt(el, "fields.description")))
			name := strings.TrimSpace(key + " " + summary)
			content := desc
			if !strings.Contains(desc, summary) && summary != "" {
				content = summary + "\n" + desc
			}
			if content == "" {
				content = name
			}
			items, warns = saasItem(items, warns, cfg, name, content, max)
		}
		if len(els) < limit {
			break
		}
		startAt += limit
	}
	return items, warns, nil
}

// ---------- GitLab ----------

func fetchGitLab(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "")
	if base == "" {
		return nil, nil, errors.New("gitlab: baseUrl 不能为空")
	}
	project := cfgGet(cfg, "project")
	if project == "" {
		project = cfgGet(cfg, "projectId")
	}
	if project == "" {
		return nil, nil, errors.New("gitlab: project 不能为空（ID 或 group/repo 路径）")
	}
	ref := cfgGet(cfg, "ref")
	if ref == "" {
		ref = "main"
	}
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := saasHeaders(cfg, "private-token")
	encProj := url.PathEscape(project)

	var items []syncItem
	var warns []string
	page := 1
	for len(items) < max {
		q := url.Values{}
		q.Set("recursive", "true")
		q.Set("per_page", "100")
		q.Set("page", strconv.Itoa(page))
		if sub := cfgGet(cfg, "path"); sub != "" {
			q.Set("path", sub)
		}
		listURL := joinURL(base, "/api/v4/projects/"+encProj+"/repository/tree") + "?" + q.Encode()
		raw, err := saasGET(ctx, client, listURL, headers, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("gitlab: %w", err)
		}
		var arr []any
		if err := saasDecode(raw, &arr); err != nil {
			return nil, nil, fmt.Errorf("gitlab: %w", err)
		}
		if len(arr) == 0 {
			break
		}
		for _, el := range arr {
			if len(items) >= max {
				break
			}
			if asString(nodeAt(el, "type")) != "blob" {
				continue
			}
			filePath := strings.TrimSpace(asString(nodeAt(el, "path")))
			if filePath == "" || !saasExtAllowed(cfg, filePath) {
				continue
			}
			fq := url.Values{}
			fq.Set("ref", ref)
			fileURL := joinURL(base, "/api/v4/projects/"+encProj+"/repository/files/"+url.PathEscape(filePath)+"/raw") + "?" + fq.Encode()
			body, ferr := saasGET(ctx, client, fileURL, headers, opts)
			if ferr != nil {
				warns = append(warns, filePath+": "+ferr.Error())
				continue
			}
			items, warns = saasItem(items, warns, cfg, filePath, string(body), max)
		}
		if len(arr) < 100 {
			break
		}
		page++
	}
	return items, warns, nil
}

// ---------- Google Drive ----------

func fetchGDrive(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "https://www.googleapis.com")
	max := saasMax(cfg)
	pageSize := cfgInt(cfg, "pageSize", 50)
	if pageSize <= 0 || pageSize > 1000 {
		pageSize = 50
	}
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := saasHeaders(cfg, "bearer")

	var items []syncItem
	var warns []string
	pageToken := ""
	for len(items) < max {
		q := url.Values{}
		q.Set("pageSize", strconv.Itoa(pageSize))
		q.Set("fields", "nextPageToken,files(id,name,mimeType)")
		if v := cfgGet(cfg, "q"); v != "" {
			q.Set("q", v)
		}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		raw, err := saasGET(ctx, client, joinURL(base, "/drive/v3/files")+"?"+q.Encode(), headers, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("gdrive: %w", err)
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			return nil, nil, fmt.Errorf("gdrive: %w", err)
		}
		els := toElements(nodeAt(root, "files"))
		if len(els) == 0 {
			break
		}
		for _, el := range els {
			if len(items) >= max {
				break
			}
			id := strings.TrimSpace(asString(nodeAt(el, "id")))
			name := strings.TrimSpace(asString(nodeAt(el, "name")))
			mime := asString(nodeAt(el, "mimeType"))
			if id == "" {
				continue
			}
			if !saasExtAllowed(cfg, name) && !strings.HasPrefix(mime, "application/vnd.google-apps.") {
				continue
			}
			var body []byte
			var ferr error
			if strings.HasPrefix(mime, "application/vnd.google-apps.") {
				body, ferr = saasGET(ctx, client, joinURL(base, "/drive/v3/files/"+url.PathEscape(id)+"/export")+"?mimeType=text%2Fplain", headers, opts)
			} else {
				body, ferr = saasGET(ctx, client, joinURL(base, "/drive/v3/files/"+url.PathEscape(id))+"?alt=media", headers, opts)
			}
			if ferr != nil {
				warns = append(warns, name+": "+ferr.Error())
				continue
			}
			items, warns = saasItem(items, warns, cfg, name, htmlToText(string(body)), max)
		}
		pageToken = strings.TrimSpace(asString(nodeAt(root, "nextPageToken")))
		if pageToken == "" {
			break
		}
	}
	return items, warns, nil
}

// ---------- Notion ----------

func fetchNotion(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "https://api.notion.com")
	version := cfgGet(cfg, "notionVersion")
	if version == "" {
		version = "2022-06-28"
	}
	max := saasMax(cfg)
	pageSize := cfgInt(cfg, "pageSize", 50)
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := saasHeaders(cfg, "bearer")
	headers["Notion-Version"] = version

	var items []syncItem
	var warns []string
	cursor := ""
	for len(items) < max {
		payload := map[string]any{
			"filter":    map[string]any{"property": "object", "value": "page"},
			"page_size": pageSize,
			"sort":      map[string]any{"direction": "descending", "timestamp": "last_edited_time"},
		}
		if v := cfgGet(cfg, "query"); v != "" {
			payload["query"] = v
		}
		if cursor != "" {
			payload["start_cursor"] = cursor
		}
		raw, err := saasPOSTJSON(ctx, client, joinURL(base, "/v1/search"), headers, payload, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("notion: %w", err)
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			return nil, nil, fmt.Errorf("notion: %w", err)
		}
		els := toElements(nodeAt(root, "results"))
		if len(els) == 0 {
			break
		}
		for _, el := range els {
			if len(items) >= max {
				break
			}
			id := strings.TrimSpace(asString(nodeAt(el, "id")))
			if id == "" {
				continue
			}
			title := notionTitle(nodeAt(el, "properties"))
			body, ferr := notionBlocks(ctx, client, base, id, headers, opts)
			if ferr != nil {
				warns = append(warns, "blocks "+id+": "+ferr.Error())
			}
			content := strings.TrimSpace(body)
			if content == "" {
				content = title
			}
			if title == "" {
				title = "notion-" + id
			}
			items, warns = saasItem(items, warns, cfg, title, content, max)
		}
		if hasMore, _ := nodeAt(root, "has_more").(bool); !hasMore {
			break
		}
		cursor = strings.TrimSpace(asString(nodeAt(root, "next_cursor")))
		if cursor == "" {
			break
		}
	}
	return items, warns, nil
}

func notionTitle(props any) string {
	m, ok := props.(map[string]any)
	if !ok {
		return ""
	}
	for _, v := range m {
		arr, ok := lookupPath(v, "title")
		if !ok {
			continue
		}
		var sb strings.Builder
		for _, seg := range toElements(arr) {
			if s, ok := lookupPath(seg, "plain_text"); ok {
				sb.WriteString(asString(s))
			}
		}
		if s := strings.TrimSpace(sb.String()); s != "" {
			return s
		}
	}
	return ""
}

func notionBlocks(ctx context.Context, client *http.Client, base, pageID string, headers map[string]string, opts syncOptions) (string, error) {
	var sb strings.Builder
	cursor := ""
	for {
		q := url.Values{}
		q.Set("page_size", "100")
		if cursor != "" {
			q.Set("start_cursor", cursor)
		}
		u := joinURL(base, "/v1/blocks/"+url.PathEscape(pageID)+"/children") + "?" + q.Encode()
		raw, err := saasGET(ctx, client, u, headers, opts)
		if err != nil {
			return "", err
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			return "", err
		}
		els := toElements(nodeAt(root, "results"))
		if len(els) == 0 {
			break
		}
		for _, el := range els {
			sb.WriteString(notionBlockText(el))
			sb.WriteString("\n")
		}
		if len(els) < 100 {
			break
		}
		cursor = strings.TrimSpace(asString(nodeAt(root, "next_cursor")))
		if cursor == "" {
			break
		}
	}
	return sb.String(), nil
}

func notionBlockText(el any) string {
	typ := asString(nodeAt(el, "type"))
	if typ == "" {
		return ""
	}
	rt, ok := lookupPath(el, typ+".rich_text")
	if !ok {
		return ""
	}
	var sb strings.Builder
	for _, seg := range toElements(rt) {
		if s, ok := lookupPath(seg, "plain_text"); ok {
			sb.WriteString(asString(s))
		}
	}
	return sb.String()
}

// ---------- SharePoint（Microsoft Graph） ----------

func fetchSharePoint(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "https://graph.microsoft.com")
	siteID := cfgGet(cfg, "siteId")
	if siteID == "" {
		return nil, nil, errors.New("sharepoint: siteId 不能为空")
	}
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := saasHeaders(cfg, "bearer")
	encSite := url.PathEscape(siteID)

	rootPath := "/v1.0/sites/" + encSite + "/drive/root"
	if folder := cfgGet(cfg, "folder"); folder != "" {
		rootPath = "/v1.0/sites/" + encSite + "/drive/root:/" + strings.Trim(folder, "/")
	}
	q := url.Values{}
	q.Set("$top", "200")
	next := joinURL(base, rootPath+"/children") + "?" + q.Encode()

	var items []syncItem
	var warns []string
	for next != "" && len(items) < max {
		raw, err := saasGET(ctx, client, next, headers, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("sharepoint: %w", err)
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			return nil, nil, fmt.Errorf("sharepoint: %w", err)
		}
		els := toElements(nodeAt(root, "value"))
		if len(els) == 0 {
			break
		}
		for _, el := range els {
			if len(items) >= max {
				break
			}
			if _, isFolder := lookupPath(el, "folder"); isFolder {
				continue
			}
			if _, isFile := lookupPath(el, "file"); !isFile {
				continue
			}
			id := strings.TrimSpace(asString(nodeAt(el, "id")))
			name := strings.TrimSpace(asString(nodeAt(el, "name")))
			if id == "" || !saasExtAllowed(cfg, name) {
				continue
			}
			body, ferr := saasGET(ctx, client, joinURL(base, "/v1.0/sites/"+encSite+"/drive/items/"+url.PathEscape(id)+"/content"), headers, opts)
			if ferr != nil {
				warns = append(warns, name+": "+ferr.Error())
				continue
			}
			items, warns = saasItem(items, warns, cfg, name, htmlToText(string(body)), max)
		}
		next = strings.TrimSpace(asString(nodeAt(root, "@odata.nextLink")))
	}
	return items, warns, nil
}

// ---------- 飞书文档 ----------

func fetchFeishu(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "https://open.feishu.cn")
	docIDs := cfgList(cfg, "docIds")
	if len(docIDs) == 0 {
		docIDs = cfgList(cfg, "documentIds")
	}
	if len(docIDs) == 0 {
		return nil, nil, errors.New("feishu: docIds 不能为空（文档 ID 列表）")
	}
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)

	token := cfgGet(cfg, "token")
	if token == "" {
		appID, appSecret := cfgGet(cfg, "appId"), cfgGet(cfg, "appSecret")
		if appID == "" || appSecret == "" {
			return nil, nil, errors.New("feishu: 需要 token，或同时提供 appId / appSecret 换取 tenant_access_token")
		}
		raw, err := saasPOSTJSON(ctx, client, joinURL(base, "/open-apis/auth/v3/tenant_access_token/internal"), nil,
			map[string]string{"app_id": appID, "app_secret": appSecret}, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("feishu: 换取 tenant_access_token 失败: %w", err)
		}
		var tr any
		if err := saasDecode(raw, &tr); err != nil {
			return nil, nil, fmt.Errorf("feishu: %w", err)
		}
		token = strings.TrimSpace(asString(nodeAt(tr, "tenant_access_token")))
		if token == "" {
			return nil, nil, errors.New("feishu: 响应里没有 tenant_access_token（请检查 appId / appSecret）")
		}
	}
	headers := saasHeaders(cfg, "bearer")
	headers["Authorization"] = "Bearer " + token

	var items []syncItem
	var warns []string
	for _, docID := range docIDs {
		if len(items) >= max {
			break
		}
		docID = strings.TrimSpace(docID)
		if docID == "" {
			continue
		}
		title := ""
		if raw, err := saasGET(ctx, client, joinURL(base, "/open-apis/docx/v1/documents/"+url.PathEscape(docID)), headers, opts); err == nil {
			var meta any
			if saasDecode(raw, &meta) == nil {
				title = strings.TrimSpace(asString(nodeAt(meta, "data.document.title")))
			}
		}
		raw, err := saasGET(ctx, client, joinURL(base, "/open-apis/docx/v1/documents/"+url.PathEscape(docID)+"/raw_content"), headers, opts)
		if err != nil {
			warns = append(warns, docID+": "+err.Error())
			continue
		}
		var root any
		if err := saasDecode(raw, &root); err != nil {
			warns = append(warns, docID+": "+err.Error())
			continue
		}
		if code := asString(nodeAt(root, "code")); code != "" && code != "0" {
			warns = append(warns, docID+": 飞书返回 code="+code+" "+asString(nodeAt(root, "msg")))
			continue
		}
		if title == "" {
			title = docID
		}
		items, warns = saasItem(items, warns, cfg, title, asString(nodeAt(root, "data.content")), max)
	}
	return items, warns, nil
}

// ---------- S3 / 兼容对象存储（预签名 listUrl + 对象 URL 模板） ----------

type s3ListResult struct {
	Contents []struct {
		Key  string "xml:\"Key\""
		Size string "xml:\"Size\""
	} "xml:\"Contents\""
	IsTruncated           bool   "xml:\"IsTruncated\""
	NextContinuationToken string "xml:\"NextContinuationToken\""
}

func fetchS3(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	if accessKey, secretKey := cfgGet(cfg, "accessKey"), cfgGet(cfg, "secretKey"); accessKey != "" && secretKey != "" {
		return fetchS3SigV4(ctx, cfg, opts, accessKey, secretKey)
	}
	listURL := cfgGet(cfg, "listUrl")
	template := cfgGet(cfg, "objectUrlTemplate")
	if template == "" {
		if b := cfgGet(cfg, "baseUrl"); b != "" {
			template = strings.TrimRight(b, "/") + "/{key}"
		}
	}
	if listURL == "" || template == "" {
		return nil, nil, errors.New("s3: 需要 listUrl（预签名 ListObjectsV2 URL）与 objectUrlTemplate（含 {key} 的对象地址模板，或用 baseUrl）")
	}
	if !strings.Contains(template, "{key}") {
		return nil, nil, errors.New("s3: objectUrlTemplate 必须包含 {key} 占位符")
	}
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)
	headers := cfgHeaders(cfg, "headers")

	var items []syncItem
	var warns []string
	next := listURL
	for next != "" && len(items) < max {
		raw, err := saasGET(ctx, client, next, headers, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("s3: 列对象失败: %w", err)
		}
		var res s3ListResult
		if err := xml.Unmarshal(raw, &res); err != nil {
			return nil, nil, fmt.Errorf("s3: listUrl 响应不是合法 ListBucketResult XML: %w", err)
		}
		for _, obj := range res.Contents {
			if len(items) >= max {
				break
			}
			key := strings.TrimSpace(obj.Key)
			if key == "" || strings.HasSuffix(key, "/") || !saasExtAllowed(cfg, key) {
				continue
			}
			objURL := strings.ReplaceAll(template, "{key}", url.PathEscape(key))
			body, ferr := saasGET(ctx, client, objURL, headers, opts)
			if ferr != nil {
				warns = append(warns, key+": "+ferr.Error())
				continue
			}
			items, warns = saasItem(items, warns, cfg, key, htmlToText(string(body)), max)
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			break
		}
		next = listURL + "&continuation-token=" + url.QueryEscape(res.NextContinuationToken)
	}
	return items, warns, nil
}

// nodeAt 是 lookupPath 的便捷封装：命中返回值，未命中返回 nil。
func nodeAt(root any, p string) any {
	v, _ := lookupPath(root, p)
	return v
}

// ---------- 钉钉文档 ----------

// fetchDingtalk 拉取钉钉文档：
//
//	鉴权：token 直填，或用 appKey/appSecret 走 POST /v1.0/oauth2/accessToken 换取；
//	清单：显式 docIds，或用 workspaceId 走 listPathTemplate（默认 /v1.0/doc/workspaces/{workspaceId}/dentries）列目录；
//	正文：按 contentPathTemplate（默认 /v1.0/doc/docs/{docId}）逐篇拉取。
func fetchDingtalk(ctx context.Context, cfg map[string]string, opts syncOptions) ([]syncItem, []string, error) {
	base := saasBase(cfg, "https://api.dingtalk.com")
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)

	token := cfgGet(cfg, "token")
	if token == "" {
		appKey, appSecret := cfgGet(cfg, "appKey"), cfgGet(cfg, "appSecret")
		if appKey == "" || appSecret == "" {
			return nil, nil, errors.New("dingtalk: 需要 token，或同时提供 appKey / appSecret 换取 accessToken")
		}
		raw, err := saasPOSTJSON(ctx, client, joinURL(base, "/v1.0/oauth2/accessToken"), nil,
			map[string]string{"appKey": appKey, "appSecret": appSecret}, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("dingtalk: 换取 accessToken 失败: %w", err)
		}
		var tr any
		if err := saasDecode(raw, &tr); err != nil {
			return nil, nil, fmt.Errorf("dingtalk: %w", err)
		}
		token = strings.TrimSpace(asString(nodeAt(tr, "accessToken")))
		if token == "" {
			return nil, nil, errors.New("dingtalk: 响应里没有 accessToken（请检查 appKey / appSecret）")
		}
	}
	headers := saasHeaders(cfg, "bearer")
	headers["x-acs-dingtalk-access-token"] = token

	type dingDoc struct{ id, name string }
	var docs []dingDoc
	for _, id := range cfgList(cfg, "docIds") {
		if id = strings.TrimSpace(id); id != "" {
			docs = append(docs, dingDoc{id: id, name: id})
		}
	}

	if len(docs) == 0 {
		wsID := cfgGet(cfg, "workspaceId")
		if wsID == "" {
			return nil, nil, errors.New("dingtalk: 需要 docIds（文档 ID 列表）或 workspaceId（列目录）")
		}
		listTpl := cfgGet(cfg, "listPathTemplate")
		if listTpl == "" {
			listTpl = "/v1.0/doc/workspaces/{workspaceId}/dentries"
		}
		listPath := strings.ReplaceAll(listTpl, "{workspaceId}", url.PathEscape(wsID))
		next := ""
		for len(docs) < max {
			u := withQuery(joinURL(base, listPath), "maxResults", strconv.Itoa(max-len(docs)))
			u = withQuery(u, "nextToken", next)
			raw, err := saasGET(ctx, client, u, headers, opts)
			if err != nil {
				return nil, nil, fmt.Errorf("dingtalk: 列文档失败: %w", err)
			}
			var root any
			if err := saasDecode(raw, &root); err != nil {
				return nil, nil, fmt.Errorf("dingtalk: %w", err)
			}
			els := toElements(nodeAt(root, "dentries"))
			for _, el := range els {
				if len(docs) >= max {
					break
				}
				if strings.EqualFold(strings.TrimSpace(asString(nodeAt(el, "type"))), "folder") {
					continue
				}
				id := asString(nodeAt(el, "dentryUuid"))
				if id == "" {
					id = asString(nodeAt(el, "dentryId"))
				}
				if id == "" {
					id = asString(nodeAt(el, "docId"))
				}
				if id == "" {
					continue
				}
				name := strings.TrimSpace(asString(nodeAt(el, "name")))
				if name == "" {
					name = id
				}
				docs = append(docs, dingDoc{id: id, name: name})
			}
			next = strings.TrimSpace(asString(nodeAt(root, "nextToken")))
			if next == "" || len(els) == 0 {
				break
			}
		}
	}
	if len(docs) == 0 {
		return nil, nil, errors.New("dingtalk: 未取到任何文档（检查 workspaceId / docIds 或接口权限）")
	}

	contentTpl := cfgGet(cfg, "contentPathTemplate")
	if contentTpl == "" {
		contentTpl = "/v1.0/doc/docs/{docId}"
	}
	var items []syncItem
	var warns []string
	for _, dc := range docs {
		if len(items) >= max {
			break
		}
		cp := strings.ReplaceAll(contentTpl, "{docId}", url.PathEscape(dc.id))
		cp = strings.ReplaceAll(cp, "{dentryUuid}", url.PathEscape(dc.id))
		raw, err := saasGET(ctx, client, joinURL(base, cp), headers, opts)
		if err != nil {
			warns = append(warns, dc.id+": "+err.Error())
			continue
		}
		items, warns = saasItem(items, warns, cfg, dc.name, dingtalkContent(raw), max)
	}
	return items, warns, nil
}

// dingtalkContent 从钉钉文档正文响应里取文本：JSON 取常见字段，非 JSON 视为纯文本。
func dingtalkContent(raw []byte) string {
	var root any
	if err := saasDecode(raw, &root); err == nil && root != nil {
		for _, p := range []string{"content", "data.content", "text", "data.text"} {
			if s := strings.TrimSpace(asString(nodeAt(root, p))); s != "" {
				return s
			}
		}
		return saasText(root)
	}
	return string(raw)
}

// withQuery 在 URL 后追加一个查询参数（值为空则原样返回）。
func withQuery(rawURL, key, val string) string {
	if val == "" {
		return rawURL
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + key + "=" + url.QueryEscape(val)
}

// ---------- AWS SigV4（S3 直连签名） ----------

// sigV4Signer 按 AWS Signature Version 4 对单个请求签名（service 固定 s3）。
type sigV4Signer struct {
	accessKey    string
	secretKey    string
	sessionToken string
	region       string
	service      string
	now          time.Time
}

// sign 就地给 req 加上 x-amz-date / x-amz-content-sha256 / Authorization。
func (s *sigV4Signer) sign(req *http.Request) {
	payloadHash := hexSHA256(nil) // GET 无正文：SHA256("")
	amzDate := s.now.UTC().Format("20060102T150405Z")
	dateStamp := s.now.UTC().Format("20060102")

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	canonHeaders := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if s.sessionToken != "" {
		req.Header.Set("x-amz-security-token", s.sessionToken)
		canonHeaders["x-amz-security-token"] = s.sessionToken
	}
	names := make([]string, 0, len(canonHeaders))
	for k := range canonHeaders {
		names = append(names, k)
	}
	sort.Strings(names)
	var hb strings.Builder
	for _, k := range names {
		hb.WriteString(k)
		hb.WriteString(":")
		hb.WriteString(strings.TrimSpace(canonHeaders[k]))
		hb.WriteString("\n")
	}
	signedHeaders := strings.Join(names, ";")

	canonicalURI := awsURIEncode(req.URL.Path, false)
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQueryString(req.URL),
		hb.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := dateStamp + "/" + s.region + "/" + s.service + "/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hexSHA256([]byte(canonicalRequest)),
	}, "\n")

	key := hmacSHA256([]byte("AWS4"+s.secretKey), dateStamp)
	key = hmacSHA256(key, s.region)
	key = hmacSHA256(key, s.service)
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, stringToSign))

	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.accessKey+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+signature)
}

// get 发起经 SigV4 签名的 GET 并返回响应体。
func (s *sigV4Signer) get(ctx context.Context, client *http.Client, rawURL string, opts syncOptions) ([]byte, error) {
	if err := guardURL(ctx, rawURL, opts.allowPrivate); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", syncUserAgent)
	req.Header.Set("Accept", "*/*")
	s.sign(req)
	return doRead(client, req)
}

// doRead 发送请求并读取响应体（非 2xx 视为错误）。
func doRead(client *http.Client, req *http.Request) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, syncMaxBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, clipName(string(raw)))
	}
	return raw, nil
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// awsURIEncode 按 AWS SigV4 规则做 RFC3986 百分号编码；encodeSlash=false 时保留 '/'。
func awsURIEncode(s string, encodeSlash bool) string {
	const unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.~"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case strings.IndexByte(unreserved, c) >= 0:
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteString(fmt.Sprintf("%%%02X", c))
		}
	}
	return b.String()
}

// canonicalQueryString 生成 SigV4 规范化查询串：按 key、值排序后 AWS 百分号编码。
func canonicalQueryString(u *url.URL) string {
	values := u.Query()
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		vs := append([]string(nil), values[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, awsURIEncode(k, true)+"="+awsURIEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}

// fetchS3SigV4 直连 S3（或兼容对象存储）并用 SigV4 签名，路径一律 path-style。
func fetchS3SigV4(ctx context.Context, cfg map[string]string, opts syncOptions, accessKey, secretKey string) ([]syncItem, []string, error) {
	region := cfgGet(cfg, "region")
	if region == "" {
		region = "us-east-1"
	}
	bucket := strings.TrimSpace(cfgGet(cfg, "bucket"))
	if bucket == "" {
		return nil, nil, errors.New("s3: 使用 SigV4 签名时需要 bucket")
	}
	host := cfgGet(cfg, "endpoint")
	if host == "" {
		host = cfgGet(cfg, "baseUrl")
	}
	if host == "" {
		host = "https://s3." + region + ".amazonaws.com"
	}
	host = strings.TrimRight(host, "/")
	prefix := cfgGet(cfg, "prefix")
	max := saasMax(cfg)
	client := newSyncHTTPClient(opts.allowPrivate)
	signer := &sigV4Signer{accessKey: accessKey, secretKey: secretKey, sessionToken: cfgGet(cfg, "sessionToken"),
		region: region, service: "s3", now: time.Now().UTC()}

	var items []syncItem
	var warns []string
	next := ""
	for len(items) < max {
		q := url.Values{}
		q.Set("list-type", "2")
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if next != "" {
			q.Set("continuation-token", next)
		}
		q.Set("max-keys", strconv.Itoa(max-len(items)+1))
		listURL := host + "/" + bucket + "?" + q.Encode()
		raw, err := signer.get(ctx, client, listURL, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("s3: 列对象失败: %w", err)
		}
		var res s3ListResult
		if err := xml.Unmarshal(raw, &res); err != nil {
			return nil, nil, fmt.Errorf("s3: 列表响应不是合法 ListBucketResult XML: %w", err)
		}
		for _, obj := range res.Contents {
			if len(items) >= max {
				break
			}
			key := strings.TrimSpace(obj.Key)
			if key == "" || strings.HasSuffix(key, "/") || !saasExtAllowed(cfg, key) {
				continue
			}
			objURL := host + "/" + bucket + "/" + s3EscapeKey(key)
			body, ferr := signer.get(ctx, client, objURL, opts)
			if ferr != nil {
				warns = append(warns, key+": "+ferr.Error())
				continue
			}
			items, warns = saasItem(items, warns, cfg, key, htmlToText(string(body)), max)
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			break
		}
		next = res.NextContinuationToken
	}
	return items, warns, nil
}

// s3EscapeKey 对对象 key 逐段做 URL 编码（保留 '/' 作为路径分隔）。
func s3EscapeKey(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
