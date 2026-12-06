package validate

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type sampleValidateReq struct {
	Name string `validate:"required"`
	Age  int    `validate:"gte=1"`
}

func TestValidateObjectNonStructAndNilNoPanic(t *testing.T) {
	// 1. nil、nil 结构体指针、非结构体入参不应因 unchecked type assertion 触发 panic
	var nilPtr *sampleValidateReq
	for _, input := range []interface{}{nil, nilPtr, "plain-string", 123, []string{"a"}} {
		assert.NotPanics(t, func() {
			msg := ValidateObject(input)
			assert.NotEmpty(t, msg)
		})
	}

	// 2. 合法结构体通过校验，非法结构体返回中文提示
	assert.Equal(t, "", ValidateObject(&sampleValidateReq{Name: "alice", Age: 18}))
	errMsg := ValidateObject(&sampleValidateReq{Name: "", Age: 0})
	assert.NotEmpty(t, errMsg)

	// 3. checkEmailHost 必须校验以 @email.com 结尾，拒绝后缀伪造
	type emailReq struct {
		Email string `validate:"checkEmailHost"`
	}
	assert.Equal(t, "", ValidateObject(&emailReq{Email: "alice@email.com"}))
	assert.NotEmpty(t, ValidateObject(&emailReq{Email: "alice@email.com.evil.org"}))
}
