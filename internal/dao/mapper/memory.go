package mapper

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"backend/internal/dao/entity"
)

// MemoryMapper 长期记忆（ap_memory）与主旨裁决日志（ap_topic_verdict）。
type MemoryMapper struct {
	db *gorm.DB
}

func NewMemoryMapper(db *gorm.DB) *MemoryMapper {
	return &MemoryMapper{db: db}
}

// ListActive 某用户在某智能体下的生效记忆，旧的在前。
func (m *MemoryMapper) ListActive(ctx context.Context, agentNo, userKey string) ([]entity.Memory, error) {
	var list []entity.Memory
	err := conn(m.db, ctx).Where("agent_no = ? AND user_key = ? AND status = 'active'", agentNo, userKey).
		Order("id asc").Find(&list).Error
	return list, err
}

// List 页面用：按智能体（可选用户）列，含已失效的，新的在前。
func (m *MemoryMapper) List(ctx context.Context, agentNo, userKey string, includeInactive bool, limit int) ([]entity.Memory, error) {
	q := conn(m.db, ctx).Where("agent_no = ?", agentNo)
	if userKey != "" {
		q = q.Where("user_key = ?", userKey)
	}
	if !includeInactive {
		q = q.Where("status = 'active'")
	}
	var list []entity.Memory
	err := q.Order("id desc").Limit(limit).Find(&list).Error
	return list, err
}

func (m *MemoryMapper) Create(ctx context.Context, mem *entity.Memory) error {
	return conn(m.db, ctx).Create(mem).Error
}

func (m *MemoryMapper) GetByNo(ctx context.Context, no string) (*entity.Memory, error) {
	var mem entity.Memory
	err := conn(m.db, ctx).Where("memory_no = ?", no).Take(&mem).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	return &mem, err
}

// SetStatus 改状态（软删 / 替换 / 淘汰）。
func (m *MemoryMapper) SetStatus(ctx context.Context, no, status, supersededBy string) error {
	return conn(m.db, ctx).Model(&entity.Memory{}).Where("memory_no = ?", no).
		Updates(map[string]any{"status": status, "superseded_by": supersededBy, "updated_at": time.Now()}).Error
}

// CreateVerdict 同一 run 只记一次。
func (m *MemoryMapper) CreateVerdict(ctx context.Context, v *entity.TopicVerdict) error {
	return conn(m.db, ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(v).Error
}

// ListVerdicts 某会话（或智能体）最近的裁决，新的在前。
func (m *MemoryMapper) ListVerdicts(ctx context.Context, agentNo, conversationNo string, limit int) ([]entity.TopicVerdict, error) {
	q := conn(m.db, ctx).Model(&entity.TopicVerdict{})
	if agentNo != "" {
		q = q.Where("agent_no = ?", agentNo)
	}
	if conversationNo != "" {
		q = q.Where("conversation_no = ?", conversationNo)
	}
	var list []entity.TopicVerdict
	err := q.Order("id desc").Limit(limit).Find(&list).Error
	return list, err
}
