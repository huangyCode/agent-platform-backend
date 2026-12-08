// Package req 定义所有 HTTP 请求体结构，**一个资源一个文件**（agent.go、tool.go），
// 该资源全部接口的入参都在里面，按接口注册顺序排列；跨资源共用的基础结构体
// （如本文件的 PageQueryReq）单独成文件，被其它请求结构体内嵌，不重复定义。
package req

// PageQueryReq 分页查询参数，pageNum 从 1 开始。
//
// ⚠ 查询参数叫 `pageNum` 不是 `page`：对齐 agent-platform-frontend 的
// `agentService.list(pageNum, pageSize, ...)` 调用形状——前端已经按这个键名写好了，
// 后端跟着改，不是内部风格选择。
type PageQueryReq struct {
	PageNum  int `form:"pageNum,default=1"`
	PageSize int `form:"pageSize,default=20"`
}

// SetDefaults 就地校正 pageNum/pageSize：pageNum 最小 1，pageSize 默认 20、上限 100。
//
// 实现 commonapi.Defaulter，**绑参之后由 commonapi.Query / Body 自动调用**——
// 任何内嵌了 PageQueryReq 的 Req 都白拿这个能力，biz 直接读 r.PageNum / r.PageSize 即可。
//
// 指针接收者，因为它要改自己。值接收者改的是副本，调了等于没调。
func (q *PageQueryReq) SetDefaults() {
	if q.PageNum < 1 {
		q.PageNum = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}
}
