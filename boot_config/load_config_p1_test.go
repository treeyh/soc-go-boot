package boot_config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	socconfig "github.com/treeyh/soc-go-common/core/config"
	"github.com/treeyh/soc-go-common/core/logger"
	"github.com/treeyh/soc-go-common/library/tracing"
)

func TestBootConfigP1EffectConfigNilGuardsNoSecretLogAndLoadConfigIdempotent(t *testing.T) {
	origConf := conf
	origEnv := env
	t.Cleanup(func() {
		Dispose()
		conf = origConf
		env = origEnv
		logger.InitLogger("default", &socconfig.LogConfig{
			Level:            "info",
			IsSyncConsoleOut: true,
		}, true)
	})

	// 1. GetSocConfig() == nil 或 App == nil 时 effectConfig 不得 panic
	conf.SocBoot = nil
	assert.NotPanics(t, func() {
		effectConfig()
	})

	conf.SocBoot = &SocConfig{
		Trace: &socconfig.TraceConfig{
			Enable: true,
			Type:   "skywalking",
		},
	}
	assert.NotPanics(t, func() {
		effectConfig()
	})
	assert.NotNil(t, tracing.GetTracer())
	Dispose()
	assert.Nil(t, tracing.GetTracer())

	// 2. loadConfigInfo 不得将敏感凭据（WeChat AppSecret / ALiYun AccessKeySecret）明文打印到日志
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "boot.log")
	yamlCfg := `SocBoot:
  App:
    Name: test-boot-app
    AppKey: SUPER_SECRET_APP_KEY_123
  Logger:
    default:
      LogPath: ` + logPath + `
      Level: info
      IsSyncConsoleOut: false
  WeChat:
    default:
      Type: weapp
      AppId: wx_test_1
      AppSecret: SUPER_SECRET_WECHAT_KEY_456
  ALiYun:
    default:
      AccessKey: ak_test
      AccessKeySecret: SUPER_SECRET_ALIYUN_KEY_789
      RegionId: cn-hangzhou
`
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "application.yml"), []byte(yamlCfg), 0644))
	LoadConfigForceEnv(tmpDir, "")
	_ = logger.Logger().Sync()

	logBytes, err := os.ReadFile(logPath)
	require.NoError(t, err)
	logContent := string(logBytes)
	assert.Contains(t, logContent, "test-boot-app")
	assert.NotContains(t, logContent, "SUPER_SECRET_APP_KEY_123")
	assert.NotContains(t, logContent, "SUPER_SECRET_WECHAT_KEY_456")
	assert.NotContains(t, logContent, "SUPER_SECRET_ALIYUN_KEY_789")

	// 3. LoadConfig 重复调用不应因重复注册 -env flag 而 panic
	assert.NotPanics(t, func() {
		// 使用空 application.local.yml 避免 env=local 找不到文件
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "application.local.yml"), []byte("SocBoot:\n  App:\n    Name: test-boot-app\n"), 0644))
		LoadConfig(tmpDir)
		LoadConfig(tmpDir)
	})
}

func TestBootConfigLoadEnvIsolationAndConcurrentRead(t *testing.T) {
	dirA := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dirA, "application.yml"), []byte("SocBoot:\n  App:\n    Name: app-a\n  Params:\n    onlya: val-a\n"), 0644))

	dirB := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dirB, "application.yml"), []byte("SocBoot:\n  App:\n    Name: app-b\n"), 0644))

	LoadEnvConfig(dirA, "application", "")
	require.Equal(t, "app-a", GetSocConfig().App.Name)
	require.Equal(t, "val-a", GetSocConfig().Params["onlya"])

	// 切换配置目录重新加载后，旧环境的 Params 不应残留
	LoadEnvConfig(dirB, "application", "")
	assert.Equal(t, "app-b", GetSocConfig().App.Name)
	assert.Empty(t, GetSocConfig().Params["onlya"], "stale config from previous LoadEnvConfig must not bleed into new config")

	// LoadAppConfig 异常入参不应 panic
	assert.NotPanics(t, func() {
		LoadAppConfig(nil)
		LoadAppConfig("not-a-pointer")
	})

	// 并发读写配置与 env 不应触发 data race
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = GetSocConfig()
				_ = GetEnv()
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				LoadEnvConfig(dirB, "application", "")
			}
		}()
	}
	wg.Wait()
}
