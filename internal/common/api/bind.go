package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// 绑参 + 校验 + 响应包装收在注册这一层，controller 因此只剩「收 Req、给 Resp」。
// 用法与取舍见 docs/开发规范/后端Go开发规范.md §五。

// Defaulter 让 Req 声明「绑完参之后要怎么规整」，由 bound 自动调用。
// 内嵌 PageQueryReq 即白拿分页规整。
type Defaulter interface {
	SetDefaults()
}

// Query 绑定「路径参数 + query」，用于 GET / DELETE。
func Query[R, T any](h func(*gin.Context, R) (T, error)) gin.HandlerFunc {
	return bound(h, BindQuery)
}

// Body 绑定「路径参数 + JSON body」，用于 POST / PUT。
func Body[R, T any](h func(*gin.Context, R) (T, error)) gin.HandlerFunc {
	return bound(h, BindJSON)
}

// bound 是 Query / Body 的公共骨架：绑参 → 调 handler → 写响应。
func bound[R, T any](h func(*gin.Context, R) (T, error), bind func(*gin.Context, any) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 每个请求一份。提到闭包外面就是 data race。
		var r R
		if err := bind(c, &r); err != nil {
			writeError(c, err)
			return
		}
		// 规整在校验之后：反过来的话，被规整过的值就绕过校验了。
		if d, ok := any(&r).(Defaulter); ok {
			d.SetDefaults()
		}
		data, err := h(c, r)
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, OK(data))
	}
}

// BindQuery 绑定路径参数 + query，最后统一校验。
func BindQuery(c *gin.Context, r any) error {
	if err := mapURIParams(c, r); err != nil {
		return ErrBadRequest(err.Error())
	}
	// ShouldBindQuery 填完 form 字段后会跑一次 validator，此时结构体已经完整。
	if err := c.ShouldBindQuery(r); err != nil {
		return ErrBadRequest(err.Error())
	}
	return nil
}

// BindJSON 绑定路径参数 + JSON body，最后统一校验。
func BindJSON(c *gin.Context, r any) error {
	if err := mapURIParams(c, r); err != nil {
		return ErrBadRequest(err.Error())
	}
	if err := c.ShouldBindJSON(r); err != nil {
		return ErrBadRequest(err.Error())
	}
	return nil
}

// mapURIParams 把路径参数填进 uri 字段，只填值不校验。
//
// ⚠ 不能用 c.ShouldBindUri：它填完就立刻校验整个结构体，而那一刻 query/body 还是空的，
// 于是标了 required 的 query 字段会在这一步被误判成缺参数。
func mapURIParams(c *gin.Context, r any) error {
	if len(c.Params) == 0 {
		return nil
	}
	m := make(map[string][]string, len(c.Params))
	for _, p := range c.Params {
		m[p.Key] = []string{p.Value}
	}
	return binding.MapFormWithTag(r, m, "uri")
}
