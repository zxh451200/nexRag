package ragdoc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/core/tenant"
	"nextrag--git/pkg/idgen"
)

// 分片上传 / 下载相关的可写常量。
const (
	// defaultUploadDir 是分片上传的临时目录（未完成分片的 .part / .json 落在这里）。
	defaultUploadDir = "data/rag-uploads"
	// uploadExpiresIn 是 upload-init 声明的上传会话有效期（秒）。
	uploadExpiresIn = 3600
	// maxUploadBytes 是单次分片上传允许声明的最大字节数（512 MiB），超过即 400。
	maxUploadBytes = 512 << 20
	// downloadExpiresIn 是 /download 返回的下载地址有效期（秒）。
	downloadExpiresIn = 3600
	// downloadTTL 是对象存储预签名 URL 的实际有效期。
	downloadTTL = time.Hour
)

// UploadMeta 是一次分片上传的元数据（<uploadId>.json）。
type UploadMeta struct {
	KBID        string   `json:"kbId"`
	Title       string   `json:"title"`
	Filename    string   `json:"filename"`
	ContentType string   `json:"contentType"`
	Length      int64    `json:"length"`
	Offset      int64    `json:"offset"`
	ExpireAt    *string  `json:"expireAt"`
	TenantID    idgen.ID `json:"tenantId"`
}

// UploadInitForm 是 POST /ragdocs/upload-init 的请求体。
type UploadInitForm struct {
	KBID        string  `json:"kbId"`
	Title       string  `json:"title"`
	Filename    string  `json:"filename"`
	ContentType string  `json:"contentType"`
	Size        int64   `json:"size"`
	ExpireAt    *string `json:"expireAt"`
}

// uploadStore 管理上传临时文件（本模块磁盘目录，不新建数据库表）。
type uploadStore struct {
	dir string

	mu    sync.Mutex             // 保护 locks
	locks map[string]*uploadLock // uploadId -> 该上传的互斥锁（引用计数归零后回收）
}

// uploadLock 是单个 uploadId 的进程内互斥锁，带引用计数以便空闲时回收（避免 map 无限增长）。
type uploadLock struct {
	mu   sync.Mutex
	refs int
}

func newUploadStore(dir string) *uploadStore {
	if strings.TrimSpace(dir) == "" {
		dir = defaultUploadDir
	}
	return &uploadStore{dir: dir, locks: make(map[string]*uploadLock)}
}

// acquire 返回已加锁的该 uploadId 互斥锁；调用方必须在临界区结束后 release。
func (u *uploadStore) acquire(id string) *uploadLock {
	u.mu.Lock()
	if u.locks == nil {
		u.locks = make(map[string]*uploadLock)
	}
	lk := u.locks[id]
	if lk == nil {
		lk = &uploadLock{}
		u.locks[id] = lk
	}
	lk.refs++
	u.mu.Unlock()

	lk.mu.Lock()
	return lk
}

// release 解锁并递减引用计数；计数归零时从 map 删除，避免锁对象泄漏。
func (u *uploadStore) release(id string, lk *uploadLock) {
	lk.mu.Unlock()
	u.mu.Lock()
	lk.refs--
	if lk.refs <= 0 {
		delete(u.locks, id)
	}
	u.mu.Unlock()
}

func (u *uploadStore) partPath(id string) string { return filepath.Join(u.dir, id+".part") }
func (u *uploadStore) metaPath(id string) string { return filepath.Join(u.dir, id+".json") }

// validUploadID 只接受十六进制 uploadId，避免路径穿越。
func validUploadID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func (u *uploadStore) saveMeta(m *UploadMeta, id string) error {
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(u.dir, ".meta-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	target := u.metaPath(id)
	if err := os.Rename(name, target); err != nil {
		_ = os.Remove(target)
		if err2 := os.Rename(name, target); err2 != nil {
			_ = os.Remove(name)
			return err2
		}
	}
	return nil
}

func (u *uploadStore) loadMeta(id string) (*UploadMeta, error) {
	b, err := os.ReadFile(u.metaPath(id))
	if err != nil {
		return nil, err
	}
	var m UploadMeta
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (u *uploadStore) partSize(id string) (int64, error) {
	fi, err := os.Stat(u.partPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	return fi.Size(), nil
}

func (u *uploadStore) append(id string, data []byte) (int64, error) {
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(u.partPath(id), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

func (u *uploadStore) read(id string) ([]byte, error) { return os.ReadFile(u.partPath(id)) }

func (u *uploadStore) remove(id string) {
	_ = os.Remove(u.partPath(id))
	_ = os.Remove(u.metaPath(id))
}

// cleanupExpired 尽力清理 mtime 早于 ttl 之前的分片上传临时产物（.part / .json / .meta-*）。
// best-effort：忽略所有错误，失败不影响调用方。
func (u *uploadStore) cleanupExpired(now time.Time, ttl time.Duration) {
	entries, err := os.ReadDir(u.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !isUploadArtifact(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > ttl {
			_ = os.Remove(filepath.Join(u.dir, name))
		}
	}
}

// isUploadArtifact 判断目录项是否属于分片上传的临时产物：
// <id>.part / <id>.json（id 必须是合法十六进制）或 saveMeta 落盘的 .meta-* 临时文件。
func isUploadArtifact(name string) bool {
	if strings.HasPrefix(name, ".meta-") {
		return true
	}
	switch {
	case strings.HasSuffix(name, ".part"):
		return validUploadID(strings.TrimSuffix(name, ".part"))
	case strings.HasSuffix(name, ".json"):
		return validUploadID(strings.TrimSuffix(name, ".json"))
	default:
		return false
	}
}

func newUploadID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// ---------- 对象键 / blob ----------

// putBlob 把文档原始字节写入对象存储，成功返回 storage_key；未配置或写入失败返回 ""（降级为不落盘）。
func (s *Service) putBlob(ctx context.Context, docID idgen.ID, data []byte) string {
	if s.store == nil {
		return ""
	}
	key := s.objectKey(docID)
	if err := s.store.Put(ctx, key, data); err != nil {
		return ""
	}
	return key
}

// objectKey 生成对象键：prefix + "ragdoc/" + <docID> + "/v1.bin"（prefix 为空则省略）。
func (s *Service) objectKey(docID idgen.ID) string {
	p := strings.Trim(s.prefix, "/")
	if p != "" {
		p += "/"
	}
	return p + "ragdoc/" + docID.String() + "/v1.bin"
}

// storageKeyOf 取文档的对象键；无对象（未落盘）时 404。
func (s *Service) storageKeyOf(ctx context.Context, id idgen.ID) (string, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(m.StorageKey)
	if key == "" {
		return "", response.NotFound("error.not_found").WithMsg("document has no stored blob")
	}
	return key, nil
}

// DownloadURL 返回下载地址：对象存储已配置时为预签名 URL，否则回退到本地 /blob。
func (s *Service) DownloadURL(ctx context.Context, id idgen.ID) (string, int, error) {
	key, err := s.storageKeyOf(ctx, id)
	if err != nil {
		return "", 0, err
	}
	if s.store != nil {
		if u, perr := s.store.PresignGet(ctx, key, downloadTTL); perr == nil && u != "" {
			return u, downloadExpiresIn, nil
		}
	}
	return "/api/v1/ragdocs/" + id.String() + "/blob", downloadExpiresIn, nil
}

// Blob 直出对象字节（本地对象存储回源用）。
func (s *Service) Blob(ctx context.Context, id idgen.ID) ([]byte, error) {
	key, err := s.storageKeyOf(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, response.NotFound("error.not_found").WithMsg("object storage is not configured")
	}
	b, err := s.store.Get(ctx, key)
	if err != nil {
		return nil, response.NotFound("error.not_found").WithMsg("blob not found")
	}
	return b, nil
}

// ---------- 分片上传 ----------

// InitUpload 校验知识库后创建一次分片上传会话，返回 uploadId。
func (s *Service) InitUpload(ctx context.Context, f UploadInitForm) (string, error) {
	kbID, err := idgen.Parse(strings.TrimSpace(f.KBID))
	if err != nil || kbID == 0 {
		return "", response.BadRequest("error.bad_request").WithMsg("invalid kbId")
	}
	if f.Size <= 0 || f.Size > maxUploadBytes {
		return "", response.BadRequest("error.bad_request").WithMsg("invalid size")
	}
	if _, err := s.kbs.EngineDatasetID(ctx, kbID); err != nil {
		return "", err // 知识库不存在 -> 404（其余错误原样上抛）
	}
	// 顺带清理过期的上传会话（best-effort：清理失败不影响本次 init）。
	s.uploads.cleanupExpired(time.Now(), time.Duration(uploadExpiresIn)*time.Second)
	id, err := newUploadID()
	if err != nil {
		return "", response.Internal().Wrap(err)
	}
	meta := &UploadMeta{
		KBID:        strings.TrimSpace(f.KBID),
		Title:       strings.TrimSpace(f.Title),
		Filename:    strings.TrimSpace(f.Filename),
		ContentType: strings.TrimSpace(f.ContentType),
		Length:      f.Size,
		ExpireAt:    f.ExpireAt,
	}
	if tid, ok := tenant.From(ctx); ok {
		meta.TenantID = tid
	}
	if err := s.uploads.saveMeta(meta, id); err != nil {
		return "", response.Internal().Wrap(err)
	}
	return id, nil
}

// AppendUpload 追加一个分片（O_APPEND）；写满 length 时走与 Save 相同的创建流程并返回 documentId。
func (s *Service) AppendUpload(ctx context.Context, id string, offset int64, body []byte) (int64, bool, string, error) {
	if !validUploadID(id) {
		return 0, false, "", response.NotFound("error.not_found")
	}
	// 同一 uploadId 串行化「读 offset -> 校验 -> 追加写」，避免并发 PATCH 交错写坏文件。
	lk := s.uploads.acquire(id)
	defer s.uploads.release(id, lk)

	meta, err := s.uploads.loadMeta(id)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, false, "", response.NotFound("error.not_found")
		}
		return 0, false, "", response.Internal().Wrap(err)
	}
	cur, err := s.uploads.partSize(id)
	if err != nil {
		return 0, false, "", response.Internal().Wrap(err)
	}
	if offset != cur {
		return 0, false, "", response.Conflict("error.bad_request").WithMsg("Upload-Offset 与服务端已收字节数不一致")
	}
	if meta.Length > 0 && cur+int64(len(body)) > meta.Length {
		return 0, false, "", response.BadRequest("error.bad_request").WithMsg("chunk exceeds declared length")
	}
	newOff, err := s.uploads.append(id, body)
	if err != nil {
		return 0, false, "", response.Internal().Wrap(err)
	}
	meta.Offset = newOff
	if meta.Length > 0 && newOff < meta.Length {
		_ = s.uploads.saveMeta(meta, id)
		return newOff, false, "", nil
	}
	// 写满：读回字节 -> 走与 Save 相同的创建流程（对象存储 + 引擎 + AutoTag）-> 清理临时文件。
	data, err := s.uploads.read(id)
	if err != nil {
		return 0, false, "", response.Internal().Wrap(err)
	}
	docID, cerr := s.createFromBytes(ctx, meta, data)
	s.uploads.remove(id)
	if cerr != nil {
		return 0, false, "", cerr
	}
	return newOff, true, docID, nil
}

// createFromBytes 复用 Save(id=0) 的创建流程（对象存储落盘 + 送引擎 + AutoTag）。
func (s *Service) createFromBytes(ctx context.Context, meta *UploadMeta, data []byte) (string, error) {
	f := Form{
		KBID:        meta.KBID,
		Title:       meta.Title,
		Filename:    meta.Filename,
		ContentType: meta.ContentType,
		Content:     base64.StdEncoding.EncodeToString(data),
		ExpireAt:    meta.ExpireAt,
	}
	v, err := s.Save(ctx, 0, f)
	if err != nil {
		return "", err
	}
	return v.ID.String(), nil
}

// HeadUpload 返回断点续传所需的已收偏移与总长。
func (s *Service) HeadUpload(id string) (int64, int64, error) {
	if !validUploadID(id) {
		return 0, 0, response.NotFound("error.not_found")
	}
	meta, err := s.uploads.loadMeta(id)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, response.NotFound("error.not_found")
		}
		return 0, 0, response.Internal().Wrap(err)
	}
	cur, err := s.uploads.partSize(id)
	if err != nil {
		return 0, 0, response.Internal().Wrap(err)
	}
	return cur, meta.Length, nil
}

// DeleteUpload 清理未完成的分片上传（幂等：未知 uploadId 也返回 nil）。
func (s *Service) DeleteUpload(id string) error {
	if validUploadID(id) {
		// 与 AppendUpload 串行化，避免删除与追加写并发。
		lk := s.uploads.acquire(id)
		defer s.uploads.release(id, lk)
		s.uploads.remove(id)
	}
	return nil
}

// ---------- handler ----------

// UploadInit POST /ragdocs/upload-init
func (h *Handler) UploadInit(c *gin.Context) {
	var f UploadInitForm
	if !response.BindJSON(c, &f) {
		return
	}
	id, err := h.svc.InitUpload(c.Request.Context(), f)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"uploadId": id, "expiresIn": uploadExpiresIn})
}

// UploadPatch PATCH /ragdocs/upload/:uploadId
func (h *Handler) UploadPatch(c *gin.Context) {
	raw := strings.TrimSpace(c.GetHeader("Upload-Offset"))
	if raw == "" {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("missing Upload-Offset"))
		return
	}
	offset, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || offset < 0 {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("invalid Upload-Offset"))
		return
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		response.Fail(c, response.BadRequest("error.bad_request").WithMsg("read body failed"))
		return
	}
	newOff, done, docID, err := h.svc.AppendUpload(c.Request.Context(), c.Param("uploadId"), offset, body)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"offset": newOff, "done": done, "documentId": docID})
}

// UploadHead HEAD /ragdocs/upload/:uploadId
func (h *Handler) UploadHead(c *gin.Context) {
	off, length, err := h.svc.HeadUpload(c.Param("uploadId"))
	if err != nil {
		response.Fail(c, err)
		return
	}
	c.Header("Upload-Offset", strconv.FormatInt(off, 10))
	c.Header("Upload-Length", strconv.FormatInt(length, 10))
	c.Status(http.StatusOK)
}

// UploadDelete DELETE /ragdocs/upload/:uploadId（幂等）
func (h *Handler) UploadDelete(c *gin.Context) {
	if err := h.svc.DeleteUpload(c.Param("uploadId")); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, nil)
}

// Download GET /ragdocs/:id/download
func (h *Handler) Download(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	url, expiresIn, err := h.svc.DownloadURL(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"url": url, "expiresIn": expiresIn})
}

// Blob GET /ragdocs/:id/blob（本地对象存储回源直出）
func (h *Handler) Blob(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	b, err := h.svc.Blob(c.Request.Context(), id)
	if err != nil {
		response.Fail(c, err)
		return
	}
	c.Data(http.StatusOK, "application/octet-stream", b)
}
