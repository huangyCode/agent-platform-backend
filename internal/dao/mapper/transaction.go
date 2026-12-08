package mapper

import (
	"context"

	"gorm.io/gorm"
)

// TransactionManager 事务边界。
//
// **事务由 service 声明，连接不出 mapper 层
type TransactionManager struct {
	db *gorm.DB
}

func NewTransactionManager(db *gorm.DB) *TransactionManager {
	return &TransactionManager{db: db}
}

// Do 在一个事务里执行 fn。fn 返回 error 则整体回滚。
// fn 里拿到的 ctx 带着这个事务，用它调任何 mapper 方法都会落到同一个事务上。
func (t *TransactionManager) Do(ctx context.Context, fn func(context.Context) error) error {
	return t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

// txKey 私有类型做 context key，避免和别的包的 key 撞上（context 的标准做法）。
type txKey struct{}

// conn 取连接：ctx 里有事务就用事务，没有就用普通连接。
func conn(db *gorm.DB, ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}
