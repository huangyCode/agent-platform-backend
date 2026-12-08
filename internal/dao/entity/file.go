package entity

import "time"

// File 上传 / 工具产出的文件，对应 ap_file（sql/20261208/02）。正文在对象存储，表里只有元数据。
type File struct {
	ID             uint   `gorm:"primaryKey"`
	FileNo         string `gorm:"column:file_no"`
	AgentNo        string `gorm:"column:agent_no"`
	ConversationNo string `gorm:"column:conversation_no"`
	RunNo          string `gorm:"column:run_no"`
	// Source upload=用户上传，output=工具产出。
	Source    string
	Name      string
	MimeType  string `gorm:"column:mime_type"`
	SizeBytes int64  `gorm:"column:size_bytes"`
	Sha256    string `gorm:"column:sha256"`
	ObjectKey string `gorm:"column:object_key"`
	CreatedBy string `gorm:"column:created_by"`
	CreatedAt time.Time
}

func (File) TableName() string { return "ap_file" }
