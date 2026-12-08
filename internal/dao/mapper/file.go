package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

// FileMapper ap_file 读写。
type FileMapper struct {
	db *gorm.DB
}

func NewFileMapper(db *gorm.DB) *FileMapper { return &FileMapper{db: db} }

func (m *FileMapper) Create(ctx context.Context, f *entity.File) error {
	return conn(m.db, ctx).Create(f).Error
}

// GetByNo 不存在返回 nil。
func (m *FileMapper) GetByNo(ctx context.Context, no string) (*entity.File, error) {
	var f entity.File
	err := conn(m.db, ctx).Where("file_no = ?", no).Take(&f).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &f, err
}

func (m *FileMapper) ListByNos(ctx context.Context, nos []string) ([]entity.File, error) {
	var out []entity.File
	if len(nos) == 0 {
		return out, nil
	}
	err := conn(m.db, ctx).Where("file_no IN ?", nos).Find(&out).Error
	return out, err
}

func (m *FileMapper) DeleteByNo(ctx context.Context, no string) error {
	return conn(m.db, ctx).Where("file_no = ?", no).Delete(&entity.File{}).Error
}

// List 按会话或智能体列文件，新的在前。
func (m *FileMapper) List(ctx context.Context, agentNo, conversationNo string, limit int) ([]entity.File, error) {
	q := conn(m.db, ctx).Model(&entity.File{})
	if conversationNo != "" {
		q = q.Where("conversation_no = ?", conversationNo)
	}
	if agentNo != "" {
		q = q.Where("agent_no = ?", agentNo)
	}
	var out []entity.File
	err := q.Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}
