package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"backend/internal/dao/entity"
)

// GatewayMapper 网关执行链路需要的只读查询，全部打在能力层负责人建的 ap_* 表上
// （表结构见 sql/init/01-建表.sql）。能力层负责人做 CRUD 域时各建各的 mapper，
// 这里的方法保留或搬走都行，但**查询语义不能变**（enabled 过滤在 SQL 里做）。
type GatewayMapper struct {
	db *gorm.DB
}

func NewGatewayMapper(db *gorm.DB) *GatewayMapper {
	return &GatewayMapper{db: db}
}

// FindAgentByNo 按业务编号查智能体（ap_agent），查不到返回 (nil, nil)。
func (m *GatewayMapper) FindAgentByNo(ctx context.Context, agentNo string) (*entity.Agent, error) {
	var row entity.Agent
	err := m.db.WithContext(ctx).Where("agent_no = ?", agentNo).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindAgentByToken 按调用凭证查智能体（OpenAI 式鉴权：Authorization: Bearer <token>）。
// token 与智能体一一对应（创建时生成，见 entity.Agent.Token 的注释），查不到返回 (nil, nil)。
func (m *GatewayMapper) FindAgentByToken(ctx context.Context, token string) (*entity.Agent, error) {
	var row entity.Agent
	err := m.db.WithContext(ctx).Where("token = ?", token).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindCapabilities 查一个智能体的全部能力绑定（ap_agent_capability），由 service 按 ref_type 分拣。
// 按 id 升序 = 绑定写入顺序（ReplaceByAgentNo 按表单顺序批量插入）——快照里工具/技能的
// 顺序要和页面上绑定的顺序一致，不加 ORDER BY 的话行序由存储引擎决定，是不可靠的。
func (m *GatewayMapper) FindCapabilities(ctx context.Context, agentNo string) ([]entity.AgentCapability, error) {
	var rows []entity.AgentCapability
	err := m.db.WithContext(ctx).Where("agent_no = ?", agentNo).Order("id asc").Find(&rows).Error
	return rows, err
}

// FindEnabledModelByName 按请求里的 model 字段查启用的模型，查不到返回 (nil, nil)。
// 平台内模型名、供应商侧模型 ID、模型编号三者都能命中（调用方常直接写 qwen3:14b 这种供应商名），
// 同时命中多行时平台名优先、其次编号、最后供应商名。
func (m *GatewayMapper) FindEnabledModelByName(ctx context.Context, name string) (*entity.Model, error) {
	return m.oneModel(m.db.WithContext(ctx).
		Where("(name = ? OR model_no = ? OR model_id = ?) AND status = ?", name, name, name, "enabled").
		Order(clause.Expr{SQL: "CASE WHEN name = ? THEN 0 WHEN model_no = ? THEN 1 ELSE 2 END, id ASC",
			Vars: []any{name, name}, WithoutParentheses: true}))
}

// FindEnabledModelByNo 按业务编号查启用的模型，查不到返回 (nil, nil)。
func (m *GatewayMapper) FindEnabledModelByNo(ctx context.Context, modelNo string) (*entity.Model, error) {
	return m.oneModel(m.db.WithContext(ctx).Where("model_no = ? AND status = ?", modelNo, "enabled"))
}

// FindDefaultModel 查平台默认模型（启用的），查不到返回 (nil, nil)。
func (m *GatewayMapper) FindDefaultModel(ctx context.Context) (*entity.Model, error) {
	return m.oneModel(m.db.WithContext(ctx).Where("is_default = ? AND status = ?", true, "enabled"))
}

// FindVisionModel 一个启用且能看图的模型（默认模型优先）。没有返回 nil。
func (m *GatewayMapper) FindVisionModel(ctx context.Context) (*entity.Model, error) {
	return m.oneModel(m.db.WithContext(ctx).Where("supports_vision = ? AND status = ?", true, "enabled").
		Order("is_default DESC, id ASC"))
}

func (m *GatewayMapper) oneModel(db *gorm.DB) (*entity.Model, error) {
	var row entity.Model
	err := db.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindEnabledToolsByNos 按业务编号批量查启用的工具。查回来的条数可以比传入少
// （被禁用/被删的引用直接不出现），由 service 决定要不要把缺失当错误。
func (m *GatewayMapper) FindEnabledToolsByNos(ctx context.Context, toolNos []string) ([]entity.Tool, error) {
	if len(toolNos) == 0 {
		return nil, nil
	}
	var rows []entity.Tool
	err := m.db.WithContext(ctx).
		Where("tool_no IN ? AND status = ?", toolNos, "enabled").
		Find(&rows).Error
	return rows, err
}

// FindEnabledMcpsByNos 按业务编号批量查启用的 MCP Server。查回来的条数可以比传入少
// （被禁用/被删的引用直接不出现），由 service 决定要不要把缺失当错误。
func (m *GatewayMapper) FindEnabledMcpsByNos(ctx context.Context, mcpNos []string) ([]entity.Mcp, error) {
	if len(mcpNos) == 0 {
		return nil, nil
	}
	var rows []entity.Mcp
	err := m.db.WithContext(ctx).
		Where("mcp_no IN ? AND status = ?", mcpNos, "enabled").
		Find(&rows).Error
	return rows, err
}

// ⚠ 这里原来还有一个 FindEnabledMcps（全量启用的 MCP，给临时挂在网关上的
// GET /mcp/enabled 用）。MCP 正式域落地后那个读取面搬去了 McpMapper.FindByStatus，
// 这个方法没有调用方了，一并删掉——网关只留编译真正要用的按编号批量查。

// FindEnabledSkillsByNos 按业务编号批量查启用的技能。同一个 skill_no 可能有多个版本
// （ap_skill 的唯一键是 skill_no+version），按 id 升序返回，service 取每个编号的最新一行。
// 查全部列（entity.Skill 的字段即选择列），object_key / content_sha256 / size_bytes
// 一并带出——快照按 object_key 是否非空决定下发提货单还是正文回退（service/gateway.go）。
func (m *GatewayMapper) FindEnabledSkillsByNos(ctx context.Context, skillNos []string) ([]entity.Skill, error) {
	if len(skillNos) == 0 {
		return nil, nil
	}
	var rows []entity.Skill
	err := m.db.WithContext(ctx).
		Where("skill_no IN ? AND status = ?", skillNos, "enabled").
		Order("id asc").
		Find(&rows).Error
	return rows, err
}
