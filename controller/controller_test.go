package controller

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/treeyh/soc-go-boot/boot_config"
	"github.com/treeyh/soc-go-boot/common/boot_consts"
	"github.com/treeyh/soc-go-boot/model"
	socconfig "github.com/treeyh/soc-go-common/core/config"
	"github.com/treeyh/soc-go-common/core/errors"
	"github.com/treeyh/soc-go-common/library/i18n"
)

func TestControllerJsonNilConfigAndNilI18nNoPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. 未初始化 SocConfig（GetSocConfig() == nil）时，OkJson/FailJson/FailStatusJson 不应 panic
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodGet, "/ok", nil)
	assert.NotPanics(t, func() {
		OkJson(c1, map[string]string{"k": "v"})
	})
	assert.Equal(t, http.StatusOK, w1.Code)
	assert.Contains(t, w1.Body.String(), `"code":0`)

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/fail", nil)
	assert.NotPanics(t, func() {
		FailJson(c2, errors.NewAppError(errors.ParamError, "userId"))
	})
	assert.Equal(t, http.StatusOK, w2.Code)
	assert.Contains(t, w2.Body.String(), `"code":600`)
	assert.Contains(t, w2.Body.String(), "userId")

	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodGet, "/fail-status", nil)
	assert.NotPanics(t, func() {
		FailStatusJson(c3, http.StatusBadRequest, errors.NewAppError(errors.RequestError))
	})
	assert.Equal(t, http.StatusBadRequest, w3.Code)
	assert.Contains(t, w3.Body.String(), `"code":400`)

	// 2. getCodeLangMessage 传入 nil AppError 不应 panic
	assert.NotPanics(t, func() {
		assert.Equal(t, "", getCodeLangMessage(c1.Request.Context(), nil))
	})
}

func TestControllerI18nParameterizedErrorMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	i18nDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(i18nDir, "en.yaml"), []byte("ErrorMsg:\n  600: \"invalid param: %s\"\n"), 0644))
	i18n.InitI18n(&socconfig.I18nConfig{
		Enable:      true,
		Path:        i18nDir,
		DefaultLang: "en",
	})

	cfgDir := t.TempDir()
	cfgYAML := "SocBoot:\n  I18n:\n    Enable: true\n    Path: " + i18nDir + "\n    DefaultLang: en\n"
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "application.yml"), []byte(cfgYAML), 0644))
	boot_config.LoadEnvConfig(cfgDir, "application", "")
	t.Cleanup(func() {
		// 恢复关闭 i18n 避免污染同包其他测试
		offDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(offDir, "application.yml"), []byte("SocBoot:\n  I18n:\n    Enable: false\n"), 0644)
		boot_config.LoadEnvConfig(offDir, "application", "")
	})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodGet, "/param", nil)
	ctx := context.WithValue(req.Context(), boot_consts.ContextHttpContextKey, &model.HttpContext{Lang: "en"})
	c.Request = req.WithContext(ctx)

	FailJson(c, errors.NewAppError(errors.ParamError, "email"))
	assert.Contains(t, w.Body.String(), `"message":"invalid param: email"`)

	// NewAppErrorByExistError 带参数同样应命中 i18n 模板并正确格式化 args
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = req.WithContext(ctx)
	FailJson(c2, errors.NewAppErrorByExistError(errors.ParamError, stderrors.New("bad format"), "phone"))
	assert.Contains(t, w2.Body.String(), `"message":"invalid param: phone"`)
}
