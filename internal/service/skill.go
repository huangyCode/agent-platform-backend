package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"backend/internal/client/objectstore"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	"backend/internal/enum"
	"backend/internal/model/convert"
	"backend/internal/model/dto"
	"backend/internal/util/bean"
	"backend/internal/util/generateNoUtil"
)

// SkillService 技能的领域逻辑：增删改、启停、依赖清单。
//
// # 版本语义
//
// ap_skill 的唯一键是 (skill_no, version)：同一个 skill_no 下可以有多行，每行是一个
// 不可变的已发布版本（DDL 注释：「智能体绑定的 (skillNo, version)」；前端版本字段提示：
// 「发布即冻结；已绑定的智能体仍指向它当时绑的版本，不会被这次修改影响」）。
//
// 但前端只有一个编辑表单、一个 rowKey=skillNo 的列表，没有单独的「发布新版本」入口，
// 所以这里定的规则是：
//   - 列表 / 详情 / 启停：只看得到、只能动这个 skill_no 下**最新**的一行（FindLatestByNo）。
//     历史版本对管理员是只读存档，不通过这套接口暴露。
//   - 编辑（SkillUpdate）：提交的 version 和当前最新版本**相同** → 原地改这一行；
//     **不同** → 插入新行（旧版本原样保留，已绑定它的智能体不受影响），版本号如果
//     和这个 skill_no 下任何历史版本重复则 409。
//   - 删除：删的是这个 skill_no 下**全部版本**（删除确认文案："「X」的所有版本都将被
//     删除"），不是删某一行。
//   - 启停：只切最新那一行的 status。⚠ 网关取「该编号下最新的已启用版本」，如果某个
//     历史版本单独还是 enabled 状态，这里不会去动它——这本身是个已知但尚未对齐的缺口
//     （ap_agent_capability 目前也只存 skill_no、不存 version，"绑定锁版本"在网关那边
//     还没真正落地，entity/ap_agent.go 里有同一个缺口的记录），等版本绑定问题解决后
//     一并处理，不是这次要解的范围。
//
// # 依赖清单
//
// 技能依赖的工具/MCP 存在关联表 ap_skill_requirement（ref_type + ref_no，不是名字），
// 见 sql/20260825/02-ap_skill依赖拆关联表.sql。展示时把 ref_no 解析成人能看的名字
// （目前只有 tool 能解析，mcp 那张表还没建）。
type SkillService struct {
	skills *mapper.SkillMapper
	reqs   *mapper.SkillRequirementMapper
	tools  *mapper.ToolMapper // 校验 ref_type=tool 时 ref_no 是否真实存在，并解析成展示名
	txm    *mapper.TransactionManager
	store  *objectstore.Client // 技能正文的对象存储出口，保存链路双写（见 entity.Skill.Content 的注释）
}

func NewSkillService(
	skills *mapper.SkillMapper,
	reqs *mapper.SkillRequirementMapper,
	tools *mapper.ToolMapper,
	txm *mapper.TransactionManager,
	store *objectstore.Client,
) *SkillService {
	return &SkillService{skills: skills, reqs: reqs, tools: tools, txm: txm, store: store}
}

// skillObjectMeta 保存正文前算好提货单三件套：对象 key（{skill_no}/{version}.md，
// 规则定死）、SHA-256（hex 小写）、字节数。库和对象存储写的是同一份 content，
// 摘要在这里算一次、两边共用，不存在算出来对不上的问题。
func skillObjectMeta(skillNo, version, content string) (key, sum string, size int64) {
	digest := sha256.Sum256([]byte(content))
	return objectstore.SkillObjectKey(skillNo, version), hex.EncodeToString(digest[:]), int64(len(content))
}

// SkillPage 分页。过滤与翻页全在 SQL 里，这里只负责把行装成视图（含依赖清单）。
func (s *SkillService) SkillPage(ctx context.Context, in dto.SkillPageIn) (*dto.SkillPageOut, error) {
	rows, total, err := s.skills.FindPage(ctx, convert.ToSkillPageCondition(in))
	if err != nil {
		return nil, err
	}
	items, err := s.toSkillOutList(ctx, rows)
	if err != nil {
		return nil, err
	}
	return &dto.SkillPageOut{Items: items, Total: total}, nil
}

// SkillEnabledList 可用技能清单，不分页。智能体表单勾选技能时用它。
func (s *SkillService) SkillEnabledList(ctx context.Context) ([]dto.SkillOut, error) {
	rows, err := s.skills.FindByStatus(ctx, enum.RunnableEnabled.String())
	if err != nil {
		return nil, err
	}
	return s.toSkillOutList(ctx, rows)
}

// SkillDetail 详情：该编号下最新版本。
func (s *SkillService) SkillDetail(ctx context.Context, in dto.SkillDetailIn) (*dto.SkillOut, error) {
	row, err := s.mustFindLatest(ctx, in.SkillNo)
	if err != nil {
		return nil, err
	}
	out, err := s.toSkillOut(ctx, *row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SkillContent 只取正文。运行时的 read_skill 工具最终打的也是这个方法。
func (s *SkillService) SkillContent(ctx context.Context, in dto.SkillContentIn) (*dto.SkillContentOut, error) {
	row, err := s.mustFindLatest(ctx, in.SkillNo)
	if err != nil {
		return nil, err
	}
	return &dto.SkillContentOut{Content: row.Content}, nil
}

// SkillCreate 新建技能：全新编号，第一个版本。默认 enabled。
func (s *SkillService) SkillCreate(ctx context.Context, in dto.SkillCreateIn) (*dto.SkillOut, error) {
	if err := validateFrontmatter(in.Content, in.Name, in.Description); err != nil {
		return nil, err
	}
	if err := s.checkSkillNameFree(ctx, in.Name, ""); err != nil {
		return nil, err
	}
	if err := s.validateRequirements(ctx, in.Requires); err != nil {
		return nil, err
	}

	row := entity.Skill{
		SkillNo:     generateNoUtil.New(enum.NoPrefixSkill),
		Name:        in.Name,
		Description: in.Description,
		Version:     in.Version,
		Content:     in.Content,
		HasScripts:  in.HasScripts,
		Enforcement: normalizeEnforcement(in.Enforcement),
		Status:      enum.RunnableEnabled.String(),
		CreatedBy:   in.CreatedBy,
	}
	row.ObjectKey, row.ContentSHA256, row.SizeBytes = skillObjectMeta(row.SkillNo, row.Version, in.Content)

	err := s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.skills.Create(ctx, &row); err != nil {
			return err
		}
		if err := s.reqs.ReplaceBySkillVersion(ctx, row.SkillNo, row.Version, toRequirementRows(row.SkillNo, row.Version, in.Requires)); err != nil {
			return err
		}
		// 对象存储放在事务末尾：PUT 失败整个事务回滚，不允许「库里有、存储没有」的
		// 静默不一致。反过来（对象已 PUT、库回滚）只多一个没人引用的对象，无害。
		return s.store.PutSkillContent(ctx, row.ObjectKey, in.Content)
	})
	if err != nil {
		return nil, err
	}

	out, err := s.toSkillOut(ctx, row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SkillUpdate 编辑。版本语义见本文件顶部的模块级注释。
func (s *SkillService) SkillUpdate(ctx context.Context, in dto.SkillUpdateIn) (*dto.SkillOut, error) {
	latest, err := s.mustFindLatest(ctx, in.SkillNo)
	if err != nil {
		return nil, err
	}
	if err := validateFrontmatter(in.Content, in.Name, in.Description); err != nil {
		return nil, err
	}
	if err := s.checkSkillNameFree(ctx, in.Name, in.SkillNo); err != nil {
		return nil, err
	}
	if err := s.validateRequirements(ctx, in.Requires); err != nil {
		return nil, err
	}

	objectKey, contentSHA, sizeBytes := skillObjectMeta(in.SkillNo, in.Version, in.Content)

	var row entity.Skill
	if in.Version == latest.Version {
		// 版本没变：原地更新这一行，不新增版本。对象 key 也没变（key 里只有编号和版本），
		// PUT 是同 key 覆盖写。
		fields := map[string]any{
			"name":           in.Name,
			"description":    in.Description,
			"content":        in.Content,
			"has_scripts":    in.HasScripts,
			"enforcement":    normalizeEnforcement(in.Enforcement),
			"object_key":     objectKey,
			"content_sha256": contentSHA,
			"size_bytes":     sizeBytes,
		}
		err = s.txm.Do(ctx, func(ctx context.Context) error {
			if err := s.skills.UpdateByID(ctx, latest.ID, fields); err != nil {
				return err
			}
			if err := s.reqs.ReplaceBySkillVersion(ctx, in.SkillNo, in.Version, toRequirementRows(in.SkillNo, in.Version, in.Requires)); err != nil {
				return err
			}
			// PUT 失败整个事务回滚，理由见 SkillCreate 里的同一条注释。
			return s.store.PutSkillContent(ctx, objectKey, in.Content)
		})
		if err != nil {
			return nil, err
		}
		row = *latest
		row.Name, row.Description, row.Content, row.HasScripts = in.Name, in.Description, in.Content, in.HasScripts
		row.Enforcement = normalizeEnforcement(in.Enforcement)
		row.ObjectKey, row.ContentSHA256, row.SizeBytes = objectKey, contentSHA, sizeBytes
	} else {
		// 版本变了：发布新版本，插新行，旧版本原样保留。
		existing, err := s.skills.FindByNoAndVersion(ctx, in.SkillNo, in.Version)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return nil, ErrConflict("「%s」已有版本 %s，请换一个版本号", in.Name, in.Version)
		}
		row = entity.Skill{
			SkillNo:     in.SkillNo,
			Name:        in.Name,
			Description: in.Description,
			Version:     in.Version,
			Content:     in.Content,
			HasScripts:  in.HasScripts,
			Enforcement: normalizeEnforcement(in.Enforcement),
			Status:      enum.RunnableEnabled.String(), // 新版本默认可用，同 SkillCreate
			CreatedBy:   latest.CreatedBy,              // 沿用技能首次创建的人，不是这次操作人
		}
		row.ObjectKey, row.ContentSHA256, row.SizeBytes = objectKey, contentSHA, sizeBytes
		err = s.txm.Do(ctx, func(ctx context.Context) error {
			if err := s.skills.Create(ctx, &row); err != nil {
				return err
			}
			if err := s.reqs.ReplaceBySkillVersion(ctx, row.SkillNo, row.Version, toRequirementRows(row.SkillNo, row.Version, in.Requires)); err != nil {
				return err
			}
			// PUT 失败整个事务回滚，理由见 SkillCreate 里的同一条注释。
			return s.store.PutSkillContent(ctx, row.ObjectKey, in.Content)
		})
		if err != nil {
			return nil, err
		}
	}

	out, err := s.toSkillOut(ctx, row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SkillDelete 删除：这个 skill_no 下**全部版本**一起删，理由见模块级注释。
// 不检查是否已被智能体绑定——和 ToolDelete 同一个产品决定，确认文案已经把后果说清楚了。
func (s *SkillService) SkillDelete(ctx context.Context, in dto.SkillDeleteIn) error {
	if _, err := s.mustFindLatest(ctx, in.SkillNo); err != nil {
		return err
	}
	return s.txm.Do(ctx, func(ctx context.Context) error {
		if err := s.reqs.DeleteBySkillNo(ctx, in.SkillNo); err != nil {
			return err
		}
		return s.skills.DeleteBySkillNo(ctx, in.SkillNo)
	})
}

// SkillStatusUpdate 启用 / 禁用：只切最新那一行，理由见模块级注释。
func (s *SkillService) SkillStatusUpdate(ctx context.Context, in dto.SkillStatusUpdateIn) (*dto.SkillOut, error) {
	latest, err := s.mustFindLatest(ctx, in.SkillNo)
	if err != nil {
		return nil, err
	}
	if latest.Status != in.Status {
		if err := s.skills.UpdateByID(ctx, latest.ID, map[string]any{"status": in.Status}); err != nil {
			return nil, err
		}
		latest.Status = in.Status
	}
	out, err := s.toSkillOut(ctx, *latest)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// mustFindLatest 查不到就返回 404 业务错误。**状态码由领域层声明**，api / biz 都不做翻译。
func (s *SkillService) mustFindLatest(ctx context.Context, skillNo string) (*entity.Skill, error) {
	row, err := s.skills.FindLatestByNo(ctx, skillNo)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound("技能不存在")
	}
	return row, nil
}

// checkSkillNameFree 技能名全局唯一（跨 skill_no，不局限最新版本）：模型按名字调
// read_skill，重名的话模型自己也分不清该读哪一份。selfSkillNo 是编辑场景下自己的
// 编号——同一个技能换版本时名字通常不变，不能把自己判成重名。
func (s *SkillService) checkSkillNameFree(ctx context.Context, name, selfSkillNo string) error {
	row, err := s.skills.FindByName(ctx, name)
	if err != nil {
		return err
	}
	if row != nil && row.SkillNo != selfSkillNo {
		return ErrConflict("技能名 %q 已被占用", name)
	}
	return nil
}

// validateRequirements 校验依赖清单：ref_type=tool 的必须是真实存在的工具编号；
// ref_type=mcp 的暂时放行——ap_mcp 表还没建，没有地方可查，见迁移脚本里的同一条注释。
func (s *SkillService) validateRequirements(ctx context.Context, items []dto.SkillRequirementIn) error {
	for _, it := range items {
		if it.RefType != enum.RefTypeTool.String() {
			continue
		}
		tool, err := s.tools.FindByNo(ctx, it.RefNo)
		if err != nil {
			return err
		}
		if tool == nil {
			return ErrInvalid("依赖的工具编号 %q 不存在", it.RefNo)
		}
	}
	return nil
}

// toRequirementRows dto → entity，落库用。
func toRequirementRows(skillNo, version string, items []dto.SkillRequirementIn) []entity.SkillRequirement {
	rows := make([]entity.SkillRequirement, len(items))
	for i, it := range items {
		rows[i] = entity.SkillRequirement{
			SkillNo: skillNo,
			Version: version,
			RefType: it.RefType,
			RefNo:   it.RefNo,
		}
	}
	return rows
}

// toSkillOut entity → 领域视图，**就地用 bean**（不进 model/convert，理由见 toToolOut），
// 附带把依赖清单查出来并解析展示名。
func (s *SkillService) toSkillOut(ctx context.Context, row entity.Skill) (dto.SkillOut, error) {
	reqRows, err := s.reqs.FindBySkillVersion(ctx, row.SkillNo, row.Version)
	if err != nil {
		return dto.SkillOut{}, err
	}
	requires, err := s.toRequirementOutList(ctx, reqRows)
	if err != nil {
		return dto.SkillOut{}, err
	}
	out := bean.New[dto.SkillOut](row)
	out.Requires = requires
	return out, nil
}

func (s *SkillService) toSkillOutList(ctx context.Context, rows []entity.Skill) ([]dto.SkillOut, error) {
	out := make([]dto.SkillOut, len(rows))
	for i, row := range rows {
		o, err := s.toSkillOut(ctx, row)
		if err != nil {
			return nil, err
		}
		out[i] = o
	}
	return out, nil
}

// toRequirementOutList 把 ref_no 解析成展示名。tool 类型查 ap_tool.name；
// mcp 类型查不到（ap_mcp 表还没建），RefName 留空，前端兜底显示 RefNo。
func (s *SkillService) toRequirementOutList(ctx context.Context, rows []entity.SkillRequirement) ([]dto.SkillRequirementOut, error) {
	out := make([]dto.SkillRequirementOut, len(rows))
	for i, row := range rows {
		refName := ""
		if row.RefType == enum.RefTypeTool.String() {
			tool, err := s.tools.FindByNo(ctx, row.RefNo)
			if err != nil {
				return nil, err
			}
			if tool != nil {
				refName = tool.Name
			}
		}
		out[i] = dto.SkillRequirementOut{RefType: row.RefType, RefNo: row.RefNo, RefName: refName}
	}
	return out, nil
}

// frontmatterBlockRE / frontmatterKVRE 复刻前端 src/service/skill.ts 的 parseFrontmatter：
// 只认最简单的 key: value，不引入 YAML 解析器（frontmatter 就这两三个字段），
// 两边解析规则必须一致，否则前端解析出来回填的值和后端校验的结果对不上。
var (
	frontmatterBlockRE = regexp.MustCompile(`(?s)^---\r?\n(.*?)\r?\n---`)
	frontmatterKVRE    = regexp.MustCompile(`^([a-zA-Z_]+):\s*(.*)$`)
)

func parseFrontmatter(content string) (name, description string) {
	m := frontmatterBlockRE.FindStringSubmatch(strings.TrimSpace(content))
	if m == nil {
		return "", ""
	}
	for _, line := range strings.Split(m[1], "\n") {
		kv := frontmatterKVRE.FindStringSubmatch(strings.TrimSpace(strings.TrimRight(line, "\r")))
		if kv == nil {
			continue
		}
		v := strings.Trim(kv[2], `"'`)
		switch kv[1] {
		case "name":
			name = v
		case "description":
			description = v
		}
	}
	return name, description
}

// validateFrontmatter 校验正文里的 frontmatter 与提交的 name/description 一致。
//
// 前端表单本身**不让人另填**，name/description 是从 content 解析出来回填的
// （src/pages/skill/list/SkillFormDialog.tsx）；这里校验防的是绕过前端的调用方直接
// 交叉写两处不一致的数据——网关塞进 system prompt 的名字和模型 read_skill 时读到的
// 正文对不上，模型自己会懵。
func validateFrontmatter(content, name, description string) error {
	fmName, fmDescription := parseFrontmatter(content)
	if fmName == "" || fmDescription == "" {
		return ErrInvalid("SKILL.md 正文缺少 frontmatter：开头需要一段 --- 包裹的 name / description")
	}
	if fmName != name {
		return ErrInvalid("提交的技能名 %q 与正文 frontmatter 里的 name %q 不一致", name, fmName)
	}
	if fmDescription != description {
		return ErrInvalid("提交的描述与正文 frontmatter 里的 description 不一致")
	}
	return nil
}

// normalizeEnforcement 空串兜底为 optional——旧前端不传该字段时保持现状语义。
func normalizeEnforcement(v string) string {
	if v == "required" {
		return v
	}
	return "optional"
}
