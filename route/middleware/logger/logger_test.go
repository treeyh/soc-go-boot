package logger

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/treeyh/soc-go-boot/boot_config"
	"github.com/treeyh/soc-go-boot/common/boot_consts"
	"github.com/treeyh/soc-go-boot/model"
	"github.com/treeyh/soc-go-common/core/config"
	commonlogger "github.com/treeyh/soc-go-common/core/logger"
)

func TestLang(t *testing.T) {
	lang := "en;q=0.9,;zh-CN,q=0.8"

	// 未初始化 SocConfig / I18n 时不应触发空指针 panic，应返回空串
	assert.NotPanics(t, func() {
		assert.Equal(t, "", formatRequestLang(context.Background(), lang))
	})

	// 开启 i18n 后应正确处理带空格权重（q=0.9）与小写语言码（zh-cn）
	cfgDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "application.yml"), []byte("SocBoot:\n  I18n:\n    Enable: true\n    DefaultLang: en\n"), 0644))
	boot_config.LoadEnvConfig(cfgDir, "application", "")
	t.Cleanup(func() {
		offDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(offDir, "application.yml"), []byte("SocBoot:\n  I18n:\n    Enable: false\n"), 0644)
		boot_config.LoadEnvConfig(offDir, "application", "")
	})
	assert.Equal(t, boot_consts.LangZhCn, formatRequestLang(context.Background(), "en-US; q=0.5, zh-cn; q=0.9"))
}

func TestLoggerMiddlewareP1BodyCapTokenRedactUTF8HealthAndClientIP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	logPath := filepath.Join(t.TempDir(), "rr.log")
	l := commonlogger.InitLogger("default", &config.LogConfig{
		LogPath:          logPath,
		Level:            "debug",
		IsSyncConsoleOut: false,
	}, true)
	t.Cleanup(func() {
		_ = l.Close()
		commonlogger.InitLogger("default", &config.LogConfig{
			Level:            "info",
			IsSyncConsoleOut: true,
		}, true)
	})

	// 1. 两个独立引擎并发注册不同 ignoreLogUrls（含空串），不应存在数据竞争或跨实例污染
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = StartTrace("/tmp-skip", "")
		}()
	}
	wg.Wait()

	engineA := gin.New()
	require.NoError(t, engineA.SetTrustedProxies(nil))
	engineA.Use(StartTrace("/skip-a", ""))

	engineB := gin.New()
	require.NoError(t, engineB.SetTrustedProxies(nil))
	engineB.Use(StartTrace("/skip-b"))

	var receivedReqBodyLen int
	var capturedIP string
	engineA.POST("/large", func(c *gin.Context) {
		raw, _ := io.ReadAll(c.Request.Body)
		receivedReqBodyLen = len(raw)
		capturedIP = model.GetHttpContext(c.Request.Context()).Ip
		c.Data(http.StatusOK, "text/plain", bytes.Repeat([]byte("R"), 100*1024))
	})
	engineA.GET("/中文路径/health", func(c *gin.Context) {
		c.String(http.StatusOK, "healthy-utf8")
	})
	engineB.GET("/skip-a", func(c *gin.Context) {
		c.String(http.StatusOK, "engineB-logged-skip-a")
	})

	// 2. 100KB 请求体与 100KB 响应体：下游必须收到完整 100KB 请求体，日志体应截断，authToken 严禁明文落盘，伪造代理头不得生效
	largePayload := strings.Repeat("A", 100*1024)
	req := httptest.NewRequest(http.MethodPost, "/large", strings.NewReader(largePayload))
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(boot_consts.HeaderAuthTokenKey, "SECRET_AUTH_TOKEN_XYZ")
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	req.Header.Set("HTTP_CLIENT_IP", "5.6.7.8")
	w := httptest.NewRecorder()
	engineA.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 100*1024, receivedReqBodyLen, "downstream must receive complete request body even when log is truncated")
	assert.Equal(t, 100*1024, w.Body.Len(), "client must receive complete response body")
	assert.Equal(t, "127.0.0.1", capturedIP, "spoofed X-Forwarded-For must not be trusted when TrustedProxies is nil")

	// 3. UTF-8 路径以 health 结尾不应切片破坏 UTF-8 且跳过日志
	wHealth := httptest.NewRecorder()
	engineA.ServeHTTP(wHealth, httptest.NewRequest(http.MethodGet, "/中文路径/health", nil))
	assert.Equal(t, "healthy-utf8", wHealth.Body.String())

	// 4. engineB 未忽略 /skip-a，应正常记录（验证未受 engineA 的 StartTrace 污染）
	wB := httptest.NewRecorder()
	engineB.ServeHTTP(wB, httptest.NewRequest(http.MethodGet, "/skip-a", nil))
	assert.Equal(t, "engineB-logged-skip-a", wB.Body.String())

	_ = l.Sync()
	logData, err := os.ReadFile(logPath)
	require.NoError(t, err)
	logStr := string(logData)
	assert.NotContains(t, logStr, "SECRET_AUTH_TOKEN_XYZ", "authToken must not be logged in plaintext")
	assert.NotContains(t, logStr, "healthy-utf8", "UTF-8 health endpoint should not be logged")
	assert.Contains(t, logStr, "engineB-logged-skip-a", "engineB must not inherit engineA ignoreLogUrls")
	assert.Less(t, len(logData), 150*1024, "large request/response bodies must be capped in logs to prevent OOM")
}
