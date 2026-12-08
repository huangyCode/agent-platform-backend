package entity

import "time"

// 事件账本五张表的 Go 映射，表结构以 sql/20260925/01-事件账本五表.sql 为准，不进 AutoMigrate。
// 设计见 agent-platform-docs/事件记录与任务卡设计.html。
//
// 两组账 + 一份记忆：
//   - 聊天记录账 Conversation / Message：恢复聊天界面、续聊组装上下文
//   - 执行过程账 Run / RunStep：监控数据源、断点恢复的预写账
//   - 记忆 Summary：任务卡 / 阶段摘要，append-only 版本化

// Conversation 会话头，对应 ap_conversation。
type Conversation struct {
	ID             uint   `gorm:"primaryKey"`
	ConversationNo string `gorm:"column:conversation_no"`
	AgentNo        string `gorm:"column:agent_no"`
	Title          string
	CreatedBy      string `gorm:"column:created_by"`
	// LastSeq 会话内消息序号水位，分配 seq 用（同一事务里原子自增）。
	LastSeq     int   `gorm:"column:last_seq"`
	TotalTokens int64 `gorm:"column:total_tokens"`
	Status      string
	// ContextMode 会话级上下文模式（二期 P2）：空=跟随智能体，full=本会话回退全量。
	ContextMode string `gorm:"column:context_mode"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Conversation) TableName() string { return "ap_conversation" }

// Message 逐条消息，对应 ap_message。append-only，永不改写。
type Message struct {
	ID             uint   `gorm:"primaryKey"`
	ConversationNo string `gorm:"column:conversation_no"`
	Seq            int
	RunNo          string `gorm:"column:run_no"`
	// Role user / assistant / tool_result。
	Role string
	// Content content 块数组 JSON。
	Content    string
	ToolCallID string `gorm:"column:tool_call_id"`
	ToolName   string `gorm:"column:tool_name"`
	IsError    bool   `gorm:"column:is_error"`
	TokenCount int    `gorm:"column:token_count"`
	// ObjectKey 大结果（>4KB）归档到对象存储的 key；非空时 Content 只是开头一段 + 归档说明
	ObjectKey     string `gorm:"column:object_key"`
	ContentBytes  int    `gorm:"column:content_bytes"`
	ContentSha256 string `gorm:"column:content_sha256"`
	CreatedAt     time.Time
}

func (Message) TableName() string { return "ap_message" }

// Run 一次运行，对应 ap_run。
type Run struct {
	ID             uint   `gorm:"primaryKey"`
	RunNo          string `gorm:"column:run_no"`
	ConversationNo string `gorm:"column:conversation_no"`
	AgentNo        string `gorm:"column:agent_no"`
	ModelID        string `gorm:"column:model_id"`
	TraceID        string `gorm:"column:trace_id"`
	// Status running / done / aborted / error。running 且 updated_at 长期不动 = 崩溃悬案。
	Status       string
	StopReason   string `gorm:"column:stop_reason"`
	UsageInput   int    `gorm:"column:usage_input"`
	UsageOutput  int    `gorm:"column:usage_output"`
	UsageTotal   int    `gorm:"column:usage_total"`
	LastEventIdx int    `gorm:"column:last_event_idx"`
	ErrorMessage *string
	StartedAt    *time.Time
	FinishedAt   *time.Time
	UpdatedAt    *time.Time
}

func (Run) TableName() string { return "ap_run" }

// RunStep 工具执行预写账，对应 ap_run_step。
type RunStep struct {
	ID             uint   `gorm:"primaryKey"`
	RunNo          string `gorm:"column:run_no"`
	StepNo         int    `gorm:"column:step_no"`
	ToolCallID     string `gorm:"column:tool_call_id"`
	ToolName       string `gorm:"column:tool_name"`
	Args           *string
	IdempotencyKey string `gorm:"column:idempotency_key"`
	SideEffect     bool   `gorm:"column:side_effect"`
	// Status dispatched（执行前先记）→ done / failed。
	Status        string
	ErrorCode     string `gorm:"column:error_code"`
	DurationMs    int    `gorm:"column:duration_ms"`
	Attempt       int
	Truncated     bool
	ResultBytes   int    `gorm:"column:result_bytes"`
	ResultPreview string `gorm:"column:result_preview"`
	DispatchedAt  *time.Time
	FinishedAt    *time.Time
}

func (RunStep) TableName() string { return "ap_run_step" }

// Summary 任务卡 / 阶段摘要，对应 ap_summary。append-only 版本化。
type Summary struct {
	ID             uint   `gorm:"primaryKey"`
	ConversationNo string `gorm:"column:conversation_no"`
	// Type task_card / stage_summary。
	Type        string
	Version     int
	CoversToSeq int `gorm:"column:covers_to_seq"`
	Content     string
	Ops         *string
	SourceHash  string `gorm:"column:source_hash"`
	TokenCount  int    `gorm:"column:token_count"`
	Status      string
	AuditScore  *int       `gorm:"column:audit_score"`
	AuditedAt   *time.Time `gorm:"column:audited_at"`
	CreatedAt   time.Time
}

func (Summary) TableName() string { return "ap_summary" }

// ContextShadow 上下文压缩对比记录，对应 ap_context_shadow（二期 P2）。
type ContextShadow struct {
	ID             uint   `gorm:"primaryKey"`
	RunNo          string `gorm:"column:run_no"`
	ConversationNo string `gorm:"column:conversation_no"`
	AgentNo        string `gorm:"column:agent_no"`
	Mode           string
	TurnsTotal     int    `gorm:"column:turns_total"`
	TurnsKept      int    `gorm:"column:turns_kept"`
	FoldedResults  int    `gorm:"column:folded_results"`
	FullTokens     int    `gorm:"column:full_tokens"`
	ClientTokens   int    `gorm:"column:client_tokens"`
	CompactTokens  int    `gorm:"column:compact_tokens"`
	FactsTotal     int    `gorm:"column:facts_total"`
	FactsMissing   int    `gorm:"column:facts_missing"`
	MissingSample  string `gorm:"column:missing_sample"`
	CreatedAt      time.Time
}

func (ContextShadow) TableName() string { return "ap_context_shadow" }

// Memory 长期记忆（用户 × 智能体，跨会话），对应 ap_memory（二期 P3）。
type Memory struct {
	ID                   uint   `gorm:"primaryKey"`
	MemoryNo             string `gorm:"column:memory_no"`
	AgentNo              string `gorm:"column:agent_no"`
	UserKey              string `gorm:"column:user_key"`
	Kind                 string // preference / fact
	Content              string
	SourceConversationNo string `gorm:"column:source_conversation_no"`
	SourceSeq            int    `gorm:"column:source_seq"`
	// Status active / superseded / deleted / evicted
	Status       string
	SupersededBy string `gorm:"column:superseded_by"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (Memory) TableName() string { return "ap_memory" }

// TopicVerdict 主旨变更裁决日志，对应 ap_topic_verdict（二期 P3）。
type TopicVerdict struct {
	ID              uint   `gorm:"primaryKey"`
	ConversationNo  string `gorm:"column:conversation_no"`
	RunNo           string `gorm:"column:run_no"`
	AgentNo         string `gorm:"column:agent_no"`
	Message         string
	MainTask        string `gorm:"column:main_task"`
	PrefilterHit    bool   `gorm:"column:prefilter_hit"`
	PrefilterReason string `gorm:"column:prefilter_reason"`
	Verdict         string
	Reason          string
	Applied         bool
	ModelID         string `gorm:"column:model_id"`
	LatencyMs       int    `gorm:"column:latency_ms"`
	CreatedAt       time.Time
}

func (TopicVerdict) TableName() string { return "ap_topic_verdict" }
