package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

// SkillMapper 技能（ap_skill）。同一个 skill_no 下可以有多行（多个版本），
// 版本语义见 service/skill.go 的模块级注释；这里只负责按那套语义查/写具体的行。
type SkillMapper struct {
	db *gorm.DB
}

func NewSkillMapper(db *gorm.DB) *SkillMapper {
	return &SkillMapper{db: db}
}

// SkillPageCondition 技能分页的查询条件，零值表示不过滤。
type SkillPageCondition struct {
	// Search 只按名称模糊——对齐前端 skillService.list 的 search 语义
	// （searchPlaceholder 写的是"搜索技能名称"，没提描述，故意不搜 description）。
	Search string
	Status string
	Paging
}

func (c SkillPageCondition) where(db *gorm.DB) *gorm.DB {
	if c.Search != "" {
		db = db.Where("name LIKE ?", "%"+c.Search+"%")
	}
	if c.Status != "" {
		db = db.Where("status = ?", c.Status)
	}
	return db
}

// latestSub 每个 skill_no 下 id 最大的那一行——即"最新版本"。
// 用自增主键而不是 created_at 排序：id 单调递增，不会像 created_at 那样在同一
// 毫秒内插入多行时并列。
func (m *SkillMapper) latestSub(ctx context.Context) *gorm.DB {
	return conn(m.db, ctx).Model(&entity.Skill{}).Select("MAX(id)").Group("skill_no")
}

// FindPage 分页查技能。**每个 skill_no 只出现一行**（该编号下最新的版本）——
// 管理员看到、能操作的永远是最新版本，历史版本是只读存档，理由见 service/skill.go。
func (m *SkillMapper) FindPage(ctx context.Context, c SkillPageCondition) ([]entity.Skill, int64, error) {
	build := func() *gorm.DB {
		return c.where(conn(m.db, ctx).Model(&entity.Skill{}).Where("id IN (?)", m.latestSub(ctx)))
	}
	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// Order 放在 Count 之后：部分数据库对 SELECT count(*) ... ORDER BY 会报错。
	var list []entity.Skill
	err := c.scope(build().Order("created_at desc")).Find(&list).Error
	return list, total, err
}

// FindByStatus 按状态查全部技能的最新版本，不分页。智能体表单勾选技能时用它。
func (m *SkillMapper) FindByStatus(ctx context.Context, status string) ([]entity.Skill, error) {
	var list []entity.Skill
	err := conn(m.db, ctx).Where("id IN (?)", m.latestSub(ctx)).
		Where("status = ?", status).Order("created_at desc").Find(&list).Error
	return list, err
}

// FindLatestByNo 查一个技能编号下最新的版本行，查不到返回 (nil, nil)。
// 列表/详情/编辑/删除/启停都落在这一行上。
func (m *SkillMapper) FindLatestByNo(ctx context.Context, skillNo string) (*entity.Skill, error) {
	var row entity.Skill
	err := conn(m.db, ctx).Where("skill_no = ?", skillNo).Order("id desc").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByNoAndVersion 查一个技能编号下某个具体版本，发布新版本前判断这个版本号
// 有没有被同一个技能用过（uk_ap_skill_skill_no_version 的应用层预检）。
func (m *SkillMapper) FindByNoAndVersion(ctx context.Context, skillNo, version string) (*entity.Skill, error) {
	var row entity.Skill
	err := conn(m.db, ctx).Where("skill_no = ? AND version = ?", skillNo, version).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByName 按名称查一行（任意版本，不限最新）。全局唯一性校验用——历史版本占用的
// 名字同样算数：换名字不能撞到另一个 skill_no 用过的名字，哪怕那个版本已经不是最新的。
func (m *SkillMapper) FindByName(ctx context.Context, name string) (*entity.Skill, error) {
	var row entity.Skill
	err := conn(m.db, ctx).Where("name = ?", name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (m *SkillMapper) Create(ctx context.Context, row *entity.Skill) error {
	return conn(m.db, ctx).Create(row).Error
}

// UpdateByID 按自增主键改某一行。**不能按 skill_no 改**——skill_no 不唯一，
// 那样会把同一个技能的所有版本一起改掉。
func (m *SkillMapper) UpdateByID(ctx context.Context, id uint, fields map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Skill{}).Where("id = ?", id).Updates(fields).Error
}

// DeleteBySkillNo 删掉一个技能编号下的**全部版本**。删除是整个技能维度的操作，
// 不是删某一个版本，理由见 service/skill.go。
func (m *SkillMapper) DeleteBySkillNo(ctx context.Context, skillNo string) error {
	return conn(m.db, ctx).Where("skill_no = ?", skillNo).Delete(&entity.Skill{}).Error
}
