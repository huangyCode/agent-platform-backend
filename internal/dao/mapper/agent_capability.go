package mapper

import (
	"context"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

// AgentCapabilityMapper 智能体-能力绑定关系（ap_agent_capability）。
//
// CountByRef 是反查：能力域（模型 / 工具 / 技能）删除前要知道「还有没有智能体绑着我」。
// 其余四个方法是 agent CRUD 改造（entity.Agent → 表 ap_agent）补的正查/写入：
// 网关侧另有一份只读的 GatewayMapper.FindCapabilities，查询语义必须保持一致，
// 改这边时留意那边要不要跟着改。
type AgentCapabilityMapper struct {
	db *gorm.DB
}

func NewAgentCapabilityMapper(db *gorm.DB) *AgentCapabilityMapper {
	return &AgentCapabilityMapper{db: db}
}

// CountByRef 反查：有多少条绑定指向这个能力。走 idx_ap_agent_capability_ref_type_ref_no。
//
// 只回条数不回行：调用方要的是「能不能删」这个是非题，把行捞上来只会诱导上层去拼
// 「被 xx、yy 引用」的文案，而那需要再查一遍 ap_agent 拿名字。
func (m *AgentCapabilityMapper) CountByRef(ctx context.Context, refType, refNo string) (int64, error) {
	var total int64
	err := conn(m.db, ctx).Model(&entity.AgentCapability{}).
		Where("ref_type = ? AND ref_no = ?", refType, refNo).Count(&total).Error
	return total, err
}

// FindByAgentNo 查一个智能体的全部能力绑定，详情/编辑回显用。
func (m *AgentCapabilityMapper) FindByAgentNo(ctx context.Context, agentNo string) ([]entity.AgentCapability, error) {
	var list []entity.AgentCapability
	err := conn(m.db, ctx).Where("agent_no = ?", agentNo).Order("id asc").Find(&list).Error
	return list, err
}

// FindByAgentNos 批量查多个智能体的能力绑定，列表页用它——逐行查库是 N+1，
// 列表接口一定会撑爆连接池。调用方按 AgentNo 自己分组。
func (m *AgentCapabilityMapper) FindByAgentNos(ctx context.Context, agentNos []string) ([]entity.AgentCapability, error) {
	if len(agentNos) == 0 {
		return nil, nil
	}
	var list []entity.AgentCapability
	err := conn(m.db, ctx).Where("agent_no IN ?", agentNos).Order("id asc").Find(&list).Error
	return list, err
}

// ReplaceByAgentNo 整体替换一个智能体的能力绑定：先删后插。**不是增量 patch**——
// 前端每次提交的都是"这个智能体现在完整的绑定清单"，语义同
// SkillRequirementMapper.ReplaceBySkillVersion。
func (m *AgentCapabilityMapper) ReplaceByAgentNo(ctx context.Context, agentNo string, rows []entity.AgentCapability) error {
	if err := conn(m.db, ctx).Where("agent_no = ?", agentNo).
		Delete(&entity.AgentCapability{}).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return conn(m.db, ctx).Create(&rows).Error
}

// DeleteByAgentNo 删除一个智能体的全部能力绑定，智能体整体删除时同事务调用。
func (m *AgentCapabilityMapper) DeleteByAgentNo(ctx context.Context, agentNo string) error {
	return conn(m.db, ctx).Where("agent_no = ?", agentNo).Delete(&entity.AgentCapability{}).Error
}
