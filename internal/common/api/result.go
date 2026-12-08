package api

// Result 统一 HTTP 响应包装，对标 Java 的 HttpResult<T>。
type Result[T any] struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data T      `json:"data,omitempty"`
}

func OK[T any](data T) Result[T] {
	return Result[T]{Code: 0, Msg: "ok", Data: data}
}

func Fail(msg string) Result[any] {
	return Result[any]{Code: -1, Msg: msg}
}
