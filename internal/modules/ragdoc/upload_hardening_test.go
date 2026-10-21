package ragdoc

import (
	"bytes"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestUploadInitSizeValidation size<=0 与 size>上限 -> 400（校验在 kb 查询之前，不查库）；
// 恰好等于上限（512 MiB）在 kb 存在时可 200。
func TestUploadInitSizeValidation(t *testing.T) {
	svc, mock := newUploadSvc(t)
	e := newUploadRouter(NewHandler(svc))

	for _, body := range []string{
		`{"kbId":"1","size":0}`,
		`{"kbId":"1","size":-5}`,
		`{"kbId":"1","size":536870913}`, // maxUploadBytes(512MiB)+1
	} {
		w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init", body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("body %s: code = %d, want 400", body, w.Code)
		}
	}

	// 边界：恰好 512 MiB 合法
	expectKBPresent(mock)
	w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init", `{"kbId":"1","size":536870912}`)
	if w.Code != http.StatusOK {
		t.Fatalf("size=上限: code = %d, want 200 (%s)", w.Code, w.Body.String())
	}
}

// TestUploadInitCleansExpired upload-init 顺带清理过期上传会话（.part/.json/.meta-*），
// best-effort：过期文件被删、新鲜文件不被误删。
func TestUploadInitCleansExpired(t *testing.T) {
	svc, mock := newUploadSvc(t)
	e := newUploadRouter(NewHandler(svc))

	oldID := strings.Repeat("a", 32)
	freshID := strings.Repeat("b", 32)
	oldPart := svc.uploads.partPath(oldID)
	oldMeta := svc.uploads.metaPath(oldID)
	freshPart := svc.uploads.partPath(freshID)
	freshMeta := svc.uploads.metaPath(freshID)
	staleTmp := svc.uploads.dir + string(os.PathSeparator) + ".meta-stale"

	for _, f := range []string{oldPart, oldMeta, freshPart, freshMeta, staleTmp} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	for _, f := range []string{oldPart, oldMeta, staleTmp} {
		if err := os.Chtimes(f, past, past); err != nil {
			t.Fatal(err)
		}
	}

	expectKBPresent(mock)
	w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init", `{"kbId":"1","title":"t","size":4}`)
	if w.Code != http.StatusOK {
		t.Fatalf("upload-init = %d (%s)", w.Code, w.Body.String())
	}

	for _, f := range []string{oldPart, oldMeta, staleTmp} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("过期文件未删除: %s (err=%v)", f, err)
		}
	}
	for _, f := range []string{freshPart, freshMeta} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("新鲜文件被误删: %s (err=%v)", f, err)
		}
	}
}

// TestAppendUploadConcurrentSameOffset 用同一 offset 并发 PATCH：恰好 1 个 200，其余 409，
// 且 .part 长度 == 那 1 次写入长度（不变量：文件长度 == 已确认 offset）。
func TestAppendUploadConcurrentSameOffset(t *testing.T) {
	svc, mock := newUploadSvc(t)
	e := newUploadRouter(NewHandler(svc))

	expectKBPresent(mock)
	w := doJSON(t, e, http.MethodPost, "/ragdocs/upload-init",
		`{"kbId":"1","title":"t","filename":"a.bin","size":64}`)
	if w.Code != http.StatusOK {
		t.Fatalf("upload-init = %d (%s)", w.Code, w.Body.String())
	}
	var initRes struct {
		UploadID string `json:"uploadId"`
	}
	decodeData(t, w, &initRes)
	up := initRes.UploadID

	const n = 8
	chunk := bytes.Repeat([]byte("z"), 16) // 16 < 64，首片写不满，不会触发 done

	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := make([]int, 0, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			rw := doPatch(t, e, "/ragdocs/upload/"+up, chunk, "0", nil)
			mu.Lock()
			codes = append(codes, rw.Code)
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()

	okN, conflictN := 0, 0
	for _, code := range codes {
		switch code {
		case http.StatusOK:
			okN++
		case http.StatusConflict:
			conflictN++
		default:
			t.Errorf("意外状态码 %d", code)
		}
	}
	if okN != 1 || conflictN != n-1 {
		t.Fatalf("200=%d 409=%d, want 200=1 409=%d", okN, conflictN, n-1)
	}

	sz, err := svc.uploads.partSize(up)
	if err != nil {
		t.Fatal(err)
	}
	if sz != int64(len(chunk)) {
		t.Fatalf(".part 长度 = %d, want %d（不变量：文件长度==已确认 offset）", sz, len(chunk))
	}

	// 锁对象应在临界区结束后回收（无内存泄漏）。
	svc.uploads.mu.Lock()
	leaked := len(svc.uploads.locks)
	svc.uploads.mu.Unlock()
	if leaked != 0 {
		t.Errorf("uploadId 锁未回收，残留 %d 个", leaked)
	}
}
