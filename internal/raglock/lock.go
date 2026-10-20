// Package raglock 用缓存做跨实例的短期互斥 / 幂等：获取成功才执行，避免定时触发器、摄取去重被重复执行。
package raglock

import (
	"context"
	"time"

	"nextrag--git/core/cache"
)

// Acquire 尝试获取名为 key 的短期锁。成功返回 (release, true, nil)；已被占用返回 (noop, false, nil)。
// 缓存未实现计数器能力时降级为“永远获取成功”（单实例场景等价）。
func Acquire(ctx context.Context, c cache.Cache, key string, ttl time.Duration) (release func(), ok bool, err error) {
	noop := func() {}
	if c == nil {
		return noop, true, nil
	}
	counter, okc := c.(cache.Counter)
	if !okc {
		return noop, true, nil
	}
	n, _, err := counter.Incr(ctx, key, ttl)
	if err != nil {
		return noop, false, err
	}
	if n != 1 {
		return noop, false, nil
	}
	return func() { _ = c.Del(context.Background(), key) }, true, nil
}
