package exception

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestExceptionMiddlewareWrittenAndAbortHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(SetUp())
	r.GET("/boom", func(c *gin.Context) {
		panic("unexpected failure")
	})
	r.GET("/written-boom", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		panic("late failure")
	})
	r.GET("/abort", func(c *gin.Context) {
		panic(http.ErrAbortHandler)
	})

	// 1. 未写响应前 panic：返回 SystemErr (998) JSON
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/boom", nil))
	assert.Contains(t, w1.Body.String(), `"code":998`)

	// 2. 已写出响应后 panic：不得向已有响应追加拼接损坏的 JSON
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/written-boom", nil))
	assert.Equal(t, "partial", w2.Body.String())

	// 3. http.ErrAbortHandler 必须原样 re-panic 透传给 net/http
	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		w3 := httptest.NewRecorder()
		r.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/abort", nil))
	})
}
