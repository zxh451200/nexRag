package ragchannel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSendOutboundTelegram(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":7}}`))
	}))
	defer srv.Close()

	ch := &Channel{Enabled: true, Provider: ProviderTelegram, Secret: "123456:BOT-TOKEN", Config: `{"apiBase":"` + srv.URL + `"}`}
	svc := NewService(nil, newMemCache(t))
	if err := svc.SendOutbound(context.Background(), ch, "42", "hello"); err != nil {
		t.Fatalf("telegram send: %v", err)
	}
	if !strings.Contains(gotPath, "/bot") || !strings.HasSuffix(gotPath, "/sendMessage") {
		t.Fatalf("telegram path=%q", gotPath)
	}
	if gotAuth != "" {
		t.Errorf("telegram 不应带 Authorization，得到 %q", gotAuth)
	}
	var p map[string]any
	_ = json.Unmarshal([]byte(gotBody), &p)
	if obStr(p["chat_id"]) != "42" || p["text"] != "hello" {
		t.Fatalf("telegram body=%s", gotBody)
	}

	// ok:false 应报错
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
	}))
	defer srv2.Close()
	ch2 := &Channel{Enabled: true, Provider: ProviderTelegram, Secret: "t", Config: `{"apiBase":"` + srv2.URL + `"}`}
	if err := svc.SendOutbound(context.Background(), ch2, "1", "x"); err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("telegram ok=false 应报错，得到 %v", err)
	}
}

func TestSendOutboundSlack(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"1"}`))
	}))
	defer srv.Close()

	ch := &Channel{Enabled: true, Provider: ProviderSlack, Secret: "xoxb-1", Config: `{"apiBase":"` + srv.URL + `"}`}
	svc := NewService(nil, newMemCache(t))
	if err := svc.SendOutbound(context.Background(), ch, "C123", "hi slack"); err != nil {
		t.Fatalf("slack send: %v", err)
	}
	if gotPath != "/chat.postMessage" {
		t.Fatalf("slack path=%q", gotPath)
	}
	if gotAuth != "Bearer xoxb-1" {
		t.Fatalf("slack auth=%q", gotAuth)
	}
	var p map[string]any
	_ = json.Unmarshal([]byte(gotBody), &p)
	if p["channel"] != "C123" || p["text"] != "hi slack" {
		t.Fatalf("slack body=%s", gotBody)
	}
}

func TestSendOutboundVendorMissingSecret(t *testing.T) {
	svc := NewService(nil, newMemCache(t))
	ctx := context.Background()
	if err := svc.SendOutbound(ctx, &Channel{Enabled: true, Provider: ProviderTelegram}, "1", "t"); err == nil {
		t.Fatal("telegram 缺 bot token 应报错")
	}
	if err := svc.SendOutbound(ctx, &Channel{Enabled: true, Provider: ProviderSlack}, "1", "t"); err == nil {
		t.Fatal("slack 缺 bot token 应报错")
	}
}

func TestSlackSignatureAndSkew(t *testing.T) {
	secret := "signing-secret"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	body := `{"type":"event_callback","event":{"type":"message","text":"hi"}}`
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + ts + ":" + body))
	sig := "v0=" + hex.EncodeToString(mac.Sum(nil))

	if !slackVerify(secret, ts, body, sig) {
		t.Fatal("合法签名应通过")
	}
	if slackVerify(secret, ts, body, "v0=deadbeef") {
		t.Fatal("错误签名应被拒")
	}
	if slackVerify(secret, ts, body+"x", sig) {
		t.Fatal("body 被篡改应被拒")
	}
	if !slackVerify("", ts, body, "") {
		t.Fatal("未配置 signing secret 时跳过校验")
	}
	if !slackWithinSkew(ts) {
		t.Fatal("当前时间戳应在偏移内")
	}
	if slackWithinSkew(strconv.FormatInt(time.Now().Unix()-3600, 10)) {
		t.Fatal("过期时间戳应被拒")
	}
	if slackWithinSkew("not-a-number") {
		t.Fatal("非法时间戳应被拒")
	}
}
