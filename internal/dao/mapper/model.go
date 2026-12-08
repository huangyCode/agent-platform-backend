package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

type ModelMapper struct {
	db *gorm.DB
}

func NewModelMapper(db *gorm.DB) *ModelMapper {
	return &ModelMapper{db: db}
}

// ModelPageCondition 模型分页的查询条件，零值表示不过滤。判据同 ToolPageCondition：
// 零值是不是这一列的合法取值——是就得用指针，不是就用普通字段。
type ModelPageCondition struct {
	// Search 按平台内模型名 + 供应商侧模型 ID + 描述模糊。
	// 比工具多一个 model_id：前端搜索框的 placeholder 写的就是「搜索模型名或供应商模型 ID」。
	Search string
	Status string
	Paging
}

func (c ModelPageCondition) where(db *gorm.DB) *gorm.DB {
	if c.Search != "" {
		like := "%" + c.Search + "%"
		db = db.Where("name LIKE ? OR model_id LIKE ? OR description LIKE ?", like, like, like)
	}
	if c.Status != "" {
		db = db.Where("status = ?", c.Status)
	}
	return db
}

// FindPage 分页查模型。过滤与翻页都下推 SQL，理由同 ToolMapper.FindPage。
func (m *ModelMapper) FindPage(ctx context.Context, c ModelPageCondition) ([]entity.Model, int64, error) {
	build := func() *gorm.DB { return c.where(conn(m.db, ctx).Model(&entity.Model{})) }

	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// Order 放在 Count 之后：部分数据库对 SELECT count(*) ... ORDER BY 会报错。
	var list []entity.Model
	err := c.scope(build().Order("created_at desc")).Find(&list).Error
	return list, total, err
}

// FindByStatus 按状态查全部，不分页。智能体表单选模型时要完整清单，那个下拉框没有翻页。
func (m *ModelMapper) FindByStatus(ctx context.Context, status string) ([]entity.Model, error) {
	var list []entity.Model
	err := conn(m.db, ctx).Where("status = ?", status).Order("created_at desc").Find(&list).Error
	return list, err
}

// FindByNo 按业务编号查单条，查不到返回 (nil, nil)——「没有这个模型」是业务分支，
// 不是数据库错误，由 service 决定回 404 还是别的什么。
func (m *ModelMapper) FindByNo(ctx context.Context, modelNo string) (*entity.Model, error) {
	return m.one(conn(m.db, ctx).Where("model_no = ?", modelNo))
}

// FindByName 按平台内模型名查单条，重名校验用。语义同 FindByNo。
//
// name 上有唯一索引，不预检也写不进重复数据，但那时报出来的是驱动层的
// "Duplicate entry ... for key 'idx_ap_model_name'"，用户看不懂。预检是为了给一句人话。
func (m *ModelMapper) FindByName(ctx context.Context, name string) (*entity.Model, error) {
	return m.one(conn(m.db, ctx).Where("name = ?", name))
}

// Count 模型总数，判断「这是不是平台上第一个模型」用。
func (m *ModelMapper) Count(ctx context.Context) (int64, error) {
	var total int64
	err := conn(m.db, ctx).Model(&entity.Model{}).Count(&total).Error
	return total, err
}

func (m *ModelMapper) Create(ctx context.Context, row *entity.Model) error {
	return conn(m.db, ctx).Create(row).Error
}

func (m *ModelMapper) UpdateByNo(ctx context.Context, modelNo string, fields map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Model{}).
		Where("model_no = ?", modelNo).Updates(fields).Error
}

// ClearDefault 把当前的平台默认标记全部清掉。设默认是「先清后设」两步，必须在同一个
// 事务里跑（见 ModelService.ModelSetDefault），否则中间那一瞬平台上没有默认模型。
func (m *ModelMapper) ClearDefault(ctx context.Context) error {
	return conn(m.db, ctx).Model(&entity.Model{}).
		Where("is_default = ?", true).Update("is_default", false).Error
}

func (m *ModelMapper) DeleteByNo(ctx context.Context, modelNo string) error {
	return conn(m.db, ctx).Where("model_no = ?", modelNo).Delete(&entity.Model{}).Error
}

func (m *ModelMapper) one(db *gorm.DB) (*entity.Model, error) {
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
