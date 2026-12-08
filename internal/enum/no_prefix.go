// Package enum 集中定义领域内的枚举（带类型的 string 常量），消除魔法字符串。
package enum

// NoPrefix 业务编号的前缀，配合 util/generateNoUtil 使用：
//
//	agent.AgentNo = generateNoUtil.New(enum.NoPrefixAgent)   // AGT20260824153045k3m9
//
// **前缀集中登记在这一处**，不要在各自的 service 里写字面量——散着写迟早有两个模块撞同一个
// 前缀，而那时候编号已经落了库，改不动了。加新模块时在下面追加一行，顺手扫一眼有没有重复。
//
// 约定：
//   - **三个大写字母**。大写是为了和后面的时间段、随机段（小写字母+数字）在视觉上一刀切开——
//     编号不带分隔符，靠大小写变化断句
//   - **只用字母，不能带数字**。数字结尾的前缀和紧跟着的时间段连起来就分不清边界了
//   - **不能出现字母颠倒的一对**（如 PT / TP）。两字符互换是最常见的手误，而两个互为颠倒的
//     前缀会让手误变成「另一个合法编号」——不报错，是各查各的表都能查到东西。
//     这条是三字母而不是两字母的直接原因：两字母的助记空间挤到 15 个实体就开始互相打架了
//
// 编号规则与理由见 docs/开发规范/后端Go开发规范.md §十四；这个文件本身照抄 console 的
// internal/enum/no_prefix.go，两边的约定必须保持一致（哪天两个仓库合并成一个 module，
// 不能出现同一个前缀在两边指代不同实体）。
type NoPrefix string

// 已启用。
const (
	NoPrefixAgent NoPrefix = "AGT" // 智能体 ap_agent
	NoPrefixTool  NoPrefix = "TOL" // 工具 ap_tool
	NoPrefixModel NoPrefix = "MDL" // 模型 ap_model
	NoPrefixSkill NoPrefix = "SKL" // 技能 ap_skill
	NoPrefixMcp   NoPrefix = "MCP" // MCP ap_mcp
	// 事件账本（二期 T2）。网关在没收到调用方会话编号时代为生成会话编号；运行编号每次请求都生成。
	NoPrefixConversation NoPrefix = "CVS" // 会话 ap_conversation
	NoPrefixRun          NoPrefix = "RUN" // 运行 ap_run（同时用作 SSE 流 id）
	NoPrefixFile         NoPrefix = "FIL" // 文件 ap_file
	NoPrefixMemory       NoPrefix = "MEM" // 长期记忆 ap_memory
)

// 待启用：新业务资源落地前先在这里占一个前缀，防止两个人同时开发两个模块时撞车。
// 加一行、写清楚它对应哪张表，暂时不用管有没有代码在用它。
//
// 智能体平台域的资源现在全部启用（AGT / TOL / MDL / SKL / MCP，两两之间都不是字母
// 颠倒的一对），这里暂时空着；新占前缀时在下面重新开一个 const 块。

func (p NoPrefix) String() string { return string(p) }
