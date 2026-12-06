package route

import (
	"bytes"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/treeyh/soc-go-boot/common/boot_consts/boot_error_consts"
	"github.com/treeyh/soc-go-boot/controller"
	"github.com/treeyh/soc-go-boot/model"
	socreq "github.com/treeyh/soc-go-boot/model/req"
	"github.com/treeyh/soc-go-boot/model/resp"
	"github.com/treeyh/soc-go-common/core/errors"
	"github.com/treeyh/soc-go-common/core/types"
)

type testJSONBody struct {
	Name string `json:"name" validate:"required"`
}

type testXMLBody struct {
	XMLName xml.Name `xml:"req"`
	Name    string   `xml:"name" validate:"required"`
}

func TestInjectFuncBodyValidationAndXMLBind(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. BodyAssign 必须对真实业务结构体执行 validate 校验（而非校验 *reflect.Value）
	jsonHandler := func(ctx *socreq.GinContext, body *testJSONBody) *resp.HttpJsonRespResult {
		return controller.OkHttpRespResult(body.Name)
	}
	hfJSON := &model.HandlerFuncInOut{
		Name:    "Create",
		Func:    jsonHandler,
		InCount: 2,
		Ins: []model.InParamsType{
			{Name: "ctx", AssignType: model.UnAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(socreq.GinContext{}), Kind: reflect.Struct, IsPointer: true}},
			{Name: "body", AssignType: model.BodyAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(testJSONBody{}), Kind: reflect.Struct, IsPointer: true}},
		},
		RouteMethods: []model.RouteMethod{{Methods: []string{http.MethodPost}, ReqContentType: model.ReqContentTypeJson, RespContentType: model.RespContentTypeJson}},
	}

	// 缺少必填字段 name 必须返回 ParamError (600)
	wBad := httptest.NewRecorder()
	cBad, _ := gin.CreateTestContext(wBad)
	cBad.Request = httptest.NewRequest(http.MethodPost, "/create", bytes.NewBufferString(`{}`))
	cBad.Request.Header.Set("Content-Type", "application/json")
	_, appErr := InjectFunc(&socreq.GinContext{Ctx: cBad}, hfJSON)
	require.NotNil(t, appErr, "BodyAssign must validate struct tags and reject empty required field")
	assert.Equal(t, errors.ParamError.Code(), appErr.Code())

	// 合法 JSON 正常通过
	wOK := httptest.NewRecorder()
	cOK, _ := gin.CreateTestContext(wOK)
	cOK.Request = httptest.NewRequest(http.MethodPost, "/create", bytes.NewBufferString(`{"name":"alice"}`))
	cOK.Request.Header.Set("Content-Type", "application/json")
	results, appErr := InjectFunc(&socreq.GinContext{Ctx: cOK}, hfJSON)
	require.Nil(t, appErr)
	require.Len(t, results, 1)
	resObj := results[0].Interface().(*resp.HttpJsonRespResult)
	assert.Equal(t, "alice", resObj.Resp.Data)

	// 2. XML Body 绑定：传 targetInterface 而非 &targetInterface，XML 解组应成功
	xmlHandler := func(ctx *socreq.GinContext, body *testXMLBody) *resp.HttpJsonRespResult {
		return controller.OkHttpRespResult(body.Name)
	}
	hfXML := &model.HandlerFuncInOut{
		Name:    "CreateXML",
		Func:    xmlHandler,
		InCount: 2,
		Ins: []model.InParamsType{
			{Name: "ctx", AssignType: model.UnAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(socreq.GinContext{}), Kind: reflect.Struct, IsPointer: true}},
			{Name: "body", AssignType: model.BodyAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(testXMLBody{}), Kind: reflect.Struct, IsPointer: true}},
		},
		RouteMethods: []model.RouteMethod{{Methods: []string{http.MethodPost}, ReqContentType: model.ReqContentTypeXml, RespContentType: model.RespContentTypeJson}},
	}
	wXML := httptest.NewRecorder()
	cXML, _ := gin.CreateTestContext(wXML)
	cXML.Request = httptest.NewRequest(http.MethodPost, "/xml", bytes.NewBufferString(`<req><name>bob</name></req>`))
	cXML.Request.Header.Set("Content-Type", "application/xml")
	xmlRes, appErr := InjectFunc(&socreq.GinContext{Ctx: cXML}, hfXML)
	require.Nil(t, appErr)
	require.Len(t, xmlRes, 1)
	assert.Equal(t, "bob", xmlRes[0].Interface().(*resp.HttpJsonRespResult).Resp.Data)
}

func TestParseTimeTypePointerNoPanic(t *testing.T) {
	inStdTimePtr := &model.InParamsType{
		Name: "start",
		ParamsType: model.ParamsType{
			Type:      reflect.TypeOf(time.Time{}),
			Kind:      reflect.Struct,
			IsPointer: true,
		},
	}
	assert.NotPanics(t, func() {
		v, err := parseTimeType("2024-06-01 10:20:30", inStdTimePtr)
		require.Nil(t, err)
		ptr, ok := v.Interface().(*time.Time)
		require.True(t, ok)
		require.NotNil(t, ptr)
		assert.Equal(t, 2024, ptr.Year())
	})

	inTypesTimePtr := &model.InParamsType{
		Name: "end",
		ParamsType: model.ParamsType{
			Type:      reflect.TypeOf(types.Time{}),
			Kind:      reflect.Struct,
			IsPointer: true,
		},
	}
	assert.NotPanics(t, func() {
		v, err := parseTimeType("2024-06-01 10:20:30", inTypesTimePtr)
		require.Nil(t, err)
		ptr, ok := v.Interface().(*types.Time)
		require.True(t, ok)
		require.NotNil(t, ptr)
		assert.Equal(t, 2024, ptr.ToTime().Year())
	})
}

func TestRouteOutParamCheckAndNilResponseNoPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. 非指针返回值不应在 checkAndBuildOutParam 中触发 elem.Elem() panic，而应返回 ControllerMethodError
	badFunc := func(ctx *socreq.GinContext) int { return 1 }
	hf := model.HandlerFuncInOut{
		ControllerName: "Demo",
		Name:           "BadOut",
		Func:           badFunc,
		Ins:            []model.InParamsType{{Name: "ctx"}},
		Outs:           []model.ParamsType{{}},
		RouteMethods:   []model.RouteMethod{{Methods: []string{http.MethodGet}, RespContentType: model.RespContentTypeJson}},
	}
	assert.NotPanics(t, func() {
		err := checkAndBuildOutParam(reflect.TypeOf(badFunc), &hf)
		require.NotNil(t, err)
		assert.Equal(t, boot_error_consts.ControllerMethodError.Code(), err.Code())
	})

	// 2. buildHandler 必须检查 checkAndBuildOutParam 错误并拒绝非法返回值方法
	assert.Panics(t, func() {
		buildHandler(http.MethodGet, "/demo", "/bad", []model.HandlerFuncInOut{hf})
	})

	// 3. 返回 nil 指针或空结果时，所有 response* 函数均不得解引用 nil panic
	var nilJSON *resp.HttpJsonRespResult
	var nilText *resp.HttpTextRespResult
	var nilXML *resp.HttpXmlRespResult
	var nilPB *resp.HttpProtoBufRespResult
	var nilRedir *resp.HttpRedirectRespResult
	var nilFile *resp.HttpFileRespResult
	var nilHTML *resp.HttpHtmlRespResult

	cases := []struct {
		name string
		fn   func(*socreq.GinContext, []reflect.Value, errors.AppError)
		vals []reflect.Value
	}{
		{"json-nil", responseJson, []reflect.Value{reflect.ValueOf(nilJSON)}},
		{"text-nil", responseText, []reflect.Value{reflect.ValueOf(nilText)}},
		{"text-empty", responseText, nil},
		{"xml-nil", responseXml, []reflect.Value{reflect.ValueOf(nilXML)}},
		{"pb-nil", responseProtoBuf, []reflect.Value{reflect.ValueOf(nilPB)}},
		{"redirect-nil", responseRedirect, []reflect.Value{reflect.ValueOf(nilRedir)}},
		{"file-nil", responseFile, []reflect.Value{reflect.ValueOf(nilFile)}},
		{"html-nil", responseHtml, []reflect.Value{reflect.ValueOf(nilHTML)}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/test", nil)
			assert.NotPanics(t, func() {
				tc.fn(&socreq.GinContext{Ctx: c}, tc.vals, nil)
			})
		})
	}
}
