// Package init 负责数据库初始化：打开连接、自动迁移表结构。
//
// ⚠ 本项目目前没有 Seed：身份权限子系统（用户/角色/权限/初始管理员）还没接进来，
// 没有需要幂等灌入的种子数据。等 console 的 user/system 服务接进来，照那边的
// internal/init/seed.go 补一个（Seed 函数、幂等 upsert、admin 账号引导）。
package dbinit

import (
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend/internal/config"
)

// NewDB 连接 MySQL；**只有 dev 环境会自动迁移表结构**。
//
// ⚠ **生产环境一律不自动改表结构。** 表结构变更走 `sql/<上线日期>/` 下的迭代 SQL，
// 人工在停服窗口内执行，确认无误再发对应版本的代码。原因不只是「破坏性 DDL 不可逆」：
// 生产是多副本滚动更新，N 个 pod 会同时执行 AutoMigrate，同一张表上并发建索引/加列本身就是
// 一次没人安排的在线 DDL——它挑的时间是发版那一刻，而不是你选的窗口。
//
// dev 保留 AutoMigrate 只是为了改 entity 时不用手写建表语句。它做的仍然只有加表、加列、加索引，
// 删列、改列类型、改主键、数据回填**任何环境都不写进代码**（见开发规范 §十）。
//
// 代价明确：新版代码 + 没跑变更单的生产库 = 运行时 `Unknown column`。所以发版顺序是
// **先跑变更单，再发代码**，且变更单必须与代码同一个 commit 进仓库。
func NewDB(cfg config.Config) (*gorm.DB, error) {
	db, err := gorm.Open(mysql.Open(cfg.MySQLDSN()), &gorm.Config{
		// 查不到记录是正常分支（mapper 统一转成 nil），不当错误刷日志
		Logger: logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{
			SlowThreshold: 200 * time.Millisecond, LogLevel: logger.Warn,
			IgnoreRecordNotFoundError: true, Colorful: false,
		}),
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	if cfg.IsProd() {
		log.Printf("env=prod: 跳过 AutoMigrate，表结构以 sql/<上线日期>/ 的迭代 SQL 为准")
		return db, nil
	}

	// ⚠ ap_* 五张表（ap_agent / ap_agent_capability / ap_model / ap_tool / ap_skill）
	// 不进 AutoMigrate：它们由 sql/init/01-建表.sql 建好（能力层负责人），代码不碰表结构。
	// if err := db.AutoMigrate(
	// 	&entity.Agent{},
	// ); err != nil {
	// 	return nil, fmt.Errorf("migrate: %w", err)
	// }
	return db, nil
}
