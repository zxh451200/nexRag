package ragdoc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

// jsonList 把字符串切片编成配置里的 JSON 数组文本。
func jsonList(ss ...string) string {
	b, _ := json.Marshal(ss)
	return string(b)
}

func TestHTMLToText(t *testing.T) {
	page := `<html><head><style>.a{color:red}</style></head><body>
<article>
  <h1>Hello</h1>
  <p>World &amp; friends</p>
  <script>bad()</script>
  <!-- comment -->
</article>
</body></html>`
	got := htmlToText(extractBySelector(page, "article"))
	for _, want := range []string{"Hello", "World & friends"} {
		if !strings.Contains(got, want) {
			t.Fatalf("htmlToText missing %q in %q", want, got)
		}
	}
	for _, bad := range []string{"<", ">", "bad(", "color:red", "comment"} {
		if strings.Contains(got, bad) {
			t.Fatalf("htmlToText should drop %q, got %q", bad, got)
		}
	}
}

func TestExtractBySelector(t *testing.T) {
	page := `<body><nav>skip me</nav><article><p>keep me</p></article></body>`
	got := htmlToText(extractBySelector(page, "article"))
	if strings.Contains(got, "skip me") || !strings.Contains(got, "keep me") {
		t.Fatalf("selector extraction failed: %q", got)
	}
	if extractBySelector(page, ".cls") != page || extractBySelector(page, "") != page {
		t.Fatal("non-tag selector must fall back to whole document")
	}
	if extractBySelector(page, "section") != page {
		t.Fatal("missing tag must fall back to whole document")
	}
}

func TestSha256Hex(t *testing.T) {
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := sha256Hex("abc"); got != want {
		t.Fatalf("sha256Hex(abc) = %s, want %s", got, want)
	}
	if sha256Hex("a") == sha256Hex("b") {
		t.Fatal("different content must hash differently")
	}
}

func TestDiffSyncItemsChangeDetection(t *testing.T) {
	items := []syncItem{{Name: "https://x", Content: "first version"}}
	changes, prev := diffSyncItems(items, map[string]string{})
	if len(changes) != 1 || !changes[0].Changed {
		t.Fatalf("first sync must be a change: %+v", changes)
	}
	if changes[0].Hash != sha256Hex("first version") {
		t.Fatal("change hash must match content digest")
	}
	again, next := diffSyncItems(items, prev)
	if len(again) != 1 || again[0].Changed {
		t.Fatalf("identical content on second sync must be skipped: %+v", again)
	}
	if next["https://x"] != prev["https://x"] {
		t.Fatal("unchanged content must keep the same fingerprint")
	}
	changed, _ := diffSyncItems([]syncItem{{Name: "https://x", Content: "second version"}}, prev)
	if len(changed) != 1 || !changed[0].Changed {
		t.Fatal("changed content must be detected")
	}
	fresh, _ := diffSyncItems([]syncItem{{Name: "https://y", Content: "first version"}}, prev)
	if !fresh[0].Changed {
		t.Fatal("new name must be treated as added")
	}
}

func TestHashMapRoundTrip(t *testing.T) {
	if got := parseHashMap(""); len(got) != 0 {
		t.Fatalf("empty hash map: %v", got)
	}
	if got := parseHashMap("not json"); len(got) != 0 {
		t.Fatalf("invalid hash map: %v", got)
	}
	in := map[string]string{"a": "1", "b": "2"}
	got := parseHashMap(marshalHashMap(in))
	if len(got) != 2 || got["a"] != "1" || got["b"] != "2" {
		t.Fatalf("round trip: %v", got)
	}
}

func TestCfgList(t *testing.T) {
	if got := cfgList(map[string]string{"urls": `["a","b"]`}, "urls"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("json array: %v", got)
	}
	if got := cfgList(map[string]string{"urls": "a,b\nc"}, "urls"); len(got) != 3 {
		t.Fatalf("delimited: %v", got)
	}
	if got := cfgList(map[string]string{"urls": "https://only"}, "urls"); len(got) != 1 || got[0] != "https://only" {
		t.Fatalf("single value: %v", got)
	}
	if got := cfgList(map[string]string{}, "urls"); got != nil {
		t.Fatalf("absent key: %v", got)
	}
}

func TestGuardURLBlocksSSRF(t *testing.T) {
	ctx := context.Background()
	blocked := []string{
		"http://127.0.0.1/x",
		"http://[::1]/x",
		"http://10.1.2.3/x",
		"http://192.168.0.1/x",
		"http://172.16.5.5/x",
		"http://169.254.169.254/latest/meta-data",
		"http://0.0.0.0/x",
		"http://100.64.0.1/x",
		"http://localhost/x",
		"ftp://example.com/x",
		"file:///etc/passwd",
	}
	for _, raw := range blocked {
		if err := guardURL(ctx, raw, false); err == nil {
			t.Fatalf("expected %s to be blocked", raw)
		}
	}
	if err := guardURL(ctx, "http://8.8.8.8/x", false); err != nil {
		t.Fatalf("public IP must be allowed: %v", err)
	}
	if err := guardURL(ctx, "http://127.0.0.1/x", true); err != nil {
		t.Fatalf("allowPrivate must permit loopback: %v", err)
	}
	if err := guardURL(ctx, "ftp://127.0.0.1/x", true); err == nil {
		t.Fatal("allowPrivate must not bypass scheme check")
	}
}

func TestFetchWebScrapeAndStrip(t *testing.T) {
	page := `<html><body><article><h2>Title</h2><p>Body &amp; text</p></article></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	}))
	defer srv.Close()

	cfg := map[string]string{"urls": jsonList(srv.URL), "selector": "article", "allowPrivate": "true"}
	items, warns, err := fetchSyncItems(context.Background(), "web", cfg, nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %v", warns)
	}
	if len(items) != 1 || items[0].Name != srv.URL {
		t.Fatalf("unexpected items: %+v", items)
	}
	if !strings.Contains(items[0].Content, "Title") || !strings.Contains(items[0].Content, "Body & text") {
		t.Fatalf("content not extracted: %q", items[0].Content)
	}
	if strings.Contains(items[0].Content, "<") {
		t.Fatalf("tags must be stripped: %q", items[0].Content)
	}
}

func TestFetchWebOneFailureDoesNotAbortOthers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<p>ok</p>"))
	}))
	defer srv.Close()

	cfg := map[string]string{
		"urls":         jsonList(srv.URL, "http://127.0.0.1:1/never"),
		"allowPrivate": "true",
	}
	items, warns, err := fetchSyncItems(context.Background(), "web", cfg, nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(items) != 1 || len(warns) != 1 {
		t.Fatalf("one ok + one warn expected, got items=%d warns=%v", len(items), warns)
	}
}

func TestFetchWebSSRFRejected(t *testing.T) {
	cfg := map[string]string{"urls": jsonList("http://127.0.0.1:9/secret")}
	items, warns, err := fetchSyncItems(context.Background(), "web", cfg, nil)
	if err != nil {
		t.Fatalf("web fetch should be best-effort, got error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("blocked target must not yield items: %+v", items)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "拦截") {
		t.Fatalf("expected SSRF block warning, got %v", warns)
	}
}

func TestFetchAPIDotPath(t *testing.T) {
	payload := `{"data":{"items":[{"title":"A","content":"alpha"},{"title":"B","content":"beta"}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	cfg := map[string]string{
		"url":          srv.URL,
		"listPath":     "data.items",
		"allowPrivate": "true",
	}
	items, warns, err := fetchSyncItems(context.Background(), "api", cfg, nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(warns) != 0 || len(items) != 2 {
		t.Fatalf("unexpected result: items=%+v warns=%v", items, warns)
	}
	if items[0].Name != "A" || items[0].Content != "alpha" || items[1].Name != "B" || items[1].Content != "beta" {
		t.Fatalf("extraction mismatch: %+v", items)
	}
}

func TestFetchAPINestedPaths(t *testing.T) {
	payload := `{"items":[{"meta":{"name":"n1","body":"b1"}},{"meta":{"name":"n2","body":"b2"}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	cfg := map[string]string{
		"url":          srv.URL,
		"listPath":     "items",
		"contentPath":  "meta.body",
		"namePath":     "meta.name",
		"allowPrivate": "true",
	}
	items, _, err := fetchSyncItems(context.Background(), "api", cfg, nil)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(items) != 2 || items[0].Name != "n1" || items[0].Content != "b1" || items[1].Name != "n2" {
		t.Fatalf("nested extraction mismatch: %+v", items)
	}
}

func TestFetchAPIBadListPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()
	cfg := map[string]string{"url": srv.URL, "listPath": "data.items", "allowPrivate": "true"}
	if _, _, err := fetchSyncItems(context.Background(), "api", cfg, nil); err == nil {
		t.Fatal("missing listPath must be an error")
	}
}

func TestFetchUnsupportedKind(t *testing.T) {
	if _, _, err := fetchSyncItems(context.Background(), "confluence", map[string]string{}, nil); err == nil {
		t.Fatal("unsupported kind must error")
	}
}

func TestFetchDBGuards(t *testing.T) {
	_, _, err := fetchSyncItems(context.Background(), "db", map[string]string{
		"driver": "sqlite", "dsn": "file:test.db", "query": "SELECT 1", "contentColumn": "c",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "不支持的驱动") || !strings.Contains(err.Error(), "sqlite") || !strings.Contains(err.Error(), "postgres") {
		t.Fatalf("unsupported driver must error clearly (driver + supported list), got %v", err)
	}
	if _, _, err := fetchSyncItems(context.Background(), "db", map[string]string{"driver": "mysql"}, nil); err == nil {
		t.Fatal("missing dsn must error")
	}
	if _, _, err := fetchSyncItems(context.Background(), "db", map[string]string{"driver": "mysql", "dsn": "x", "query": "SELECT 1"}, nil); err == nil {
		t.Fatal("missing contentColumn must error")
	}
	if _, _, err := fetchSyncItems(context.Background(), "db", map[string]string{
		"driver": "mysql", "dsn": "x", "query": "DELETE FROM t", "contentColumn": "c",
	}, nil); err == nil {
		t.Fatal("non-select must be rejected")
	}
}

func TestIsReadOnlySelect(t *testing.T) {
	ok := []string{
		"SELECT a FROM t",
		"select * from t where x=1",
		"WITH c AS (SELECT 1) SELECT * FROM c",
		"with c as (select 1) select * from c",
	}
	for _, q := range ok {
		if !isReadOnlySelect(q) {
			t.Fatalf("should accept: %q", q)
		}
	}
	bad := []string{
		"",
		"DELETE FROM t",
		"delete from t",
		"UPDATE t SET a=1",
		"update t set a=1",
		"INSERT INTO t VALUES (1)",
		"insert into t values (1)",
		"CREATE TABLE t (a int)",
		"DROP TABLE t",
		"SELECT 1; DROP TABLE t", // 多条语句
		"SELECT 1; SELECT 2",     // 多条语句
		"select * from t;",       // 结尾分号
		"  SELECT a FROM t;  ",   // 结尾分号（含空白）
		"SELECT a FROM t INTO OUTFILE '/tmp/x'",
	}
	for _, q := range bad {
		if isReadOnlySelect(q) {
			t.Fatalf("should reject: %q", q)
		}
	}
}

func TestResolveMaxRows(t *testing.T) {
	if syncMaxDBRowsCap <= syncMaxDBRows {
		t.Fatalf("hard cap %d must exceed default %d", syncMaxDBRowsCap, syncMaxDBRows)
	}
	cases := []struct {
		in   string
		want int
	}{
		{"", syncMaxDBRows},
		{"500", 500},
		{"120", 120},
		{"2000", syncMaxDBRowsCap},
		{"2001", syncMaxDBRowsCap},
		{"99999", syncMaxDBRowsCap},
		{"0", syncMaxDBRows},
		{"-5", syncMaxDBRows},
		{"abc", syncMaxDBRows},
	}
	for _, c := range cases {
		if got := resolveMaxRows(map[string]string{"maxRows": c.in}); got != c.want {
			t.Fatalf("resolveMaxRows(%q) = %d, want %d", c.in, got, c.want)
		}
	}
	if got := resolveMaxRows(map[string]string{}); got != syncMaxDBRows {
		t.Fatalf("absent maxRows = %d, want default %d", got, syncMaxDBRows)
	}
}

func TestDecodeSyncConfigPlatform(t *testing.T) {
	raw := `{"driver":"platform","query":"SELECT content, title FROM biz_rag_document","contentColumn":"content","nameColumn":"title","maxRows":"120"}`
	cfg, err := decodeSyncConfig(raw)
	if err != nil {
		t.Fatalf("decodeSyncConfig: %v", err)
	}
	if cfg["driver"] != "platform" {
		t.Fatalf("driver = %q, want platform", cfg["driver"])
	}
	if cfg["contentColumn"] != "content" || cfg["maxRows"] != "120" {
		t.Fatalf("platform config not parsed: %+v", cfg)
	}
	if got := resolveMaxRows(cfg); got != 120 {
		t.Fatalf("platform maxRows = %d, want 120", got)
	}
}

func TestFetchDBPlatformGuards(t *testing.T) {
	// platform 不需要 dsn，但缺少平台 DB 句柄时须明确报错。
	if _, _, err := fetchSyncItems(context.Background(), "db", map[string]string{
		"driver": "platform", "query": "SELECT 1", "contentColumn": "c",
	}, nil); err == nil {
		t.Fatal("platform driver without platform DB handle must error")
	}
	// platform 也走同一套只读校验：非 SELECT 直接拒绝（无需连接）。
	if _, _, err := fetchSyncItems(context.Background(), "db", map[string]string{
		"driver": "platform", "query": "DELETE FROM t", "contentColumn": "c",
	}, nil); err == nil {
		t.Fatal("platform driver must still reject non-select query")
	}
	// driver 校验失败须列出受支持集合（含新增的 platform）。
	_, _, err := fetchSyncItems(context.Background(), "db", map[string]string{
		"driver": "sqlite", "query": "SELECT 1", "contentColumn": "c",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "platform") {
		t.Fatalf("driver error must list supported set (incl. platform), got %v", err)
	}
}

func TestClipName(t *testing.T) {
	long := strings.Repeat("x", 500)
	if got := clipName(long); len(got) != syncNameMax {
		t.Fatalf("clip len = %d, want %d", len(got), syncNameMax)
	}
	cn := strings.Repeat("中", 200)
	if got := clipName(cn); !utf8.ValidString(got) {
		t.Fatalf("clipped name must be valid utf8: %q", got)
	}
	if got := clipName("  hi  "); got != "hi" {
		t.Fatalf("trim: %q", got)
	}
}
