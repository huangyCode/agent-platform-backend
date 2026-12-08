// Package bean 是 jinzhu/copier 的薄封装：结构体之间按字段名拷贝，用来消掉分层之间
// 成片的手工赋值。用法与约束见 docs/开发规范/后端Go开发规范.md §三。
package bean

import (
	"strconv"
	"sync"

	"github.com/jinzhu/copier"
)

// Copy 把 src 的字段按**同名**拷进 dst。dst 必须是非 nil 指针。
//
// copier 的匹配规则：同名字段，类型可赋值或可转换（`enum.Stage` ↔ `string` 这类具名
// 类型直接过）、注册过转换器、双方都是结构体/切片则递归；内嵌结构体的字段自动拉平，
// 所以内嵌 `PageQueryReq` 的 Req 白拿 Page / PageSize。dst 有而 src 没有的字段不动。
//
// ⚠ **拷不动的字段 copier 是静默跳过的**——改字段名编译器不报错，只会留个零值。
// 这是用安全换简洁，本项目接受这个风险且不写配套测试，理由见规范 §三。
func Copy(dst, src any) {
	if err := copier.CopyWithOption(dst, src, option()); err != nil {
		panic("bean: " + err.Error())
	}
}

// New 返回一个由 src 拷出来的 D。
//
// after 是可选的收尾回调，同名规则接不上的字段在这里补——改过名的、要计算的、
// 要拼几个源字段的，都走这儿。
//
// 回调**只收 dst**：src 就在调用处的作用域里，闭包直接捕获，不用再当参数传一遍
// （Go 的函数字面量必须写全形参类型，少一个参数就少写一个类型名）。
//
//	bean.New[dto.LLMExperimentRunPageIn](r, func(in *dto.LLMExperimentRunPageIn) {
//		in.Experiment = r.Name
//	})
func New[D, S any](src S, after ...func(dst *D)) D {
	var d D
	Copy(&d, src)
	for _, fn := range after {
		fn(&d)
	}
	return d
}

// List 逐行拷贝，after 对每一行各跑一次。空输入返回空切片而不是 nil——JSON 里 [] 比 null 好接。
//
// 这里的回调**要收 src**，和 New 不同：每一行的源值在调用处没有名字，捕获不到。
func List[D, S any](src []S, after ...func(src S, dst *D)) []D {
	out := make([]D, len(src))
	for i := range src {
		Copy(&out[i], src[i])
		for _, fn := range after {
			fn(src[i], &out[i])
		}
	}
	return out
}

// Register 注册一对类型的转换，给 copier 转不动的字段用（如 time.Time → string）。
// 写在 init 里：copier 每次调用都重建转换表，晚注册不会报错，只会让先跑的那些拷贝
// 悄悄漏掉字段。
func Register[S, D any](fn func(S) D) {
	mu.Lock()
	defer mu.Unlock()
	converters = append(converters, copier.TypeConverter{
		SrcType: *new(S),
		DstType: *new(D),
		Fn: func(src any) (any, error) {
			return fn(src.(S)), nil
		},
	})
}

var (
	mu         sync.RWMutex
	converters []copier.TypeConverter
)

func option() copier.Option {
	mu.RLock()
	defer mu.RUnlock()
	return copier.Option{Converters: converters}
}

// copier 的 set() 只判 ConvertibleTo，不判 Kind——而 Go 的 int → string 是合法转换，
// 结果却是那个码点的字符（65 → "A"）而不是 "65"。这几条转换器把这个坑堵上：注册过的
// 类型对优先于 ConvertibleTo。
func init() {
	Register(strconv.Itoa)
	Register(func(v int64) string { return strconv.FormatInt(v, 10) })
	Register(func(v int32) string { return strconv.FormatInt(int64(v), 10) })
	Register(func(v uint) string { return strconv.FormatUint(uint64(v), 10) })
	Register(func(v uint64) string { return strconv.FormatUint(v, 10) })
}
