package api

import "net/http"

// APIError 携带 HTTP 状态码的业务错误，由 Handle 统一处理。
type APIError struct {
	Status int
	Msg    string
}

func (e *APIError) Error() string { return e.Msg }

func ErrBadRequest(msg string) *APIError { return &APIError{Status: http.StatusBadRequest, Msg: msg} }
func ErrUnauthorized(msg string) *APIError {
	return &APIError{Status: http.StatusUnauthorized, Msg: msg}
}
func ErrNotFound(msg string) *APIError  { return &APIError{Status: http.StatusNotFound, Msg: msg} }
func ErrForbidden(msg string) *APIError { return &APIError{Status: http.StatusForbidden, Msg: msg} }
func ErrInternal(msg string) *APIError {
	return &APIError{Status: http.StatusInternalServerError, Msg: msg}
}
func ErrConflict(msg string) *APIError { return &APIError{Status: http.StatusConflict, Msg: msg} }
