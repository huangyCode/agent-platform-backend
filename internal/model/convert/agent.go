package convert

import (
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/model/dto"
	"backend/internal/model/req"
	"backend/internal/model/resp"
	"backend/internal/util/bean"
)

// 本文件是 agent 资源的全部层间转换。开头是五个操作共用的 ToAgentResp，
// 其后按接口注册顺序排列：Page / Detail / Create / Update / Delete / StatusUpdate / Copy，
// 最后是只在本文件内部复用的 AgentSkill 搬运函数。

// ToAgentResp dto.AgentOut → resp.AgentResp，Detail / Create / Update / Copy / StatusUpdate
// 五个操作共用（理由见 dto.AgentOut 与 resp.AgentResp 的注释）。Tools/Skills 两个嵌套
// 切片字段名两两相同（dto.AgentToolOut ↔ resp.AgentToolResp、dto.AgentSkillOut ↔
// resp.AgentSkillResp，含内层 Requires），bean 递归拷贝整段搞定，不用手写循环，
// 写法同 convert/skill.go 的 ToSkillResp。
func ToAgentResp(out dto.AgentOut) resp.AgentResp {
	return bean.New[resp.AgentResp](out)
}

// ToAgentPageIn 全部字段同名（PageNum/PageSize 从内嵌的 PageQueryReq 拉平过来），
// bean.New 一行拷完。
func ToAgentPageIn(r req.AgentPageReq) dto.AgentPageIn {
	return bean.New[dto.AgentPageIn](r)
}

// ToAgentPageCondition dto → mapper 的查询条件。
//
// **条件也必须走 convert**：调用处堆 mapper.AgentPageCondition{...} 字面量，等条件长到
// 十几个（列表接口一定会）service 就没法读了，而且字段写反编译器不吭声。
func ToAgentPageCondition(in dto.AgentPageIn) mapper.AgentPageCondition {
	return bean.New[mapper.AgentPageCondition](in)
}

// ToAgentPageResp 逐行转换，复用 ToAgentResp——列表行和详情本来就是同一种形状。
func ToAgentPageResp(items []dto.AgentOut) []resp.AgentResp {
	out := make([]resp.AgentResp, len(items))
	for i, item := range items {
		out[i] = ToAgentResp(item)
	}
	return out
}

func ToAgentDetailIn(r req.AgentDetailReq) dto.AgentDetailIn {
	return dto.AgentDetailIn{AgentNo: r.No}
}

// ToAgentCreateIn Name/Description/SystemPrompt/ModelNo/ToolNos/McpNos/MultiAgent/
// SubAgentNos/CreatedBy 全部同名直拷；Skills 是 []req.AgentSkillReq → []entity.AgentSkill，
// 两边不是同一个类型，after 回调里单独转换。
func ToAgentCreateIn(r req.AgentCreateReq) dto.AgentCreateIn {
	return bean.New[dto.AgentCreateIn](r, func(in *dto.AgentCreateIn) {
		in.Skills = toAgentSkillList(r.Skills)
	})
}

// ToAgentUpdateIn No → AgentNo 同名规则接不上（req 的路径参数叫 No，dto 里叫 AgentNo，
// 见开发规范 §三「dto 是扁平包，类型要带域前缀」），跟 Skills 一起在 after 回调里补。
func ToAgentUpdateIn(r req.AgentUpdateReq) dto.AgentUpdateIn {
	return bean.New[dto.AgentUpdateIn](r, func(in *dto.AgentUpdateIn) {
		in.AgentNo = r.No
		in.Skills = toAgentSkillList(r.Skills)
	})
}

func ToAgentDeleteIn(r req.AgentDeleteReq) dto.AgentDeleteIn {
	return dto.AgentDeleteIn{AgentNo: r.No}
}

func ToAgentStatusUpdateIn(r req.AgentStatusUpdateReq) dto.AgentStatusUpdateIn {
	return dto.AgentStatusUpdateIn{AgentNo: r.No, Status: r.Status}
}

func ToAgentCopyIn(r req.AgentCopyReq) dto.AgentCopyIn {
	return dto.AgentCopyIn{AgentNo: r.No}
}

// toAgentSkillList 是 AgentSkill 在 req/entity 之间的搬运（入参方向：创建、编辑都要用），
// 抽出来避免两处各写一遍。出参方向（entity.AgentSkill → resp）不需要它——AgentOut.Skills
// 是解析好的 dto.AgentSkillOut，ToAgentResp 靠 bean 递归拷贝，见该函数的注释。
func toAgentSkillList(list []req.AgentSkillReq) []entity.AgentSkill {
	return bean.List[entity.AgentSkill](list)
}
