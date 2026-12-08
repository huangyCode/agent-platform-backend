package mapper

import "gorm.io/gorm"

// Paging 是各 Condition 内嵌的翻页参数，页码从 1 开始。
//
// 它不是查询条件，所以不叫 Condition——Condition 结构体描述「筛什么」，Paging 描述
// 「取哪一段」，内嵌进去只是为了每个分页 Condition 不用各写一遍这两个字段。
//
// 页码换偏移量在这一层算：LIMIT/OFFSET 是 SQL 的词汇，service 不该重复这个算术。
//
// 字段叫 PageNum 不叫 Page：跟 req.PageQueryReq / resp.PageResp 对齐（对齐的源头是
// agent-platform-frontend 的查询参数名 `pageNum`），这样 dto → Condition 的 bean 转换
// 能同名直拷，不用为了改个名字专门写 after 回调。
type Paging struct {
	PageNum  int
	PageSize int
}

func (p Paging) scope(db *gorm.DB) *gorm.DB {
	return db.Offset((p.PageNum - 1) * p.PageSize).Limit(p.PageSize)
}
