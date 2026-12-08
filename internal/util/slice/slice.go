// Package slice 是切片的通用操作。泛型实现，编译期检查——和 util/bean 的反射拷贝
// 不是一回事：bean 按字段名搬字段，这里按你给的函数逐个转换。
package slice

// Map 逐个转换。空输入返回空切片而不是 nil——JSON 里 [] 比 null 好接。
func Map[S, D any](src []S, fn func(S) D) []D {
	out := make([]D, len(src))
	for i, v := range src {
		out[i] = fn(v)
	}
	return out
}

// Page 内存切页，越界一律夹到边界。页码从 1 开始。
//
// ⚠ 只给「过滤条件推不下 SQL」的存量接口用（见规范 §八）。新接口一律把分页下推到 mapper。
func Page[T any](list []T, page, pageSize int) []T {
	start := min((page-1)*pageSize, len(list))
	return list[start:min(start+pageSize, len(list))]
}

// KeyBy 把切片索引成 map，用来免掉 N+1 查询。key 重复时后者覆盖前者。
func KeyBy[S any, K comparable](src []S, key func(S) K) map[K]S {
	out := make(map[K]S, len(src))
	for _, v := range src {
		out[key(v)] = v
	}
	return out
}
