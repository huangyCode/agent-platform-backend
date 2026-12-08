package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// H 是可返回 error 的 handler 函数类型。
//
// ⚠ 迁移期存量。新接口用 Query / Body / Data；H 只留给流式响应、文件下载这类要自己写响应的特例。
type H func(*gin.Context) error

// Handler 是「返回数据」的 handler：成功路径也交给包装器。
// T 是响应体类型而不是 any——签名本身就是这个接口的契约。
type Handler[T any] func(*gin.Context) (T, error)

// Handle 将 H 包装成 gin.HandlerFunc，统一捕获错误并返回 JSON。
func Handle(h H) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := h(c); err != nil {
			writeError(c, err)
		}
	}
}

// Data 将 Handler[T] 包装成 gin.HandlerFunc：成功回 200 + OK(data)，失败走统一错误处理。
// T 由实参推导，注册路由时不用写。
func Data[T any](h Handler[T]) gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := h(c)
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, OK(data))
	}
}

// StatusError 让业务错误自己声明 HTTP 状态码，api 层因此不用反向依赖 service。
type StatusError interface {
	error
	HTTPStatus() int
}

func writeError(c *gin.Context, err error) {
	c.Abort()

	var apiErr *APIError
	if errors.As(err, &apiErr) {
		c.JSON(apiErr.Status, Fail(apiErr.Msg))
		return
	}
	var se StatusError
	if errors.As(err, &se) {
		c.JSON(se.HTTPStatus(), Fail(se.Error()))
		return
	}
	c.JSON(http.StatusInternalServerError, Fail(err.Error()))
}
