package tracer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SkyAPM/go2sky"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/treeyh/soc-go-common/core/config"
	"github.com/treeyh/soc-go-common/library/tracing"
)

func TestTracerSetUpDynamicTracerLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tracing.CloseReport()
	t.Cleanup(tracing.CloseReport)

	// 在 InitTracing 之前注册中间件
	engine := gin.New()
	engine.Use(SetUp(engine))
	var gotTraceID string
	engine.GET("/ping", func(c *gin.Context) {
		gotTraceID = go2sky.TraceID(c.Request.Context())
		c.String(http.StatusOK, "ok")
	})

	// 1. 未初始化 tracing 时安全放行
	w1 := httptest.NewRecorder()
	engine.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Equal(t, "ok", w1.Body.String())

	// 2. 后置初始化 tracing 后，动态感知 tracer 并注入有效 traceID
	tracing.InitTracing(config.TraceConfig{Enable: true, Type: "skywalking"}, "boot-tracer-test")
	w2 := httptest.NewRecorder()
	engine.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Equal(t, "ok", w2.Body.String())
	assert.NotEmpty(t, gotTraceID)
	assert.NotEqual(t, go2sky.EmptyTraceID, gotTraceID, "tracer middleware registered before InitTracing must activate dynamically")

	// 3. CloseReport 后仍可安全处理请求不 panic
	tracing.CloseReport()
	w3 := httptest.NewRecorder()
	assert.NotPanics(t, func() {
		engine.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/ping", nil))
	})
	assert.Equal(t, "ok", w3.Body.String())
}
