package mapper

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"backend/internal/dao/entity"
)

// ContextShadowMapper 上下文压缩对比记录（ap_context_shadow）。
type ContextShadowMapper struct {
	db *gorm.DB
}

func NewContextShadowMapper(db *gorm.DB) *ContextShadowMapper {
	return &ContextShadowMapper{db: db}
}

// Create 同一 run 重复写忽略。
func (m *ContextShadowMapper) Create(ctx context.Context, r *entity.ContextShadow) error {
	return conn(m.db, ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(r).Error
}

// ListEffective 某智能体最近的有效样本（真发生了压缩：历史轮数 > keepTurns 或有折叠），新的在前。
func (m *ContextShadowMapper) ListEffective(ctx context.Context, agentNo string, keepTurns, limit int) ([]entity.ContextShadow, error) {
	var list []entity.ContextShadow
	err := conn(m.db, ctx).Where("agent_no = ? AND (turns_total > ? OR folded_results > 0)", agentNo, keepTurns).
		Order("id desc").Limit(limit).Find(&list).Error
	return list, err
}
