package ragops

// 国密适配：加解密门面状态 + 已知答案自检（运维面板一键复核）。
//
// 说明（与实现一致）：
//   - 对称算法由 NEXRAG_CRYPTO_ALGO 选择：默认 aes 走框架 core/secret 的 AES-256-GCM；
//     设为 sm4 时改用内部 ragcrypto 的 SM4-GCM（密文 sm4:v1: 前缀，密钥来自 NEXRAG_CRYPTO_KEY / 密钥文件）。
//   - 摘要由 NEXRAG_DIGEST 选择：默认 sha256，可切 sm3（对外 API Key 摘要、文档去重摘要随之切换）。
//   - 自检用 GB/T 标准向量跑 SM3 / SM4，并现场生成 SM2 密钥做签名 / 验签 / 篡改拒绝，供随时复核。
import (
	"github.com/gin-gonic/gin"

	"nextrag--git/internal/ragcrypto"
)

// cryptoStatusResp 是 /ragops/crypto/status 的响应：国密门面状态 + 运维备份落盘加密态。
type cryptoStatusResp struct {
	ragcrypto.Status
	BackupEncrypt bool   `json:"backupEncrypt"`
	BackupCipher  string `json:"backupCipher"`
}

// CryptoStatus GET /ragops/crypto/status
func (h *Handler) CryptoStatus(c *gin.Context) {
	respond(c, cryptoStatusResp{
		Status:        ragcrypto.CurrentStatus(),
		BackupEncrypt: backupEncryptEnabled(),
		BackupCipher:  ragcrypto.CipherAlgo(),
	}, nil)
}

// CryptoSelfTest POST /ragops/crypto/selftest
func (h *Handler) CryptoSelfTest(c *gin.Context) {
	respond(c, ragcrypto.RunSelfTest(), nil)
}
