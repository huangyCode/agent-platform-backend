package dto

import "time"

// 本文件是 model 资源的全部 service 出入参。开头是各操作共用的 ModelOut，其后按接口
// 注册顺序排列各操作的 In：Page / Detail / Create / Update / Delete / StatusUpdate /
// SetDefault，In 与它专属的 Out 相邻。
//
// 少一个 EnabledList（GET /model/enabled）不是漏写：它没有请求参数，也没有自己的出参
// 结构体——service 直接返回 []ModelOut。

// ModelOut 模型的完整状态，Detail / Create / Update / StatusUpdate / SetDefault 共用。
//
// 同 ToolOut，这是 §三「每个接口一套，不共用」的一处刻意例外：前端
// （src/service/model.ts）只声明了一个 Model 接口，这几个操作在真实契约里返回的就是同一
// 种形状（"写操作返回当前资源的完整表示"）。列表行也是它。
//
// ⚠ **字段叫 ApiKeyMasked，不是 ApiKey**。掩码在 service 里就做掉，明文不出 entity 那一层——
// 领域视图里放明文的话，哪天谁在 convert 里补一个同名字段，密钥就顺着 JSON 出去了，
// 而 bean 的同名直拷不会给任何提示。
type ModelOut struct {
	ModelNo        string
	Name           string
	Provider       string
	ModelID        string
	Endpoint       string
	ApiKeyMasked   string
	ContextWindow  int
	SupportsTools  bool
	SupportsVision bool
	IsDefault      bool
	Description    string
	Status         string
	CreatedBy      string
	CreatedAt      time.Time
}

// ModelPageIn 模型分页入参。
type ModelPageIn struct {
	Search   string
	Status   string
	PageNum  int
	PageSize int
}

// ModelPageOut 分页出参。用结构体而不是 ([]Item, int64, error) 的理由见 ToolPageOut。
type ModelPageOut struct {
	Items []ModelOut
	Total int64
}

// ModelDetailIn 详情入参。
type ModelDetailIn struct {
	ModelNo string
}

// ModelCreateIn 新建入参。ApiKey 是明文，只在 service 里落库，不进任何 Out。
type ModelCreateIn struct {
	Name           string
	Provider       string
	ModelID        string
	Endpoint       string
	ApiKey         string
	ContextWindow  int
	SupportsTools  bool
	SupportsVision bool
	Description    string
	CreatedBy      string
}

// ModelUpdateIn 编辑入参。出参复用 ModelOut。
// ApiKey 空串 = 不修改（不是"改成空"）——理由见 req.ModelUpdateReq。
type ModelUpdateIn struct {
	ModelNo        string
	Name           string
	Provider       string
	ModelID        string
	Endpoint       string
	ApiKey         string
	ContextWindow  int
	SupportsTools  bool
	SupportsVision bool
	Description    string
}

// ModelDeleteIn 删除入参。
type ModelDeleteIn struct {
	ModelNo string
}

// ModelStatusUpdateIn 启用 / 禁用入参。出参复用 ModelOut。
type ModelStatusUpdateIn struct {
	ModelNo string
	Status  string
}

// ModelSetDefaultIn 设为平台默认入参。出参复用 ModelOut。
type ModelSetDefaultIn struct {
	ModelNo string
}
