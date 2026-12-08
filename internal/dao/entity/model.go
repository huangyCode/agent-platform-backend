package entity

import "time"

// Model 平台注册的模型，对应表 ap_model——表结构以 sql/init/01-建表.sql（能力层负责人）为准，
// entity 只是它的 Go 映射，**不进 AutoMigrate**（表已由建表 SQL 建好，代码不碰表结构）。
type Model struct {
	ID uint `gorm:"primaryKey"`

	ModelNo string `gorm:"column:model_no"`
	// Name 平台内的模型名，调用方在请求体 model 字段里写的就是它，唯一。
	Name     string
	Provider string
	// ModelID 供应商侧的真实模型名，转发推理请求时替换成它。
	ModelID  string `gorm:"column:model_id"`
	Endpoint string
	// APIKey 明文只存库，查询接口只回掩码尾号。
	APIKey        string `gorm:"column:api_key"`
	ContextWindow int    `gorm:"column:context_window"`
	SupportsTools bool   `gorm:"column:supports_tools"`
	// SupportsVision 能看图：用户图片直接给它看；不能看图的模型，图片走通用解析工具交给视觉模型。
	SupportsVision bool `gorm:"column:supports_vision"`
	// IsDefault 平台默认模型，全局只有一个；设默认要在事务里先清后设
	// （列由 sql/20260825/01-ap_model加is_default.sql 补上）。
	IsDefault   bool `gorm:"column:is_default"`
	Description string

	// Status enabled / disabled。
	Status string

	CreatedBy string `gorm:"column:created_by"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Model) TableName() string { return "ap_model" }
