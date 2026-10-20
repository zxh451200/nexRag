package raglock

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"nextrag--git/core/cache"
)

// fakeCache 是实现了 cache.Cache + cache.Counter 的内存假实现，用于验证互斥语义。
type fakeCache struct {
	mu   sync.Mutex
	data map[string]string
}

func newFakeCache() *fakeCache { return &fakeCache{data: map[string]string{}} }

func (f *fakeCache) Get(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.data[key]
	if !ok {
		return "", cache.ErrNotFound
	}
	return v, nil
}

func (f *fakeCache) Set(_ context.Context, key, value string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[key] = value
	return nil
}

func (f *fakeCache) Del(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.data, k)
	}
	return nil
}

func (f *fakeCache) Exists(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.data[key]
	return ok, nil
}

func (f *fakeCache) Close() error { return nil }

func (f *fakeCache) Incr(_ context.Context, key string, _ time.Duration) (int64, time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	if v, ok := f.data[key]; ok {
		if parsed, err := strconv.ParseInt(v, 10, 64); err == nil {
			n = parsed
		}
	}
	n++
	f.data[key] = strconv.FormatInt(n, 10)
	return n, time.Minute, nil
}

func TestAcquireNilCacheAlwaysSucceeds(t *testing.T) {
	release, ok, err := Acquire(context.Background(), nil, "k", time.Minute)
	if err != nil || !ok {
		t.Fatalf("nil cache 应降级为获取成功: ok=%v err=%v", ok, err)
	}
	release()
}

func TestAcquireMutualExclusion(t *testing.T) {
	c := newFakeCache()
	ctx := context.Background()

	release1, ok1, err := Acquire(ctx, c, "trigger:timer", time.Minute)
	if err != nil || !ok1 {
		t.Fatalf("首次获取应当成功: ok=%v err=%v", ok1, err)
	}
	_, ok2, err := Acquire(ctx, c, "trigger:timer", time.Minute)
	if err != nil {
		t.Fatalf("第二次获取不应报错: %v", err)
	}
	if ok2 {
		t.Fatalf("同 key 第二次获取应当失败（跨实例只触发一次）")
	}
	if _, ok3, _ := Acquire(ctx, c, "trigger:other", time.Minute); !ok3 {
		t.Fatalf("不同 key 应当可获取")
	}
	release1()
	if _, ok4, _ := Acquire(ctx, c, "trigger:timer", time.Minute); !ok4 {
		t.Fatalf("释放后应当可再次获取")
	}
}

func TestAcquireWithoutCounterDegrades(t *testing.T) {
	release, ok, err := Acquire(context.Background(), plainCache{}, "k", time.Minute)
	if err != nil || !ok {
		t.Fatalf("无 Counter 能力应降级为获取成功: ok=%v err=%v", ok, err)
	}
	release()
}

// plainCache 只实现 cache.Cache，不实现 cache.Counter。
type plainCache struct{}

func (plainCache) Get(context.Context, string) (string, error) { return "", cache.ErrNotFound }
func (plainCache) Set(context.Context, string, string, time.Duration) error {
	return nil
}
func (plainCache) Del(context.Context, ...string) error         { return nil }
func (plainCache) Exists(context.Context, string) (bool, error) { return false, nil }
func (plainCache) Close() error                                 { return nil }
