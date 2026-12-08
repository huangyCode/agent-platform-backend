package req

// 本文件是 model 资源的全部 HTTP 入参，按接口注册顺序排列：
// Page / Detail / Create / Update / Delete / StatusUpdate / SetDefault。
//
// 少一个 EnabledList（GET /model/enabled）不是漏写：它没有请求参数，注册时用的是
// commonapi.Data，没有对应的 Req 类型。

// ModelPageReq 模型列表分页。
type ModelPageReq struct {
	PageQueryReq
	Search string `form:"search"`
	Status string `form:"status" binding:"omitempty,oneof=enabled disabled"`
}

// ModelDetailReq 模型详情。路径参数是业务编号，不是自增 id。
type ModelDetailReq struct {
	No string `uri:"no" binding:"required"`
}

// ModelCreateReq 新建模型，对齐前端的 ModelInput（src/service/model.ts）。建出来默认可用。
//
// ApiKey 是这里唯一一个**只进不出**的字段：明文存库，任何查询接口都只回掩码尾号。
// 新建必填——没有密钥的模型转发出去必然 401，注册它没有意义。
type ModelCreateReq struct {
	Name           string `json:"name" binding:"required,max=191"`
	Provider       string `json:"provider" binding:"required,oneof=anthropic openai custom"`
	ModelID        string `json:"modelId" binding:"required,max=191"`
	Endpoint       string `json:"endpoint" binding:"required,max=512"`
	ApiKey         string `json:"apiKey" binding:"required,max=512"`
	ContextWindow  int    `json:"contextWindow" binding:"gte=0"`
	SupportsTools  bool   `json:"supportsTools"`
	SupportsVision bool   `json:"supportsVision"`
	Description    string `json:"description" binding:"max=512"`
}

// ModelUpdateReq 编辑模型。**原地生效**，改完立刻就是网关下次转发时用的接入信息。
// 没有 CreatedBy：创建人不随编辑变化。也没有 IsDefault / Status：那两个各有自己的接口。
//
// ⚠ ApiKey 在这里**没有 required**，和新建不一样：留空表示不修改，沿用库里那把。
// 前端表单永远拿不到明文（只有掩码），不给这条路的话每次改个描述都要重填密钥。
type ModelUpdateReq struct {
	No             string `uri:"no" binding:"required"`
	Name           string `json:"name" binding:"required,max=191"`
	Provider       string `json:"provider" binding:"required,oneof=anthropic openai custom"`
	ModelID        string `json:"modelId" binding:"required,max=191"`
	Endpoint       string `json:"endpoint" binding:"required,max=512"`
	ApiKey         string `json:"apiKey" binding:"max=512"`
	ContextWindow  int    `json:"contextWindow" binding:"gte=0"`
	SupportsTools  bool   `json:"supportsTools"`
	SupportsVision bool   `json:"supportsVision"`
	Description    string `json:"description" binding:"max=512"`
}

// ModelDeleteReq 删除模型。
type ModelDeleteReq struct {
	No string `uri:"no" binding:"required"`
}

// ModelStatusUpdateReq 启用 / 禁用模型。
type ModelStatusUpdateReq struct {
	No     string `uri:"no" binding:"required"`
	Status string `json:"status" binding:"required,oneof=enabled disabled"`
}

// ModelSetDefaultReq 设为平台默认模型。
//
// 没有请求体：这个操作只有"设成默认"一个方向，没有"取消默认"——平台任何时候都该有一个
// 默认模型，取消等于把网关的第三级兜底抽掉。要换默认就去把另一个设成默认。
type ModelSetDefaultReq struct {
	No string `uri:"no" binding:"required"`
}
