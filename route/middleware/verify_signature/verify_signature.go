package verify_signature

import (
	"bytes"
	"crypto/subtle"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/treeyh/soc-go-boot/boot_config"
	"github.com/treeyh/soc-go-boot/common/boot_consts"
	"github.com/treeyh/soc-go-boot/common/boot_consts/boot_error_consts"
	"github.com/treeyh/soc-go-boot/controller"
	"github.com/treeyh/soc-go-boot/model"
	"github.com/treeyh/soc-go-common/core/consts"
	"github.com/treeyh/soc-go-common/core/errors"
	"github.com/treeyh/soc-go-common/core/logger"
	"github.com/treeyh/soc-go-common/core/utils/encrypt"
	"github.com/treeyh/soc-go-common/core/utils/times"
)

const maxSignBodyBytes = 1 << 20 // 1MB

var (
	log = logger.Logger()

	encryptMap = map[string]func(string) string{
		boot_consts.SignPolicySha256: encrypt.SHA256String,
	}
)

func isIgnoreURL(path string, ignoreUrls []string) bool {
	for _, u := range ignoreUrls {
		if u != "" && path == u {
			return true
		}
	}
	return false
}

func isSignedHeader(lowerKey string, configured []string) bool {
	for _, h := range configured {
		if h != "" && strings.EqualFold(lowerKey, h) {
			return true
		}
	}
	return false
}

// StartVerifySignature 签名校验中间件
func StartVerifySignature(getVerifyConfig func(*gin.Context) *boot_config.VerifyConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := boot_config.GetSocConfig()
		if cfg == nil || cfg.Signature == nil || !cfg.Signature.Enable ||
			isIgnoreURL(c.Request.URL.Path, cfg.Signature.IgnoreUrls) {
			c.Next()
			return
		}

		querys := c.Request.URL.Query()
		env := boot_config.GetEnv()
		if cfg.Signature.IgnoreQuery != consts.EmptyStr && env != consts.EmptyStr && env != consts.EnvProd && env != consts.EnvStag {
			// 判断忽略参数是否存在
			if _, ok := querys[cfg.Signature.IgnoreQuery]; ok {
				c.Next()
				return
			}
		}

		if !checkTimestampOverLimit(c) {
			return
		}

		if getVerifyConfig == nil {
			controller.FailJson(c, errors.NewAppError(boot_error_consts.SignKeyNotExist))
			c.Abort()
			return
		}
		verifyConfig := getVerifyConfig(c)
		if verifyConfig == nil {
			controller.FailJson(c, errors.NewAppError(boot_error_consts.SignKeyNotExist))
			c.Abort()
			return
		}

		// 签名源字符串格式：{timestampStr}&{METHOD}&{PATH}[&{排序后的query kv}][&{排序后的header kv}][&{body}]&{签名key}
		sourceStr := buildSignSourceStr(c)

		reqSignStr := c.Request.Header.Get(boot_consts.HeaderSignKey)
		signPolicy := c.Request.Header.Get(boot_consts.HeaderSignPolicyKey)

		checkFlag := false
		for _, sk := range verifyConfig.SecretKeys {
			sourceStrTemp := sourceStr + "&" + sk
			sign := ""
			if v, ok := encryptMap[signPolicy]; ok {
				sign = v(sourceStrTemp)
			} else {
				sign = encryptMap[boot_consts.SignPolicySha256](sourceStrTemp)
			}
			if subtle.ConstantTimeCompare([]byte(sign), []byte(reqSignStr)) == 1 {
				checkFlag = true
				break
			}
		}

		if !checkFlag {
			log.WarnCtx(c.Request.Context(), "sign verify failed; policy:"+signPolicy+"; reqSignLen:"+strconv.Itoa(len(reqSignStr)))
			controller.FailJson(c, errors.NewAppError(boot_error_consts.SignAuthFail))
			c.Abort()
			return
		}

		c.Next()
	}
}

// checkTimestampOverLimit 校验时间戳是否在阈值范围内
func checkTimestampOverLimit(c *gin.Context) bool {
	timestampStr := c.Request.Header.Get(boot_consts.HeaderTimestampKey)
	timestamp, err := times.ParseByFormat(consts.AppSystemTimeFormat8, timestampStr)
	if err != nil {
		log.ErrorCtx2(c.Request.Context(), err, "header timestamp param error. timestamp:"+timestampStr)

		controller.FailJson(c, errors.NewAppError(errors.ParamError, boot_consts.HeaderTimestampKey))
		c.Abort()
		return false
	}

	now := time.Now().UTC()
	if (now.Unix()+boot_config.GetSocConfig().Signature.TimeRange) < timestamp.UTC().Unix() ||
		(now.Unix()-boot_config.GetSocConfig().Signature.TimeRange) > timestamp.UTC().Unix() {
		err = errors.NewAppError(boot_error_consts.RequestTimestampOverLimit)

		log.ErrorCtx2(c.Request.Context(), err, "now.Unix():"+strconv.FormatInt(now.Unix(), 10)+";now:"+now.String()+
			";timestamp.Unix():"+strconv.FormatInt(timestamp.UTC().Unix(), 10)+";timestamp:"+timestamp.UTC().String())

		controller.FailJson(c, err)
		c.Abort()
		return false
	}
	return true
}

func readBodyForSign(c *gin.Context) string {
	if body := model.GetHttpContext(c.Request.Context()).Body; body != "" {
		return body
	}
	if c.Request.Body == nil {
		return ""
	}
	origBody := c.Request.Body
	raw, err := io.ReadAll(io.LimitReader(origBody, maxSignBodyBytes))
	if err != nil {
		c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), origBody))
		return ""
	}
	if len(raw) < maxSignBodyBytes {
		_ = origBody.Close()
		c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	} else {
		c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), origBody))
	}
	return string(raw)
}

// buildSignSourceStr 构造签名源字符串
func buildSignSourceStr(c *gin.Context) string {
	var sb strings.Builder
	sb.WriteString(c.Request.Header.Get(boot_consts.HeaderTimestampKey))
	sb.WriteByte('&')
	sb.WriteString(c.Request.Method)
	sb.WriteByte('&')
	sb.WriteString(c.Request.URL.Path)

	// 1. 全量 Query 参数按 key 及同 key 多值排序拼接，防止多值参数篡改
	querys := c.Request.URL.Query()
	queryKeys := make([]string, 0, len(querys))
	for k := range querys {
		queryKeys = append(queryKeys, k)
	}
	sort.Strings(queryKeys)
	for _, k := range queryKeys {
		if strings.EqualFold(k, boot_consts.HeaderSignKey) || strings.EqualFold(k, boot_consts.HeaderTimestampKey) {
			continue
		}
		vals := append([]string(nil), querys[k]...)
		sort.Strings(vals)
		for _, val := range vals {
			sb.WriteByte('&')
			sb.WriteString(k)
			sb.WriteByte('=')
			sb.WriteString(val)
		}
	}

	// 2. 配置的签名 Header 独立命名空间排序拼接，避免与 Query 同名冲突或重复
	var configuredHeaders []string
	if cfg := boot_config.GetSocConfig(); cfg != nil && cfg.Signature != nil {
		configuredHeaders = cfg.Signature.Headers
	}
	headerMap := make(map[string]string)
	headerKeys := make([]string, 0)
	for k := range c.Request.Header {
		lowerKey := strings.ToLower(k)
		if strings.EqualFold(lowerKey, boot_consts.HeaderSignKey) || strings.EqualFold(lowerKey, boot_consts.HeaderTimestampKey) {
			continue
		}
		if !isSignedHeader(lowerKey, configuredHeaders) {
			continue
		}
		if _, exists := headerMap[lowerKey]; !exists {
			headerKeys = append(headerKeys, lowerKey)
		}
		headerMap[lowerKey] = c.Request.Header.Get(k)
	}
	sort.Strings(headerKeys)
	for _, k := range headerKeys {
		sb.WriteByte('&')
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(headerMap[k])
	}

	// 3. 请求体（支持 JSON/XML/Form 等任意类型，独立读取并恢复 Body）
	if body := readBodyForSign(c); body != "" {
		sb.WriteByte('&')
		sb.WriteString(body)
	}
	return sb.String()
}
