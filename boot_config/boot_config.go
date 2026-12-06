package boot_config

import (
	"sync"

	"github.com/spf13/viper"
	"github.com/treeyh/soc-go-common/core/config"
)

var (
	confMu sync.RWMutex
	conf   = SocBootConfig{
		Viper:   viper.New(),
		SocBoot: nil,
	}
)

type SocBootConfig struct {
	Viper   *viper.Viper
	SocBoot *SocConfig
}

type SocConfig struct {
	App        *AppConfig
	DataSource map[string]config.DBConfig    //数据库配置
	Redis      map[string]config.RedisConfig //redis配置
	Logger     map[string]config.LogConfig
	Trace      *config.TraceConfig
	Signature  *SignatureConfig
	I18n       *config.I18nConfig
	WeChat     map[string]config.WeChatConfig
	ALiYun     map[string]config.ALiYunConfig
	Params     map[string]string
}

// AppConfig 应用配置
type AppConfig struct {
	Name    string
	Server  *ServerConfig
	AppCode string
	AppKey  string
}

// ServerConfig 服务配置
type ServerConfig struct {
	Port        int
	ContextPath string
}

// SignatureConfig 签名配置
type SignatureConfig struct {

	// Enable 是否开启
	Enable bool `json:"enable"`

	// Headers 需要加入签名的http 头
	Headers []string `json:"headers"`

	// IgnoreUrls 忽略签名校验Url
	IgnoreUrls []string `json:"ignoreUrls"`

	// TimeRange 时间戳允许正负范围，单位秒。
	TimeRange int64 `json:"timeRange"`

	// IgnoreQuery  忽略校验的query参数，只能在非pre和prod环境生效
	IgnoreQuery string `json:"ignoreQuery"`
}

type VerifyConfig struct {

	// PartnerCode 合作方编号
	PartnerCode string `json:"partnerCode"`

	// AppCode 应用编号
	AppCode string `json:"appCode"`

	// SecretKeys 签名密钥
	SecretKeys []string `json:"secretKeys"`
}

func GetSocConfig() *SocConfig {
	confMu.RLock()
	defer confMu.RUnlock()
	return conf.SocBoot
}

func LoadEnvConfig(dir string, config string, env string) {
	newConf := SocBootConfig{
		Viper:   viper.New(),
		SocBoot: nil,
	}
	loadConfigInto(&newConf, dir, config, "")

	if env != "" {
		loadConfigInto(&newConf, dir, config, env)
	}

	confMu.Lock()
	conf = newConf
	confMu.Unlock()
}

// loadConfigInto 加载配置到独立的 SocBootConfig 实例，避免多次/跨环境加载产生配置残留与竞态
func loadConfigInto(target *SocBootConfig, dir string, config string, env string) {
	configName := config
	if env != "" {
		configName += "." + env
	}

	target.Viper.SetConfigName(configName)
	target.Viper.AddConfigPath(dir)
	target.Viper.SetConfigType("yml")
	if err := target.Viper.MergeInConfig(); err != nil {
		panic("Load config file fail. " + err.Error())
	}
	if err := target.Viper.Unmarshal(target); err != nil {
		panic("Load config file fail. " + err.Error())
	}
}
