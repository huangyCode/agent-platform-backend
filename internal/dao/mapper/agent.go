package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

// AgentMapper 智能体（ap_agent）。绑定的工具/MCP/技能不在这张表上，
// 见 AgentCapabilityMapper（ap_agent_capability）。
type AgentMapper struct {
	db *gorm.DB
}

func NewAgentMapper(db *gorm.DB) *AgentMapper {
	return &AgentMapper{db: db}
}

// AgentPageCondition 智能体分页的查询条件，零值表示不过滤。
//
// Status 的零值 "" 不是合法状态，用普通字段就够；如果某个条件的零值本身合法，那个字段
// 必须用指针，否则「不过滤」和「筛零值」永远分不开。判据是：零值是不是这一列的合法取值。
type AgentPageCondition struct {
	Search string // 按名称 + 描述模糊，对齐前端 agentService.list 的 search 语义
	Status string
	Paging
}

func (c AgentPageCondition) where(db *gorm.DB) *gorm.DB {
	if c.Search != "" {
		like := "%" + c.Search + "%"
		db = db.Where("name LIKE ? OR description LIKE ?", like, like)
	}
	if c.Status != "" {
		db = db.Where("status = ?", c.Status)
	}
	return db
}

// FindPage 分页查智能体。**过滤与翻页都下推到 SQL**——查全量再在内存里切片，
// 页码算出来是错的，而且每翻一页都把全表拉一遍。
func (m *AgentMapper) FindPage(ctx context.Context, c AgentPageCondition) ([]entity.Agent, int64, error) {
	build := func() *gorm.DB { return c.where(conn(m.db, ctx).Model(&entity.Agent{})) }

	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// Order 放在 Count 之后：部分数据库对 SELECT count(*) ... ORDER BY 会报错。
	var list []entity.Agent
	err := c.scope(build().Order("created_at desc")).Find(&list).Error
	return list, total, err
}

// FindByNo 按业务编号查单条，查不到返回 (nil, nil)——「没有这个智能体」是业务分支，
// 不是数据库错误，由 service 决定回 404 还是别的什么。
func (m *AgentMapper) FindByNo(ctx context.Context, agentNo string) (*entity.Agent, error) {
	var row entity.Agent
	err := conn(m.db, ctx).Where("agent_no = ?", agentNo).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (m *AgentMapper) Create(ctx context.Context, row *entity.Agent) error {
	return conn(m.db, ctx).Create(row).Error
}

func (m *AgentMapper) UpdateByNo(ctx context.Context, agentNo string, fields map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Agent{}).
		Where("agent_no = ?", agentNo).Updates(fields).Error
}

func (m *AgentMapper) DeleteByNo(ctx context.Context, agentNo string) error {
	return conn(m.db, ctx).Where("agent_no = ?", agentNo).Delete(&entity.Agent{}).Error
}

// CountByModelNo 有多少个智能体把这个模型设成了默认模型（ap_agent.model_no）。
// ModelService 删除模型前用它做引用检查。
//
// ⚠ 没走索引：ap_agent 上没有 model_no 的索引。智能体总量是「平台上注册了多少个智能体」
// 这个量级，删模型又是低频操作，先这么用；等 ap_agent 上千行再补索引。
func (m *AgentMapper) CountByModelNo(ctx context.Context, modelNo string) (int64, error) {
	var total int64
	err := conn(m.db, ctx).Model(&entity.Agent{}).
		Where("model_no = ?", modelNo).Count(&total).Error
	return total, err
}
