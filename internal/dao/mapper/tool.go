package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

type ToolMapper struct {
	db *gorm.DB
}

func NewToolMapper(db *gorm.DB) *ToolMapper {
	return &ToolMapper{db: db}
}

// ToolPageCondition 工具分页的查询条件，零值表示不过滤。
//
// Status 的零值 "" 不是合法状态，用普通字段就够；如果某个条件的零值本身合法，那个字段
// 必须用指针，否则「不过滤」和「筛零值」永远分不开。判据是：零值是不是这一列的合法取值。
type ToolPageCondition struct {
	Search string // 按名称 + 描述模糊，对齐前端 toolService.list 的 search 语义
	Status string
	Paging
}

func (c ToolPageCondition) where(db *gorm.DB) *gorm.DB {
	if c.Search != "" {
		like := "%" + c.Search + "%"
		db = db.Where("name LIKE ? OR description LIKE ?", like, like)
	}
	if c.Status != "" {
		db = db.Where("status = ?", c.Status)
	}
	return db
}

// FindPage 分页查工具。**过滤与翻页都下推到 SQL**——查全量再在内存里切片，
// 页码算出来是错的，而且每翻一页都把全表拉一遍。
func (m *ToolMapper) FindPage(ctx context.Context, c ToolPageCondition) ([]entity.Tool, int64, error) {
	build := func() *gorm.DB { return c.where(conn(m.db, ctx).Model(&entity.Tool{})) }

	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// Order 放在 Count 之后：部分数据库对 SELECT count(*) ... ORDER BY 会报错。
	var list []entity.Tool
	err := c.scope(build().Order("created_at desc")).Find(&list).Error
	return list, total, err
}

// FindByStatus 按状态查全部，不分页。智能体表单勾选工具时要的是完整清单，
// 不是某一页——那个下拉框没有翻页，漏掉的工具用户根本看不见。
func (m *ToolMapper) FindByStatus(ctx context.Context, status string) ([]entity.Tool, error) {
	var list []entity.Tool
	err := conn(m.db, ctx).Where("status = ?", status).Order("created_at desc").Find(&list).Error
	return list, err
}

// FindByNo 按业务编号查单条，查不到返回 (nil, nil)——「没有这个工具」是业务分支，
// 不是数据库错误，由 service 决定回 404 还是别的什么。
func (m *ToolMapper) FindByNo(ctx context.Context, toolNo string) (*entity.Tool, error) {
	var row entity.Tool
	err := conn(m.db, ctx).Where("tool_no = ?", toolNo).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByName 按工具名查单条，重名校验用。语义同 FindByNo：查不到返回 (nil, nil)。
//
// 名字上有唯一索引，不做这层预检也不会写进重复数据——但那时报出来的是驱动层的
// "Duplicate entry ... for key 'idx_ap_tool_name'"，用户看不懂。预检是为了给一句人话。
func (m *ToolMapper) FindByName(ctx context.Context, name string) (*entity.Tool, error) {
	var row entity.Tool
	err := conn(m.db, ctx).Where("name = ?", name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (m *ToolMapper) Create(ctx context.Context, t *entity.Tool) error {
	return conn(m.db, ctx).Create(t).Error
}

func (m *ToolMapper) UpdateByNo(ctx context.Context, toolNo string, fields map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Tool{}).
		Where("tool_no = ?", toolNo).Updates(fields).Error
}

func (m *ToolMapper) DeleteByNo(ctx context.Context, toolNo string) error {
	return conn(m.db, ctx).Where("tool_no = ?", toolNo).Delete(&entity.Tool{}).Error
}
