package ragcrypto

import (
	"bytes"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sm2FieldHex(v *big.Int) string {
	return strings.ToUpper(hex.EncodeToString(sm2Field32(v)))
}

func TestSM3KnownVectors(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "1ab21d8355cfa17f8e61194831e81a8f22bec8c728fefb747ed035eb5082aa2b"},
		{"abc", "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0"},
		{
			"abcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcd",
			"debe9ff92275b8a138604889c18e5a4d6fdb70e5387e5765293dcba39c0c5732",
		},
	}
	for _, c := range cases {
		if got := SM3Hex([]byte(c.in)); got != c.want {
			t.Fatalf("SM3(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestSM3Streaming(t *testing.T) {
	msg := []byte("the quick brown fox jumps over the lazy dog")
	h := NewSM3()
	for i := 0; i < len(msg); i += 7 {
		end := i + 7
		if end > len(msg) {
			end = len(msg)
		}
		_, _ = h.Write(msg[i:end])
	}
	if got, want := hex.EncodeToString(h.Sum(nil)), SM3Hex(msg); got != want {
		t.Fatalf("streaming mismatch: %s != %s", got, want)
	}
}

func TestSM4KnownVector(t *testing.T) {
	key, _ := hex.DecodeString("0123456789abcdeffedcba9876543210")
	c, err := NewSM4(key)
	if err != nil {
		t.Fatal(err)
	}
	dst := make([]byte, 16)
	c.Encrypt(dst, key)
	if got, want := hex.EncodeToString(dst), "681edf34d206965e86b3e94f536e4246"; got != want {
		t.Fatalf("SM4 encrypt = %s, want %s", got, want)
	}
	back := make([]byte, 16)
	c.Decrypt(back, dst)
	if !bytes.Equal(back, key) {
		t.Fatalf("SM4 decrypt roundtrip failed: %s", hex.EncodeToString(back))
	}
}

func TestSM4RejectsBadKey(t *testing.T) {
	if _, err := NewSM4(make([]byte, 15)); err == nil {
		t.Fatal("15 字节密钥必须被拒绝")
	}
	if _, err := NewSM4(make([]byte, 16)); err != nil {
		t.Fatalf("16 字节密钥必须被接受: %v", err)
	}
}

// TestSM2KnownAnswer 用 GB/T 32918.5-2016 附录示例（A.2）校验 d / 公钥 / k / (r,s)。
// 若 r、s 与标准一致，则 SM3、Z_A、曲线运算、签名公式全部自洽。
func TestSM2KnownAnswer(t *testing.T) {
	priv, err := ParseSM2PrivateHex("3945208F7B2144B13F36E38AC6D39F95889393692860B51A42FB81EF4DF7C5B8")
	if err != nil {
		t.Fatal(err)
	}
	pub := priv.Public()
	if got := sm2FieldHex(pub.X); got != "09F9DF311E5421A150DD7D161E4BC5C672179FAD1833FC076BB08FF356F35020" {
		t.Fatalf("公钥 x = %s", got)
	}
	if got := sm2FieldHex(pub.Y); got != "CCEA490CE26775A52DC6EA718CC1AA600AED05FBF35E084A6632F6072DA9AD13" {
		t.Fatalf("公钥 y = %s", got)
	}
	e := sm2HashE("1234567812345678", []byte("message digest"), pub)
	k, _ := new(big.Int).SetString("59276E27D506861A16680F3AD9C02DCCEF3CC1FA3CDBE4CE6D54B80DEAC1BC21", 16)
	r, s := sm2SignWithK(priv, e, k)
	if r == nil {
		t.Fatal("签名计算失败")
	}
	if got := sm2FieldHex(r); got != "F5A03B0648D2C4630EEAC513E1BB81A15944DA3827D5B74143AC7EACEEE720B3" {
		t.Fatalf("r = %s", got)
	}
	if got := sm2FieldHex(s); got != "B1B6AA29DF212FD8763182BC0D421CA1BB9038FD1F7F42D4840B69C485BBC1AA" {
		t.Fatalf("s = %s", got)
	}
	der, err := asn1.Marshal(sm2Signature{R: r, S: s})
	if err != nil {
		t.Fatal(err)
	}
	if !VerifySM2(pub, []byte("message digest"), der, "1234567812345678") {
		t.Fatal("标准向量签名必须验签通过")
	}
	if VerifySM2(pub, []byte("message digest!"), der, "1234567812345678") {
		t.Fatal("被篡改的消息必须验签失败")
	}
	// 不同用户标识（Z_A 变化）必须验签失败。
	if VerifySM2(pub, []byte("message digest"), der, "other-id") {
		t.Fatal("用户标识不符必须验签失败")
	}
}

func TestSM2SignVerifyRoundTrip(t *testing.T) {
	priv, err := GenerateSM2Key()
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("nexRag enterprise RAG")
	sig, err := SignSM2(priv, msg, "")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifySM2(priv.Public(), msg, sig, "") {
		t.Fatal("round trip verify failed")
	}
	if VerifySM2(priv.Public(), []byte("tampered"), sig, "") {
		t.Fatal("tampered must fail")
	}
	// 另一把私钥的公钥不能验证。
	other, _ := GenerateSM2Key()
	if VerifySM2(other.Public(), msg, sig, "") {
		t.Fatal("wrong key must fail")
	}
	// DER 被截断必须安全失败（不 panic）。
	if VerifySM2(priv.Public(), msg, sig[:len(sig)-2], "") {
		t.Fatal("truncated signature must fail")
	}
}

func TestSM2KeyEncoding(t *testing.T) {
	priv, _ := GenerateSM2Key()
	pub := priv.Public()
	if _, err := ParseSM2PrivateHex(priv.Hex()); err != nil {
		t.Fatalf("hex 私钥回读失败: %v", err)
	}
	// 带 04 前缀的未压缩点也能解析。
	if _, err := ParseSM2PublicHex("04" + pub.Hex()); err != nil {
		t.Fatalf("04 前缀公钥解析失败: %v", err)
	}
	if _, err := ParseSM2PublicHex("zz"); err == nil {
		t.Fatal("非法 hex 必须报错")
	}
	pp, err := ParseSM2PrivatePEM(priv.PEM())
	if err != nil {
		t.Fatalf("私钥 PEM 回读失败: %v", err)
	}
	if pp.Hex() != priv.Hex() {
		t.Fatal("PEM 私钥不一致")
	}
	pub2, err := ParseSM2PublicPEM(pub.PEM())
	if err != nil || pub2.Hex() != pub.Hex() {
		t.Fatalf("公钥 PEM 回读失败: %v", err)
	}
}

func TestFacadeCipherAlgoSwitch(t *testing.T) {
	t.Setenv(EnvCipher, "")
	if CipherAlgo() != "aes" {
		t.Fatal("默认算法必须是 aes")
	}
	t.Setenv(EnvCipher, "sm4")
	if CipherAlgo() != "sm4" {
		t.Fatal("环境变量必须切到 sm4")
	}
	t.Setenv(EnvKey, "hex:"+hex.EncodeToString(bytes.Repeat([]byte{0x7a}, 32)))
	ResetKeyCache()
	defer ResetKeyCache()

	enc, err := Encrypt("top-secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, CipherPrefix) {
		t.Fatalf("期望 sm4 前缀，得到 %q", enc)
	}
	if strings.Contains(enc, "top-secret") {
		t.Fatal("密文不得包含明文")
	}
	if got, err := Decrypt(enc); err != nil || got != "top-secret" {
		t.Fatalf("往返失败: %q %v", got, err)
	}
	if enc2, _ := Encrypt("top-secret"); enc2 == enc {
		t.Fatal("nonce 必须随机（两次密文不得相同）")
	}
	raw, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(enc, CipherPrefix))
	raw[len(raw)-1] ^= 1
	if _, err := Decrypt(CipherPrefix + base64.RawURLEncoding.EncodeToString(raw)); err == nil {
		t.Fatal("被篡改的 sm4 密文必须解密失败")
	}
	if got, err := Decrypt("legacy-plain"); err != nil || got != "legacy-plain" {
		t.Fatalf("明文直通失败: %q %v", got, err)
	}
	if !IsCipher(enc) {
		t.Fatal("IsCipher(sm4 密文) 必须为 true")
	}
	if IsCipher("legacy-plain") {
		t.Fatal("IsCipher(明文) 必须为 false")
	}
	if got, err := Decrypt(CipherPrefix + "!!!"); err == nil || got != "" {
		t.Fatal("非法 sm4 密文必须报错")
	}
}

func TestFacadeDigestSwitch(t *testing.T) {
	t.Setenv(EnvDigest, "")
	if DigestAlgo() != "sha256" {
		t.Fatal("默认摘要必须是 sha256")
	}
	b := []byte("nexrag")
	sum := sha256.Sum256(b)
	if DigestHex(b) != hex.EncodeToString(sum[:]) {
		t.Fatal("默认摘要与 sha256 不一致")
	}
	t.Setenv(EnvDigest, "sm3")
	if DigestAlgo() != "sm3" {
		t.Fatal("环境变量必须切到 sm3")
	}
	if DigestHex(b) != SM3Hex(b) {
		t.Fatal("sm3 摘要不一致")
	}
}

func TestHmacSM3(t *testing.T) {
	mac := HmacSM3([]byte("key"), []byte("data"))
	if len(mac) != SM3Size {
		t.Fatalf("HMAC-SM3 长度 = %d, 期望 %d", len(mac), SM3Size)
	}
	if !bytes.Equal(mac, HmacSM3([]byte("key"), []byte("data"))) {
		t.Fatal("HMAC-SM3 必须确定性")
	}
	if bytes.Equal(mac, HmacSM3([]byte("key2"), []byte("data"))) {
		t.Fatal("不同密钥的 HMAC 必须不同")
	}
}

func TestCurrentStatusAndSelfTest(t *testing.T) {
	t.Setenv(EnvCipher, "sm4")
	t.Setenv(EnvDigest, "sm3")
	t.Setenv(EnvKey, hex.EncodeToString(bytes.Repeat([]byte{0x11}, 32)))
	t.Setenv(EnvSM2Key, "")
	ResetKeyCache()
	defer ResetKeyCache()

	st := CurrentStatus()
	if st.Cipher != "sm4" || st.Digest != "sm3" || !st.Guomi {
		t.Fatalf("status = %+v", st)
	}
	if st.CipherLabel != "SM4-GCM" || st.DigestLabel != "SM3" || st.KeySource != "env" {
		t.Fatalf("status labels = %+v", st)
	}
	if _, err := ParseSM2PrivateHex(st.SM2PublicKey); err == nil && st.SM2PublicKey != "" {
		t.Fatal("未配置 SM2 私钥时不该有公钥")
	}

	res := RunSelfTest()
	if !res.AllOK {
		t.Fatalf("国密自检未全通过: %+v", res)
	}
	if !res.SM3.VectorOK || !res.SM4.VectorOK || !res.SM4.RoundTrip || !res.SM2.Verified || !res.SM2.TamperRejected {
		t.Fatalf("自检分项异常: %+v", res)
	}
}

// TestMasterKeyFileFallback 覆盖未设 NEXRAG_CRYPTO_KEY 时的密钥文件分支：自动生成 32 字节 hex、可复用、明文不落盘。
func TestMasterKeyFileFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nexrag-sm4.key")
	t.Setenv(EnvCipher, "sm4")
	t.Setenv(EnvKey, "")
	t.Setenv(EnvKeyFile, path)
	ResetKeyCache()
	defer ResetKeyCache()

	enc, err := Encrypt("file-secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, CipherPrefix) {
		t.Fatalf("期望 sm4 前缀，得到 %q", enc)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("密钥文件应被自动生成: %v", err)
	}
	if n := len(strings.TrimSpace(string(raw))); n != 64 {
		t.Fatalf("密钥文件应为 32 字节 hex（64 字符），实际 %d: %q", n, string(raw))
	}
	if strings.Contains(string(raw), "file-secret") {
		t.Fatal("密钥文件不得包含明文")
	}
	if st := CurrentStatus(); st.KeySource != "file" {
		t.Fatalf("keySource=%q, 期望 file", st.KeySource)
	}
	// 清缓存后再解同一密文，验证复用同一密钥文件。
	ResetKeyCache()
	if got, err := Decrypt(enc); err != nil || got != "file-secret" {
		t.Fatalf("密钥文件复用失败: %q %v", got, err)
	}
}
