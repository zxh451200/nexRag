package ragcrypto

import (
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"nextrag--git/core/secret"
)

// 环境变量：
//
//	NEXRAG_CRYPTO_ALGO  对称算法：aes（默认）｜sm4
//	NEXRAG_DIGEST       摘要算法：sha256（默认）｜sm3
//	NEXRAG_CRYPTO_KEY   SM4 主密钥（32 字节 hex / base64）；缺省时用密钥文件
//	NEXRAG_CRYPTO_KEYFILE   SM4 主密钥文件路径（默认 data/nexrag-sm4.key，0600 自动生成）
//	NEXRAG_SM2_KEY      SM2 私钥（32 字节 hex），供签名 / 展示公钥
const (
	// CipherPrefix 标记 SM4 密文（与框架 core/secret 的 enc:v1: 前缀并列）。
	CipherPrefix = "sm4:v1:"
	// EnvCipher 选择对称算法。
	EnvCipher = "NEXRAG_CRYPTO_ALGO"
	// EnvDigest 选择摘要算法。
	EnvDigest = "NEXRAG_DIGEST"
	// EnvKey 指定 SM4 主密钥。
	EnvKey = "NEXRAG_CRYPTO_KEY"
	// EnvKeyFile 指定 SM4 主密钥文件。
	EnvKeyFile = "NEXRAG_CRYPTO_KEYFILE"
	// EnvSM2Key 指定 SM2 私钥（hex）。
	EnvSM2Key = "NEXRAG_SM2_KEY"
	// DefaultKeyFile 是默认 SM4 密钥文件（相对进程工作目录）。
	DefaultKeyFile = "data/nexrag-sm4.key"

	algoAES = "aes"
	algoSM4 = "sm4"
)

// CipherAlgo 返回当前对称加密算法：默认 aes，NEXRAG_CRYPTO_ALGO=sm4 时返回 sm4。
func CipherAlgo() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvCipher))) {
	case "sm4", "sm4-gcm", "guomi", "gm", "gmssl":
		return algoSM4
	default:
		return algoAES
	}
}

// DigestAlgo 返回当前摘要算法：默认 sha256，NEXRAG_DIGEST=sm3 时返回 sm3。
func DigestAlgo() string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(EnvDigest)), "sm3") {
		return "sm3"
	}
	return "sha256"
}

func cipherLabel(a string) string {
	if a == algoSM4 {
		return "SM4-GCM"
	}
	return "AES-256-GCM"
}

func digestLabel(a string) string {
	if a == "sm3" {
		return "SM3"
	}
	return "SHA-256"
}

func hexEncode(b []byte) string { return hex.EncodeToString(b) }

var (
	keyMu    sync.Mutex
	keyCache []byte
	keySrc   string
)

// ResetKeyCache 清空 SM4 主密钥缓存（轮换密钥后调用）。
func ResetKeyCache() {
	keyMu.Lock()
	keyCache, keySrc = nil, ""
	keyMu.Unlock()
}

// sm4Key 返回 16 字节 SM4 密钥与密钥来源；密钥由 32 字节主密钥经 SM3 派生（k = SM3(master)[:16]）。
func sm4Key() ([]byte, string, error) {
	keyMu.Lock()
	defer keyMu.Unlock()
	if keyCache != nil {
		return keyCache, keySrc, nil
	}
	master, src, err := loadMasterKey()
	if err != nil {
		return nil, "", err
	}
	sum := SM3Sum(master)
	keyCache = append([]byte(nil), sum[:16]...)
	keySrc = src
	return keyCache, keySrc, nil
}

func loadMasterKey() ([]byte, string, error) {
	if v := strings.TrimSpace(os.Getenv(EnvKey)); v != "" {
		b, err := decodeKeyText(v)
		if err != nil {
			return nil, "", err
		}
		return b, "env", nil
	}
	path := strings.TrimSpace(os.Getenv(EnvKeyFile))
	if path == "" {
		path = DefaultKeyFile
	}
	if raw, err := os.ReadFile(path); err == nil {
		if k, derr := decodeKeyText(strings.TrimSpace(string(raw))); derr == nil {
			return k, "file", nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, "", err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(b)), 0o600); err != nil {
		return nil, "", err
	}
	return b, "file", nil
}

func decodeKeyText(v string) ([]byte, error) {
	v = strings.TrimSpace(v)
	body := v
	if i := strings.IndexByte(v, ':'); i > 0 {
		if pre := strings.ToLower(v[:i]); pre == "hex" || pre == "base64" {
			body = strings.TrimSpace(v[i+1:])
			if pre == "base64" {
				if b, err := base64.StdEncoding.DecodeString(body); err == nil && len(b) == 32 {
					return b, nil
				}
				return nil, errors.New("ragcrypto: 主密钥 base64 必须是 32 字节")
			}
			if b, err := hex.DecodeString(body); err == nil && len(b) == 32 {
				return b, nil
			}
			return nil, errors.New("ragcrypto: 主密钥 hex 必须是 32 字节")
		}
	}
	if b, err := hex.DecodeString(body); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(body); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(body); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, errors.New("ragcrypto: 主密钥必须是 32 字节的 hex 或 base64（或用密钥文件）")
}

func sm4GCM() (cipher.AEAD, error) {
	key, _, err := sm4Key()
	if err != nil {
		return nil, err
	}
	block, err := NewSM4(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt 按当前算法加密明文。
//
//	默认（aes）：交框架 core/secret，AES-256-GCM，密文 enc:v1: 前缀。
//	sm4：SM4-GCM，密文 sm4:v1: 前缀，密钥来自 NEXRAG_CRYPTO_KEY / 密钥文件。
func Encrypt(plain string) (string, error) {
	if CipherAlgo() != algoSM4 {
		return secret.Encrypt(plain)
	}
	aead, err := sm4GCM()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := aead.Seal(nonce, nonce, []byte(plain), nil)
	return CipherPrefix + base64.RawURLEncoding.EncodeToString(ct), nil
}

// Decrypt 按密文前缀自动判别算法：sm4:v1: 用 SM4 解；其余交框架（兼容 enc:v1: 与明文）。
func Decrypt(s string) (string, error) {
	if !strings.HasPrefix(s, CipherPrefix) {
		return secret.Decrypt(s)
	}
	aead, err := sm4GCM()
	if err != nil {
		return "", err
	}
	raw, err := base64.RawURLEncoding.DecodeString(s[len(CipherPrefix):])
	if err != nil || len(raw) < aead.NonceSize() {
		return "", errors.New("ragcrypto: 非法 SM4 密文")
	}
	pt, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return "", errors.New("ragcrypto: SM4 解密失败（数据被篡改或密钥不匹配）")
	}
	return string(pt), nil
}

// IsCipher 报告 s 是否是本包或框架产生的密文。
func IsCipher(s string) bool {
	return strings.HasPrefix(s, CipherPrefix) || secret.IsEncrypted(s)
}

// HmacSM3 返回 key 对 data 的 HMAC-SM3。
func HmacSM3(key, data []byte) []byte {
	h := hmac.New(NewSM3, key)
	_, _ = h.Write(data)
	return h.Sum(nil)
}

// Digest 按当前摘要算法返回摘要（默认 SHA-256，NEXRAG_DIGEST=sm3 时 SM3）。
func Digest(b []byte) []byte {
	if DigestAlgo() == "sm3" {
		sum := SM3Sum(b)
		return sum[:]
	}
	sum := sha256.Sum256(b)
	return sum[:]
}

// DigestHex 返回摘要的十六进制。
func DigestHex(b []byte) string { return hex.EncodeToString(Digest(b)) }

// Status 是国密能力状态，供运维面板展示。
type Status struct {
	Cipher           string `json:"cipher"`
	CipherLabel      string `json:"cipherLabel"`
	Digest           string `json:"digest"`
	DigestLabel      string `json:"digestLabel"`
	KeySource        string `json:"keySource"`
	SM2Available     bool   `json:"sm2Available"`
	SM2PrivateKeySet bool   `json:"sm2PrivateKeySet"`
	SM2PublicKey     string `json:"sm2PublicKey"`
	Guomi            bool   `json:"guomi"`
}

// CurrentStatus 返回当前加密 / 国密配置。
func CurrentStatus() Status {
	a := CipherAlgo()
	st := Status{
		Cipher:       a,
		CipherLabel:  cipherLabel(a),
		Digest:       DigestAlgo(),
		DigestLabel:  digestLabel(DigestAlgo()),
		SM2Available: true,
	}
	st.Guomi = a == algoSM4 && st.Digest == "sm3"
	if a == algoSM4 {
		if _, src, err := sm4Key(); err == nil {
			st.KeySource = src
		} else {
			st.KeySource = "unavailable"
		}
	} else {
		st.KeySource = "framework"
	}
	if k := strings.TrimSpace(os.Getenv(EnvSM2Key)); k != "" {
		if priv, err := ParseSM2PrivateHex(k); err == nil {
			st.SM2PrivateKeySet = true
			st.SM2PublicKey = priv.Public().Hex()
		}
	}
	return st
}

// SelfTestSM3 / SelfTestSM4 / SelfTestSM2 是自检结果分项。
type SelfTestSM3 struct {
	OK        bool   `json:"ok"`
	VectorOK  bool   `json:"vectorOk"`
	DigestHex string `json:"digestHex"`
	ExpectHex string `json:"expectHex"`
}

type SelfTestSM4 struct {
	OK           bool   `json:"ok"`
	VectorOK     bool   `json:"vectorOk"`
	CipherHex    string `json:"cipherHex"`
	ExpectHex    string `json:"expectHex"`
	RoundTrip    bool   `json:"roundTrip"`
	CipherPrefix string `json:"cipherPrefix"`
}

type SelfTestSM2 struct {
	OK             bool   `json:"ok"`
	PublicKey      string `json:"publicKey"`
	Signature      string `json:"signature"`
	Verified       bool   `json:"verified"`
	TamperRejected bool   `json:"tamperRejected"`
}

// SelfTest 是国密自检结果。
type SelfTest struct {
	SM3   SelfTestSM3 `json:"sm3"`
	SM4   SelfTestSM4 `json:"sm4"`
	SM2   SelfTestSM2 `json:"sm2"`
	AllOK bool        `json:"allOk"`
}

// RunSelfTest 跑一组国密已知答案自检：SM3 标准向量 / SM4 标准向量 / SM2 签名验签，供运维面板一键复核。
func RunSelfTest() SelfTest {
	var st SelfTest
	// SM3 标准向量：SM3("abc")。
	got := SM3Hex([]byte("abc"))
	const wantSM3 = "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0"
	st.SM3 = SelfTestSM3{VectorOK: got == wantSM3, DigestHex: got, ExpectHex: wantSM3}
	st.SM3.OK = st.SM3.VectorOK

	// SM4 标准向量（GB/T 32907-2016 附录 A.1）。
	key, _ := hex.DecodeString("0123456789abcdeffedcba9876543210")
	var cipherHex string
	roundTrip := false
	if blk, err := NewSM4(key); err == nil {
		dst := make([]byte, 16)
		blk.Encrypt(dst, key)
		cipherHex = hex.EncodeToString(dst)
		back := make([]byte, 16)
		blk.Decrypt(back, dst)
		roundTrip = hex.EncodeToString(back) == hex.EncodeToString(key)
	}
	const wantSM4 = "681edf34d206965e86b3e94f536e4246"
	st.SM4 = SelfTestSM4{VectorOK: cipherHex == wantSM4, CipherHex: cipherHex, ExpectHex: wantSM4, RoundTrip: roundTrip, CipherPrefix: CipherPrefix}
	st.SM4.OK = st.SM4.VectorOK && roundTrip

	// SM2 签名 / 验签（临时密钥）。
	var s2 SelfTestSM2
	if priv, err := GenerateSM2Key(); err == nil {
		msg := []byte("nexRag sm2 selftest")
		if sig, serr := SignSM2(priv, msg, ""); serr == nil {
			s2.Verified = VerifySM2(priv.Public(), msg, sig, "")
			bad := append([]byte(nil), msg...)
			bad[0] ^= 0x01
			s2.TamperRejected = !VerifySM2(priv.Public(), bad, sig, "")
			s2.PublicKey = priv.Public().Hex()
			s2.Signature = hex.EncodeToString(sig)
		}
	}
	s2.OK = s2.Verified && s2.TamperRejected
	st.SM2 = s2

	st.AllOK = st.SM3.OK && st.SM4.OK && st.SM2.OK
	return st
}
