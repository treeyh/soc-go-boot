package logger

import (
	"bytes"
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/treeyh/soc-go-boot/boot_config"
	"github.com/treeyh/soc-go-boot/common/boot_consts"
)

// langInfo 语言结构
type langInfo struct {

	// LangCode  语言编号
	LangCode string `json:"langCode"`

	// Weight  权重
	Weight float64 `json:"weight"`
}

// 语言对象排序支持 begin

type langInfoWrapper struct {
	langs []langInfo
	by    func(p, q *langInfo) bool
}
type SortBy func(p, q *langInfo) bool

func (pw langInfoWrapper) Len() int { // 重写 Len () 方法
	return len(pw.langs)
}
func (pw langInfoWrapper) Swap(i, j int) { // 重写 Swap () 方法
	pw.langs[i], pw.langs[j] = pw.langs[j], pw.langs[i]
}
func (pw langInfoWrapper) Less(i, j int) bool { // 重写 Less () 方法
	return pw.by(&pw.langs[i], &pw.langs[j])
}
func SortLangInfo(langs []langInfo, by SortBy) { // SortPerson 方法
	sort.Sort(langInfoWrapper{langs, by})
}

// 语言对象排序支持 end

// formatRequestLang 格式化请求头语言  zh-CN,zh;q=0.9,en;q=0.8,en-GB;q=0.7,en-US;q=0.6
func formatRequestLang(ctx context.Context, acceptLang string) string {
	cfg := boot_config.GetSocConfig()
	if cfg == nil || cfg.I18n == nil || !cfg.I18n.Enable {
		return ""
	}
	if acceptLang == "" {
		return cfg.I18n.DefaultLang
	}

	als := strings.Split(acceptLang, ",")

	langs := make([]langInfo, 0, len(als))
	for _, v := range als {
		ss := strings.Split(v, ";")
		code := strings.TrimSpace(ss[0])
		if code == "" || strings.Contains(code, "=") {
			continue
		}
		if len(ss) <= 1 {
			langs = append(langs, langInfo{
				LangCode: code,
				Weight:   1,
			})
			continue
		}
		ss2 := strings.Split(ss[1], "=")
		if len(ss2) <= 1 {
			langs = append(langs, langInfo{
				LangCode: code,
				Weight:   0.9,
			})
			continue
		}
		q, err := strconv.ParseFloat(strings.TrimSpace(ss2[1]), 64)
		if err != nil {
			langs = append(langs, langInfo{
				LangCode: code,
				Weight:   0.9,
			})
			continue
		}
		langs = append(langs, langInfo{
			LangCode: code,
			Weight:   q,
		})
	}
	if len(langs) <= 0 {
		return cfg.I18n.DefaultLang
	}

	sort.Sort(langInfoWrapper{langs, func(p, q *langInfo) bool {
		return q.Weight < p.Weight // Weight 递减排序
	}})

	langCode := strings.ToLower(langs[0].LangCode)
	if strings.Contains(langCode, strings.ToLower(boot_consts.LangZhCn)) || strings.Contains(langCode, strings.ToLower(boot_consts.LangZhChs)) {
		return boot_consts.LangZhCn
	} else if strings.Contains(langCode, strings.ToLower(boot_consts.LangZhTw)) || strings.Contains(langCode, strings.ToLower(boot_consts.LangZhHk)) || strings.Contains(langCode, strings.ToLower(boot_consts.LangZhMo)) || strings.Contains(langCode, strings.ToLower(boot_consts.LangZhCht)) {
		return boot_consts.LangZhTw
	} else if strings.Contains(langCode, strings.ToLower(boot_consts.LangEn)) {
		return boot_consts.LangEn
	}
	return cfg.I18n.DefaultLang
}

type bodyLogWriter struct {
	gin.ResponseWriter
	body      *bytes.Buffer
	maxBytes  int
	truncated bool
}

func (w *bodyLogWriter) shouldBuffer() bool {
	if w.maxBytes <= 0 || w.truncated {
		return false
	}
	if isBinaryContent(w.Header().Get("Content-Type")) {
		return false
	}
	if strings.Contains(strings.ToLower(w.Header().Get("Content-Disposition")), "attachment") {
		return false
	}
	return true
}

func (w *bodyLogWriter) appendLogBytes(b []byte) {
	if !w.shouldBuffer() || len(b) == 0 {
		return
	}
	remain := w.maxBytes - w.body.Len()
	if remain <= 0 {
		w.truncated = true
		return
	}
	if len(b) > remain {
		w.body.Write(b[:remain])
		w.truncated = true
		return
	}
	w.body.Write(b)
}

func (w *bodyLogWriter) Write(b []byte) (int, error) {
	w.appendLogBytes(b)
	return w.ResponseWriter.Write(b)
}

func (w *bodyLogWriter) WriteString(s string) (int, error) {
	if w.shouldBuffer() && len(s) > 0 {
		remain := w.maxBytes - w.body.Len()
		if remain <= 0 {
			w.truncated = true
		} else if len(s) > remain {
			w.body.WriteString(s[:remain])
			w.truncated = true
		} else {
			w.body.WriteString(s)
		}
	}
	return w.ResponseWriter.WriteString(s)
}

func (w *bodyLogWriter) loggedBody() string {
	if w.truncated {
		return w.body.String() + "...(truncated)"
	}
	return w.body.String()
}

// getClientIp 获取请求ip，遵循 Gin TrustedProxies 配置防止伪造代理头
func getClientIp(c *gin.Context) string {
	return c.ClientIP()
}
