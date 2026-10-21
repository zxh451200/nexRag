package ragcrypto

import (
	"crypto/rand"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
)

// SM2 椭圆曲线公钥密码（GB/T 32918 系列）：曲线参数、签名 / 验签、密钥编解码。
//
// 说明：本实现为纯 Go 自实现（不引第三方库），签名杂凑用 SM3（GB/T 32918.2）。
// 默认用户标识 UA 取 GB/T 32918.5 示例值 1234567812345678。

// SM2DefaultID 是默认用户标识（GB/T 32918 推荐 / 示例值）。
const SM2DefaultID = "1234567812345678"

var (
	sm2P, _  = new(big.Int).SetString("FFFFFFFEFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00000000FFFFFFFFFFFFFFFF", 16)
	sm2A, _  = new(big.Int).SetString("FFFFFFFEFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00000000FFFFFFFFFFFFFFFC", 16)
	sm2B, _  = new(big.Int).SetString("28E9FA9E9D9F5E344D5A9E4BCF6509A7F39789F515AB8F92DDBCBD414D940E93", 16)
	sm2N, _  = new(big.Int).SetString("FFFFFFFEFFFFFFFFFFFFFFFFFFFFFFFF7203DF6B21C6052B53BBF40939D54123", 16)
	sm2Gx, _ = new(big.Int).SetString("32C4AE2C1F1981195F9904466A39C9948FE30BBFF2660BE1715A4589334C74C7", 16)
	sm2Gy, _ = new(big.Int).SetString("BC3736A2F4F6779C59BDCEE36B692153D0A9877CC62A474002DF32E52139F0A0", 16)
)

var sm2G = &sm2Point{x: sm2Gx, y: sm2Gy}

// sm2Point 是仿射坐标点；nil 表示无穷远点 O。
type sm2Point struct{ x, y *big.Int }

// SM2PublicKey 是 SM2 公钥（未压缩点 x||y）。
type SM2PublicKey struct {
	X *big.Int
	Y *big.Int
}

// SM2PrivateKey 是 SM2 私钥（含派生出的公钥）。
type SM2PrivateKey struct {
	D *big.Int
	X *big.Int
	Y *big.Int
}

type sm2Signature struct {
	R *big.Int
	S *big.Int
}

func sm2Field32(v *big.Int) []byte {
	out := make([]byte, 32)
	b := v.Bytes()
	if len(b) > 32 {
		b = b[len(b)-32:]
	}
	copy(out[32-len(b):], b)
	return out
}

// sm2IsOnCurve 判断点是否在 SM2 曲线上（y² == x³ + a·x + b）。
func sm2IsOnCurve(x, y *big.Int) bool {
	if x == nil || y == nil {
		return false
	}
	if x.Sign() < 0 || y.Sign() < 0 || x.Cmp(sm2P) >= 0 || y.Cmp(sm2P) >= 0 {
		return false
	}
	x2 := new(big.Int).Mod(new(big.Int).Mul(x, x), sm2P)
	x3 := new(big.Int).Mod(new(big.Int).Mul(x2, x), sm2P)
	ax := new(big.Int).Mod(new(big.Int).Mul(sm2A, x), sm2P)
	right := new(big.Int).Add(x3, ax)
	right.Add(right, sm2B)
	right.Mod(right, sm2P)
	y2 := new(big.Int).Mod(new(big.Int).Mul(y, y), sm2P)
	return y2.Cmp(right) == 0
}

// sm2Add 计算 p1 + p2（仿射坐标，含倍点）。
func sm2Add(p1, p2 *sm2Point) *sm2Point {
	if p1 == nil {
		return p2
	}
	if p2 == nil {
		return p1
	}
	var lambda *big.Int
	if p1.x.Cmp(p2.x) == 0 {
		if p1.y.Cmp(p2.y) != 0 {
			return nil
		}
		num := new(big.Int).Mul(p1.x, p1.x)
		num.Mul(num, big.NewInt(3))
		num.Add(num, sm2A)
		den := new(big.Int).Mod(new(big.Int).Lsh(p1.y, 1), sm2P)
		inv := new(big.Int).ModInverse(den, sm2P)
		if inv == nil {
			return nil
		}
		lambda = new(big.Int).Mod(new(big.Int).Mul(num, inv), sm2P)
	} else {
		num := new(big.Int).Sub(p2.y, p1.y)
		den := new(big.Int).Mod(new(big.Int).Sub(p2.x, p1.x), sm2P)
		inv := new(big.Int).ModInverse(den, sm2P)
		if inv == nil {
			return nil
		}
		lambda = new(big.Int).Mod(new(big.Int).Mul(num, inv), sm2P)
	}
	x3 := new(big.Int).Mul(lambda, lambda)
	x3.Sub(x3, p1.x)
	x3.Sub(x3, p2.x)
	x3.Mod(x3, sm2P)
	y3 := new(big.Int).Sub(p1.x, x3)
	y3.Mul(y3, lambda)
	y3.Sub(y3, p1.y)
	y3.Mod(y3, sm2P)
	return &sm2Point{x: x3, y: y3}
}

// sm2ScalarMult 计算 k·p（double-and-add）。
func sm2ScalarMult(k *big.Int, p *sm2Point) *sm2Point {
	if p == nil || k == nil {
		return nil
	}
	kk := new(big.Int).Mod(k, sm2N)
	if kk.Sign() == 0 {
		return nil
	}
	var r *sm2Point
	for i := kk.BitLen() - 1; i >= 0; i-- {
		r = sm2Add(r, r)
		if kk.Bit(i) == 1 {
			r = sm2Add(r, p)
		}
	}
	return r
}

// GenerateSM2Key 生成一对 SM2 密钥。
func GenerateSM2Key() (*SM2PrivateKey, error) {
	d, err := rand.Int(rand.Reader, new(big.Int).Sub(sm2N, big.NewInt(1)))
	if err != nil {
		return nil, err
	}
	d.Add(d, big.NewInt(1))
	return sm2PrivateFromD(d)
}

func sm2PrivateFromD(d *big.Int) (*SM2PrivateKey, error) {
	if d.Sign() <= 0 || d.Cmp(sm2N) >= 0 {
		return nil, errors.New("sm2: 私钥超出取值范围")
	}
	pt := sm2ScalarMult(d, sm2G)
	if pt == nil {
		return nil, errors.New("sm2: 私钥无效")
	}
	return &SM2PrivateKey{D: d, X: pt.x, Y: pt.y}, nil
}

// Public 返回私钥对应的公钥。
func (k *SM2PrivateKey) Public() *SM2PublicKey { return &SM2PublicKey{X: k.X, Y: k.Y} }

// sm2ZA 计算杂凑值 Z_A = SM3(ENTLA || IDA || a || b || Gx || Gy || Px || Py)。
func sm2ZA(id string, pub *SM2PublicKey) []byte {
	ida := []byte(id)
	if len(ida) == 0 {
		ida = []byte(SM2DefaultID)
	}
	entla := uint16(len(ida) * 8)
	buf := make([]byte, 0, 2+len(ida)+32*6)
	buf = append(buf, byte(entla>>8), byte(entla))
	buf = append(buf, ida...)
	for _, v := range []*big.Int{sm2A, sm2B, sm2Gx, sm2Gy, pub.X, pub.Y} {
		buf = append(buf, sm2Field32(v)...)
	}
	sum := SM3Sum(buf)
	return sum[:]
}

// sm2HashE 计算待签名杂凑 e = SM3(Z_A || M) 并转为大整数。
func sm2HashE(id string, msg []byte, pub *SM2PublicKey) *big.Int {
	za := sm2ZA(id, pub)
	h := NewSM3()
	_, _ = h.Write(za)
	_, _ = h.Write(msg)
	return new(big.Int).SetBytes(h.Sum(nil))
}

// sm2SignWithK 用指定随机数 k 生成 (r, s)；失败（需要换 k）返回 nil, nil。
func sm2SignWithK(priv *SM2PrivateKey, e, k *big.Int) (*big.Int, *big.Int) {
	pt := sm2ScalarMult(k, sm2G)
	if pt == nil {
		return nil, nil
	}
	r := new(big.Int).Add(e, pt.x)
	r.Mod(r, sm2N)
	if r.Sign() == 0 {
		return nil, nil
	}
	if new(big.Int).Add(r, k).Cmp(sm2N) == 0 {
		return nil, nil
	}
	d1 := new(big.Int).Add(big.NewInt(1), priv.D)
	d1.ModInverse(d1, sm2N)
	if d1 == nil {
		return nil, nil
	}
	t := new(big.Int).Mul(r, priv.D)
	t.Sub(k, t)
	t.Mod(t, sm2N)
	s := new(big.Int).Mod(new(big.Int).Mul(d1, t), sm2N)
	if s.Sign() == 0 {
		return nil, nil
	}
	return r, s
}

// SignSM2 对 msg 做 SM2 签名，返回 ASN.1 DER 编码的 (r, s)。id 为空时用默认用户标识。
func SignSM2(priv *SM2PrivateKey, msg []byte, id string) ([]byte, error) {
	if priv == nil || priv.D == nil {
		return nil, errors.New("sm2: 私钥为空")
	}
	e := sm2HashE(id, msg, priv.Public())
	for i := 0; i < 1000; i++ {
		k, err := rand.Int(rand.Reader, new(big.Int).Sub(sm2N, big.NewInt(1)))
		if err != nil {
			return nil, err
		}
		k.Add(k, big.NewInt(1))
		r, s := sm2SignWithK(priv, e, k)
		if r != nil {
			return asn1.Marshal(sm2Signature{R: r, S: s})
		}
	}
	return nil, errors.New("sm2: 生成签名失败（重试上限）")
}

// VerifySM2 校验 msg 上的 SM2 签名 sig（DER）。
func VerifySM2(pub *SM2PublicKey, msg, sig []byte, id string) bool {
	if pub == nil || !sm2IsOnCurve(pub.X, pub.Y) {
		return false
	}
	var sg sm2Signature
	if _, err := asn1.Unmarshal(sig, &sg); err != nil {
		return false
	}
	r, s := sg.R, sg.S
	if r == nil || s == nil || r.Sign() <= 0 || s.Sign() <= 0 || r.Cmp(sm2N) >= 0 || s.Cmp(sm2N) >= 0 {
		return false
	}
	e := sm2HashE(id, msg, pub)
	t := new(big.Int).Add(r, s)
	t.Mod(t, sm2N)
	if t.Sign() == 0 {
		return false
	}
	p1 := sm2ScalarMult(s, sm2G)
	p2 := sm2ScalarMult(t, &sm2Point{x: pub.X, y: pub.Y})
	pt := sm2Add(p1, p2)
	if pt == nil {
		return false
	}
	rr := new(big.Int).Add(e, pt.x)
	rr.Mod(rr, sm2N)
	return rr.Cmp(r) == 0
}

// ---- 密钥编解码（hex + PEM）----

// Hex 返回私钥 d 的 32 字节十六进制。
func (k *SM2PrivateKey) Hex() string { return hex.EncodeToString(sm2Field32(k.D)) }

// Hex 返回公钥未压缩点（64 字节 x||y）的十六进制。
func (k *SM2PublicKey) Hex() string {
	return hex.EncodeToString(append(sm2Field32(k.X), sm2Field32(k.Y)...))
}

// ParseSM2PrivateHex 解析 32 字节十六进制私钥。
func ParseSM2PrivateHex(s string) (*SM2PrivateKey, error) {
	b, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != 32 {
		return nil, errors.New("sm2: 私钥必须是 32 字节十六进制")
	}
	return sm2PrivateFromD(new(big.Int).SetBytes(b))
}

// ParseSM2PublicHex 解析公钥，接受 64 字节（x||y）或 65 字节（04||x||y）十六进制。
func ParseSM2PublicHex(s string) (*SM2PublicKey, error) {
	b, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, errors.New("sm2: 公钥必须是十六进制")
	}
	if len(b) == 65 && b[0] == 4 {
		b = b[1:]
	}
	if len(b) != 64 {
		return nil, errors.New("sm2: 公钥必须是 64 / 65 字节十六进制")
	}
	pub := &SM2PublicKey{X: new(big.Int).SetBytes(b[:32]), Y: new(big.Int).SetBytes(b[32:])}
	if !sm2IsOnCurve(pub.X, pub.Y) {
		return nil, errors.New("sm2: 公钥不在曲线上")
	}
	return pub, nil
}

// PEM 返回私钥的 PEM 编码（block 类型 SM2 PRIVATE KEY，内容为 32 字节 d）。
func (k *SM2PrivateKey) PEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "SM2 PRIVATE KEY", Bytes: sm2Field32(k.D)}))
}

// PEM 返回公钥的 PEM 编码（block 类型 SM2 PUBLIC KEY，内容为 64 字节 x||y）。
func (k *SM2PublicKey) PEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "SM2 PUBLIC KEY", Bytes: append(sm2Field32(k.X), sm2Field32(k.Y)...)}))
}

// ParseSM2PrivatePEM 解析私钥 PEM。
func ParseSM2PrivatePEM(s string) (*SM2PrivateKey, error) {
	blk, _ := pem.Decode([]byte(s))
	if blk == nil || blk.Type != "SM2 PRIVATE KEY" || len(blk.Bytes) != 32 {
		return nil, errors.New("sm2: 非法私钥 PEM")
	}
	return sm2PrivateFromD(new(big.Int).SetBytes(blk.Bytes))
}

// ParseSM2PublicPEM 解析公钥 PEM。
func ParseSM2PublicPEM(s string) (*SM2PublicKey, error) {
	blk, _ := pem.Decode([]byte(s))
	if blk == nil || blk.Type != "SM2 PUBLIC KEY" || len(blk.Bytes) != 64 {
		return nil, errors.New("sm2: 非法公钥 PEM")
	}
	pub := &SM2PublicKey{X: new(big.Int).SetBytes(blk.Bytes[:32]), Y: new(big.Int).SetBytes(blk.Bytes[32:])}
	if !sm2IsOnCurve(pub.X, pub.Y) {
		return nil, errors.New("sm2: 公钥不在曲线上")
	}
	return pub, nil
}
