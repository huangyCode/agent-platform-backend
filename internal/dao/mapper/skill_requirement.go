package mapper

import (
	"context"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

// SkillRequirementMapper 技能依赖的工具/MCP（ap_skill_requirement）。
type SkillRequirementMapper struct {
	db *gorm.DB
}

func NewSkillRequirementMapper(db *gorm.DB) *SkillRequirementMapper {
	return &SkillRequirementMapper{db: db}
}

// FindBySkillVersion 查某个技能版本的全部依赖，展示（详情/列表）用它。
func (m *SkillRequirementMapper) FindBySkillVersion(ctx context.Context, skillNo, version string) ([]entity.SkillRequirement, error) {
	var list []entity.SkillRequirement
	err := conn(m.db, ctx).Where("skill_no = ? AND version = ?", skillNo, version).
		Order("id asc").Find(&list).Error
	return list, err
}

// ReplaceBySkillVersion 整体替换某个技能版本的依赖清单：先删后插。
//
// **不是增量 patch**——前端每次提交的都是"这个版本现在完整的依赖清单"，不是"新增了
// 哪几个"，这样从清单里去掉一个依赖只需要提交时不带它，不用另开一个删除接口。
func (m *SkillRequirementMapper) ReplaceBySkillVersion(ctx context.Context, skillNo, version string, rows []entity.SkillRequirement) error {
	if err := conn(m.db, ctx).Where("skill_no = ? AND version = ?", skillNo, version).
		Delete(&entity.SkillRequirement{}).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return conn(m.db, ctx).Create(&rows).Error
}

// DeleteBySkillNo 删掉一个技能编号下**全部版本**的依赖行，技能整体删除时同事务调用。
func (m *SkillRequirementMapper) DeleteBySkillNo(ctx context.Context, skillNo string) error {
	return conn(m.db, ctx).Where("skill_no = ?", skillNo).Delete(&entity.SkillRequirement{}).Error
}
