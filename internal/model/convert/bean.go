package convert

import (
	"time"

	"backend/internal/util/bean"
)

// timeLayout 领域时间统一按 RFC3339（ISO 8601）出到响应，如 "2026-08-07T10:15:00+08:00"。
// 对齐 agent-platform-frontend 的 Agent.createdAt 格式——那边是 JS/TS 前端，`new Date(s)`
// 原生认 ISO 8601，用空格分隔的 "2006-01-02 15:04:05" 反而要它自己写解析。
// 前端不做时区换算，后端出什么显示什么。
const timeLayout = time.RFC3339

// copier 转不动 time.Time → string（不是可转换类型），**不注册的话这类字段会被静默跳过、
// 留个空串**——这是 bean 反射拷贝最容易踩的坑，注册在这里一次，全项目生效。
func init() {
	bean.Register(fmtTime)
	bean.Register(func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return fmtTime(*t)
	})
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(timeLayout)
}
