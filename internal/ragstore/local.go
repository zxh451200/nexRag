package ragstore

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// localStore 是基于本地文件系统的实现：写用「临时文件 + rename」原子替换。
type localStore struct{ dir string }

func newLocalStore(dir string) *localStore {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		dir = defaultLocalDir
	}
	return &localStore{dir: dir}
}

// normalizeKey 规范化对象键：去掉首尾空白、拒绝绝对路径与含 ".." 的路径。
// 键统一用 '/' 分隔；空段与 "." 段被忽略。
func normalizeKey(key string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" {
		return "", ErrInvalidKey
	}
	k = strings.ReplaceAll(k, "\\", "/")
	if strings.HasPrefix(k, "/") {
		return "", ErrInvalidKey
	}
	if len(k) >= 2 && k[1] == ':' { // Windows 盘符（C:/...）
		return "", ErrInvalidKey
	}
	parts := strings.Split(k, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		switch p {
		case "", ".":
			continue
		case "..":
			return "", ErrInvalidKey
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return "", ErrInvalidKey
	}
	return strings.Join(out, "/"), nil
}

func (s *localStore) filePath(key string) (string, error) {
	nk, err := normalizeKey(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dir, filepath.FromSlash(nk)), nil
}

// Put 原子写入：先写同目录临时文件，再 rename 覆盖目标。
func (s *localStore) Put(_ context.Context, key string, data []byte) error {
	full, err := s.filePath(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(full)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, full); err != nil {
		// Windows 上 rename 不能覆盖已存在目标：先删再改名。
		_ = os.Remove(full)
		if err2 := os.Rename(tmpName, full); err2 != nil {
			_ = os.Remove(tmpName)
			return err2
		}
	}
	return nil
}

// Get 读取对象字节。
func (s *localStore) Get(_ context.Context, key string) ([]byte, error) {
	full, err := s.filePath(key)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return b, nil
}

// Stat 返回对象字节数。
func (s *localStore) Stat(_ context.Context, key string) (int64, error) {
	full, err := s.filePath(key)
	if err != nil {
		return 0, err
	}
	fi, err := os.Stat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return fi.Size(), nil
}

// Delete 删除对象；不存在视为成功（幂等）。
func (s *localStore) Delete(_ context.Context, key string) error {
	full, err := s.filePath(key)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// PresignGet 本地存储无签名 URL，返回空串 + nil（调用方回退到 /blob 回源）。
func (s *localStore) PresignGet(_ context.Context, _ string, _ time.Duration) (string, error) {
	return "", nil
}

// List 遍历本地目录，返回 key 以 prefix 开头的文件；按 key 升序。目录不存在返回空列表。
func (s *localStore) List(_ context.Context, prefix string) ([]Object, error) {
	out := []Object{}
	root := s.dir
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if os.IsNotExist(werr) {
				return nil
			}
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		key := filepath.ToSlash(rel)
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		out = append(out, Object{Key: key, Size: info.Size(), ModifiedAt: info.ModTime().UTC()})
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
