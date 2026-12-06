package limiter

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestLimiterSetUpRateScalesWithParam(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// SetUp(20) 应允许 20 QPS（而非硬编码 1 QPS）：耗尽 20 次突发后等待 150ms 应补充至少 2 个令牌
	r := gin.New()
	r.Use(SetUp(20))
	r.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	for i := 0; i < 20; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
		assert.Equal(t, "ok", w.Body.String())
	}

	time.Sleep(150 * time.Millisecond)

	allowed := 0
	for i := 0; i < 5; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
		if w.Body.String() == "ok" {
			allowed++
		}
	}
	assert.GreaterOrEqual(t, allowed, 2, "limiter rate should scale with maxBurstSize (20 QPS), not fixed 1 QPS")

	// <= 0 参数应安全兜底为至少 1，不永久拒绝所有请求
	rZero := gin.New()
	rZero.Use(SetUp(0))
	rZero.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	wZero := httptest.NewRecorder()
	rZero.ServeHTTP(wZero, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Equal(t, "ok", wZero.Body.String())
}
