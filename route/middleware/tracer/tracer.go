package tracer

import (
	"sync"

	"github.com/SkyAPM/go2sky"
	v3 "github.com/SkyAPM/go2sky-plugins/gin/v3"
	"github.com/gin-gonic/gin"
	"github.com/treeyh/soc-go-common/library/tracing"
)

// SetUp 注册 SkyWalking Gin 中间件，动态感知 tracing.InitTracing / CloseReport 生命周期变化
func SetUp(engine *gin.Engine) gin.HandlerFunc {
	var (
		mu           sync.RWMutex
		cachedTracer *go2sky.Tracer
		cachedMW     gin.HandlerFunc
	)

	return func(c *gin.Context) {
		cur := tracing.GetTracer()
		if cur == nil {
			c.Next()
			return
		}

		mu.RLock()
		mw := cachedMW
		hit := cachedTracer == cur && mw != nil
		mu.RUnlock()

		if !hit {
			mu.Lock()
			if cachedTracer != cur || cachedMW == nil {
				cachedTracer = cur
				cachedMW = v3.Middleware(engine, cur)
			}
			mw = cachedMW
			mu.Unlock()
		}

		mw(c)
	}
}
