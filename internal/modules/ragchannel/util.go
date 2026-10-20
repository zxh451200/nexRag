package ragchannel

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// likeArg 转义 LIKE 通配符。
func likeArg(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// configJSON 把请求里的 config 规整成合法 JSON 对象文本（默认 {}）。
func configJSON(raw json.RawMessage) string {
	v := strings.TrimSpace(string(raw))
	if v == "" || v == "null" || !json.Valid(raw) || !strings.HasPrefix(v, "{") {
		return "{}"
	}
	return v
}

// rawJSONObject 把库里的文本还原为接口 JSON 对象。
func rawJSONObject(s string) json.RawMessage {
	if strings.TrimSpace(s) == "" || !json.Valid([]byte(s)) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(s)
}

// cdata 包装 CDATA，并拆掉会提前闭合的 "]]>"。
func cdata(s string) string {
	return "<![CDATA[" + strings.ReplaceAll(s, "]]>", "]]]]><![CDATA[>") + "]]>"
}

// ---- AES-CBC / PKCS7（企业微信、公众号加解密口径）----
//
// 微信 / 企业微信回调消息用 AES-256-CBC，密钥是 43 位 encodingAESKey 还原出的 32 字节，
// IV 取密钥前 16 字节；明文结构为 random(16) + msg_len(4, 大端) + msg + receiveid，
// 填充用 PKCS7 且 block_size=32（官方样例 PKCS7Encoder.block_size=32）。

// aesKeyFromEncoding 把 43 位 encodingAESKey 还原为 32 字节 AES 密钥。
func aesKeyFromEncoding(encodingAESKey string) ([]byte, error) {
	k := strings.TrimSpace(encodingAESKey)
	if k == "" {
		return nil, errors.New("ragchannel: empty encoding_aes_key")
	}
	if !strings.HasSuffix(k, "=") {
		k += "="
	}
	raw, err := base64.StdEncoding.DecodeString(k)
	if err != nil {
		return nil, fmt.Errorf("ragchannel: decode encoding_aes_key: %w", err)
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("ragchannel: encoding_aes_key must decode to 32 bytes, got %d", len(raw))
	}
	return raw, nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	if blockSize <= 0 {
		blockSize = 32
	}
	pad := blockSize - len(data)%blockSize
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if blockSize <= 0 {
		blockSize = 32
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("ragchannel: invalid padded data length")
	}
	pad := int(data[len(data)-1])
	if pad < 1 || pad > blockSize || pad > len(data) {
		return nil, errors.New("ragchannel: invalid pkcs7 padding")
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errors.New("ragchannel: invalid pkcs7 padding bytes")
		}
	}
	return data[:len(data)-pad], nil
}

func aesCBCEncrypt(key, iv, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(plain)%aes.BlockSize != 0 {
		return nil, errors.New("ragchannel: plaintext not block aligned")
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, plain)
	return out, nil
}

func aesCBCDecrypt(key, iv, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("ragchannel: ciphertext not block aligned")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	return out, nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// wecomDecrypt 解密企业微信 / 公众号的密文，返回明文与 receiveid。
func wecomDecrypt(encodingAESKey, encrypted string) (msg, receiveID string, err error) {
	key, err := aesKeyFromEncoding(encodingAESKey)
	if err != nil {
		return "", "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return "", "", fmt.Errorf("ragchannel: decode ciphertext: %w", err)
	}
	plain, err := aesCBCDecrypt(key, key[:16], raw)
	if err != nil {
		return "", "", err
	}
	unpadded, err := pkcs7Unpad(plain, 32)
	if err != nil {
		return "", "", err
	}
	if len(unpadded) < 20 {
		return "", "", errors.New("ragchannel: decrypted payload too short")
	}
	msgLen := int(binary.BigEndian.Uint32(unpadded[16:20]))
	if msgLen < 0 || 20+msgLen > len(unpadded) {
		return "", "", errors.New("ragchannel: invalid message length")
	}
	return string(unpadded[20 : 20+msgLen]), string(unpadded[20+msgLen:]), nil
}

// wecomEncrypt 加密被动回复正文（receiveid 用渠道的 CorpID / AppID）。
func wecomEncrypt(encodingAESKey string, receiveID, msg string) (string, error) {
	key, err := aesKeyFromEncoding(encodingAESKey)
	if err != nil {
		return "", err
	}
	buf := make([]byte, 0, 20+len(msg)+len(receiveID))
	rnd, err := randomBytes(16)
	if err != nil {
		return "", err
	}
	buf = append(buf, rnd...)
	var lenBytes [4]byte
	binary.BigEndian.PutUint32(lenBytes[:], uint32(len(msg)))
	buf = append(buf, lenBytes[:]...)
	buf = append(buf, []byte(msg)...)
	buf = append(buf, []byte(receiveID)...)
	out, err := aesCBCEncrypt(key, key[:16], pkcs7Pad(buf, 32))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// wecomSignature 计算 sha1(token, timestamp, nonce, encrypt)（字典序拼接）。
func wecomSignature(token, timestamp, nonce, encrypt string) string {
	parts := []string{token, timestamp, nonce, encrypt}
	// 三 / 四段都按字典序排序后拼接（企业微信回调口径）。
	for i := 1; i < len(parts); i++ {
		for j := i; j > 0 && parts[j] < parts[j-1]; j-- {
			parts[j], parts[j-1] = parts[j-1], parts[j]
		}
	}
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

// wecomVerifySig 常量时间比较回调签名。
func wecomVerifySig(token, timestamp, nonce, encrypt, sig string) bool {
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(wecomSignature(token, timestamp, nonce, encrypt)), []byte(strings.TrimSpace(sig))) == 1
}

// dingtalkSign 计算钉钉自定义机器人的加签：base64(hmac-sha256(timestamp+"\n"+secret, secret))。
func dingtalkSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// dingtalkVerify 校验钉钉回调的 sign/timestamp。
func dingtalkVerify(timestamp, secret, sign string) bool {
	if secret == "" || strings.TrimSpace(sign) == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(dingtalkSign(timestamp, secret)), []byte(strings.TrimSpace(sign))) == 1
}

// feishuSign 计算飞书事件回调签名：hex(sha256(timestamp + nonce + encryptKey + body))。
// 依据飞书开放平台「事件订阅 - 签名校验」口径（X-Lark-Signature）。
// 密文事件体（encrypt 字段）由 feishuDecrypt 解密后再处理（见 callback.go 的飞书回调）。
func feishuSign(timestamp, nonce, encryptKey, body string) string {
	sum := sha256.Sum256([]byte(timestamp + nonce + encryptKey + body))
	return hex.EncodeToString(sum[:])
}

// feishuVerify 校验飞书签名。
func feishuVerify(timestamp, nonce, encryptKey, body, sig string) bool {
	if encryptKey == "" || strings.TrimSpace(sig) == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(feishuSign(timestamp, nonce, encryptKey, body)), []byte(strings.ToLower(strings.TrimSpace(sig)))) == 1
}

// feishuDecrypt 解密飞书「密文事件体」：key = sha256(encryptKey)，AES-256-CBC，
// IV 取 base64 解码后的前 16 字节，其余为密文，最后 PKCS7(block=16) 去填充。
func feishuDecrypt(encryptKey, encrypted string) (string, error) {
	if strings.TrimSpace(encryptKey) == "" {
		return "", errors.New("ragchannel: empty feishu encrypt key")
	}
	key := sha256.Sum256([]byte(encryptKey))
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return "", fmt.Errorf("ragchannel: decode feishu ciphertext: %w", err)
	}
	if len(raw) <= aes.BlockSize {
		return "", errors.New("ragchannel: feishu ciphertext too short")
	}
	plain, err := aesCBCDecrypt(key[:], raw[:aes.BlockSize], raw[aes.BlockSize:])
	if err != nil {
		return "", err
	}
	unpadded, err := pkcs7Unpad(plain, aes.BlockSize)
	if err != nil {
		return "", err
	}
	return string(unpadded), nil
}
