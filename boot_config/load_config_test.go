package boot_config

import (
	"os"
	"testing"

	"github.com/magiconair/properties/assert"
	"github.com/treeyh/soc-go-boot/tests"
	socconfig "github.com/treeyh/soc-go-common/core/config"
	socconsts "github.com/treeyh/soc-go-common/core/consts"
)

type SocTestConfig struct {
	AppParams *AppParamsConfig
}

type AppParamsConfig struct {
	Test   string
	Email  string
	WeChat *socconfig.WeChatConfig
}

func TestLoadConfigForceEnv(t *testing.T) {
	if os.Getenv("SOC_RUN_INTEGRATION_TESTS") != "1" {
		t.Skip("skip boot_config integration test (requires local DB/Redis); set SOC_RUN_INTEGRATION_TESTS=1 to enable")
	}
	t.Cleanup(Dispose)

	LoadConfigForceEnv(tests.ConfigPath, socconsts.EnvUnitTest)
	assert.Equal(t, GetEnv(), socconsts.EnvUnitTest)

	socTestConfig := &SocTestConfig{}
	LoadAppConfig(socTestConfig)

	assert.Equal(t, socTestConfig.AppParams.WeChat.Host, "https://api.weixin.qq.com")
}
