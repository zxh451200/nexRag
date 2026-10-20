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

	ch := &Channel{Provider: ProviderWecom, AppID: "corp", AgentID: "1001", Secret: "sec", Config: `{"apiBase":"` + srv.URL + `"}`}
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
	if err := svc.SendOutbound(ctx, &Channel{Provider: ProviderWecom}, "u", "t"); err == nil {
		t.Fatal("缺少 appId/secret 应报错")
	}
	if err := svc.SendOutbound(ctx, &Channel{Provider: ProviderFeishu, AppID: "a", Secret: "s"}, "", "t"); err == nil {
		t.Fatal("空目标应报错")
	}
}
