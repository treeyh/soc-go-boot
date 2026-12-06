package verify_signature

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/treeyh/soc-go-boot/boot_config"
	"github.com/treeyh/soc-go-boot/common/boot_consts"
	"github.com/treeyh/soc-go-common/core/config"
	"github.com/treeyh/soc-go-common/core/consts"
	"github.com/treeyh/soc-go-common/core/logger"
	"github.com/treeyh/soc-go-common/core/utils/encrypt"
)

func setupTestSignatureConfig(t *testing.T) {
	t.Helper()
	tmpDir := t.TempDir()
	yamlCfg := `SocBoot:
  Signature:
    Enable: true
    Headers:
      - soc-app
    IgnoreUrls:
      - /health
    TimeRange: 300
`
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "application.yml"), []byte(yamlCfg), 0644))
	boot_config.LoadEnvConfig(tmpDir, "application", "")
}

func TestVerifySignatureP0SecurityFixes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupTestSignatureConfig(t)

	const secretKey = "TOP_SECRET_SIGN_KEY_999"
	verifyCfg := &boot_config.VerifyConfig{
		PartnerCode: "p1",
		AppCode:     "a1",
		SecretKeys:  []string{secretKey},
	}

	// 捕获默认 logger 输出以验证失败日志不泄露 SecretKey
	logPath := filepath.Join(t.TempDir(), "sig.log")
	l := logger.InitLogger("default", &config.LogConfig{
		LogPath:          logPath,
		Level:            "debug",
		IsSyncConsoleOut: false,
	}, true)
	t.Cleanup(func() {
		_ = l.Close()
		logger.InitLogger("default", &config.LogConfig{
			Level:            "info",
			IsSyncConsoleOut: true,
		}, true)
	})

	router := gin.New()
	router.Use(StartVerifySignature(func(c *gin.Context) *boot_config.VerifyConfig {
		return verifyCfg
	}))
	var receivedXML string
	router.Any("/*path", func(c *gin.Context) {
		raw, _ := io.ReadAll(c.Request.Body)
		receivedXML = string(raw)
		c.String(http.StatusOK, "passed")
	})

	nowTS := time.Now().UTC().Format(consts.AppSystemTimeFormat8)

	// 1. IgnoreUrls 必须精确匹配：/health 放行，但 /api/users/health 不得绕过验签
	wHealth := httptest.NewRecorder()
	router.ServeHTTP(wHealth, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, "passed", wHealth.Body.String())

	wBypass := httptest.NewRecorder()
	router.ServeHTTP(wBypass, httptest.NewRequest(http.MethodGet, "/api/users/health", nil))
	assert.NotEqual(t, "passed", wBypass.Body.String(), "substring /health must not bypass signature check")

	// 2. 验签失败日志严禁泄露明文 SecretKey 或正确签名
	reqFail := httptest.NewRequest(http.MethodGet, "/api/orders?id=1", nil)
	reqFail.Header.Set(boot_consts.HeaderTimestampKey, nowTS)
	reqFail.Header.Set(boot_consts.HeaderSignKey, "wrong-sign")
	wFail := httptest.NewRecorder()
	router.ServeHTTP(wFail, reqFail)
	assert.NotEqual(t, "passed", wFail.Body.String())
	_ = l.Sync()
	logBytes, readErr := os.ReadFile(logPath)
	require.NoError(t, readErr)
	assert.NotContains(t, string(logBytes), secretKey, "failure log must never leak SecretKey")

	// 3. 构造 GET /api/a?amount=1 的合法签名，校验正常通过
	makeSignedReq := func(method, target, body string) *http.Request {
		r := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		r.Header.Set(boot_consts.HeaderTimestampKey, nowTS)
		r.Header.Set(boot_consts.HeaderAppCodeKey, "app1")
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = r
		src := buildSignSourceStr(c)
		// 恢复 body 供真实请求使用
		r.Body = io.NopCloser(bytes.NewBufferString(body))
		r.Header.Set(boot_consts.HeaderSignKey, encrypt.SHA256String(src+"&"+secretKey))
		return r
	}

	reqValid := makeSignedReq(http.MethodGet, "/api/a?amount=1", "")
	validSign := reqValid.Header.Get(boot_consts.HeaderSignKey)
	wValid := httptest.NewRecorder()
	router.ServeHTTP(wValid, reqValid)
	assert.Equal(t, "passed", wValid.Body.String())

	// 4. 跨接口重放：复用 GET /api/a?amount=1 的签名访问 DELETE /api/b?amount=1 必须拒绝
	reqReplay := httptest.NewRequest(http.MethodDelete, "/api/b?amount=1", nil)
	reqReplay.Header.Set(boot_consts.HeaderTimestampKey, nowTS)
	reqReplay.Header.Set(boot_consts.HeaderAppCodeKey, "app1")
	reqReplay.Header.Set(boot_consts.HeaderSignKey, validSign)
	wReplay := httptest.NewRecorder()
	router.ServeHTTP(wReplay, reqReplay)
	assert.NotEqual(t, "passed", wReplay.Body.String(), "signature from GET /api/a must not replay on DELETE /api/b")

	// 5. 多值 Query 篡改：追加第二个 amount=999999 必须拒绝
	reqPollute := httptest.NewRequest(http.MethodGet, "/api/a?amount=1&amount=999999", nil)
	reqPollute.Header.Set(boot_consts.HeaderTimestampKey, nowTS)
	reqPollute.Header.Set(boot_consts.HeaderAppCodeKey, "app1")
	reqPollute.Header.Set(boot_consts.HeaderSignKey, validSign)
	wPollute := httptest.NewRecorder()
	router.ServeHTTP(wPollute, reqPollute)
	assert.NotEqual(t, "passed", wPollute.Body.String(), "multi-value query tampering must be rejected")

	// 6. XML 请求体独立参与签名且不影响下游读取 Body；篡改 XML Body 必须拒绝
	xmlBody := `<req><amount>10</amount></req>`
	reqXML := makeSignedReq(http.MethodPost, "/api/pay", xmlBody)
	reqXML.Header.Set("Content-Type", "application/xml")
	xmlSign := reqXML.Header.Get(boot_consts.HeaderSignKey)
	wXML := httptest.NewRecorder()
	router.ServeHTTP(wXML, reqXML)
	assert.Equal(t, "passed", wXML.Body.String())
	assert.Equal(t, xmlBody, receivedXML, "downstream handler must still read intact XML body")

	reqXMLTampered := httptest.NewRequest(http.MethodPost, "/api/pay", bytes.NewBufferString(`<req><amount>9999</amount></req>`))
	reqXMLTampered.Header.Set("Content-Type", "application/xml")
	reqXMLTampered.Header.Set(boot_consts.HeaderTimestampKey, nowTS)
	reqXMLTampered.Header.Set(boot_consts.HeaderAppCodeKey, "app1")
	reqXMLTampered.Header.Set(boot_consts.HeaderSignKey, xmlSign)
	wXMLTampered := httptest.NewRecorder()
	router.ServeHTTP(wXMLTampered, reqXMLTampered)
	assert.NotEqual(t, "passed", wXMLTampered.Body.String(), "tampered XML body must be rejected")

	// 7. 客户端通过 soc-sign-policy: md5 降级到 MD5 必须被拒绝（强制使用 SHA-256）
	reqMD5 := httptest.NewRequest(http.MethodGet, "/api/a?amount=1", nil)
	reqMD5.Header.Set(boot_consts.HeaderTimestampKey, nowTS)
	reqMD5.Header.Set(boot_consts.HeaderAppCodeKey, "app1")
	reqMD5.Header.Set(boot_consts.HeaderSignPolicyKey, boot_consts.SignPolicyMd5)
	cMD5, _ := gin.CreateTestContext(httptest.NewRecorder())
	cMD5.Request = reqMD5
	md5Sign := encrypt.Md5V(buildSignSourceStr(cMD5) + "&" + secretKey)
	reqMD5.Header.Set(boot_consts.HeaderSignKey, md5Sign)
	wMD5 := httptest.NewRecorder()
	router.ServeHTTP(wMD5, reqMD5)
	assert.NotEqual(t, "passed", wMD5.Body.String(), "client must not downgrade signature algorithm to MD5")
}
