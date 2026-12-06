package boot_config

import (
	"flag"
	"fmt"

	"github.com/treeyh/soc-go-common/core/consts"
	"github.com/treeyh/soc-go-common/core/logger"
	"github.com/treeyh/soc-go-common/library/aliyun"
	"github.com/treeyh/soc-go-common/library/database"
	"github.com/treeyh/soc-go-common/library/i18n"
	"github.com/treeyh/soc-go-common/library/redis"
	"github.com/treeyh/soc-go-common/library/tracing"
	"github.com/treeyh/soc-go-common/library/wechat"
)

var (
	env = ""
	log = logger.Logger()
)

// GetEnv 获取环境
func GetEnv() string {
	confMu.RLock()
	defer confMu.RUnlock()
	return env
}

// LoadConfig 加载配置文件， configRelativePath 配置文件路径
func LoadConfig(configRelativePath string) string {
	// 获取环境变量
	curEnv := consts.GetCurrentEnv()

	if flag.Lookup("env") == nil {
		flag.StringVar(&curEnv, "env", curEnv, "env")
	}
	if !flag.Parsed() {
		flag.Parse()
	}
	if f := flag.Lookup("env"); f != nil && f.Value.String() != "" {
		curEnv = f.Value.String()
	}

	confMu.Lock()
	env = curEnv
	confMu.Unlock()

	loadConfigInfo(configRelativePath)

	return curEnv
}

// LoadConfigForceEnv 加载配置文件， configRelativePath 配置文件路径， forceEnv 强制环境变量
func LoadConfigForceEnv(configRelativePath string, forceEnv string) string {
	// 获取环境变量
	confMu.Lock()
	env = forceEnv
	confMu.Unlock()

	loadConfigInfo(configRelativePath)

	return forceEnv
}

// LoadAppConfig 加载应用配置
func LoadAppConfig(customConfig interface{}) {
	if customConfig == nil {
		return
	}
	confMu.RLock()
	v := conf.Viper
	confMu.RUnlock()
	if v == nil {
		log.Error("LoadAppConfig fail: viper is not initialized")
		return
	}
	if err := v.Unmarshal(customConfig); err != nil {
		log.Error("LoadAppConfig unmarshal fail: " + err.Error())
	}
}

// loadConfigInfo 加载配置文件， configRelativePath 配置文件路径
func loadConfigInfo(configRelativePath string) string {
	curEnv := GetEnv()
	LoadEnvConfig(configRelativePath, "application", curEnv)
	effectConfig()

	log.Info("app env: " + curEnv)
	if cfg := GetSocConfig(); cfg != nil {
		appName := ""
		if cfg.App != nil {
			appName = cfg.App.Name
		}
		log.Info(fmt.Sprintf("app config loaded: app=%s dataSources=%d redis=%d loggers=%d wechat=%d aliyun=%d trace=%t i18n=%t signature=%t",
			appName, len(cfg.DataSource), len(cfg.Redis), len(cfg.Logger), len(cfg.WeChat), len(cfg.ALiYun),
			cfg.Trace != nil && cfg.Trace.Enable,
			cfg.I18n != nil && cfg.I18n.Enable,
			cfg.Signature != nil && cfg.Signature.Enable,
		))
	}

	return curEnv
}

// effectConfig 生效系统配置
func effectConfig() {
	cfg := GetSocConfig()
	if cfg == nil {
		return
	}

	// 重新初始化日志配置
	if len(cfg.Logger) > 0 {
		for k, v := range cfg.Logger {
			logger.InitLogger(k, &v, true)
		}
	}

	// 初始化sky walking配置,需要优先初始化
	if cfg.Trace != nil {
		appName := "soc-go-boot"
		if cfg.App != nil && cfg.App.Name != "" {
			appName = cfg.App.Name
		}
		tracing.InitTracing(*cfg.Trace, appName)
	}

	// 初始化缓存配置
	if len(cfg.Redis) > 0 {
		redis.InitRedisPool(cfg.Redis)
	}

	// 初始化数据库配置
	if len(cfg.DataSource) > 0 {
		database.InitDataSource(cfg.DataSource)
	}

	// 初始化微信配置
	if len(cfg.WeChat) > 0 {
		wechat.InitWeChatConfig(cfg.WeChat)
	}

	// 初始化阿里云配置
	if len(cfg.ALiYun) > 0 {
		aliyun.InitALiYunConfig(cfg.ALiYun)
	}

	if cfg.I18n != nil {
		i18n.InitI18n(cfg.I18n)
	}
}

// Dispose 服务停止时资源释放
func Dispose() {
	tracing.CloseReport()
	database.Close()
	redis.Close()
	if cfg := GetSocConfig(); cfg != nil {
		for name := range cfg.Logger {
			_ = logger.LoggerByName(name).Close()
		}
	}
	_ = logger.Logger().Sync()
}
