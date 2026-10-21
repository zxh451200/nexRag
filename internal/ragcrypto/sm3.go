// Package ragcrypto 提供国密（SM2 / SM3 / SM4）原语与统一的加解密门面。
//
// 设计要点（与实现一致）：
//   - SM2 / SM3 / SM4 均为纯 Go 实现：无 cgo、无第三方依赖，可直接交叉编译到信创平台（鲲鹏 / 龙芯）。
//   - 门面 Encrypt 按环境变量 NEXRAG_CRYPTO_ALGO 选择算法：默认 aes 走框架 core/secret 的 AES-256-GCM
//     （密文 enc:v1: 前缀）；设为 sm4 时改用 SM4-GCM（密文 sm4:v1: 前缀）。
//   - Decrypt 按密文前缀自动判别算法（sm4:v1: -> SM4；其余交框架），因此切换算法不会读不了历史数据。
//   - 摘要门面 Digest 按 NEXRAG_DIGEST 选择 sha256（默认）或 sm3。
package ragcrypto

import (
	"encoding/binary"
	"hash"
)

const (
	// SM3Size 是 SM3 摘要的字节长度。
	SM3Size = 32
	// sm3BlockSize 是 SM3 分组长度。
	sm3BlockSize = 64
)

var sm3IV = [8]uint32{
	0x7380166f, 0x4914b2b9, 0x172442d7, 0xda8a0600,
	0xa96f30bc, 0x163138aa, 0xe38dee4d, 0xb0fb0e4e,
}

type sm3Digest struct {
	h   [8]uint32
	x   [sm3BlockSize]byte
	nx  int
	len uint64
}

// NewSM3 返回一个实现了 hash.Hash 的 SM3 摘要（GB/T 32905-2016）。
func NewSM3() hash.Hash {
	d := new(sm3Digest)
	d.Reset()
	return d
}

// SM3Sum 返回 b 的 SM3 摘要。
func SM3Sum(b []byte) [SM3Size]byte {
	h := NewSM3()
	_, _ = h.Write(b)
	var out [SM3Size]byte
	copy(out[:], h.Sum(nil))
	return out
}

// SM3Hex 返回 b 的 SM3 摘要十六进制（小写）。
func SM3Hex(b []byte) string {
	sum := SM3Sum(b)
	return hexEncode(sum[:])
}

func (d *sm3Digest) Size() int      { return SM3Size }
func (d *sm3Digest) BlockSize() int { return sm3BlockSize }

func (d *sm3Digest) Reset() {
	d.h = sm3IV
	d.nx = 0
	d.len = 0
}

func (d *sm3Digest) Write(p []byte) (int, error) {
	n := len(p)
	d.len += uint64(n)
	if d.nx > 0 {
		c := copy(d.x[d.nx:], p)
		d.nx += c
		if d.nx == sm3BlockSize {
			d.block(d.x[:])
			d.nx = 0
		}
		p = p[c:]
	}
	for len(p) >= sm3BlockSize {
		d.block(p[:sm3BlockSize])
		p = p[sm3BlockSize:]
	}
	if len(p) > 0 {
		d.nx = copy(d.x[:], p)
	}
	return n, nil
}

func (d *sm3Digest) Sum(in []byte) []byte {
	d0 := *d
	sum := d0.checkSum()
	return append(in, sum[:]...)
}

func (d *sm3Digest) checkSum() [SM3Size]byte {
	var tmp [sm3BlockSize]byte
	length := d.len
	tmp[0] = 0x80
	if length%sm3BlockSize < 56 {
		_, _ = d.Write(tmp[0 : 56-length%sm3BlockSize])
	} else {
		_, _ = d.Write(tmp[0 : sm3BlockSize+56-length%sm3BlockSize])
	}
	length <<= 3
	binary.BigEndian.PutUint64(tmp[:8], length)
	_, _ = d.Write(tmp[0:8])
	var out [SM3Size]byte
	for i := 0; i < 8; i++ {
		binary.BigEndian.PutUint32(out[i*4:], d.h[i])
	}
	return out
}

// block 是 SM3 压缩函数 CF。
func (d *sm3Digest) block(p []byte) {
	var w [68]uint32
	var w1 [64]uint32
	for i := 0; i < 16; i++ {
		w[i] = binary.BigEndian.Uint32(p[i*4:])
	}
	for i := 16; i < 68; i++ {
		w[i] = p1(w[i-16]^w[i-9]^rotl32(w[i-3], 15)) ^ rotl32(w[i-13], 7) ^ w[i-6]
	}
	for i := 0; i < 64; i++ {
		w1[i] = w[i] ^ w[i+4]
	}
	a, b, c, dd := d.h[0], d.h[1], d.h[2], d.h[3]
	e, f, g, h := d.h[4], d.h[5], d.h[6], d.h[7]
	for j := 0; j < 64; j++ {
		var tj uint32
		if j < 16 {
			tj = 0x79cc4519
		} else {
			tj = 0x7a879d8a
		}
		ss1 := rotl32(rotl32(a, 12)+e+rotl32(tj, j%32), 7)
		ss2 := ss1 ^ rotl32(a, 12)
		var tt1, tt2 uint32
		if j < 16 {
			tt1 = (a ^ b ^ c) + dd + ss2 + w1[j]
			tt2 = (e ^ f ^ g) + h + ss1 + w[j]
		} else {
			tt1 = ((a & b) | (a & c) | (b & c)) + dd + ss2 + w1[j]
			tt2 = ((e & f) | (^e & g)) + h + ss1 + w[j]
		}
		dd = c
		c = rotl32(b, 9)
		b = a
		a = tt1
		h = g
		g = rotl32(f, 19)
		f = e
		e = p0(tt2)
	}
	d.h[0] ^= a
	d.h[1] ^= b
	d.h[2] ^= c
	d.h[3] ^= dd
	d.h[4] ^= e
	d.h[5] ^= f
	d.h[6] ^= g
	d.h[7] ^= h
}

func rotl32(x uint32, n int) uint32 {
	n &= 31
	if n == 0 {
		return x
	}
	return x<<uint(n) | x>>uint(32-n)
}

// p0 / p1 是 SM3 的置换函数。
func p0(x uint32) uint32 { return x ^ rotl32(x, 9) ^ rotl32(x, 17) }
func p1(x uint32) uint32 { return x ^ rotl32(x, 15) ^ rotl32(x, 23) }
