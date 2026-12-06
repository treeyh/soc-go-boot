package model

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/treeyh/soc-go-boot/common/boot_consts"
)

func TestGetHttpContextNilIsolatedAndConcurrentSafe(t *testing.T) {
	// 1. nil ctx 不应 panic
	assert.NotPanics(t, func() {
		hc := GetHttpContext(nil)
		assert.NotNil(t, hc)
	})

	// 2. 错误类型 value 不应触发类型断言 panic
	badCtx := context.WithValue(context.Background(), boot_consts.ContextHttpContextKey, "not-a-http-context")
	assert.NotPanics(t, func() {
		hc := GetHttpContext(badCtx)
		assert.NotNil(t, hc)
	})

	// 3. 缺失 key 时每次返回独立实例而非共享全局变量，并发写入无数据竞争且不跨请求污染
	hc1 := GetHttpContext(context.Background())
	hc2 := GetHttpContext(context.Background())
	assert.NotSame(t, hc1, hc2, "GetHttpContext must not return a shared global pointer")
	hc1.Lang = "zh-CN"
	assert.Equal(t, "", hc2.Lang)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				hc := GetHttpContext(context.Background())
				hc.Status = 200
				hc.Lang = "en"
			}
		}()
	}
	wg.Wait()
}
