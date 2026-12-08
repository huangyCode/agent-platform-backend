package mapper

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"backend/internal/dao/entity"
)

type McpMapper struct {
	db *gorm.DB
}

func NewMcpMapper(db *gorm.DB) *McpMapper {
	return &McpMapper{db: db}
}

// McpPageCondition MCP 分页的查询条件，零值表示不过滤。判据同 ToolPageCondition：
// Status 的零值 "" 不是合法状态，用普通字段就够。
type McpPageCondition struct {
	Search string // 按名称 + 描述模糊，对齐前端 mcpService.list 的 search 语义
	Status string
	Paging
}

func (c McpPageCondition) where(db *gorm.DB) *gorm.DB {
	if c.Search != "" {
		like := "%" + c.Search + "%"
		db = db.Where("name LIKE ? OR description LIKE ?", like, like)
	}
	if c.Status != "" {
		db = db.Where("status = ?", c.Status)
	}
	return db
}

// FindPage 分页查 MCP。**过滤与翻页都下推到 SQL**——查全量再在内存里切片，页码算出来
// 是错的，而且 tools 列是 mediumtext，全量拉回来的代价比工具表大得多。
func (m *McpMapper) FindPage(ctx context.Context, c McpPageCondition) ([]entity.Mcp, int64, error) {
	build := func() *gorm.DB { return c.where(conn(m.db, ctx).Model(&entity.Mcp{})) }

	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	// Order 放在 Count 之后：部分数据库对 SELECT count(*) ... ORDER BY 会报错。
	var list []entity.Mcp
	err := c.scope(build().Order("created_at desc")).Find(&list).Error
	return list, total, err
}

// FindByStatus 按状态查全部，不分页。智能体表单勾选 MCP 时要的是完整清单，不是某一页。
//
// 排序用 id asc 而不是 created_at desc：这份清单是「目录」，稳定顺序比新旧顺序重要——
// 网关侧的 GatewayMapper.FindEnabledMcpsByNos 也是按 id 走的，两边看到的顺序一致。
func (m *McpMapper) FindByStatus(ctx context.Context, status string) ([]entity.Mcp, error) {
	var list []entity.Mcp
	err := conn(m.db, ctx).Where("status = ?", status).Order("id asc").Find(&list).Error
	return list, err
}

// FindByNo 按业务编号查单条，查不到返回 (nil, nil)——「没有这个 MCP」是业务分支，
// 不是数据库错误，由 service 决定回 404 还是别的什么。
func (m *McpMapper) FindByNo(ctx context.Context, mcpNo string) (*entity.Mcp, error) {
	var row entity.Mcp
	err := conn(m.db, ctx).Where("mcp_no = ?", mcpNo).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByName 按 MCP 名查单条，重名校验用。语义同 FindByNo：查不到返回 (nil, nil)。
//
// 名字上有唯一索引（idx_ap_mcp_name），不做这层预检也写不进重复数据——但那时报出来的是
// 驱动层的 "Duplicate entry"，用户看不懂。预检是为了给一句人话。
func (m *McpMapper) FindByName(ctx context.Context, name string) (*entity.Mcp, error) {
	var row entity.Mcp
	err := conn(m.db, ctx).Where("name = ?", name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (m *McpMapper) Create(ctx context.Context, row *entity.Mcp) error {
	return conn(m.db, ctx).Create(row).Error
}

func (m *McpMapper) UpdateByNo(ctx context.Context, mcpNo string, fields map[string]any) error {
	return conn(m.db, ctx).Model(&entity.Mcp{}).
		Where("mcp_no = ?", mcpNo).Updates(fields).Error
}

func (m *McpMapper) DeleteByNo(ctx context.Context, mcpNo string) error {
	return conn(m.db, ctx).Where("mcp_no = ?", mcpNo).Delete(&entity.Mcp{}).Error
}
