package route

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/treeyh/soc-go-boot/controller"
	"github.com/treeyh/soc-go-boot/model"
	"github.com/treeyh/soc-go-common/core/logger"
	"github.com/treeyh/soc-go-common/core/utils/file"
	"github.com/treeyh/soc-go-common/core/utils/json"
)

const httpMethods = ",GET,POST,DELETE,PATCH,PUT,OPTIONS,HEAD,*,"

var (
	// controllerStatusTmpFileName controller记录文件，判断是否要重新生成路由
	controllerStatusTmpFileName = ".last_controller_status.tmp"
	log                         = logger.Logger()

	// @Router /create    [post,get,delete]  xml  string
	//    Router标识     url后缀     [支持的http method，为空默认get]   请求body的数据格式（get不生效），支持：json/text/xml，不填默认json    response的数据格式，支持：json/text/xml/protobuf/file/html/redirect，不填默认json
	// 同一个 controller方法 如果有多个 @Router 那么 reqest和response的类型必须相同
	routeRegex = regexp.MustCompile(`@Router\s+(\S+)(?:\s+\[(\S+)\])?(?:\s+(\S+))?(?:\s+(\S+))?`)
)

// BuildRouteMap 本地环境根据Controller注释构建RouteMap
func BuildRouteMap(controllerStatusPath, controllerPath, goModFilePath, genPath string, contrs ...controller.IController) {
	changed, newStatus := checkControllerStatus(controllerStatusPath, controllerPath)
	if !changed {
		return
	}

	buildRouteMap, buildRouteMap2 := buildHandlerFuncMap(controllerPath, contrs...)

	log.Info("buildRouteMap:" + json.ToJsonIgnoreError(buildRouteMap))
	log.Info("buildRouteMap2:" + json.ToJsonIgnoreError(buildRouteMap2))

	moduleName := readGoModModule(goModFilePath)
	if err := writeRouterCodeFile(genPath, moduleName, buildRouteMap, buildRouteMap2); err != nil {
		log.Error("Regenerate routing code failed: " + err.Error())
		panic("regenerate routing code failed: " + err.Error())
	}
	if err := saveControllerStatus(controllerStatusPath, newStatus); err != nil {
		log.Error("Save controller status failed: " + err.Error())
	}

	time.Sleep(3 * time.Second)
	log.Info("Routing code regenerated, please restart ......")
	os.Exit(0)
}

// buildHandlerFuncMap 解析controller 构建 HandlerFucMap, 返回两个对象，一个key是controllerName.methodName,value是controller.method，第二个对象key是PreUrl, 子key是RouteUrl, 再子key是httpMethod, value 是 controllerName.methodName 列表
func buildHandlerFuncMap(controllerPath string, contrs ...controller.IController) (map[string]model.HandlerFuncInOut, map[string]map[string]map[string][]string) {

	// 构建需初始化controller列表，没有则全部初始化
	controllerNames := buildRouteControllerMap(contrs...)

	fileSet := token.NewFileSet()
	astPkgs, err := parser.ParseDir(fileSet, controllerPath, func(info os.FileInfo) bool {
		name := info.Name()
		return !info.IsDir() && !strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".go")
	}, parser.ParseComments)

	if err != nil {
		panic("build handler by controller fail. load " + controllerPath + " error: " + err.Error())
	}

	buildRouteMap := make(map[string]model.HandlerFuncInOut)
	buildRouteMap2 := make(map[string]map[string]map[string][]string)
	for _, pkg := range astPkgs {
		for _, fl := range pkg.Files {
			for _, d := range fl.Decls {
				switch specDecl := d.(type) {
				case *ast.FuncDecl:
					if specDecl.Recv != nil && len(specDecl.Type.Params.List) > 0 {
						exp, ok := specDecl.Recv.List[0].Type.(*ast.StarExpr)
						if !ok {
							continue
						}
						controllerName := fmt.Sprint(exp.X)

						// 不能空默认加载所有路由，因为需要根据Controller获取PreUrl
						// if len(contrs) > 0 {
						//
						// }
						preUrl := ""
						if preUrl, ok = controllerNames[controllerName]; !ok {
							// 不需要初始化
							continue
						}
						funcPtr := parseHandlerFunc(controllerName, preUrl, specDecl)
						if funcPtr == nil {
							continue
						}
						handlerFunc := *(funcPtr)

						fullName := controllerName + "." + handlerFunc.Name
						if _, ok := buildRouteMap[fullName]; !ok {
							buildRouteMap[fullName] = handlerFunc
						}

						if _, ok := buildRouteMap2[preUrl]; !ok {
							buildRouteMap2[preUrl] = make(map[string]map[string][]string)
						}

						for _, v := range handlerFunc.RouteMethods {
							if _, ok := buildRouteMap2[preUrl][v.Route]; !ok {
								buildRouteMap2[preUrl][v.Route] = make(map[string][]string, 0)
							}
							for _, method := range v.Methods {
								if _, ok := buildRouteMap2[preUrl][v.Route][method]; !ok {
									buildRouteMap2[preUrl][v.Route][method] = make([]string, 0)
								}
								buildRouteMap2[preUrl][v.Route][method] = append(buildRouteMap2[preUrl][v.Route][method], fullName)
							}

						}
					}
				}
			}
		}
	}

	return buildRouteMap, buildRouteMap2
}

// parseHandlerFunc 构建HandlerFunc
func parseHandlerFunc(controllerName, preUrl string, specDecl *ast.FuncDecl) *model.HandlerFuncInOut {

	handlerRoute := model.HandlerFuncRoute{}
	handlerRoute.PreUrl = preUrl
	routeMethods := make([]model.RouteMethod, 0)
	paramMaps := make(map[string]model.InParamsType, 0)
	if specDecl.Doc == nil {
		return nil
	}

	for _, v := range specDecl.Doc.List {
		t := strings.TrimSpace(strings.TrimLeft(v.Text, "//"))
		if !strings.HasPrefix(t, "@Router") && !strings.HasPrefix(t, "@Param") {
			continue
		}

		if strings.HasPrefix(t, "@Router") {
			matches := routeRegex.FindStringSubmatch(t)
			routeMethod := model.RouteMethod{}
			if len(matches) != 5 {
				panic(" @Route format does not to the rules. " + v.Text)
			}

			routeMethod.Route = matches[1]
			routeMethod.PreUrl = preUrl
			methods := strings.ToUpper(matches[2])
			if matches[2] == "" {
				routeMethod.Methods = []string{"GET"}
			} else {
				routeMethod.Methods = strings.Split(methods, ",")
				for _, httpMethod := range routeMethod.Methods {
					if !strings.Contains(httpMethods, ","+httpMethod+",") {
						panic(" @Route http method format does not to the rules. " + httpMethod + ". controllerName:" + controllerName + ". preUrl:" + preUrl)
					}
				}
			}

			routeMethod.ReqContentType = getRouteReqContentType(matches[3])
			routeMethod.RespContentType = getRouteRespContentType(matches[4])

			// 判断一个方法的多个router的reqest和response类型是否相同
			if len(routeMethods) > 0 {
				if routeMethods[0].ReqContentType != routeMethod.ReqContentType || routeMethods[0].RespContentType != routeMethod.RespContentType {
					panic(" multiple @Route request and response type difference . " + ". controllerName:" + controllerName + ". preUrl:" + preUrl)
				}
			}

			routeMethods = append(routeMethods, routeMethod)
		}
		if strings.HasPrefix(t, "@Param") {
			pv := getParams(strings.TrimSpace(strings.TrimPrefix(t, "@Param")))
			if len(pv) < 4 {
				log.Error("Invalid @Param format. Needs at least 4 parameters: " + t)
				continue
			}
			param := model.InParamsType{}
			param.Name = pv[0]
			param.AssignType = getParamAssignType(pv[1])
			param.IsNeed, _ = strconv.ParseBool(pv[2])
			if len(pv) >= 5 {
				param.DefaultVal = pv[3]
			}
			paramMaps[param.Name] = param
		}
	}

	if len(routeMethods) == 0 {
		// 无需设置路由
		return nil
	}

	handlerFunc := model.HandlerFuncInOut{}
	handlerFunc.Name = specDecl.Name.Name
	handlerFunc.ControllerName = controllerName
	handlerFunc.RouteMethods = routeMethods
	ins := make([]model.InParamsType, 0)
	for _, param := range specDecl.Type.Params.List {
		for _, pn := range param.Names {
			if v, ok := paramMaps[pn.Name]; ok {
				if v.AssignType == model.HeaderAssign {
					v.Name = strings.ReplaceAll(v.Name, "_", "-")
				}
				ins = append(ins, v)
				continue
			}
			ins = append(ins, model.InParamsType{Name: pn.Name})
		}
	}
	handlerFunc.Ins = ins
	outs := make([]model.ParamsType, 0)
	if specDecl.Type.Results != nil && specDecl.Type.Results.List != nil {
		for _, param := range specDecl.Type.Results.List {
			if len(param.Names) > 0 {
				for range param.Names {
					outs = append(outs, model.ParamsType{})
				}
			} else {
				outs = append(outs, model.ParamsType{})
			}
		}
	}
	handlerFunc.Outs = outs
	return &handlerFunc
}

// getParamAssignType 获取参数注解
func getParamAssignType(val string) model.HttpParamsAssignType {
	switch strings.ToLower(val) {
	case "formdata":
		return model.PostFormAssign
	case "query":
		return model.QueryAssign
	case "path":
		return model.PathAssign
	case "body":
		return model.BodyAssign
	case "header":
		return model.HeaderAssign
	}
	return model.UnAssign
}

// getRouteReqContentType 获取route request的contentType参数
func getRouteReqContentType(val string) model.RouteReqContentType {
	switch strings.ToLower(val) {
	case "json":
		return model.ReqContentTypeJson
	case "xml":
		return model.ReqContentTypeXml
	case "protobuf":
		return model.ReqContentTypeProtoBuf
	case "file":
		return model.ReqContentTypeFile
	default:
		return model.ReqContentTypeJson
	}
}

// getRouteRespContentType 获取route respose 的contentType参数
func getRouteRespContentType(val string) model.RouteRespContentType {
	switch strings.ToLower(val) {
	case "json":
		return model.RespContentTypeJson
	case "xml":
		return model.RespContentTypeXml
	case "text":
		return model.RespContentTypeText
	case "protobuf":
		return model.RespContentTypeProtoBuf
	case "file":
		return model.RespContentTypeFile
	case "html":
		return model.RespContentTypeHtml
	case "redirect":
		return model.RespContentTypeRedirect
	case "image":
		return model.RespContentTypeImage
	case "video":
		return model.RespContentTypeVideo
	case "audio":
		return model.RespContentTypeAudio
	default:
		return model.RespContentTypeJson
	}
}

// getParams 解析@Params备注
func getParams(str string) []string {
	var s []rune
	var j int
	var start bool
	var r []string
	var quoted int8
	for _, c := range str {
		if unicode.IsSpace(c) && quoted == 0 {
			if !start {
				continue
			} else {
				start = false
				j++
				r = append(r, string(s))
				s = make([]rune, 0)
				continue
			}
		}

		start = true
		if c == '"' {
			quoted ^= 1
			continue
		}
		s = append(s, c)
	}
	if len(s) > 0 {
		r = append(r, string(s))
	}
	return r
}

// buildRouteControllerMap 获取需要路由的Constroller map
func buildRouteControllerMap(contrs ...controller.IController) map[string]string {
	controllerNames := make(map[string]string)
	for _, controller := range contrs {
		reflectVal := reflect.ValueOf(controller)
		contr := reflect.Indirect(reflectVal).Type()
		if contr.Kind() != reflect.Struct || !strings.HasSuffix(contr.Name(), "Controller") {
			panic("build handler by controller fail. " + contr.String() + " not struct or struct name not has 'Controller' suffix.")
		}
		controllerNames[contr.Name()] = controller.PreUrl()
	}
	return controllerNames
}

// readGoModModule 读取go.mod的模块
func readGoModModule(goModPath string) string {
	file, err := os.OpenFile(goModPath, os.O_RDONLY, 0666)
	if err != nil {
		panic("read go mod file fail! " + err.Error())
	}
	defer func() {
		if file != nil {
			file.Close()
		}
	}()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "module ") {
			continue
		}
		line = strings.TrimPrefix(line, "module ")
		return strings.TrimSpace(line)
	}
	if err := scanner.Err(); err != nil {
		panic("read go mod file fail! " + err.Error())
	}
	return ""
}

// checkControllerStatus 检查 controller 文件增删改状态（不提前落盘，避免代码生成失败后误跳过）
func checkControllerStatus(controllerStatusPath, controllerPath string) (bool, map[string]int64) {
	changed := false
	controllerStatusFilePath := filepath.Join(controllerStatusPath, controllerStatusTmpFileName)
	oldMap := make(map[string]int64)
	if !file.ExistFile(controllerStatusFilePath) {
		changed = true
	} else {
		tmpContent, err := os.ReadFile(controllerStatusFilePath)
		if err != nil {
			changed = true
		} else if err := json.FromJson(string(tmpContent), &oldMap); err != nil {
			changed = true
		}
	}

	files, err := file.GetDirSon(controllerPath)
	if err != nil {
		return true, oldMap
	}
	newMap := make(map[string]int64)
	for _, v := range files {
		if v.IsDir() || !strings.HasSuffix(strings.ToLower(v.Name()), "controller.go") {
			continue
		}
		newMap[v.Name()] = v.ModTime().Unix()
	}

	if !changed {
		if len(newMap) != len(oldMap) {
			changed = true
		} else {
			for name, modTime := range newMap {
				if oldTime, ok := oldMap[name]; !ok || oldTime != modTime {
					changed = true
					break
				}
			}
		}
	}
	return changed, newMap
}

func saveControllerStatus(controllerStatusPath string, statusMap map[string]int64) error {
	controllerStatusFilePath := filepath.Join(controllerStatusPath, controllerStatusTmpFileName)
	return file.WriteFile(controllerStatusFilePath, json.ToJsonIgnoreError(statusMap))
}
