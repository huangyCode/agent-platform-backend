package resp

// PageResp 分页响应包装。
type PageResp[T any] struct {
	List      []T   `json:"list"`
	Total     int64 `json:"total"`
	PageNum   int   `json:"pageNum"`
	PageSize  int   `json:"pageSize"`
	PageCount int   `json:"pageCount"`
}

// NewPage 按 total/pageSize 计算 pageCount，统一分页响应的构造方式。
func NewPage[T any](list []T, total int64, pageNum, pageSize int) PageResp[T] {
	pageCount := int((total + int64(pageSize) - 1) / int64(pageSize))
	if pageCount < 1 {
		pageCount = 1
	}
	return PageResp[T]{List: list, Total: total, PageNum: pageNum, PageSize: pageSize, PageCount: pageCount}
}
