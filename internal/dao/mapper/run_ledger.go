package mapper

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"backend/internal/dao/entity"
)

// RunLedgerMapper 事件账本（ap_conversation / ap_message / ap_run / ap_run_step / ap_summary）的读写。
// 写入方唯一：/internal/run-events 的落库 service，一批事件在一个事务里落完。
type RunLedgerMapper struct {
	db *gorm.DB
}

func NewRunLedgerMapper(db *gorm.DB) *RunLedgerMapper {
	return &RunLedgerMapper{db: db}
}

// EnsureConversation 会话首见惰性建行（已存在不动）。
func (m *RunLedgerMapper) EnsureConversation(ctx context.Context, c *entity.Conversation) error {
	return conn(m.db, ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(c).Error
}

// LockRun 锁住运行行（FOR UPDATE），同一 run 的并发批次在这里串行。不存在返回 nil。
func (m *RunLedgerMapper) LockRun(ctx context.Context, runNo string) (*entity.Run, error) {
	var r entity.Run
	err := conn(m.db, ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("run_no = ?", runNo).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &r, err
}

// CreateRun 建运行行；并发下另一批已建则忽略。
func (m *RunLedgerMapper) CreateRun(ctx context.Context, r *entity.Run) error {
	return conn(m.db, ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(r).Error
}

// UpdateRun 按 run_no 更新指定列。
func (m *RunLedgerMapper) UpdateRun(ctx context.Context, runNo string, cols map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Run{}).Where("run_no = ?", runNo).Updates(cols).Error
}

// NextSeq 在会话上原子分配下一个消息序号，并累加 token 水位。必须在事务里调用。
func (m *RunLedgerMapper) NextSeq(ctx context.Context, conversationNo string, tokens int) (int, error) {
	db := conn(m.db, ctx)
	res := db.Exec(`UPDATE ap_conversation SET last_seq = last_seq + 1, total_tokens = total_tokens + ?,
		updated_at = ? WHERE conversation_no = ?`, tokens, time.Now(), conversationNo)
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, errors.New("conversation not found: " + conversationNo)
	}
	var seq int
	err := db.Raw("SELECT last_seq FROM ap_conversation WHERE conversation_no = ?", conversationNo).Scan(&seq).Error
	return seq, err
}

// SetTitleIfEmpty 会话还没有标题时用首条用户消息填上。
func (m *RunLedgerMapper) SetTitleIfEmpty(ctx context.Context, conversationNo, title string) error {
	return conn(m.db, ctx).Model(&entity.Conversation{}).
		Where("conversation_no = ? AND title = ''", conversationNo).
		Update("title", title).Error
}

func (m *RunLedgerMapper) InsertMessage(ctx context.Context, msg *entity.Message) error {
	return conn(m.db, ctx).Create(msg).Error
}

// InsertStep 写预写账；同一 (run_no, tool_call_id) 重复上报忽略。
func (m *RunLedgerMapper) InsertStep(ctx context.Context, s *entity.RunStep) error {
	return conn(m.db, ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(s).Error
}

func (m *RunLedgerMapper) CountSteps(ctx context.Context, runNo string) (int, error) {
	var n int64
	err := conn(m.db, ctx).Model(&entity.RunStep{}).Where("run_no = ?", runNo).Count(&n).Error
	return int(n), err
}

func (m *RunLedgerMapper) UpdateStep(ctx context.Context, runNo, toolCallID string, cols map[string]any) error {
	return conn(m.db, ctx).Model(&entity.RunStep{}).
		Where("run_no = ? AND tool_call_id = ?", runNo, toolCallID).Updates(cols).Error
}

// ---- 读 ----

func (m *RunLedgerMapper) GetConversation(ctx context.Context, no string) (*entity.Conversation, error) {
	var c entity.Conversation
	err := conn(m.db, ctx).Where("conversation_no = ?", no).Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &c, err
}

// ListConversations 按智能体列会话，最近优先。
func (m *RunLedgerMapper) ListConversations(ctx context.Context, agentNo string, p Paging) ([]entity.Conversation, int64, error) {
	build := func() *gorm.DB {
		db := conn(m.db, ctx).Model(&entity.Conversation{})
		if agentNo != "" {
			db = db.Where("agent_no = ?", agentNo)
		}
		return db
	}
	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []entity.Conversation
	err := p.scope(build().Order("updated_at desc")).Find(&list).Error
	return list, total, err
}

// ListMessages 按 seq 升序取 (afterSeq, afterSeq+limit] 区间。
func (m *RunLedgerMapper) ListMessages(ctx context.Context, no string, afterSeq, limit int) ([]entity.Message, error) {
	var list []entity.Message
	err := conn(m.db, ctx).Where("conversation_no = ? AND seq > ?", no, afterSeq).
		Order("seq asc").Limit(limit).Find(&list).Error
	return list, err
}

// ListMessagesFrom 取 seq >= fromSeq 的全部消息（续聊取最近 K 轮用）。
func (m *RunLedgerMapper) ListMessagesFrom(ctx context.Context, no string, fromSeq int) ([]entity.Message, error) {
	var list []entity.Message
	err := conn(m.db, ctx).Where("conversation_no = ? AND seq >= ?", no, fromSeq).
		Order("seq asc").Find(&list).Error
	return list, err
}

// UserSeqs 会话里所有用户消息的 seq（升序），用来按"轮"切最近 K 轮。
func (m *RunLedgerMapper) UserSeqs(ctx context.Context, no string) ([]int, error) {
	var seqs []int
	err := conn(m.db, ctx).Model(&entity.Message{}).
		Where("conversation_no = ? AND role = 'user'", no).Order("seq asc").Pluck("seq", &seqs).Error
	return seqs, err
}

func (m *RunLedgerMapper) GetRun(ctx context.Context, runNo string) (*entity.Run, error) {
	var r entity.Run
	err := conn(m.db, ctx).Where("run_no = ?", runNo).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &r, err
}

func (m *RunLedgerMapper) ListRunsByConversation(ctx context.Context, no string) ([]entity.Run, error) {
	var list []entity.Run
	err := conn(m.db, ctx).Where("conversation_no = ?", no).Order("id asc").Find(&list).Error
	return list, err
}

func (m *RunLedgerMapper) ListSteps(ctx context.Context, runNo string) ([]entity.RunStep, error) {
	var list []entity.RunStep
	err := conn(m.db, ctx).Where("run_no = ?", runNo).Order("step_no asc").Find(&list).Error
	return list, err
}

// LatestSummary 取某类摘要的最新生效版本，没有返回 nil。
func (m *RunLedgerMapper) LatestSummary(ctx context.Context, no, typ string) (*entity.Summary, error) {
	var s entity.Summary
	err := conn(m.db, ctx).Where("conversation_no = ? AND type = ? AND status = 'active'", no, typ).
		Order("version desc").Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &s, err
}

// MaxSummaryVersion 某类摘要当前最大版本号（含已失效），没有为 0。
func (m *RunLedgerMapper) MaxSummaryVersion(ctx context.Context, no, typ string) (int, error) {
	var v *int
	err := conn(m.db, ctx).Model(&entity.Summary{}).Where("conversation_no = ? AND type = ?", no, typ).
		Select("MAX(version)").Scan(&v).Error
	if err != nil || v == nil {
		return 0, err
	}
	return *v, nil
}

// InsertSummary 插新版本；(no,type,version) 唯一键冲突说明有并发作业抢先，调用方据此放弃。
func (m *RunLedgerMapper) InsertSummary(ctx context.Context, s *entity.Summary) error {
	return conn(m.db, ctx).Create(s).Error
}

func (m *RunLedgerMapper) UpdateSummary(ctx context.Context, id uint, cols map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Summary{}).Where("id = ?", id).Updates(cols).Error
}

// SampleSummariesForAudit 取还没抽查过（或很久没抽查）的生效摘要，抽查作业用。
func (m *RunLedgerMapper) SampleSummariesForAudit(ctx context.Context, before time.Time, limit int) ([]entity.Summary, error) {
	var list []entity.Summary
	err := conn(m.db, ctx).Where("type = 'task_card' AND status = 'active' AND (audited_at IS NULL OR audited_at < ?)", before).
		Order("RAND()").Limit(limit).Find(&list).Error
	return list, err
}

// UpdateConversation 按会话编号更新指定列。
func (m *RunLedgerMapper) UpdateConversation(ctx context.Context, no string, cols map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Conversation{}).Where("conversation_no = ?", no).Updates(cols).Error
}

// GetMessage 按 seq 取一条消息，不存在返回 nil。
func (m *RunLedgerMapper) GetMessage(ctx context.Context, no string, seq int) (*entity.Message, error) {
	var msg entity.Message
	err := conn(m.db, ctx).Where("conversation_no = ? AND seq = ?", no, seq).Take(&msg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &msg, err
}

// ListMessagesBetween 取 [fromSeq, toSeq] 区间内某角色的消息（role 为空 = 全部角色）。
func (m *RunLedgerMapper) ListMessagesBetween(ctx context.Context, no string, fromSeq, toSeq int, role string) ([]entity.Message, error) {
	db := conn(m.db, ctx).Where("conversation_no = ? AND seq BETWEEN ? AND ?", no, fromSeq, toSeq)
	if role != "" {
		db = db.Where("role = ?", role)
	}
	var list []entity.Message
	err := db.Order("seq asc").Find(&list).Error
	return list, err
}
