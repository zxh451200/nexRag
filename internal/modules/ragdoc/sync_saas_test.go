package ragdoc

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
)

func saasTestOpts() syncOptions { return syncOptions{allowPrivate: true} }

// wjalrSecret 是 AWS 文档签名示例里的示例密钥，仅用于单测。
const wjalrSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"

func saasWriteJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

type saasFetchFunc func(context.Context, map[string]string, syncOptions) ([]syncItem, []string, error)

func saasFetchOK(t *testing.T, fn saasFetchFunc, cfg map[string]string) ([]syncItem, []string) {
	t.Helper()
	items, warns, err := fn(context.Background(), cfg, saasTestOpts())
	if err != nil {
		t.Fatalf("fetch err = %v", err)
	}
	return items, warns
}

func TestSaaSFetchConfluence(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/rest/api/content") {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		if got := r.URL.Query().Get("spaceKey"); got != "ENG" {
			t.Errorf("spaceKey = %q, want ENG", got)
		}
		if r.URL.Query().Get("start") == "" {
			saasWriteJSON(w, map[string]any{
				"results": []any{
					map[string]any{"title": "安装指南", "body": map[string]any{"storage": map[string]any{"value": "<p>第一步：安装</p>"}}},
					map[string]any{"title": "升级指南", "body": map[string]any{"storage": map[string]any{"value": "<p>第二步：升级</p>"}}},
				},
				"_links": map[string]any{"next": "/rest/api/content?spaceKey=ENG&start=2"},
			})
			return
		}
		saasWriteJSON(w, map[string]any{
			"results": []any{map[string]any{"title": "常见问题", "body": map[string]any{"storage": map[string]any{"value": "<p>FAQ 正文</p>"}}}},
			"_links":  map[string]any{},
		})
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchConfluence, map[string]string{"baseUrl": srv.URL, "spaceKey": "ENG", "token": "t-conf"})
	if auth != "Bearer t-conf" {
		t.Errorf("auth = %q, want Bearer t-conf", auth)
	}
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3 (分页应走到第二页)", len(items))
	}
	if items[0].Name != "安装指南" || !strings.Contains(items[0].Content, "第一步：安装") {
		t.Errorf("item0 = %+v", items[0])
	}
	if items[2].Name != "常见问题" || !strings.Contains(items[2].Content, "FAQ 正文") {
		t.Errorf("item2 = %+v (HTML 应被清洗为纯文本)", items[2])
	}
}

func TestSaaSFetchConfluenceRequiresConfig(t *testing.T) {
	if _, _, err := fetchConfluence(context.Background(), map[string]string{}, saasTestOpts()); err == nil {
		t.Fatalf("want error when baseUrl/spaceKey missing")
	}
	if _, _, err := fetchConfluence(context.Background(), map[string]string{"baseUrl": "https://x"}, saasTestOpts()); err == nil {
		t.Fatalf("want error when spaceKey missing")
	}
}

func TestSaaSFetchJira(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/rest/api/2/search") {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer t-jira" {
			t.Errorf("auth = %q", got)
		}
		if got := r.URL.Query().Get("jql"); got != "project = ENG" {
			t.Errorf("jql = %q", got)
		}
		saasWriteJSON(w, map[string]any{
			"total": 2,
			"issues": []any{
				map[string]any{"key": "ENG-1", "fields": map[string]any{"summary": "登录失败", "description": "复现步骤：输入错误密码"}},
				map[string]any{"key": "ENG-2", "fields": map[string]any{"summary": "导出慢", "description": map[string]any{"type": "doc"}}},
			},
		})
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchJira, map[string]string{"baseUrl": srv.URL, "jql": "project = ENG", "token": "t-jira"})
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	if !strings.HasPrefix(items[0].Name, "ENG-1 登录失败") {
		t.Errorf("name = %q", items[0].Name)
	}
	if !strings.Contains(items[0].Content, "复现步骤") {
		t.Errorf("content = %q", items[0].Content)
	}
	if !strings.Contains(items[1].Content, "\"type\"") {
		t.Errorf("结构化 description 应被序列化保留: %q", items[1].Content)
	}
}

func TestSaaSFetchGitLab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != "t-gl" {
			t.Errorf("PRIVATE-TOKEN = %q", got)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/repository/tree"):
			saasWriteJSON(w, []any{
				map[string]any{"type": "blob", "path": "docs/a.md"},
				map[string]any{"type": "blob", "path": "src/main.go"},
				map[string]any{"type": "tree", "path": "docs/sub"},
			})
		case strings.Contains(r.URL.Path, "/repository/files/"):
			_, _ = w.Write([]byte("Hello GitLab doc"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchGitLab, map[string]string{"baseUrl": srv.URL, "project": "group/repo", "ref": "main", "token": "t-gl"})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1 (.go 应被扩展名过滤)", len(items))
	}
	if items[0].Name != "docs/a.md" || items[0].Content != "Hello GitLab doc" {
		t.Errorf("item = %+v", items[0])
	}
}

func TestSaaSFetchGDrive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/drive/v3/files"):
			saasWriteJSON(w, map[string]any{"files": []any{
				map[string]any{"id": "f1", "name": "设计文档", "mimeType": "application/vnd.google-apps.document"},
				map[string]any{"id": "f2", "name": "notes.md", "mimeType": "text/markdown"},
				map[string]any{"id": "f3", "name": "image.png", "mimeType": "image/png"},
			}})
		case strings.HasSuffix(r.URL.Path, "/drive/v3/files/f1/export"):
			_, _ = w.Write([]byte("导出的正文"))
		case strings.HasSuffix(r.URL.Path, "/drive/v3/files/f2"):
			_, _ = w.Write([]byte("# 笔记正文"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchGDrive, map[string]string{"baseUrl": srv.URL, "token": "t-gd"})
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2 (png 应被跳过)", len(items))
	}
	if items[0].Name != "设计文档" || !strings.Contains(items[0].Content, "导出的正文") {
		t.Errorf("item0 = %+v", items[0])
	}
	if items[1].Name != "notes.md" || !strings.Contains(items[1].Content, "笔记正文") {
		t.Errorf("item1 = %+v", items[1])
	}
}

func TestSaaSFetchNotion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Notion-Version"); got != "2022-06-28" {
			t.Errorf("Notion-Version = %q", got)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/search"):
			saasWriteJSON(w, map[string]any{
				"has_more": false,
				"results": []any{map[string]any{
					"id":         "p1",
					"properties": map[string]any{"名称": map[string]any{"title": []any{map[string]any{"plain_text": "路线图"}}}},
				}},
			})
		case strings.Contains(r.URL.Path, "/v1/blocks/p1/children"):
			saasWriteJSON(w, map[string]any{"results": []any{
				map[string]any{"type": "paragraph", "paragraph": map[string]any{"rich_text": []any{
					map[string]any{"plain_text": "第一段"},
					map[string]any{"plain_text": "，第二段"},
				}}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchNotion, map[string]string{"baseUrl": srv.URL, "token": "t-nt"})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].Name != "路线图" {
		t.Errorf("name = %q", items[0].Name)
	}
	if !strings.Contains(items[0].Content, "第一段，第二段") {
		t.Errorf("content = %q", items[0].Content)
	}
}

func TestSaaSFetchSharePoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/drive/root/children"):
			saasWriteJSON(w, map[string]any{"value": []any{
				map[string]any{"id": "i1", "name": "readme.md", "file": map[string]any{"mimeType": "text/markdown"}},
				map[string]any{"id": "d1", "name": "folder", "folder": map[string]any{"childCount": 2}},
			}})
		case strings.HasSuffix(r.URL.Path, "/drive/items/i1/content"):
			_, _ = w.Write([]byte("sharepoint 正文"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchSharePoint, map[string]string{"baseUrl": srv.URL, "siteId": "contoso.sharepoint.com,s1,w1", "token": "t-sp"})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1 (目录应被跳过)", len(items))
	}
	if items[0].Name != "readme.md" || !strings.Contains(items[0].Content, "sharepoint 正文") {
		t.Errorf("item = %+v", items[0])
	}
}

func TestSaaSFetchFeishu(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/auth/v3/tenant_access_token/internal"):
			saasWriteJSON(w, map[string]any{"code": 0, "tenant_access_token": "t-fs"})
		case strings.HasSuffix(r.URL.Path, "/documents/dox1/raw_content"):
			if got := r.Header.Get("Authorization"); got != "Bearer t-fs" {
				t.Errorf("auth = %q", got)
			}
			saasWriteJSON(w, map[string]any{"code": 0, "data": map[string]any{"content": "欢迎加入"}})
		case strings.HasSuffix(r.URL.Path, "/documents/dox1"):
			saasWriteJSON(w, map[string]any{"code": 0, "data": map[string]any{"document": map[string]any{"title": "入职指引"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchFeishu, map[string]string{"baseUrl": srv.URL, "appId": "cli_x", "appSecret": "s", "docIds": "dox1"})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0].Name != "入职指引" || items[0].Content != "欢迎加入" {
		t.Errorf("item = %+v", items[0])
	}
}

func TestSaaSFetchFeishuRequiresCredential(t *testing.T) {
	if _, _, err := fetchFeishu(context.Background(), map[string]string{"docIds": "dox1"}, saasTestOpts()); err == nil {
		t.Fatalf("want error when token/appId missing")
	}
}

func TestSaaSFetchS3(t *testing.T) {
	xmlBody := "<ListBucketResult>" +
		"<IsTruncated>false</IsTruncated>" +
		"<Contents><Key>docs/a.md</Key><Size>10</Size></Contents>" +
		"<Contents><Key>docs/b.txt</Key><Size>12</Size></Contents>" +
		"<Contents><Key>docs/</Key><Size>0</Size></Contents>" +
		"<Contents><Key>docs/c.bin</Key><Size>9</Size></Contents>" +
		"</ListBucketResult>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/list"):
			_, _ = w.Write([]byte(xmlBody))
		default:
			_, _ = w.Write([]byte("对象 " + strings.TrimPrefix(r.URL.Path, "/bucket/")))
		}
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchS3, map[string]string{
		"listUrl":           srv.URL + "/list",
		"objectUrlTemplate": srv.URL + "/bucket/{key}",
	})
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2 (目录与 .bin 应被跳过)", len(items))
	}
	if items[0].Name != "docs/a.md" || items[0].Content != "对象 docs/a.md" {
		t.Errorf("item0 = %+v", items[0])
	}
	if items[1].Name != "docs/b.txt" {
		t.Errorf("item1 = %+v", items[1])
	}
}

func TestSaaSFetchS3RequiresTemplate(t *testing.T) {
	if _, _, err := fetchS3(context.Background(), map[string]string{"listUrl": "https://x/list"}, saasTestOpts()); err == nil {
		t.Fatalf("want error when objectUrlTemplate missing")
	}
	if _, _, err := fetchS3(context.Background(), map[string]string{"listUrl": "https://x/list", "objectUrlTemplate": "https://x/y"}, saasTestOpts()); err == nil {
		t.Fatalf("want error when template lacks {key}")
	}
}

func TestSaaSFetchSyncItemsUnsupportedKind(t *testing.T) {
	_, _, err := fetchSyncItems(context.Background(), "foobar", map[string]string{}, nil)
	if err == nil {
		t.Fatalf("want error for foobar")
	}
	if !strings.Contains(err.Error(), "暂不支持") {
		t.Errorf("err = %v", err)
	}
}

func TestSaaSSSRFBlockedByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { saasWriteJSON(w, map[string]any{}) }))
	defer srv.Close()

	_, _, err := fetchJira(context.Background(), map[string]string{"baseUrl": srv.URL, "token": "t"}, syncOptions{})
	if err == nil {
		t.Fatalf("want SSRF rejection when allowPrivate=false")
	}
	if !strings.Contains(err.Error(), "拦截") {
		t.Errorf("err = %v", err)
	}
}

func TestSaaSFetchDingtalk(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1.0/oauth2/accessToken"):
			saasWriteJSON(w, map[string]any{"accessToken": "ding-doc-token", "expireIn": 7200})
		case strings.Contains(r.URL.Path, "/v1.0/doc/workspaces/") && strings.HasSuffix(r.URL.Path, "/dentries"):
			saasWriteJSON(w, map[string]any{
				"dentries": []any{
					map[string]any{"dentryUuid": "d1", "name": "钉钉需求.md", "type": "file"},
					map[string]any{"dentryUuid": "d2", "name": "钉钉接口.txt", "type": "file"},
					map[string]any{"dentryUuid": "folder", "name": "目录", "type": "folder"},
				},
				"nextToken": "",
			})
		case strings.HasPrefix(r.URL.Path, "/v1.0/doc/docs/"):
			gotToken = r.Header.Get("x-acs-dingtalk-access-token")
			if path.Base(r.URL.Path) == "d1" {
				saasWriteJSON(w, map[string]any{"content": "# 钉钉需求\n正文 A"})
			} else {
				saasWriteJSON(w, map[string]any{"content": "钉钉接口 正文 B"})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	items, warns := saasFetchOK(t, fetchDingtalk, map[string]string{
		"baseUrl": srv.URL, "appKey": "k", "appSecret": "s", "workspaceId": "WS1",
	})
	if len(items) != 2 {
		t.Fatalf("items = %d (warns=%v), want 2（folder 应被跳过）", len(items), warns)
	}
	if items[0].Name != "钉钉需求.md" || !strings.Contains(items[0].Content, "正文 A") {
		t.Errorf("item0 = %+v", items[0])
	}
	if items[1].Name != "钉钉接口.txt" || !strings.Contains(items[1].Content, "正文 B") {
		t.Errorf("item1 = %+v", items[1])
	}
	if gotToken != "ding-doc-token" {
		t.Errorf("x-acs-dingtalk-access-token = %q", gotToken)
	}
}

func TestSaaSFetchDingtalkConfigError(t *testing.T) {
	if _, _, err := fetchDingtalk(context.Background(), map[string]string{}, saasTestOpts()); err == nil {
		t.Fatalf("want error when neither token nor appKey/appSecret")
	}
	if _, _, err := fetchDingtalk(context.Background(), map[string]string{"token": "t"}, saasTestOpts()); err == nil {
		t.Fatalf("want error when neither docIds nor workspaceId")
	}
}

func TestSaaSS3SigV4SignsRequests(t *testing.T) {
	var auth, payloadHash, amzDate string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		payloadHash = r.Header.Get("x-amz-content-sha256")
		amzDate = r.Header.Get("x-amz-date")
		if strings.HasSuffix(r.URL.Path, "/bucket") {
			if q := r.URL.Query(); q.Get("list-type") != "2" || q.Get("prefix") != "sig/" {
				t.Errorf("query = %v", q)
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>sig/a.md</Key><Size>3</Size></Contents><Contents><Key>dir/</Key><Size>0</Size></Contents></ListBucketResult>`))
			return
		}
		_, _ = w.Write([]byte("签名对象 a.md"))
	}))
	defer srv.Close()

	items, _ := saasFetchOK(t, fetchS3, map[string]string{
		"endpoint": srv.URL, "region": "us-east-1", "bucket": "bucket",
		"accessKey": "AKIDEXAMPLE", "secretKey": "secret", "prefix": "sig/",
	})
	if len(items) != 1 || items[0].Name != "sig/a.md" {
		t.Fatalf("items = %+v", items)
	}
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") {
		t.Fatalf("auth = %q", auth)
	}
	if !strings.Contains(auth, "SignedHeaders=host;x-amz-content-sha256;x-amz-date") {
		t.Errorf("signed headers wrong: %q", auth)
	}
	if !strings.Contains(auth, "/us-east-1/s3/aws4_request") {
		t.Errorf("scope wrong: %q", auth)
	}
	if payloadHash != hexSHA256(nil) {
		t.Errorf("payload hash = %q", payloadHash)
	}
	if len(amzDate) != 16 || !strings.HasSuffix(amzDate, "Z") {
		t.Errorf("x-amz-date = %q", amzDate)
	}
}

// TestSigV4SigningKeyKnownVector 用 AWS 文档给出的签名密钥已知值校验 HMAC 派生链（易错点）。
func TestSigV4SigningKeyKnownVector(t *testing.T) {
	key := hmacSHA256([]byte("AWS4"+wjalrSecret), "20150830")
	key = hmacSHA256(key, "us-east-1")
	key = hmacSHA256(key, "iam")
	key = hmacSHA256(key, "aws4_request")
	const want = "c4afb1cc5771d871763a393e44b703571b55cc28424d1a5e86da6ed3c154a4b9"
	if got := hex.EncodeToString(key); got != want {
		t.Fatalf("signing key = %s, want %s", got, want)
	}
}
