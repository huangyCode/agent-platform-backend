package dto

import (
	"time"

	"backend/internal/dao/entity"
)

// 本文件是 agent 资源的全部 service 出入参。开头是五个操作共用的 AgentOut，
// 其后按接口注册顺序排列各操作的 In：Page / Detail / Create / Update / Delete /
// StatusUpdate / Copy，In 与它专属的 Out 相邻。

// AgentOut 智能体的完整状态，Detail / Create / Update / Copy / StatusUpdate 五个操作共用。
//
// ⚠ **这是 §三「每个接口一套，不共用」的一处刻意例外**：前端（agent-platform-frontend/
// src/service/agent.ts）本来就只声明了一个 `Agent` 接口，get/create/update/copy 全部
// 复用它——不是我们偷懒少写了四个类型，是这五个接口在真实契约里就该长一个样子（"写操作
// 返回当前资源的完整表示"，同 REST 的 PUT/POST 回显资源那套惯例）。这里共用不会引入
// §三 警告的那种耦合风险：耦合风险来自"以后详情页想加个字段，会连带撑大列表页"，
// 而这五个操作本来就该看到同一份数据，加字段就是五处一起加，不存在"谁不该要这个字段"
// 的问题。列表接口的行类型不复用这个——AgentPageItemOut 单独declare，即使目前字段
// 碰巧长得一样，那是巧合不是设计，见下面 AgentPageOut 的注释。
type AgentOut struct {
	AgentNo      string
	Name         string
	Description  string
	Token        string
	SystemPrompt string
	ModelNo      string
	Tools        []AgentToolOut
	McpNos       []string
	Skills       []AgentSkillOut
	MultiAgent   bool
	SubAgentNos  []string
	// ThinkingMode 思考过程开关，枚举见 entity.Agent.ThinkingMode。
	ThinkingMode   string
	PermissionMode string
	ContextMode    string
	Status         string
	CreatedBy      string
	CreatedAt      time.Time
}

type AgentToolOut struct {
	ToolNo      string
	Name        string
	Description string
	Endpoint    string
	Sandbox     bool
	Status      string
}

type AgentSkillOut struct {
	SkillNo       string
	Version       string
	Name          string
	Description   string
	Status        string
	LatestVersion string
	Requires      []SkillRequirementOut
}

// AgentPageIn 智能体分页入参。
type AgentPageIn struct {
	Search   string
	Status   string
	PageNum  int
	PageSize int
}

// AgentPageOut 分页出参。多返回一个统计字段时签名不变，调用方不用改——
// 这是出参也用结构体而不是 ([]Item, int64, error) 的理由。
//
// Items 用的是 AgentOut，不是一个单独的 "AgentPageItemOut"——理由见上面 AgentOut
// 的注释：前端的列表接口和详情接口本来就吃同一个 Agent 类型。
type AgentPageOut struct {
	Items []AgentOut
	Total int64
}

// AgentDetailIn 详情入参。
type AgentDetailIn struct {
	AgentNo string
}

// AgentCreateIn 新建入参。
type AgentCreateIn struct {
	Name           string
	Description    string
	SystemPrompt   string
	ModelNo        string
	ToolNos        []string
	McpNos         []string
	Skills         []entity.AgentSkill
	MultiAgent     bool
	SubAgentNos    []string
	ThinkingMode   string
	PermissionMode string
	ContextMode    string
	CreatedBy      string
}

// AgentUpdateIn 编辑入参。出参复用 AgentOut——更新后把最新状态回显给调用方，
// 理由见上面 AgentOut 的注释。
type AgentUpdateIn struct {
	AgentNo        string
	Name           string
	Description    string
	SystemPrompt   string
	ModelNo        string
	ToolNos        []string
	McpNos         []string
	Skills         []entity.AgentSkill
	MultiAgent     bool
	SubAgentNos    []string
	ThinkingMode   string
	PermissionMode string
	ContextMode    string
}

// AgentDeleteIn 删除入参。
type AgentDeleteIn struct {
	AgentNo string
}

// AgentStatusUpdateIn 启动 / 停止入参。出参复用 AgentOut。
type AgentStatusUpdateIn struct {
	AgentNo string
	Status  string
}

// AgentCopyIn 复制入参。出参复用 AgentOut——返回新建出来的那一份。
type AgentCopyIn struct {
	AgentNo string
}
