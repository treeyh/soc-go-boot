package exception

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/treeyh/soc-go-boot/controller"
	"github.com/treeyh/soc-go-common/core/errors"
	"github.com/treeyh/soc-go-common/core/logger"
)

var (
	log = logger.Logger()
)

func SetUp() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				if err == http.ErrAbortHandler {
					panic(err)
				}
				DebugStack := fmt.Sprintf("%v \t", err)
				for _, v := range strings.Split(string(debug.Stack()), "\n") {
					DebugStack += v + ";"
				}

				log.ErrorCtx(c.Request.Context(), DebugStack)

				if !c.Writer.Written() {
					controller.FailJson(c, errors.NewAppError(errors.SystemErr))
				}
				c.Abort()
				return
			}
		}()
		c.Next()
	}
}
