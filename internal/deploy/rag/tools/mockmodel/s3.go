package main

// s3.go —— mockmodel 的「S3 兼容对象存储」端点（path-style，仅用于本机端到端联调）。
// 与 OpenAI 兼容路由共用同一进程/端口：由 main.go 里的 s3State.handle 前置分发——
//   - /__s3/* 是测试探针（对象列表 / 请求记录 / 重置）
//   - 其余「非保留首段」路径按 S3 path-style 处理：/{bucket} 与 /{bucket}/{key...}
// ragstore 以 endpoint/bucket/key 直连，key 内含 '/' 必须原样保留。
// mock 不解签（只查存在性），但对 PUT 要求带 SigV4 头、对 GET 允许签名头或 query 签名，
// 以证明控制面确实在签名 / 预签名。

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type s3Object struct {
	data []byte
	etag string
}

type s3ReqRec struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	HasAuth     bool   `json:"hasAuth"`
	HasQuerySig bool   `json:"hasQuerySig"`
	At          string `json:"at"`
}

type s3State struct {
	mu      sync.Mutex
	buckets map[string]bool
	objects map[string]*s3Object // key = bucket + "/" + objectKey
	reqs    []s3ReqRec
}

func newS3State() *s3State {
	return &s3State{buckets: map[string]bool{}, objects: map[string]*s3Object{}}
}

// reservedFirstSeg 判断首段是否属于既有非 S3 路由，需交回 mux。
func reservedFirstSeg(seg string) bool {
	switch seg {
	case "", "v1", "mock", "health", "__s3", "favicon.ico", "robots.txt":
		return true
	}
	return false
}

func (s *s3State) record(r *http.Request, hasAuth, hasQSig bool) {
	s.mu.Lock()
	s.reqs = append(s.reqs, s3ReqRec{
		Method: r.Method, Path: r.URL.Path, HasAuth: hasAuth, HasQuerySig: hasQSig,
		At: time.Now().UTC().Format(time.RFC3339),
	})
	if len(s.reqs) > 200 {
		s.reqs = s.reqs[len(s.reqs)-200:]
	}
	s.mu.Unlock()
}

// handle 尝试按 S3 语义处理；命中返回 true（已写响应），否则 false（交回既有 mux）。
func (s *s3State) handle(w http.ResponseWriter, r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/__s3/") {
		s.handleProbe(w, r)
		return true
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	bucket := trimmed
	key := ""
	if i := strings.IndexByte(trimmed, '/'); i >= 0 {
		bucket = trimmed[:i]
		key = trimmed[i+1:]
	}
	if reservedFirstSeg(bucket) {
		return false
	}
	hasAuth := strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256")
	hasQSig := r.URL.Query().Get("X-Amz-Signature") != ""
	s.record(r, hasAuth, hasQSig)
	fullKey := bucket + "/" + key
	isBucketOp := key == ""

	switch r.Method {
	case http.MethodPut:
		if isBucketOp {
			s.mu.Lock()
			s.buckets[bucket] = true
			s.mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return true
		}
		if !hasAuth {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "unsigned")
			return true
		}
		body, _ := io.ReadAll(r.Body)
		sum := md5.Sum(body)
		etag := hex.EncodeToString(sum[:])
		s.mu.Lock()
		s.objects[fullKey] = &s3Object{data: body, etag: etag}
		s.mu.Unlock()
		w.Header().Set("ETag", "\""+etag+"\"")
		w.WriteHeader(http.StatusOK)
		return true
	case http.MethodDelete:
		s.mu.Lock()
		if isBucketOp {
			delete(s.buckets, bucket)
		} else {
			delete(s.objects, fullKey)
		}
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return true
	case http.MethodHead, http.MethodGet:
		if isBucketOp {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, "<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>")
			return true
		}
		s.mu.Lock()
		obj, ok := s.objects[fullKey]
		s.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, "no such key")
			}
			return true
		}
		w.Header().Set("ETag", "\""+obj.etag+"\"")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(obj.data)))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return true
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(obj.data)
		return true
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
	return true
}

func (s *s3State) handleProbe(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/__s3/objects" && r.Method == http.MethodGet:
		type objBrief struct {
			Bucket string `json:"bucket"`
			Key    string `json:"key"`
			Size   int    `json:"size"`
		}
		s.mu.Lock()
		objs := make([]objBrief, 0, len(s.objects))
		for k, v := range s.objects {
			b, key := splitBucketKey(k)
			objs = append(objs, objBrief{Bucket: b, Key: key, Size: len(v.data)})
		}
		s.mu.Unlock()
		sort.Slice(objs, func(i, j int) bool {
			if objs[i].Bucket != objs[j].Bucket {
				return objs[i].Bucket < objs[j].Bucket
			}
			return objs[i].Key < objs[j].Key
		})
		writeJSON(w, http.StatusOK, map[string]any{"objects": objs, "count": len(objs)})
	case r.URL.Path == "/__s3/requests" && r.Method == http.MethodGet:
		method := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("method")))
		s.mu.Lock()
		out := make([]s3ReqRec, 0, len(s.reqs))
		for _, rec := range s.reqs {
			if method == "" || rec.Method == method {
				out = append(out, rec)
			}
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"requests": out, "count": len(out)})
	case r.URL.Path == "/__s3/reset" && r.Method == http.MethodPost:
		s.mu.Lock()
		s.objects = map[string]*s3Object{}
		s.buckets = map[string]bool{}
		s.reqs = nil
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "objects": 0})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown probe: " + r.Method + " " + r.URL.Path})
	}
}

func splitBucketKey(k string) (string, string) {
	if i := strings.IndexByte(k, '/'); i >= 0 {
		return k[:i], k[i+1:]
	}
	return k, ""
}
