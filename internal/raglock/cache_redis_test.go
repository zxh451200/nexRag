package raglock

import (
	"strings"
	"testing"
	"time"

	"nextrag--git/core/cache"
	"nextrag--git/core/config"
)

// TestCacheRedisUnavailableFailsFast 断言 cache.driver=redis 但地址不可达时，框架缓存构造立即返回
// “指名原因”的错误（不静默降级成 memory）——也就是服务会拒绝以该配置启动。
// 这是 contract-redis.ps1 里“反例”的确定性替代：进程级观测（Start-Process 重定向 + 退出码）
// 在 Windows 上并发跑套件时会给假阴性，直接调框架 cache.New 更可靠、也更快。
func TestCacheRedisUnavailableFailsFast(t *testing.T) {
	// 127.0.0.1:1 必然拒绝连接（特权端口且本机无服务）。
	ch, err := cache.New(config.Cache{Driver: "redis", Addr: "127.0.0.1:1"})
	if err == nil {
		_ = ch.Close()
		t.Fatal("不可达的 redis 不应构造成功（否则会静默降级）")
	}
	if !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("错误信息应指名 redis 不可达，实际: %v", err)
	}
}

// TestCacheMemoryDriverSanity 保证本文件在无 redis 的环境下也能跑（memory 驱动可用，
// 且其计数器语义与 raglock.Acquire 依赖的一致：第一次自增返回 1）。
func TestCacheMemoryDriverSanity(t *testing.T) {
	ch, err := cache.New(config.Cache{Driver: "memory"})
	if err != nil {
		t.Fatalf("memory 驱动应可用: %v", err)
	}
	defer func() { _ = ch.Close() }()
	release, ok, err := Acquire(t.Context(), ch, "sanity", time.Minute)
	if err != nil || !ok {
		t.Fatalf("首次获取锁应成功: ok=%v err=%v", ok, err)
	}
	_, ok2, _ := Acquire(t.Context(), ch, "sanity", time.Minute)
	if ok2 {
		t.Fatal("同一 key 第二次获取不应成功")
	}
	release()
	_, ok3, _ := Acquire(t.Context(), ch, "sanity", time.Minute)
	if !ok3 {
		t.Fatal("释放后应能再次获取")
	}
}
