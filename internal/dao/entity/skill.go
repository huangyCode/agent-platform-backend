package entity

import "time"

// Skill 技能，对应表 ap_skill——表结构以 sql/init/01-建表.sql（能力层负责人）为准，
// **不进 AutoMigrate**。skill_no + version 联合唯一：同一个技能编号可以有多个版本。
type Skill struct {
	ID uint `gorm:"primaryKey"`

	SkillNo string `gorm:"column:skill_no"`
	Name    string
	// Description 唯一常驻模型上下文的字段：写「什么时候用」。
	Description string
	Version     string

	// Content SKILL.md 全文。网关随快照下发给 worker，worker 的 read_skill 从快照本地取。
	// ⚠ 迁移期双写：正文同时 PUT 进对象存储（下面三个字段），本字段照写不误；
	// object_key 非空的行，快照改发提货单、不再下发正文（见 service/gateway.go toSkillContent）。
	Content string

	// ObjectKey 正文在 MinIO ap-skills 桶里的对象 key，规则定死 {skill_no}/{version}.md
	// （见 internal/client/objectstore）。空串 = 老数据还没写过对象存储，快照回退下发 Content。
	ObjectKey string `gorm:"column:object_key"`
	// ContentSHA256 正文的 SHA-256（hex 小写），worker 取回对象后校验用。
	ContentSHA256 string `gorm:"column:content_sha256"`
	// SizeBytes 正文字节数。
	SizeBytes int64 `gorm:"column:size_bytes"`

	HasScripts bool `gorm:"column:has_scripts"`

	// Enforcement 执行纪律，技能作者声明：optional（默认）= 清单条件式措辞，
	// 读不读规程模型自主；required = 清单强制措辞，任务匹配必须先 read_skill。
	// 网关据此把技能清单拼成两段，见 service/gateway.go skillListFragment。
	Enforcement string

	// Status enabled / disabled。
	Status string

	CreatedBy string `gorm:"column:created_by"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Skill) TableName() string { return "ap_skill" }
