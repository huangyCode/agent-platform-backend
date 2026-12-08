package resp

// 本文件是 tool 资源的全部 HTTP 出参：共用的 ToolResp 与分页别名 ToolPage。

// ToolResp 工具。Detail / Create / Update / StatusUpdate 以及列表行共用同一个类型——
// 理由见 model/dto/tool.go 里 ToolOut 的注释。
type ToolResp struct {
	ToolNo      string `json:"toolNo"`
	Name        string `json:"name"`
	Endpoint    string `json:"endpoint"`
	ParamSchema string `json:"paramSchema"`
	Description string `json:"description"`
	Sandbox     bool   `json:"sandbox"`
	Image       string `json:"image"`
	SideEffect  bool   `json:"sideEffect"`
	ToolType    string `json:"toolType"`
	Status      string `json:"status"`
	CreatedBy   string `json:"createdBy"`
	CreatedAt   string `json:"createdAt"`
}

// ToolPage 分页后的工具列表。列表行就是 ToolResp，见上面 ToolResp 的注释。
type ToolPage = PageResp[ToolResp]
