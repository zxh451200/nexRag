package ragchannel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"nextrag--git/core/cache"
	"nextrag--git/core/config"
)

func newMemCache(t *testing.T) cache.Cache {
	t.Helper()
	c, err := cache.New(config.Cache{Driver: "memory"})
	if err != nil {
		t.Fatalf("memory cache: %v", err)
	}
	return c
}

func TestFeishuDecryptRoundtrip(t *testing.T) {
	encKey := "feishu-encrypt-key-123"
	plain := `{"type":"event","header":{"event_id":"e1"},"event":{"message":{"content":"{\"text\":\"hi\"}"}}}`
	key := sha256.Sum256([]byte(encKey))
	iv := make([]byte, 16)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	ct, err := aesCBCEncrypt(key[:], iv, pkcs7Pad([]byte(plain), 16))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	enc := base64.StdEncoding.EncodeToString(append(iv, ct...))
	got, err := feishuDecrypt(encKey, enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if got != plain {
		t.Fatalf("明文不一致:\n got=%s\nwant=%s", got, plain)
	}
	if _, err := feishuDecrypt(encKey, "not-base64!!"); err == nil {
		t.Fatal("非法密文应报错")
	}
}

func TestSendOutboundWecomUsesTokenCache(t *testing.T) {
	var tokenCalls, sendCalls int32
	var lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			atomic.AddInt32(&tokenCalls, 1)
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","access_token":"TK-1","expires_in":7200}`))
		case "/cgi-bin/message/send":
			atomic.AddInt32(&sendCalls, 1)
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			lastBody = string(b)
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ch := &Channel{Enabled: true, Provider: ProviderWecom, AppID: "corp", AgentID: "1001", Secret: "sec", Config: `{"apiBase":"` + srv.URL + `"}`}
	svc := NewService(nil, newMemCache(t))
	ctx := context.Background()

	if err := svc.SendOutbound(ctx, ch, "zhangsan", "hi"); err != nil {
		t.Fatalf("send1: %v", err)
	}
	if err := svc.SendOutbound(ctx, ch, "lisi", "yo"); err != nil {
		t.Fatalf("send2: %v", err)
	}
	if tokenCalls != 1 {
		t.Fatalf("token 应缓存：gettoken 调用 %d 次，期望 1", tokenCalls)
	}
	if sendCalls != 2 {
		t.Fatalf("send 调用 %d 次，期望 2", sendCalls)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(lastBody), &payload); err != nil {
		t.Fatalf("请求体非法 JSON: %v (%s)", err, lastBody)
	}
	if payload["touser"] != "lisi" || payload["msgtype"] != "text" {
		t.Fatalf("请求体字段不符: %s", lastBody)
	}
	if !strings.Contains(lastBody, `"content":"yo"`) {
		t.Fatalf("请求体缺少文本内容: %s", lastBody)
	}
}

func TestSendOutboundErrors(t *testing.T) {
	svc := NewService(nil, newMemCache(t))
	ctx := context.Background()
	if err := svc.SendOutbound(ctx, &Channel{Enabled: true, Provider: ProviderWecom}, "u", "t"); err == nil {
		t.Fatal("缺少 appId/secret 应报错")
	}
	if err := svc.SendOutbound(ctx, &Channel{Enabled: true, Provider: ProviderFeishu, AppID: "a", Secret: "s"}, "", "t"); err == nil {
		t.Fatal("空目标应报错")
	}
}

func TestReplyOutboundFeishu(t *testing.T) {
	var tokenCalls, replyCalls int32
	var replyPath, replyAuth, replyBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal":
			atomic.AddInt32(&tokenCalls, 1)
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","tenant_access_token":"FT-1","expire":7200}`))
		case strings.HasSuffix(r.URL.Path, "/reply"):
			atomic.AddInt32(&replyCalls, 1)
			replyPath = r.URL.Path
			replyAuth = r.Header.Get("Authorization")
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			replyBody = string(b)
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"message_id":"om_r"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ch := &Channel{Enabled: true, Provider: ProviderFeishu, AppID: "cli_a", Secret: "s", Config: `{"apiBase":"` + srv.URL + `"}`}
	svc := NewService(nil, newMemCache(t))
	if err := svc.ReplyOutbound(context.Background(), ch, "om_1", "飞书回答文本"); err != nil {
		t.Fatalf("reply: %v", err)
	}
	if tokenCalls != 1 || replyCalls != 1 {
		t.Fatalf("token=%d reply=%d，期望各 1", tokenCalls, replyCalls)
	}
	if replyPath != "/open-apis/im/v1/messages/om_1/reply" {
		t.Fatalf("reply path=%q", replyPath)
	}
	if replyAuth != "Bearer FT-1" {
		t.Fatalf("reply auth=%q", replyAuth)
	}
	var payload struct {
		MsgType string `json:"msg_type"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(replyBody), &payload); err != nil {
		t.Fatalf("请求体非法 JSON: %v (%s)", err, replyBody)
	}
	if payload.MsgType != "text" || !strings.Contains(payload.Content, "飞书回答文本") {
		t.Fatalf("请求体字段不符: %s", replyBody)
	}
	// 上游非 0 code -> 明确报错
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/reply") {
			_, _ = w.Write([]byte(`{"code":9499,"msg":"param error"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"FT-1"}`))
	}))
	defer srvBad.Close()
	chBad := &Channel{Enabled: true, Provider: ProviderFeishu, AppID: "cli_a", Secret: "s", Config: `{"apiBase":"` + srvBad.URL + `"}`}
	if err := svc.ReplyOutbound(context.Background(), chBad, "om_2", "x"); err == nil {
		t.Fatal("上游非 0 code 应报错")
	}
}

func TestReplyOutboundErrors(t *testing.T) {
	svc := NewService(nil, newMemCache(t))
	ctx := context.Background()
	if err := svc.ReplyOutbound(ctx, &Channel{Enabled: true, Provider: ProviderWecom, AppID: "a", Secret: "s"}, "m", "t"); err == nil {
		t.Fatal("非飞书 provider 应报错")
	}
	if err := svc.ReplyOutbound(ctx, &Channel{Enabled: true, Provider: ProviderFeishu, AppID: "a", Secret: "s"}, "", "t"); err == nil {
		t.Fatal("空 message_id 应报错")
	}
	if err := svc.ReplyOutbound(ctx, &Channel{Enabled: true, Provider: ProviderFeishu}, "m", "t"); err == nil {
		t.Fatal("缺凭据应报错")
	}
}

// 停用的渠道一律不外发：这是外发/重发/管理端发送/工单回推的公共闸口。
func TestSendOutboundRefusesDisabledChannel(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	svc := NewService(nil, newMemCache(t))
	ch := &Channel{Provider: ProviderTelegram, Secret: "123:abc", Enabled: false, Config: `{"apiBase":"` + srv.URL + `"}`}
	err := svc.SendOutbound(context.Background(), ch, "chat-1", "hi")
	if err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("停用渠道应拒绝外发, got %v", err)
	}
	if called {
		t.Fatal("停用渠道不应打到上游")
	}
}
