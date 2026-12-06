package limiter

import (
	"github.com/gin-gonic/gin"
	"github.com/treeyh/soc-go-boot/controller"
	"github.com/treeyh/soc-go-common/core/errors"
	"github.com/treeyh/soc-go-common/core/logger"
	"golang.org/x/time/rate"
)

func SetUp(maxBurstSize int) gin.HandlerFunc {
	if maxBurstSize <= 0 {
		maxBurstSize = 1
	}
	limiter := rate.NewLimiter(rate.Limit(maxBurstSize), maxBurstSize)
	return func(c *gin.Context) {
		if limiter.Allow() {
			c.Next()
			return
		}
		logger.Logger().Error("Too many requests . ")
		controller.Json(c, 200, errors.LimitExceed.Code(), errors.LimitExceed.Message(), nil)
		c.Abort()
		return
	}
}
