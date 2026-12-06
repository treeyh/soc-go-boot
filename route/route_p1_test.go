package route

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
)

func TestRouteP1InjectFuncUnsupportedParamNoPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. i > 0 为 UnAssign 时不应留下零值 reflect.Value 导致 reflect.Call panic
	hUnAssign := func(ctx *socreq.GinContext, tags []string) *resp.HttpJsonRespResult {
		return controller.OkHttpRespResult(tags)
	}
	hfUnAssign := &model.HandlerFuncInOut{
		Name:    "List",
		Func:    hUnAssign,
		InCount: 2,
		Ins: []model.InParamsType{
			{Name: "ctx", AssignType: model.UnAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(socreq.GinContext{}), Kind: reflect.Struct, IsPointer: true}},
			{Name: "tags", AssignType: model.UnAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf([]string{}), Kind: reflect.Slice}},
		},
		RouteMethods: []model.RouteMethod{{Methods: []string{http.MethodGet}, ReqContentType: model.ReqContentTypeJson, RespContentType: model.RespContentTypeJson}},
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/list", nil)
	assert.NotPanics(t, func() {
		_, err := InjectFunc(&socreq.GinContext{Ctx: c}, hfUnAssign)
		require.NotNil(t, err)
		assert.Equal(t, boot_error_consts.ControllerMethodError.Code(), err.Code())
	})

	// 2. 不支持的参数类型（如 QueryAssign + []string）应返回明确 AppError 而不 panic
	hfUnsupported := *hfUnAssign
	hfUnsupported.Ins = []model.InParamsType{
		hfUnAssign.Ins[0],
		{Name: "tags", AssignType: model.QueryAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf([]string{}), Kind: reflect.Slice}},
	}
	assert.NotPanics(t, func() {
		_, err := InjectFunc(&socreq.GinContext{Ctx: c}, &hfUnsupported)
		require.NotNil(t, err)
		assert.Equal(t, boot_error_consts.ControllerMethodError.Code(), err.Code())
	})
}

func TestRouteP1ParseHandlerFuncParamEdgeCases(t *testing.T) {
	src := `package demo
type DemoController struct{}
// @Router /items [get]
// @Param short query
// @Param status query true active extra desc words
func (c *DemoController) List(ctx interface{}, short string, status string) {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "demo.go", src, parser.ParseComments)
	require.NoError(t, err)

	var fnDecl *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			fnDecl = fd
			break
		}
	}
	require.NotNil(t, fnDecl)

	var hf *model.HandlerFuncInOut
	assert.NotPanics(t, func() {
		hf = parseHandlerFunc("DemoController", "/demo", fnDecl)
	})
	require.NotNil(t, hf)
	require.Len(t, hf.Ins, 3)

	// len(pv) > 5 时仍应正确解析 IsNeed=true 与 DefaultVal="active"
	assert.Equal(t, "status", hf.Ins[2].Name)
	assert.True(t, hf.Ins[2].IsNeed)
	assert.Equal(t, "active", hf.Ins[2].DefaultVal)
}

func TestRouteP1WriteRouterCodeAtomicAndPreservesExistingOnError(t *testing.T) {
	// 1. 正常写入到临时目录，生成文件且无残留临时文件
	dir := t.TempDir()
	err := writeRouterCodeFile(dir, "example.com/demo", map[string]model.HandlerFuncInOut{}, map[string]map[string]map[string][]string{})
	require.NoError(t, err)
	content, readErr := os.ReadFile(filepath.Join(dir, genFileName))
	require.NoError(t, readErr)
	assert.Contains(t, string(content), "example.com/demo")
	entries, dirErr := os.ReadDir(dir)
	require.NoError(t, dirErr)
	assert.Len(t, entries, 1)

	// 2. 目标目录不存在时返回 error，不 panic
	err = writeRouterCodeFile(filepath.Join(dir, "non_existent_dir"), "example.com/demo", map[string]model.HandlerFuncInOut{}, map[string]map[string]map[string][]string{})
	assert.Error(t, err)
}

type customStatus int

func TestRouteP2InjectIsNeedOptionalNamedTypeAndHeaderDefault(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. 必填 string 参数缺失返回 ParamError；可选 int / *time.Time 缺失注入零值/nil；HeaderAssign 支持 DefaultVal；命名类型 customStatus 不 panic
	handler := func(ctx *socreq.GinContext, reqStr string, optInt int, optTime *time.Time, hdr string, status customStatus) *resp.HttpJsonRespResult {
		return controller.OkHttpRespResult(map[string]interface{}{
			"reqStr":  reqStr,
			"optInt":  optInt,
			"optTime": optTime == nil,
			"hdr":     hdr,
			"status":  int(status),
		})
	}
	hf := &model.HandlerFuncInOut{
		Name:    "Query",
		Func:    handler,
		InCount: 6,
		Ins: []model.InParamsType{
			{Name: "ctx", AssignType: model.UnAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(socreq.GinContext{}), Kind: reflect.Struct, IsPointer: true}},
			{Name: "reqStr", AssignType: model.QueryAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(""), Kind: reflect.String, IsNeed: true}},
			{Name: "optInt", AssignType: model.QueryAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(0), Kind: reflect.Int, IsNeed: false}},
			{Name: "optTime", AssignType: model.QueryAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(time.Time{}), Kind: reflect.Struct, IsPointer: true, IsNeed: false}},
			{Name: "X-Custom", AssignType: model.HeaderAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(""), Kind: reflect.String, DefaultVal: "hdr-default"}},
			{Name: "status", AssignType: model.QueryAssign, ParamsType: model.ParamsType{Type: reflect.TypeOf(customStatus(0)), Kind: reflect.Int}},
		},
		RouteMethods: []model.RouteMethod{{Methods: []string{http.MethodGet}, ReqContentType: model.ReqContentTypeJson, RespContentType: model.RespContentTypeJson}},
	}

	// 缺少必填 reqStr -> 必须返回 ParamError
	wMiss := httptest.NewRecorder()
	cMiss, _ := gin.CreateTestContext(wMiss)
	cMiss.Request = httptest.NewRequest(http.MethodGet, "/q?status=2", nil)
	_, err := InjectFunc(&socreq.GinContext{Ctx: cMiss}, hf)
	require.NotNil(t, err, "missing required string param must return error")

	// 传入 reqStr 与 status=2，省略 optInt / optTime / X-Custom
	wOK := httptest.NewRecorder()
	cOK, _ := gin.CreateTestContext(wOK)
	cOK.Request = httptest.NewRequest(http.MethodGet, "/q?reqStr=hello&status=2", nil)
	res, err := InjectFunc(&socreq.GinContext{Ctx: cOK}, hf)
	require.Nil(t, err)
	require.Len(t, res, 1)
	data := res[0].Interface().(*resp.HttpJsonRespResult).Resp.Data.(map[string]interface{})
	assert.Equal(t, "hello", data["reqStr"])
	assert.Equal(t, 0, data["optInt"])
	assert.Equal(t, true, data["optTime"])
	assert.Equal(t, "hdr-default", data["hdr"])
	assert.Equal(t, 2, data["status"])
}

func TestRouteP2CodeGenVoidOutReadGoModAndCheckStatus(t *testing.T) {
	// 1. 无返回值方法 Outs 应为空（长度为 0）
	src := `package demo
type DemoController struct{}
// @Router /ping [get]
func (c *DemoController) Ping(ctx interface{}) {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "demo.go", src, parser.ParseComments)
	require.NoError(t, err)
	var fnDecl *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			fnDecl = fd
		}
	}
	hf := parseHandlerFunc("DemoController", "/demo", fnDecl)
	require.NotNil(t, hf)
	assert.Empty(t, hf.Outs, "void controller method must have 0 Outs")

	// 2. readGoModModule 对无末尾换行的 go.mod 也能读出模块名
	goModPath := filepath.Join(t.TempDir(), "go.mod")
	require.NoError(t, os.WriteFile(goModPath, []byte("module example.com/no-newline"), 0644))
	assert.Equal(t, "example.com/no-newline", readGoModModule(goModPath))

	// 3. ContentType 默认映射应为 Json 而非 Xml，且显式支持 Xml
	assert.Equal(t, "model.ReqContentTypeJson", getRouteReqContentTypeString(""))
	assert.Equal(t, "model.ReqContentTypeXml", getRouteReqContentTypeString(model.ReqContentTypeXml))
	assert.Equal(t, "model.RespContentTypeJson", getRouteRespContentTypeString(""))
	assert.Equal(t, "model.RespContentTypeXml", getRouteRespContentTypeString(model.RespContentTypeXml))

	// 4. Image/Video/Audio 响应类型应已注册
	assert.Contains(t, responseFuncMap, model.RespContentTypeImage)
	assert.Contains(t, responseFuncMap, model.RespContentTypeVideo)
	assert.Contains(t, responseFuncMap, model.RespContentTypeAudio)

	// 5. checkControllerStatus 应检测非下划线 controller.go 修改及文件删除
	ctrlDir := t.TempDir()
	statusDir := t.TempDir()
	ctrlFile := filepath.Join(ctrlDir, "userController.go")
	require.NoError(t, os.WriteFile(ctrlFile, []byte("package c"), 0644))
	changed, statusMap := checkControllerStatus(statusDir, ctrlDir)
	assert.True(t, changed)
	require.NoError(t, saveControllerStatus(statusDir, statusMap))
	changed, _ = checkControllerStatus(statusDir, ctrlDir)
	assert.False(t, changed)

	// 修改 mtime 应触发重新生成
	future := time.Now().Add(10 * time.Second)
	require.NoError(t, os.Chtimes(ctrlFile, future, future))
	changed, _ = checkControllerStatus(statusDir, ctrlDir)
	assert.True(t, changed, "modifying userController.go must trigger regeneration")

	// 删除文件应触发重新生成
	require.NoError(t, os.Remove(ctrlFile))
	changed, _ = checkControllerStatus(statusDir, ctrlDir)
	assert.True(t, changed, "deleting controller file must trigger regeneration")
}
