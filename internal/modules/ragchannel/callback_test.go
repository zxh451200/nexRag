package ragchannel

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
)

// testEncodingAESKey 是 43 位合法 encodingAESKey：去掉尾部 '=' 后 base64 解码为 32 字节（末字节低比特为 0）。
const testEncodingAESKey = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFA"

// TestWecomEncryptDecryptRoundtrip 覆盖企微 / 公众号 AES-CBC 加解密全链路（含 receiveid 与 PKCS7(32)）。
func TestWecomEncryptDecryptRoundtrip(t *testing.T) {
	msg := `<xml><Content><![CDATA[你好，企业微信]]></Content></xml>`
	receiveID := "ww-contract"
	enc, err := wecomEncrypt(testEncodingAESKey, receiveID, msg)
	if err != nil {
		t.Fatalf("wecomEncrypt: %v", err)
	}
	gotMsg, gotReceive, err := wecomDecrypt(testEncodingAESKey, enc)
	if err != nil {
		t.Fatalf("wecomDecrypt: %v", err)
	}
	if gotMsg != msg {
		t.Fatalf("明文不一致: got=%q want=%q", gotMsg, msg)
	}
	if gotReceive != receiveID {
		t.Fatalf("receiveid 不一致: got=%q want=%q", gotReceive, receiveID)
	}
}

// TestWecomDecryptRejectsBadInput 覆盖非法输入必须报错（不 panic、不返回空明文）。
func TestWecomDecryptRejectsBadInput(t *testing.T) {
	if _, _, err := wecomDecrypt(testEncodingAESKey, "not-base64!!"); err == nil {
		t.Fatal("非法 base64 应报错")
	}
	if _, _, err := wecomDecrypt("", "QUJD"); err == nil {
		t.Fatal("空 encodingAESKey 应报错")
	}
	if _, _, err := wecomDecrypt(testEncodingAESKey, base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("非块对齐密文应报错")
	}
}

// TestWecomSignatureVerify 覆盖 sha1 签名（字典序拼接 token/timestamp/nonce/encrypt）的确定性与负例。
func TestWecomSignatureVerify(t *testing.T) {
	sig := wecomSignature("tok", "1700000000", "nonce-1", "ENC")
	if sig != wecomSignature("tok", "1700000000", "nonce-1", "ENC") {
		t.Fatal("签名应确定性")
	}
	if len(sig) != 40 {
		t.Fatalf("sha1 hex 长度应为 40，实际 %d", len(sig))
	}
	if !wecomVerifySig("tok", "1700000000", "nonce-1", "ENC", sig) {
		t.Fatal("正确签名应通过")
	}
	if wecomVerifySig("tok", "1700000000", "nonce-1", "ENC", "deadbeef") {
		t.Fatal("错误签名不应通过")
	}
	if wecomVerifySig("tok", "1700000000", "nonce-1", "ENC", "") {
		t.Fatal("空签名不应通过")
	}
	if wecomVerifySig("", "1700000000", "nonce-1", "ENC", sig) {
		t.Fatal("空 token 不应通过")
	}
}

// feishuEncryptForTest 按飞书口径加密明文：key=sha256(encryptKey)，AES-256-CBC，IV=密文前 16 字节，PKCS7(16)。
func feishuEncryptForTest(t *testing.T, encKey, plain string) string {
	t.Helper()
	key := sha256.Sum256([]byte(encKey))
	iv := make([]byte, 16)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	ct, err := aesCBCEncrypt(key[:], iv, pkcs7Pad([]byte(plain), 16))
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(append(iv, ct...))
}

// TestFeishuEncryptedURLVerification 锁定修复：飞书配置 Encrypt Key 时，url_verification 的 challenge
// 随事件体一起加密下发，实现必须先解密再判定并原样回 challenge（此前在解密前判定，加密模式下取不到）。
func TestFeishuEncryptedURLVerification(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	encKey := "feishu-encrypt-key-xyz"
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "name", "provider", "enabled", "aes_key"}).
			AddRow(7, 1, "ch", ProviderFeishu, true, encKey))

	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.POST("/ragchannels/:id/callback/feishu", NewHandler(svc).FeishuMessage)

	chal := "chal-xyz"
	inner := `{"type":"url_verification","challenge":"` + chal + `"}`
	body := `{"encrypt":"` + feishuEncryptForTest(t, encKey, inner) + `"}`
	ts, nonce := "1700000000", "nonce-1"
	sig := feishuSign(ts, nonce, encKey, body)

	req := httptest.NewRequest(http.MethodPost, "/ragchannels/7/callback/feishu", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lark-Request-Timestamp", ts)
	req.Header.Set("X-Lark-Request-Nonce", nonce)
	req.Header.Set("X-Lark-Signature", sig)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("密文 url_verification code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var out struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析响应失败: %v (%s)", err, w.Body.String())
	}
	if out.Challenge != chal {
		t.Fatalf("challenge = %q, want %q", out.Challenge, chal)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("未满足的期望: %v", err)
	}
}

// TestFeishuEncryptedURLVerificationBadSignature 密文模式下错签名 -> 403（先验签再解密）。
func TestFeishuEncryptedURLVerificationBadSignature(t *testing.T) {
	svc, mock := newChannelUserSvc(t)
	encKey := "feishu-encrypt-key-xyz"
	mock.ExpectQuery("SELECT .* FROM `biz_rag_channel`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "tenant_id", "name", "provider", "enabled", "aes_key"}).
			AddRow(7, 1, "ch", ProviderFeishu, true, encKey))

	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.POST("/ragchannels/:id/callback/feishu", NewHandler(svc).FeishuMessage)

	inner := `{"type":"url_verification","challenge":"chal"}`
	body := `{"encrypt":"` + feishuEncryptForTest(t, encKey, inner) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/ragchannels/7/callback/feishu", bytes.NewReader([]byte(body)))
	req.Header.Set("X-Lark-Request-Timestamp", "1700000000")
	req.Header.Set("X-Lark-Request-Nonce", "nonce-1")
	req.Header.Set("X-Lark-Signature", "deadbeef")
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("错签名 code = %d, want 403 (%s)", w.Code, w.Body.String())
	}
}
