// Package generateNoUtil 生成业务编号。
//
// **业务实体一律用业务编号标识，不暴露自增主键。** 编号既是对外标识（URL、接口出入参、
// 前端），也是**表间外键**（如 TrainingRun.SweepNo 引用 TrainingSweep.SweepNo）；自增 ID
// 只剩下当主键这一个用途，不出所属的那张表。
//
// 理由是自增 ID 可枚举（少一个免费的越权攻击面）、泄露业务规模、跨环境导数据后全变，
// 而一旦有人把它当稳定标识引用（写进文档、发在群里、存进别的系统），将来分库/迁移就没有退路。
//
// 编号形如：
//
//	SWP20260814153045k3m9
//	└─┤└──────┬─────┘└─┬┘
//	  │       │        └── 4 位随机（小写字母+数字），同秒并发去重
//	  │       └─────────── 生成时刻 yyyyMMddHHmmss，可读且字典序=时间序
//	  └─────────────────── 三位大写业务前缀，登记在 enum.NoPrefix
//
// **不带分隔符**，整串就是一个标识符：不用考虑 URL 转义，双击能一次选中，贴进表格/日志里
// 也不会被当成两个词断开。断句靠大小写——前缀是大写字母，后两段是小写字母和数字。
//
// 时间段让编号自带「什么时候建的」这个信息，同前缀下按字符串排序就是按时间排序；随机段负责
// 同秒并发的去重。**唯一性最终由列上的 uniqueIndex 保证**——36^4 ≈ 168 万的同秒碰撞概率
// 下再写一层查库重试是没人会执行到的死代码。
package generateNoUtil

import (
	"math/rand"
	"strings"
	"time"

	"backend/internal/enum"
)

const (
	timeLayout = "20060102150405"
	// defaultRandomLen 随机段默认位数。够挡住同秒并发即可，不必更长——
	// 编号是要被人看、被人念、被人贴的，每多一位都摊在所有使用场景上。
	defaultRandomLen = 4
	randomChars      = "abcdefghijklmnopqrstuvwxyz0123456789"
)

// New 生成一个业务编号。prefix 用 enum.NoPrefix* 常量，不要传字面量——前缀集中登记是为了
// 防止两个模块撞车，绕开它这层保护就没了。
//
// randomLen 可选，用来给写入并发特别高的业务加长随机段（默认 4 位 = 同秒 168 万种）；
// 不传就是默认值，绝大多数场景都不需要传。
func New(prefix enum.NoPrefix, randomLen ...int) string {
	n := defaultRandomLen
	if len(randomLen) > 0 {
		n = randomLen[0]
	}
	var b strings.Builder
	b.Grow(len(prefix) + len(timeLayout) + n)
	b.WriteString(prefix.String())
	b.WriteString(time.Now().Format(timeLayout))
	for i := 0; i < n; i++ {
		b.WriteByte(randomChars[rand.Intn(len(randomChars))])
	}
	return b.String()
}
