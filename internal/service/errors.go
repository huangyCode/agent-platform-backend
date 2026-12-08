package service

import (
	"fmt"
	"net/http"
)

// StatusError 是自带 HTTP 状态码的业务错误。
//
// 不标状态码的错误会走 writeError 的兜底分支变成 500——用户填错原密码看到的会是
// 「服务器错误」。实现 commonapi.StatusError（隐式，service 不 import api 包）。
type StatusError struct {
	Status int
	Msg    string
}

func (e *StatusError) Error() string   { return e.Msg }
func (e *StatusError) HTTPStatus() int { return e.Status }

// ErrInvalid 入参有问题，用户改一下就能过。
func ErrInvalid(format string, a ...any) error {
	return &StatusError{Status: http.StatusBadRequest, Msg: fmt.Sprintf(format, a...)}
}

// ErrUnauthorized 身份或口令没通过校验。
func ErrUnauthorized(format string, a ...any) error {
	return &StatusError{Status: http.StatusUnauthorized, Msg: fmt.Sprintf(format, a...)}
}

// ErrNotFound 目标不存在。
func ErrNotFound(format string, a ...any) error {
	return &StatusError{Status: http.StatusNotFound, Msg: fmt.Sprintf(format, a...)}
}

// ErrConflict 与现状冲突（重名、当前状态不允许这个动作）。
func ErrConflict(format string, a ...any) error {
	return &StatusError{Status: http.StatusConflict, Msg: fmt.Sprintf(format, a...)}
}
