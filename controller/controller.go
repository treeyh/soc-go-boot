package controller

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/treeyh/soc-go-boot/boot_config"
	"github.com/treeyh/soc-go-boot/model"
	"github.com/treeyh/soc-go-boot/model/resp"
	"github.com/treeyh/soc-go-common/core/errors"
	"github.com/treeyh/soc-go-common/core/logger"
	"github.com/treeyh/soc-go-common/library/i18n"
)

var (
	log   = logger.Logger()
	okErr = errors.NewAppError(errors.OK)
)

type IController interface {
	// PreUrl url前缀
	PreUrl() string
}

func getCodeLangMessage(ctx context.Context, err errors.AppError) string {
	if err == nil {
		return ""
	}
	cfg := boot_config.GetSocConfig()
	if cfg != nil && cfg.I18n != nil && cfg.I18n.Enable {
		key := fmt.Sprintf("ErrorMsg.%d", err.Code())
		tpl := i18n.Get(model.GetHttpContext(ctx).Lang, key)
		if tpl == "" {
			return err.Message()
		}
		if args := err.Args(); len(args) > 0 {
			return fmt.Sprintf(tpl, args...)
		}
		return tpl
	}
	return err.Message()
}

func BuildRespResult(appError errors.AppError, data ...interface{}) *resp.RespResult {
	if len(data) > 0 {
		return &resp.RespResult{
			Code:      appError.Code(),
			Message:   appError.Message(),
			Data:      data[0],
			Timestamp: time.Now().Unix(),
		}
	}
	return &resp.RespResult{
		Code:      appError.Code(),
		Message:   appError.Message(),
		Timestamp: time.Now().Unix(),
	}

}

func BuildOkRespResult(data interface{}) *resp.RespResult {
	return &resp.RespResult{
		Code:      errors.OK.Code(),
		Message:   errors.OK.Message(),
		Data:      data,
		Timestamp: time.Now().Unix(),
	}
}

func BuildFailRespResult(appError errors.ResultCode, data ...interface{}) *resp.RespResult {
	if len(data) > 0 {
		return &resp.RespResult{
			Code:      appError.Code(),
			Message:   appError.Message(),
			Data:      data[0],
			Timestamp: time.Now().Unix(),
		}
	}
	return &resp.RespResult{
		Code:      appError.Code(),
		Message:   appError.Message(),
		Timestamp: time.Now().Unix(),
	}
}

func OkHttpRespResult(data ...interface{}) *resp.HttpJsonRespResult {
	var result *resp.HttpJsonRespResult
	if len(data) > 0 {
		result = &resp.HttpJsonRespResult{
			Resp: resp.RespResult{
				Code:      errors.OK.Code(),
				Message:   errors.OK.Message(),
				Timestamp: time.Now().Unix(),
				Data:      data[0],
			},
			HttpStatus: 200,
		}
	} else {
		result = &resp.HttpJsonRespResult{
			Resp: resp.RespResult{
				Code:      errors.OK.Code(),
				Message:   errors.OK.Message(),
				Timestamp: time.Now().Unix(),
			},
			HttpStatus: 200,
		}
	}

	return result
}

func HttpRespResult(respResult *resp.RespResult) *resp.HttpJsonRespResult {
	if respResult == nil {
		return &resp.HttpJsonRespResult{HttpStatus: 200}
	}
	return &resp.HttpJsonRespResult{
		Resp:       *respResult,
		HttpStatus: 200,
	}
}

// OkJson 输出成功Json结果，仅支持0或1个data
func OkJson(c *gin.Context, data ...interface{}) {
	json(c, 200, errors.OK.Code(), getCodeLangMessage(c.Request.Context(), okErr), data...)
}

// FailJson 输出失败Json结果，仅支持0或1个data
func FailJson(c *gin.Context, err errors.AppError, data ...interface{}) {
	json(c, 200, err.Code(), getCodeLangMessage(c.Request.Context(), err), data...)
}

// FailStatusJson 输出失败Json结果，仅支持0或1个data
func FailStatusJson(c *gin.Context, httpStatus int, err errors.AppError, data ...interface{}) {
	json(c, httpStatus, err.Code(), getCodeLangMessage(c.Request.Context(), err), data...)
}

// Json 输出Json结果，仅支持0或1个data
func Json(c *gin.Context, httpStatus int, code int, msg string, data ...interface{}) {
	json(c, httpStatus, code, msg, data...)
}

// json 输出Json结果，仅支持0或1个data
func json(c *gin.Context, httpStatus int, code int, msg string, data ...interface{}) {

	if len(data) > 0 {
		c.JSON(httpStatus, resp.RespResult{
			Code:      code,
			Message:   msg,
			Data:      data[0],
			Timestamp: time.Now().Unix(),
		})
	} else {
		c.JSON(httpStatus, resp.RespResult{
			Code:      code,
			Message:   msg,
			Timestamp: time.Now().Unix(),
		})
	}
}

func TextHttpRespResult(c *gin.Context, resp *resp.HttpTextRespResult) {
	if resp == nil {
		c.Status(http.StatusOK)
		return
	}
	if resp.HttpStatus == 0 {
		resp.HttpStatus = 200
	}
	c.String(resp.HttpStatus, "%s", resp.Text)
}

func HtmlHttpRespResult(c *gin.Context, resp *resp.HttpHtmlRespResult) {
	if resp == nil {
		c.Status(http.StatusOK)
		return
	}
	if resp.HttpStatus == 0 {
		resp.HttpStatus = 200
	}
	c.HTML(resp.HttpStatus, resp.Name, resp.Data)
}

func XmlHttpRespResult(c *gin.Context, resp *resp.HttpXmlRespResult) {
	if resp == nil {
		c.Status(http.StatusOK)
		return
	}
	if resp.HttpStatus == 0 {
		resp.HttpStatus = 200
	}
	c.XML(resp.HttpStatus, resp.Data)
}

func ProtoBufHttpRespResult(c *gin.Context, resp *resp.HttpProtoBufRespResult) {
	if resp == nil {
		c.Status(http.StatusOK)
		return
	}
	if resp.HttpStatus == 0 {
		resp.HttpStatus = 200
	}
	c.ProtoBuf(resp.HttpStatus, resp.Data)
}

func RedirectHttpRespResult(c *gin.Context, resp *resp.HttpRedirectRespResult) {
	if resp == nil {
		c.Status(http.StatusOK)
		return
	}
	if resp.HttpStatus == 0 {
		resp.HttpStatus = 302
	}
	c.Redirect(resp.HttpStatus, resp.Location)
}

func FileHttpRespResult(c *gin.Context, resp *resp.HttpFileRespResult) {
	if resp == nil {
		c.Status(http.StatusOK)
		return
	}
	if resp.FileName == "" {
		resp.FileName = filepath.Base(resp.FilePath)
	}
	c.FileAttachment(resp.FilePath, resp.FileName)
}
