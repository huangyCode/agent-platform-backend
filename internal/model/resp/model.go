package resp

// 本文件是 model 资源的全部 HTTP 出参：共用的 ModelResp 与分页别名 ModelPage。

// ModelResp 模型。Detail / Create / Update / StatusUpdate / SetDefault 以及列表行共用
// 同一个类型——理由见 model/dto/model.go 里 ModelOut 的注释。
//
// ⚠ **没有 apiKey，只有 apiKeyMasked**。明文密钥只存库，任何接口都不回显；前端
// （src/service/model.ts 的 Model）声明的也只有掩码这一个字段。加回明文字段等于把平台上
// 所有模型的密钥挂在一个带列表权限的接口上，一次越权就全漏。
type ModelResp struct {
	ModelNo        string `json:"modelNo"`
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	ModelID        string `json:"modelId"`
	Endpoint       string `json:"endpoint"`
	ApiKeyMasked   string `json:"apiKeyMasked"`
	ContextWindow  int    `json:"contextWindow"`
	SupportsTools  bool   `json:"supportsTools"`
	SupportsVision bool   `json:"supportsVision"`
	IsDefault      bool   `json:"isDefault"`
	Description    string `json:"description"`
	Status         string `json:"status"`
	CreatedBy      string `json:"createdBy"`
	CreatedAt      string `json:"createdAt"`
}

// ModelPage 分页后的模型列表。列表行就是 ModelResp，见上面 ModelResp 的注释。
type ModelPage = PageResp[ModelResp]
