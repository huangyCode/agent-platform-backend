# 后端 Go 开发规范

> **这份是分层与编码的权威**；`README.md` 讲的是「这个仓库怎么跑起来」（技术栈、目录、
> 配置、启动、提交前检查），两者不重复。
>
> 本文来自 mlops/console 的同名规范（定稿于 2026-08-10 的分层重构），是**同一套**分层、
> 命名与约束——两个仓库的代码看起来必须像一个人写的。文中少数样例仍用 console 的领域名
> （实验 / run / sweep），规则不受影响；本项目的对应实现看 §二 与 `internal/**/agent*.go`。

## 这份文档解决什么

**代码里的 for 和 if 太多，读起来吃力。** 根因不是循环本身，是一个函数同时干四件事——
校验、转换、构造、持久化，四件事的分支堆在同一层缩进里，读的人得一直记着「现在在哪一段」。

所以本文的核心只有一条：**每一层、每个函数，只回答一个问题。**

---

## 一、四层

```
routes.go            绑什么参、怎么响应        commonapi.Query(expAPI.RunPage)
  │
internal/api/*       controller：收 Req、给 Resp，处理 gin 相关的事
  │                  **不含任何业务判断**
internal/biz/*       接口编排：Req → 领域调用 → Resp
  │                  不认识 gin，认识 Req/Resp
internal/service/*   领域逻辑
  │                  不认识 Req/Resp，不认识 HTTP
internal/dao/mapper/* 唯一允许写 gorm 查询的地方
  │
internal/dao/entity/* 只有字段和 TableName()

横向（不属于任何一层，被各层调用）：
internal/model/{req,resp,dto}       各层的出入参类型
internal/model/convert[/condition]  对象之间的转换，见 §三
internal/util/{bean,slice}          bean=按字段名反射拷贝；slice.Map=泛型逐个转换
```

依赖**单向向下**。不允许反向或跨层：handler 不能直接拿 mapper，service 里不能手写 `gorm.DB`。

外部系统（Argo / MLflow / K8s / Grafana / 飞书 / 网关）统一走 `internal/client/<name>`，由
service 调用；不要在 handler 或 mapper 里直接发 HTTP。

### 为什么加 biz 层

原来是三层，于是「接口形态的编排」无处安放，只能堆进 controller：过滤、分页切片、多个
service 拼装、DTO 转换。**那既不是 HTTP 的事，也不该进 service**——service 不该知道
「一页 20 条」这种东西。

判断一段逻辑属于哪层，问一句：

| 问题 | 答案 | 归属 |
|---|---|---|
| 换个前端（比如给 CLI 用）还需要吗？ | 不需要 | biz |
| 换个 web 框架还需要吗？ | 不需要 | api |
| 换个存储还需要吗？ | 不需要 | mapper |
| 都需要 | | service |

---

## 二、一个接口的完整样板

以「智能体列表分页」为例，从上到下。本项目的 agent 域是**全链路参考实现**，
新接口照着它写。

**routes.go / Register** —— 绑什么参、怎么响应，写在这一行

```go
func (a *AgentAPI) Register(g *gin.RouterGroup) {
	g.GET("/agent", commonapi.Query(a.AgentPage))
	g.POST("/agent", commonapi.Body(a.AgentCreate))
}
```

> ⚠ agent 域的 URL 是 `/agent` 不是 `/agent-page`——这一处偏离了下面 §三 定的
> 「资源段单数 + `-list`/`-page` 后缀」默认约定，原因是这组接口对接的是一个已经写死的
> 外部契约（agent-platform-frontend），不是自由设计。**没有外部契约约束时，照 §三 的
> 默认写法**，不要把这个例外当成新的默认。

**req** —— 校验规则写在 tag 上

```go
type AgentPageReq struct {
	PageQueryReq
	Search string `form:"search"`
	Status string `form:"status" binding:"omitempty,oneof=running stopped"`
}
```

**api** —— 一行转发

```go
func (a *AgentAPI) AgentPage(c *gin.Context, r req.AgentPageReq) (*resp.AgentPage, error) {
	return a.biz.AgentPage(c.Request.Context(), r)
}
```

**convert** —— 两个方向的字段搬运都在这里，同名字段交给 `bean`

```go
func ToAgentPageIn(r req.AgentPageReq) dto.AgentPageIn {
	return bean.New[dto.AgentPageIn](r)   // PageNum/PageSize 从内嵌的 PageQueryReq 拉平过来
}

func ToAgentPageResp(items []dto.AgentOut) []resp.AgentResp {
	out := make([]resp.AgentResp, len(items))
	for i, item := range items {
		out[i] = ToAgentResp(item)   // 逐行转换，复用详情接口同一个 ToAgentResp
	}
	return out
}
```

**biz** —— 只有编排，没有字段赋值

```go
func (b *AgentBiz) AgentPage(ctx context.Context, r req.AgentPageReq) (*resp.AgentPage, error) {
	out, err := b.agents.AgentPage(ctx, convert.ToAgentPageIn(r))
	if err != nil {
		return nil, err
	}
	page := resp.NewPage(convert.ToAgentPageResp(out.Items), out.Total, r.PageNum, r.PageSize)
	return &page, nil
}
```

**service** —— 领域逻辑：查条件下推给 mapper，再把行装成视图

```go
func (s *AgentService) AgentPage(ctx context.Context, in dto.AgentPageIn) (*dto.AgentPageOut, error) {
	rows, total, err := s.agents.FindPage(ctx, convert.ToAgentPageCondition(in))
	... // 把 entity 行逐个装成 dto.AgentOut（entity → 领域视图，就地用 bean，见 §三）；
	    // 等 user 服务接进来，created_by 存的编号要在这里批量查一次用户表补人名，
	    // 不要逐行查（见 §十三）
}
```

**mapper** —— `WHERE` + `COUNT` + `LIMIT/OFFSET`，见 §八 §九

## 三、命名

### 一个操作 = 名词 + 形式

**四层用同一个词**，从 URL 一路到 mapper 都能对上：

```
URL      GET /experiment/:name/run-page
api      RunPage(c, req.ExperimentRunPageReq)   (*resp.ExperimentRunPage, error)
biz      RunPage(ctx, req.ExperimentRunPageReq) (*resp.ExperimentRunPage, error)
service  RunPage(ctx, dto.LLMExperimentRunPageIn) (*dto.LLMExperimentRunPageOut, error)
mapper   FindPage(ctx, TrainingRunPageCondition)
```

**这条约束 service 和 mapper 的方法名，不只是 api/biz。** 方法名同样不许用复数，
集合一律用形式后缀表达：

| ❌ | ✅ | 为什么 |
|---|---|---|
| `EngineOptions` | `EngineOptionList` | 复数；且看不出分不分页 |
| `ListSweeps` | `SweepList` | 动词在前 + 复数 |
| `RunsByStage` | `StageRunList` | 复数 |
| `CompareRuns` | `RunCompare` | 复数 |
| `GetRun` / `GetSweep` | `RunDetail` / `SweepDetail` | `Get` 不携带信息，`detail` 才是形式 |
| `CreateStageWorkflow` | `RunCreate` | 名词在前 |
| `List` / `Stop` | `ExperimentList` / `RunStop` | 光看方法名不知道操作的是什么 |

最后一行是重点：`ExperimentService.List(ctx)` 读起来像「列出 service」。方法挂在哪个
struct 上不构成上下文——调用处写的是 `b.exp.List(ctx)`，跳过去之前你不知道它返回实验、
run 还是别的什么。

**convert 函数同理**：`ToExperiments` → `ToExperimentListResp`，
`ToSweeps` → `ToSweepListResp`，`ToSweepInput` → `ToSweepCreateIn`——
`To` + 目标类型名，目标类型自己已经带了 `Resp` / `In` / `Out` 后缀。

**形式**那一位的取值：

| | 含义 |
|---|---|
| `page` | 分页，返回 `PageResp`（有 total / pageNum） |
| `list` | 全量数组，不分页 |
| `detail` | 单个对象 |
| `create` / `update` / `delete` | 写操作 |

**名词在前、形式在后**——`run_page` 不是 `page_run`，`RunPageIn` 不是 `PageRunIn`。
排序后同一个名词的文件自然挨在一起。

### 类型与文件

| 后缀 | 用途 | 位置 |
|---|---|---|
| `XxxReq` | HTTP 入参，带 binding tag | `internal/model/req/` |
| `XxxResp` | HTTP 出参 | `internal/model/resp/` |
| `XxxIn` / `XxxOut` | **service 的出入参** | `internal/model/dto/` |
| `ToXxx` | 层间转换函数 | `internal/model/convert/` |

**service 包里不声明数据结构体**，见下。

**文件名 `<域>_<资源>.go`，一个资源一个文件**——该资源全部接口的类型都在里面，
按接口注册顺序排列（Page / Detail / Create / Update / Delete / StatusUpdate / …）：

```
model/req/llm_experiment_run.go      ExperimentRunPageReq、ExperimentRunDetailReq、…
model/dto/llm_experiment_run.go      LLMExperimentRunPageIn / Out、…DetailIn / Out、…
model/convert/llm_experiment_run.go  ToLLMExperimentRunPageIn、ToExperimentRunPageResp、…
model/resp/llm_experiment_run.go     ExperimentRunResp、ExperimentRunPage（分页别名）
```

**不是一个接口一个文件**（2026-08-25 改）。文件数的量纲原来是 `资源 × 操作 × 3`，
agent 一个域两个资源就已经 52 个文件，其中十个是 10 行的纯搬运——加接口就加文件，
改一个接口要在四个包里跳四次。改成一个资源一个文件后量纲变成 `资源 × 3`，**与接口
数量脱钩**，同资源的字段还能一眼扫完，命名不一致更容易被发现。

> ⚠ 这一条只改**文件怎么分**，没有放松任何类型层面的规则：req/dto/resp 的包边界、
> 下面「每个接口一套结构体，不共用」、「转换一律走 convert + bean」全部照旧。
> 合并的是文件，不是类型。

> 跨资源共用的基础结构体（`req.PageQueryReq`、`resp.PageResp`、`convert/bean.go` 里的
> 时间转换器注册）仍然单独成文件——它们不属于任何一个资源。

> ⚠ **文件名不能以 `_test.go` 结尾**——Go 会把它当测试文件排除在构建之外，
> 类型编译时「不存在」，而报错出现在引用它的**别的包**里，离现场很远。
> 本库踩过两次：`req/cluster_test.go`（`ClusterTestReq`）、`resp/cluster_test.go`
> （`ClusterTestResp`）。操作名带 test 的一律加后缀：`cluster_test_req.go` /
> `cluster_test_resp.go`。

**dto 是扁平包，文件名和类型名都要带域前缀。** 文件叫 `run.go`、类型叫 `RunPageIn`
都太泛——dataset、serving 各自也会有 run 和 page，撞车只是时间问题，而且看到
`dto.RunPageIn` 说不出它属于谁。

**dto 包里每个导出类型都以 `In` 或 `Out` 结尾，没有例外。**

行类型、嵌套类型、被 `Out` 装着的元素类型，一律也用 `Out`——它们是出参的一部分，
方向没变：

```
dto.LLMExperimentRunPageIn          入参
dto.LLMExperimentRunPageOut         出参（含 Total）
dto.LLMExperimentRunPageItemOut     出参里的行            ← 也是 Out
dto.LLMExperimentTrainMetricLineOut 面板里的一条线        ← 也是 Out
```

理由：后缀是**用来一眼判方向**的。允许一部分类型不带后缀，就得逐个点进去看它是入参、
出参还是别的什么；而「行类型算不算 Out」这种判断每次建类型都要做一遍，正是 §三 开头
说的那类「持续存在的判断」。一刀切最省事。

`In` / `Out` 成对，放同一个文件：它们是一个操作的两半，拆开要来回跳。行类型也在同一个
文件——它同样只属于这个接口。

分页响应起别名，否则签名读不下去：

```go
type ExperimentRunPage = PageResp[ExperimentRunResp]
```

用 `=`（类型别名）不是 `type X PageResp[...]`（新类型）——它就是同一个东西换个短名字。

### 每个接口一套自己的结构体，**不共用**

**这是硬规则。** `Req` / `In` / `Out` / `Out` 里的行类型 / `Resp`，一个接口一套，
哪怕两个接口的字段列表一模一样，也各写各的。

```go
// ✅ run 分页有自己的行类型
type LLMExperimentRunPageItem struct { …8 个字段… }

// ❌ 不要让 run 分页、run 详情、实验对比共用一个 Run
```

**为什么**：越靠近接口，可复用性越差。共用之后——

- 「详情页要多一个字段」会连带改到列表页，而列表页根本不需要它
- 「列表页想砍一个字段」又不敢动，因为不知道谁还在用

代价是字段列表会在几个 dto 之间重复。**这是刻意付的**：重复的字段改起来是机械劳动，
而共用类型的耦合要靠人去推理「改这里会影响谁」。

第一次落地就拿到了实际收益：`LLMExperimentRunPageItem` 只有 8 个字段，而存量共用的
`service.Run` 有 14 个——列表页不需要 `Params` / `Steps` / `Config`，共用时它们被白白
带了一路，**每行还要从 DB 解析一遍 SubmitParams JSON 去构造一个页面上根本不显示的字段**。

`convert` 函数同理，本接口专用：run 分页的 `ToExperimentRunPageResp` 不与 run 详情的
`ToRunDetail` 合并——合并就意味着两个接口又共用一个类型。

#### 例外：契约本身就是一种形状的时候

**agent 域的 `dto.AgentOut` / `resp.AgentResp` 是本项目唯一一处刻意共用**：
Detail / Create / Update / Copy / StatusUpdate 五个操作都返回它。这不是偷懒——
对接的外部契约（agent-platform-frontend/src/service/agent.ts）本来就只声明了一个
`Agent` 接口，get/create/update/copy 全部复用它，这是 REST 里「写操作回显完整资源」
的常见惯例，不是我们凭空引入的耦合。

判据：上面两条反对共用的理由——"详情页要多一个字段会连带撑大列表页"、"想砍字段不敢动
因为不知道谁在用"——成立的前提是**这几个接口的字段将来可能各自演化**。而这五个操作
天生就该看到同一份数据，加字段就是五处一起加，不存在"谁不该要这个字段"的问题，耦合
风险根本不会发生。**判断能不能共用，看的是字段变化时是否总是同步发生，不是看当下
字段是不是碰巧长得一样**——纯碰巧的相同（比如两个本该独立演化的接口现在恰好字段一致）
不构成共用的理由，那种情况仍然要按硬规则拆开，理由见上面。

### 对象转换一律走 convert + bean，任何一层都不许手写字段赋值

**这是硬规则，不限于 biz。** 只要是「把一个结构体变成另一个结构体」，就必须是
`internal/model/convert/` 下的一个函数，内部用 `bean`；调用处只能看到一行函数调用。

四个方向都算：

| 转换 | 在哪 | 例子 |
|---|---|---|
| `req` → `dto.In` | `convert` | `ToLLMExperimentRunPageIn` |
| `dto.Out` → `resp` | `convert` | `ToExperimentRunPageResp` |
| `dto.In` → `mapper.Condition` | `convert/condition` | `ToTrainingRunPage` |
| `entity` → 领域视图 | 就地用 `bean` | `toRunView`、`runDecor.pageItem` |

```go
// ❌ 调用处堆字面量——不管它在 biz、service 还是别的什么地方
s.runs.FindPage(ctx, mapper.TrainingRunPageCondition{
	ExperimentID: exp.ID,
	Stage:        in.Stage,
	Paging:       mapper.Paging{Page: in.Page, PageSize: in.PageSize},
})

// ✅
s.runs.FindPage(ctx, condition.ToTrainingRunPage(in, exp.ID))
```

> ⚠ `convert/condition` 是 `convert` 的**子包**，只为绕开一个 import cycle：`convert` 现在
> 还 import `service`（`ToExperiment(service.Experiment)` 那批遗留函数），而 dto → Condition
> 的转换要被 `service` 调用。等那批函数迁完，子包并回 `convert`。见 §十三。

> 例外只有一种：**源头不是对象**。`RoleService.List(ctx, page, pageSize, search, kind)`
> 收的是一串散参数，没有源对象可拷，Condition 只能就地构造——等这些 service 方法也迁到
> `dto.In`，它们同样要走 convert。

每个 `In` 配一个 `ToXxxIn`、每个 `Resp` 配一个 `ToXxxResp`，每个 `Condition` 配一个
`ToXxx`。

```go
// ❌ biz 被赋值撑开，真正的编排（调哪个 service、怎么组装分页）淹在里面
res, err := b.exp.RunPage(ctx, dto.LLMExperimentRunPageIn{
	Experiment: r.Name,
	Stage:      enum.Stage(r.Stage),
	Page:       r.Page,
	PageSize:   r.PageSize,
})

// ✅
res, err := b.exp.RunPage(ctx, convert.ToLLMExperimentRunPageIn(r))
```

四个字段还只是难看，等条件长到十几个（列表接口一定会）biz 就没法读了。而且**赋值本身是会
出错的代码**——`Page` 和 `PageSize` 写反编译器不吭声——把它收在一处，看的时候只看它、
改的时候只改它。

**命名与文件**：函数名 `To` + 目标类型名；一个资源的全部转换函数放同一个文件
`convert/<域>_<资源>.go`，与 req/dto/resp 的分文件方式一致（见 §三「类型与文件」）：

```
convert/llm_experiment_run.go
    ToLLMExperimentRunPageIn      req.ExperimentRunPageReq → dto.LLMExperimentRunPageIn
    ToExperimentRunPageResp       []dto.LLMExperimentRunPageItem → []resp.ExperimentRunResp
    ToLLMExperimentRunDetailIn    …本资源其余接口的转换函数依次往下排
```

只在本资源内部复用的未导出搬运函数（如 agent 的 `toAgentSkillList`）排在文件末尾。

> 不写成 Java 那样的 `LLMExperimentRunPageInConvert.convert(...)`：Go 的命名空间是**包**，
> `convert.ToLLMExperimentRunPageIn(r)` 已经读作「convert 到 LLMExperimentRunPageIn」，
> 再套一个只为挂方法的空结构体是多余的一层。

转换函数同样**每个接口一套**，不合并（见上一节）——指的是**函数**不合并：run 分页的
`ToExperimentRunPageResp` 不和 run 详情的 `ToRunDetail` 并成一个。它们并排住在同一个
`convert/<域>_<资源>.go` 文件里，是文件的分法，不是函数的合并。

### convert 内部用 bean，不手写同名字段

`internal/util/bean` 是 `jinzhu/copier` 的薄封装（copier 早就是本项目的直接依赖，
GORM 同一个作者），四个入口：

```go
bean.Copy(&dst, src)                                 // 拷进已有对象
bean.New[D](src, after ...func(*D)) D                // 造一个新的
bean.List[D](src []S, after ...func(S, *D)) []D      // 逐行拷，空输入返回空切片不是 nil
bean.Register(fn func(S) D)                          // 注册转换器，只在 init 里调
```

匹配规则由 copier 定：**同名**字段，类型可赋值或可转换（`enum.Stage` ↔ `string` 这类
具名类型直接过）/ 注册过转换器 / 双方都是结构体或切片（递归）。内嵌结构体的字段自动
拉平，所以内嵌 `PageQueryReq` 的 Req 白拿 `Page` / `PageSize`。dst 有而 src 没有的
字段保持原样。不想被拷的字段在 dst 上打 `copier:"-"`。

**类型转不动的走 Register，写在 init 里**：

```go
// convert/bean.go
func init() { bean.Register(fmtTime) } // time.Time → "2006-01-02 15:04"
```

**同名规则接不上的字段用 `after` 收尾回调补**，不要为此在 dto 上加映射 tag——那等于
让 dto 记住某个 req 的字段叫什么，正好违反下一节「dto 不认识 HTTP」。

```go
return bean.New[dto.LLMExperimentRunPageIn](r, func(in *dto.LLMExperimentRunPageIn) {
	in.Experiment = r.Name // req 里叫 Name，同名规则接不上
})
```

`List` 的 `after` 对每一行各跑一次，所以「拷完再补两个字段」不用在 convert 里另写
for 循环——这是回调真正值钱的地方。

两个回调签名不一样，是刻意的：`New` 只收 `dst`——`src` 就在调用处的作用域里，闭包直接
捕获；`List` 必须收 `src`——每一行的源值在调用处没有名字，捕获不到。

> **Go 的函数字面量必须写全形参类型**，类型推导不流进 lambda——Java 的 `(s, t) -> …`
> 在 Go 里没有对应写法（golang/go#21498，提了多年未进）。链式写法
> （`bean.From(r).To[D]()`）也绕不开：Go 的**方法不能带类型参数**。
>
> 所以回调每少一个参数就少写一个类型名，这是 `New` 不传 `src` 的全部理由。推论：
> **只补一两个字段时，直接三行更短**，别为了「函数式」硬套回调——
>
> ```go
> in := bean.New[dto.LLMExperimentRunPageIn](r)
> in.Experiment = r.Name
> return in
> ```

#### 代价：没有编译期检查，而且失败是静默的

这是用安全换简洁，必须知道换掉了什么。手写赋值时，改错字段名编译不过。换成反射之后：

| 出错方式 | 后果 |
|---|---|
| dst 字段改名 | 编译照过，该字段留零值 |
| 同名但类型不兼容（`Loss float64` ← `*float64` 之外的对不上） | **copier 静默跳过**，留零值 |
| 忘了 Register 时间转换器 | 静默跳过，时间字段变空串 |

三条都是**静默**的——copier 只在 dst 字段打了 `copier:"must"` 时才报错，我们没打。
所以这三类错在生产里的表现都是「前端某个字段空了」：没有栈、没有日志、没有告警。

**本项目接受这个风险，不写配套测试。** 仓库里没有任何单元测试，CI（`.gitlab-ci.yml`）
也只做 `docker build && push`、没有 test 阶段——为 bean 单开一套测试等于只有本地手动跑
才生效，写着「硬要求」而没有强制力，比不写更坏。

代价要知道：**改 resp / dto 的字段名时，编译器不会提醒你 convert 那边断了**。
改完自己点一下对应页面。要么哪天补上 CI 的 test 阶段，再把测试加回来。

> bean 不只用在 convert：service 里把 DB 行装成视图对象（`toRunView`、`runDecor.pageItem`）
> 也是纯搬字段，同样适用。判据是「这个函数除了搬字段还干别的吗」，不是「它在哪一层」。

还有一个 copier 自带的坑已经在 `bean` 里堵上了：copier 判可转换只看 `ConvertibleTo`
不看 Kind，而 Go 的 `int → string` 是合法转换，`65` 会变成 `"A"` 而不是 `"65"`。
`bean` 的 init 里注册了 `int` / `int64` / `uint` 等到 `string` 的转换器——注册过的
类型对优先级高于 `ConvertibleTo`，把这个坑覆盖掉了。

### dto 与 req/resp 的分工

| | 管什么 |
|---|---|
| `req` / `resp` | **对外契约**，绑 HTTP。字段名要考虑前端、要写 binding tag |
| `dto` | **对内契约**，service 的方法签名。不认识 HTTP，也不认识 gin |

不复用 req/resp 的理由：那样 service 就被 HTTP 契约绑住了——前端改个字段名、加条校验规则都会
波及领域层；而定时任务、以后拆出去的 gRPC 服务想调同一个 service 方法，得先造一个假的
HTTP 请求体。

⚠ **dto 不能 import service**（会成环）。所以 dto 里的类型只能引用 entity / enum /
client 这些更底层的东西，不能引用 service 的领域对象——这条约束正好和下面「每个接口独立」
是同向的：dto 本来就不该去共用 service 的什么类型。

### service 包里不声明数据结构体

**硬规则。** service 的出入参、视图对象一律声明在 `internal/model/dto`，
service 包里只留两样：

| 留在 service | 搬去 dto |
|---|---|
| `XxxService` 本身（持有依赖的那个） | 方法的入参 / 出参类型 |
| **未导出**的内部实现结构（`runDecor`、`panelRule`） | 领域视图对象（哪怕只有一个方法返回它） |

判据是**「这个结构体是契约还是实现」**：会被别的层引用到 → 契约 → dto；
只在 service 内部周转、且不导出 → 实现 → 留下。

**为什么**——两个后果，第二个是硬伤：

1. **命名失控。** 类型散在 service 各处，没有统一的后缀约束，本库存量就是
   `XxxInput` / `XxxView` / `XxxResult` 三套并存（实测 58 个）。放进 dto 之后
   `In` / `Out` 是文件和包结构逼出来的。
2. **它是 import cycle 的根因。** convert 要把 service 的类型转成 resp，于是
   convert import service；而 service 又要用 convert 里的转换函数——**环**。
   本库为此不得不把 `dto → mapper.Condition` 的转换塞进 `convert/condition` 子包。
   类型搬进 dto 之后，convert 只依赖 dto，环自动消失。

> ⚠ **方法跟着类型走**：Go 的方法必须和类型同包。搬 `RunConfig` 就得连
> `func (c RunConfig) IsZero() bool` 一起搬，漏掉编译不过——这是搬类型时最容易漏的一处。

搬进 dto 只解决「不该声明在 service」这一半。**跨接口共用**的视图类型（一个 `Run` 被
Detail / List / Compare 一起用）仍然违反上面「每个接口一套」，要按接口继续拆。
本项目没有这类存量，别新造。

### 一律用单数

**包名、结构体名、数据库表名、字段名，都不允许出现复数形式。**

```
✅ package agentplatform      ❌ package agentplatforms
✅ type AgentVersion          ❌ type AgentVersions
✅ table agent_run            ❌ table agent_runs
```

理由不是审美，是**消除一类持续存在的判断**：`experiment` 还是 `experiments`？
`dataset_item` 还是 `dataset_items`？每次建表建包都要想一遍，而且不同人想的结果不一样——
本库现在就是 22 张复数表 + 1 张单数表（`system_operation_record`）并存。

单复数不携带任何信息：**类型名描述的是「一行/一个对象」，不是「一堆」**。
`[]TrainingRun` 的复数性由切片语法表达，不需要名字再表达一次。

> 词尾像复数但不是的不受影响：`XxxStatus`、`Claims`（JWT 标准字段）、`MetricSeries`（series
> 单复数同形）。判据是「去掉 s 之后还是不是这个词」。

### URL 路径段也是单数

**资源段用单数，集合接口用后缀表达，不用复数。**

| | ❌ 现在 | ✅ 规范 |
|---|---|---|
| 分页列表 | `GET /experiments` | `GET /experiment-page` |
| 全量列表 | `GET /runs?stage=train` | `GET /run-list?stage=train` |
| 单个资源 | `GET /runs/:workflowName` | `GET /run/:workflowName` |
| 创建 | `POST /sweeps` | `POST /sweep` |
| 子资源分页 | `GET /experiments/:name` | `GET /experiment/:name/run-page` |

两个后缀的分工是**有信息量的**：

- `-page` 返回 `PageResp`（有 total / pageNum / pageCount）
- `-list` 返回数组，不分页

**光看 URL 就知道要不要处理翻页**，不用去翻文档或试一次。而 `/runs` 这种复数形式什么也
没说——它可能分页，可能不分页，可能是全量。

最后一行那个例子顺带修了个名实不符：`GET /experiments/:name` 现在返回的是**该实验的 run
分页**，而 URL 读起来像「实验详情」。

### 文件的第一个声明是主类型 + 构造函数

**紧跟 import，中间不放别的东西。**

```go
package service

import ( … )

// ExperimentService 是训练域编排：…
type ExperimentService struct { … }

func NewExperimentService(…) *ExperimentService { … }

// 常量、辅助类型、私有函数……都排在后面
```

一个文件的第一屏应该回答「**这个文件是干什么的、它依赖谁**」。构造函数的形参列表就是
依赖清单——`ExperimentService` 依赖 4 个 mapper 和 1 个 service，这件事看第一屏就该知道，
不该翻到第 75 行才发现。

反例是 console 改造前的 `service/llm_datasets.go`：import 之后先是常量块、`ConflictError`、
`uploadObjectKey`、一串 View 类型……**15 个声明之后**才是 `DatasetService`。

同样适用于 `XxxAPI`（api 层）、`XxxBiz`（biz 层）、`XxxMapper`（mapper 层）——
凡是「这个文件的主角 + 它的构造函数」都放最前面。

> 客户端包（`internal/client/*`）里 `const` / `var` 排在 `type Client` 之前是可以的——
> 那些是包级配置常量，不构成阅读障碍。**规则针对的是类型和函数**：不要让别的类型或函数
> 挡在主类型前面。

### 接收者：单字母

本库既有约定，**不要用 `api` / `this` / `self` 这类泛化名**：

```
c  Client      s  Service     m  Mapper
b  Biz         a  API
```

Go 官方的说法是「一两个字母、是类型的缩写」。泛化名的问题在于：六个 controller 全叫
`api` 之后，读一段代码得回头看方法签名才知道 `api.biz` 是哪个 biz。

### service 出入参一律用 dto，不摊开形参

```go
// ❌ 连着两个 int，写反了编译器不吭声
RunPage(ctx, name, stage, 20, 1)

// ✅ 字面量必须写字段名
RunPage(ctx, dto.LLMExperimentRunPageIn{Experiment: name, Page: 1, PageSize: 20})
```

出参同理：用 `*dto.LLMExperimentRunPageOut{Runs, Total}` 而不是 `([]Run, int64, error)`——
**多返回一个统计字段时签名不变**，所有调用方也不用改。

第二个理由更重要：**列表接口的条件一定会长**（按人筛、按时间、按排序）。摊开形参每加一个
都要改所有调用处；结构体加字段则一个调用方都不用动。

---

## 四、ctx

**永远是第一个形参，永远叫 `ctx`，永远不进结构体字段。**

它承载的是**取消信号**，不是「上下文对象」：

```
前端刷新页面 → 连接断开 → c.Request.Context() 被 cancel
  → 一路传到 m.db.WithContext(ctx) → GORM → database/sql
    → **正在跑的那条 SQL 被中断**
```

不传的话，用户刷十次页面，后端就有十条没人要结果的查询跑到底。

Go 没有 ThreadLocal（刻意不给）：goroutine 没有稳定标识，一个请求可能扇出到多个 goroutine，
**显式传参是唯一可靠的方式**。

---

## 五、绑参与校验

### 规则写在 tag 上，不写在 handler 里

handler 里的 `if` 是每个接口各写一遍的；tag 跟着类型走，**改字段时不会漏掉某个入口**。

### 注册函数

```go
commonapi.Query(h)   // 路径参数 + query   → GET / DELETE
commonapi.Body(h)    // 路径参数 + JSON    → POST / PUT
commonapi.Data(h)    // 无入参
commonapi.Handle(h)  // 特例：流式响应、文件下载，自己写 c.Stream / c.File
```

`R` 和 `T` 由 handler 签名推导，注册时不写类型；**签名不匹配是编译错误**，不是运行时。

### SetDefaults：绑完参之后的规整

Req 实现 `commonapi.Defaulter` 就会被自动调用。内嵌 `PageQueryReq` 即白拿分页规整，
biz 直接读 `r.Page` / `r.PageSize`。

**规整在校验之后**：校验判「客户端传的对不对」，规整做「把合法但不规范的值收进范围」。
顺序反了，被规整过的值就绕过校验了。

**这里是钳制不是拒绝**：`page=0` 悄悄变 1，不回 400。要拒绝就写 `binding:"min=1"`——
两种取向，钳制对客户端宽容，拒绝把错误暴露得更早。分页选钳制，因为「第 0 页」几乎都来自
前端边界处理，报错除了打断用户没有别的收益。

### 路径参数只映射不校验

`c.ShouldBindUri` 会在填完 uri 字段后**立刻校验整个结构体**，而那一刻 query/body 还是空的。
于是「某个 query 字段标了 required」会在这一步被误判成缺参数。

`commonapi.mapURIParams` 用 `binding.MapFormWithTag` 只映射，校验留给后面那次 bind——
**整个结构体填满之后才校验一次**。

---

## 六、错误处理

### 业务错误自报状态码

```go
func (e *SubmitParamError) HTTPStatus() int { return http.StatusBadRequest }
```

实现 `commonapi.StatusError` 即可。**service 不 import api 包**，靠接口的隐式实现，两层没有
依赖关系。

在此之前每个 handler 都要抄一遍：

```go
var pe *service.SubmitParamError
if errors.As(err, &pe) { return commonapi.ErrBadRequest(pe.Msg) }
```

同一段代码在 `llmexperiments` 包里出现过**四次**。新加一种业务错误也不必回头改任何 handler。

### handler 只 `return err`

不在 handler 里 `c.JSON` 错误响应，不判断状态码。

---

## 七、函数复杂度

四条硬规矩：

1. **service 方法 = 编排**。理想是十来行，每行调一个有名字的东西，看方法体就能看出流程
2. **校验独立**，`validateXxx` 只返回 error，不产生任何值
3. **构造用纯函数**，不碰 ctx、不碰 DB
4. **循环体超过 5 行就提出去**——循环负责遍历，不负责细节

样板是 `service.CreateSweep`：重构前 137 行、12 个 if、4 个 for；重构后 25 行、5 个 if、
零 for，方法体就是六行调用序列。

自查：函数超过 40 行、或最大缩进 ≥4，多半是把几件事挤在了一起。

---

## 八、分页下推到 SQL

**不要「查全量再在内存里切片」。** 过滤条件必须同时参与 `WHERE` 和 `COUNT`，否则页码算出来
是错的。

```go
func (m *TrainingRunMapper) FindPage(
	ctx context.Context, c TrainingRunPageCondition,
) ([]entity.TrainingRun, int64, error)
```

`Order` 放在 `Count` 之后，避开部分数据库对 `SELECT count(*) ... ORDER BY` 的报错。
条件怎么包成 `Condition` 见 §九；页码换偏移量在 mapper 层做，service 不重复这个算术。

> 内存分页曾经存在于本项目第一版的 run 分页接口里，并附了一句「等数据量上来再下推」。
> **那是错的**——它是第一个迁移的接口，是模板，后面 30 个都会照抄。

> 例外：**批量游标**（在循环里带着移动的偏移量分批处理）保留 offset/limit 是对的，
> 它不是页码分页。判据：调用方是不是在循环里推进这个偏移量。

---

## 九、mapper 的查询条件用 Condition 结构体

**除 `ctx` 外入参超过 3 个的查询方法，条件一律包成 `XxxCondition`。**

```go
// ❌ 两个相邻 int + 两个相邻 string，写反了编译器不吭声
FindPage(ctx, offset, limit int, search, roleKey string)

// ✅
FindPage(ctx, c UserPageCondition)
```

命名 `<表名><形式>Condition`，和方法一一对应，放在该 mapper 自己的文件里。
翻页参数内嵌共用的 `mapper.Paging{Page, PageSize}`——它不是筛选条件所以不叫
Condition，`scope()` 在 mapper 层把页码换成 `LIMIT/OFFSET`。

条件的组装写成 `where(db *gorm.DB) *gorm.DB` 方法，一处维护：

```go
type UserPageCondition struct {
	Search  string
	RoleKey string
	Paging
}

func (c UserPageCondition) where(db *gorm.DB) *gorm.DB {
	if c.Search != "" {
		like := "%" + c.Search + "%"
		db = db.Where("username LIKE ? OR name LIKE ?", like, like)
	}
	...
	return db
}
```

> 子查询要用到 `m.db` 的（如面试按候选人姓名模糊匹配），`where` 写成 mapper 的方法而不是
> Condition 的方法。

### 为什么这里可以每张表共用，而 req/resp/dto 不行

§三那条「每个接口一套，不共用」的理由是「越靠近接口可复用性越差——共用之后详情页多一个
字段会连带改列表页」。**查询条件的耦合方向是反的：加一个条件字段是加性安全的**，老调用方
留零值＝不过滤，行为一个字都不变。而共享视图结构体加字段，所有接口都被迫背着它。
mapper 又离接口最远。所以这条例外有依据，不是偷懒。

### 三个必须当场设计掉的坑

**1. 零值歧义。** `Stage: ""` 表示不过滤没问题（空阶段不是合法取值）；但 `SweepID: 0`
是**合法值**时（比如「筛版本号 = 0 的草稿」），这类字段必须用
指针，否则「不过滤」和「筛 sweep_id = 0」永远分不开，而且错得无声。

判据：**零值是不是这一列的合法取值**。是 → 指针；不是 → 普通字段。别一刀切全用指针，
那样每个调用点都要 `&id`，噪音换不来收益。

**2. 排序不能收裸字符串。** 要支持前端选排序列时，必须是枚举 + 白名单查表，未知值退默认：

```go
var trainingRunOrderSQL = map[TrainingRunOrder]string{...}
```

定义了 `type XxxOrder string` 不等于挡住了注入——Go 允许 `XxxOrder("1; DROP TABLE")`
这种强转，必须靠查表。

**3. 不要往上暴露 `*gorm.DB` 或 scope 回调。** 「让 service 传
`func(*gorm.DB) *gorm.DB` 进来最灵活」等于把 GORM 泄到 service，违反「mapper 是唯一
允许写 gorm 查询的地方」。灵活性在 Condition 的字段里表达，不在回调里。

---

## 十、表结构变更

### 生产环境不自动迁移（2026-08-19 起）

`AutoMigrate` **只在 `APP_ENV=dev` 下执行**，`prod` 在 `internal/init/db.go` 里直接跳过。
生产库的表结构只由 `sql/` 里的**发版迭代 SQL** 决定，**按上线日期分目录**
（`sql/20260819/`），目录名是计划上线的日期不是写 SQL 的日期，
同一次上线里的多份 SQL 用 `01-` `02-` 编号表达执行顺序。

生产连「加列」都不让它做，不是因为加列危险，而是因为生产是**多副本滚动更新**：N 个 pod 同时
跑迁移，在同一张表上并发加列 / 建索引 —— 那是一次没人安排的在线 DDL，时间点由发版决定而不是
由你决定。dev 保留它只是为了改 entity 时不用手写建表语句。

**因此：改了 entity 就必须同时写这次发版的 SQL，和代码进同一个 commit。**
漏了不会有任何提示，生产上表现为运行时 `Unknown column`。
写完的 SQL 要在生产快照上验——**在 dev 上验没有意义**，那边已经被 `AutoMigrate` 改过了，
语句只会告诉你「列已存在」。

上线顺序固定：**停服 → 跑 SQL → 发代码**。反过来就是新代码打旧表。

### 破坏性 DDL 任何环境都手工

删列、改列类型、改约束、改主键、数据回填**不写进代码**，dev 也不写：服务启动往往发生在没人
盯着的时候（滚动更新、崩溃重启、扩副本），把不可逆操作挂在启动路径上，等于「每次重启都可能
改一次表结构」。

变更单要含：备份表 → 影响行数预查询 → 回填 → 校验 → DDL → 回滚步骤。
**执行顺序：先回填 → 再发版 → 最后删列**，中间不能出现「运行中的代码引用已删除的列」。

---

## 十一、注释写什么、不写什么

**规范内容不进代码注释。** 「所有地方都该怎么写」写在本文档；代码注释只回答
**「这一处为什么这么写」**。

| 该写在代码里 | 该写在本文档 |
|---|---|
| 这个字段为什么是 string 不是 int | Req/Resp/dto 的命名规则 |
| 这里为什么不用 `c.ShouldBindUri` | 绑参校验的整体设计 |
| 这个常量为什么是 24 | 分层职责、依赖方向 |
| 与外部系统的约定（改一处要同步改另一处） | 已否决的写法 |

抄进代码的规范内容有两个具体害处：

1. **同一件事维护两处**。规则改了，代码注释成了「看起来很权威的过期说明」
2. **淹没真正的局部信息**。一个 20 行的结构体顶着 30 行的分层讲解，读的人会开始跳过注释——
   连那句「这里不能用 ShouldBindUri，否则 required 的 query 字段会被误判」也一起跳过了

包注释一行带过 + 指向文档就够：

```go
// Package agentplatform 是智能体平台域的 biz 层：接口编排。
// 分层职责见 docs/开发规范/后端Go开发规范.md §一。
```

同理**不要为了写注释而建 `doc.go`**——包注释超过几行，多半是文档内容跑进代码了。

---

## 十二、已否决的写法

**记否决理由是为了不重复讨论。**

| 写法 | 为什么否 | 何时重新评估 |
|---|---|---|
| **工厂闭包 handler**<br>`func h(biz *X) Handler[T]` | 依赖每个 handler 重复传一遍，30 个接口重复 30 次；还多一层「返回函数的函数」 | 永不——结构体方法拿到了同样的能力 |
| **包级变量存依赖** | 依赖从签名上看不见、初始化时机靠约定、测试塞不进替身 | 永不 |
| **handler 返回 `any`** | 抹掉响应类型，controller 上看不出这个接口给前端什么，得跳进 biz | 永不——泛型能同时拿到通用包装和类型可见。**本项目没有例外**：console 那两个「响应形态随入参变化」的接口在这里已经拆成各自独立的 URL（§十三） |
| **反射自动绑参** | 签名写错要等请求打进来才炸；每请求一次反射；IDE 跳转与重构失效 | 永不——泛型把同样的事挪到了编译期 |
| **controller 只收 `context.Context`** | 拿不到当前用户（gin 的 `c.Set` 存在 `c.Keys`，不在 request context 里）；文件上传/流式响应需要框架对象；而且 controller 签名会与 biz 完全一样，这层就没有存在价值了 | 若决定**连 controller 层一起删掉**（那是自洽的三层方案），前置：用户搬进 request context、上传/流式走 `Handle` |
| **ctx 放进 Input DTO** | 它是每次调用的取消信号，不是查询条件；存进结构体让「这个 ctx 什么时候失效」无从判断 | 永不，Go 明确的反模式 |
| **AOP / 切面织入** | Go 没有这套机制，也刻意不给。横切关注点用中间件挂在 `apiGroup.Use`（鉴权/日志/审计，本项目暂时没挂——见 §十三「不做鉴权」）；需要类型的织入（绑参）用泛型——**切面按表达式匹配拿不到「这个接口的 Req 是哪个结构体」** | 永不 |
| **内存分页** | 每次翻页全表拉一遍再扔掉 95% | 永不 |

---

## 十三、本项目的落地状态

**全部接口都是新写法，没有并存的两套；仓库里只有 agent 一个业务域，是唯一的样例代码。**
新增业务资源照它抄：四层结构、命名（§三）、`bean` 用法（§三「convert 内部用 bean」）、
业务编号生成（§十四）。

相对 console 骨架做了这几处改造，新代码直接按结论写就行：

| 项 | console 的状态 | 本项目 |
|---|---|---|
| service 出入参 | 58 个结构体还声明在 service 包里（`XxxInput`/`View`/`Result` 三套命名并存） | agent 域全部在 `model/dto`，命名只有 `In` / `Out` |
| `convert/condition` 子包 | 为绕开 convert → service 的 import cycle 而存在 | **不存在**：convert 不依赖 service，dto → Condition 的转换直接放 `convert` |
| 响应形态随入参变化 | 2 个接口返回 `any`（`/roles` 带不带 page 两种形态、权限同步 confirm 两种形态） | 不适用——本项目目前只有 agent 一个域，没遇到这类接口；真遇到了按 console 的教训直接拆成两个 URL，不要走 `any` |
| URL 单数化 | 131 条路由绝大多数是复数，待改造 | 内部自有接口全部单数 + `-list` / `-page` 后缀；**agent 域的 URL 是唯一例外**，见下 |
| 表名单数化 | 22 张复数表待改造 | 全部单数（`agent`） |
| model 的文件组织 | 一个接口一个文件（`llm_experiment_run_page.go`） | **一个资源一个文件**（`agent.go` / `tool.go`），该资源全部接口的类型排在里面，见 §三「类型与文件」 |
| 一个接口一套结构体 | 严格执行 | agent 域的 `AgentOut` / `AgentResp` 是**唯一例外**：Detail/Create/Update/Copy/StatusUpdate 五个操作共用同一个类型，理由见 §三「每个接口一套」小节末尾 |

**agent 域的 URL 是对接外部契约，不是内部设计。** `/agent`、`/agent/:no`、
`/agent/:no/status`、`/agent/:no/copy` 这几条路径来自 agent-platform-frontend
（agent-platform-frontend/src/service/agent.ts）已经写死的路由模板，不遵循 §三的
`-list`/`-page` 后缀规则。**这不是新的默认写法**——本项目以后新增的、没有外部契约约束的
业务域，仍然按 §三 的单数 + 后缀规则来。

### ⚠ 不做鉴权、不做用户/系统管理

**这是本项目当前的一个刻意决定，不是还没写。** console 的身份权限子系统（本地账号密码登录
+ JWT + 数据驱动 RBAC + 操作日志审计 + 用户/角色/权限/应用/系统配置管理）会被提取成独立的
user / system 服务，之后这个项目直接接那两个服务，不重新实现一遍。

**结果是：**

- `internal/api/router.go` 的 `/api` 分组**不挂任何中间件**，全部接口 default-allow
- `internal/config/config.go` 没有 `JWTSecret` / `AdminPassword`
- `internal/init/` 只有 `db.go`，没有 `seed.go`（没有需要幂等灌入的权限目录/初始管理员）
- `Agent.CreatedBy` 暂时是**请求体里的普通字段**，不是从登录态派生的——
  `AgentCreateReq` 直接带 `CreatedBy string` 字段，biz 原样传下去。console 那边的
  规矩是「api 只传登录用户对象（`auth.CurrentUser(c)`），用它的什么字段在 biz 决定」——
  每多一个派生量，三层签名各加一个参数就够了，不在 api 层先算好再传。本项目现在没有登录态
  可传，所以是这里**唯一一处**偏离；等 user 服务接进来要连带改掉三处：req 删字段、api 改传
  `auth.CurrentUser(c)`、entity 的 `CreatedBy` 改存 `user_no`。改动清单与文件路径见
  [README.md「等 user/system 服务接进来」](../../README.md#等-usersystem-服务接进来)。

**新增业务资源时**，「这个字段该不该有创建人/审批人」照抄 agent 域现在的做法就行：
先按请求体字段写，别为了「架构完整性」提前引入一个不存在的鉴权概念。

### 还没做的

- **`created_by` 类字段展示成姓名**：等 user 服务接进来后再做，届时按 console 的
  `userNames` 批量查用户表补人名的写法（不加冗余姓名列，理由是「用户改名后历史记录
  不同步」的老问题）
- **单元测试**：仓库里一个 `*_test.go` 都没有，CI 也不跑测试。
  bean 的反射拷贝**没有编译期检查**（§三 说了代价），改字段名时编译器不会提醒你
  convert 那边断了——在补上测试之前，改完自己验一遍接口


## 十四、业务编号：自增主键不出表

**每个业务实体都有自己的业务编号，对外一律用编号寻址，自增主键不进 URL、不进接口出入参、
不进前端。** 自增 ID 只留在表内部与表间外键（如 `TrainingRun.SweepID`）。

理由是三条，按重要性排：

1. **自增 ID 是可猜的连续序列。** `/sweeps/3` 能猜到 `/sweeps/4`，鉴权一旦漏一处就是可枚举
   的越权；编号猜不出来，不是安全边界但少一个免费的攻击面
2. **它泄露业务规模。** 编号 `/models/7` 直接告诉对方这个平台一共发布过 7 个模型
3. **跨环境不可迁移。** 测试库导一份到生产，ID 全变；而一旦有人把 ID 当稳定标识引用
   （写进文档、发在群里、存进别的系统），将来分库/迁移/合并就没有退路了

### 格式

生成一律走 `util/generateNoUtil`，不要各模块自己拼字符串：

```go
sweep.SweepNo = generateNoUtil.New(enum.NoPrefixSweep)   // SWP20260814153045k3m9
```

```
SWP20260814153045k3m9
└─┤└──────┬─────┘└─┬┘
  │       │        └── 4 位随机（小写字母+数字），同秒并发去重
  │       └─────────── 生成时刻，可读且字典序 = 时间序
  └─────────────────── 三位大写业务前缀，登记在 enum.NoPrefix
```

**不带分隔符**，整串就是一个标识符：URL 里不用转义，双击能一次选中，贴进表格/日志也不会被
当成两个词断开。**断句靠大小写**——前缀是大写字母，后两段是小写字母和数字，一眼能看出边界，
不用去数位数。前缀因此**只能用字母**，数字结尾的前缀会和紧跟的时间段糊在一起。

### 业务编号不是秘密凭证，两者的生成器不能混用

`generateNoUtil` 内部用 `math/rand`——业务编号只是身份标识，**可预测不构成安全问题**，
撞车了后果也只是唯一索引报错走一次重试。但有些字段虽然长得像编号、实际是**秘密凭证**
（API Key、Bearer token、Webhook 签名密钥这类"谁拿到这串字符串就能冒充身份调用"的东西），
这类字段可预测性本身就是漏洞，**必须用密码学安全的随机源**，`math/rand` 在这里是真正的
安全缺陷，不是工程洁癖。

本项目的样例是 `Agent.Token`（网关鉴权凭证），走独立的 `util/token` 包（`crypto/rand` +
十六进制编码，`ak-` 前缀），不经过 `generateNoUtil`：

```go
tok, err := token.New()   // "ak-" + 16 字节 CSPRNG 的十六进制编码
```

**判据**：这个值会不会被别人直接拿去当"证明我是谁/我有权限"的凭据用。是 → `util/token`
这一类做法（用得上时新建一个同类包，`crypto/rand`，不进 `enum.NoPrefix`——那是给"编号"
登记的，凭证不是编号）；否 → `generateNoUtil` + `enum.NoPrefix`。

### 前缀为什么是三位

两位试过，不行。26² = 676 个组合听着够用，但**能让人一眼联想到某个实体的组合只有那么几个**，
15 张表挤进去就开始互相打架——第一版里职位拿了 `PT`、参数集拿了 `TP`，**互为字母颠倒**。

这不是不好看的问题：两字符互换是最常见的手误，而两个互为颠倒的前缀会让手误变成
**另一个合法编号**。不报错，是两边各查各的表都能查到东西。同一版里 `SW`(sweep) 与
`SV`(serving) 也近得可疑。

三位之后这类压力基本消失，而且一半直接可读（`RUN` / `EXP` / `POS`），代价只有 1 个字符。
**新增前缀时必须扫一眼有没有和现有的构成字母颠倒。**

随机段位数可选传（`New(prefix, 6)`），**默认 4 位就够**：编号是要被人看、被人念、被人贴的，
每多一位都摊在所有使用场景上，只有写入并发特别高的业务才需要加长。

**前缀是 `enum.NoPrefix` 枚举，不是字符串字面量。** 全部前缀集中登记在 `enum/no_prefix.go`，
包括还没启用的——散着写迟早有两个模块撞同一个前缀，而那时候编号已经落了库，改不动了。
`New` 的形参类型就是这个枚举，绕不过去。

**不是所有表都要编号。** Role / App / Group 各自已经有用户指定且唯一的业务键（`key`），
再套一层编号只是多一个要对照的标识。这条规则解决的是「拿自增 ID 对外」，不是
「每张表都得有个 no」。

`User` 是例外，**有 `UserNo`**：`Username` 唯一且当前不可改，但它承担的是**登录**
（VerifyPassword / JWT 的 sub）与展示，把它同时当引用键会让「以后放开改用户名」变成
牵动全部历史记录的改造。编号把这两件事分开。

✅ **`created_by` / `owner` / `interviewer` / `uploaded_by` 一律存 username，不存编号**
（2026-08-22 定；此前是未定状态，`entity.User.UserNo` 的注释一度写的是存编号，已作废）。

全平台 20 个此类字段（15 张表、37 处写入、24 处按 username 反查展示）都按这条走。理由三条：

1. **username 不可改**，本身就是稳定标识 —— `UserUpdateReq` 上写死了「用户名不可改」，
   `UserService.UpdateLocal` 根本没有 username 入参。编号要解决的「展示名可改导致外键要级联」
   在这里不存在，换成编号是白付代价。
2. **人被删掉之后，username 仍然可读。** `interviewerName()` 查不到用户就退化显示 username，
   页面上还能看出是谁；换成编号就只剩 `USR20260805xxxx`，谁也认不出来。
   这与 `OperationLog` 冗余存 `Username` 是同一个取向：人走了，记录仍然可读。
3. 20 个字段要么一起改要么都不改。**只改其中一个**（比如 `interviewer`），
   同一张表里会同时存在 username 和编号两种指向人的方式，比现状更难维护。

⚠ **这条结论依赖「username 不可改」。** 哪天要支持改用户名，这 20 个字段必须一起改造成
`user_no`，并且要配一份把存量值按 username→user_no 翻译的变更单——**改用户名这个需求
本身就要连带评估这件事**，不能只在用户管理页放开一个输入框。

**唯一性由列上的 `uniqueIndex` 保证**，不要再写一层「查库看撞没撞、撞了重试」：36^4 ≈ 168 万
的同秒碰撞概率下，那个重试分支永远不会被执行到，是纯粹的死代码。

### 各层怎么落

| 层 | 写法 |
|---|---|
| enum | 前缀常量 `NoPrefixXxx NoPrefix = "XXX"`，加在 `enum/no_prefix.go` |
| entity | `XxxNo string \`gorm:"column:xxx_no;uniqueIndex;size:64;not null"\`` |
| mapper | 只提供 `FindByNo`，**不提供 `FindByID`**（表间关联除外） |
| service | 出入参用编号；内部要用 ID 关联子表时，从查出来的行上取 |
| dto / resp | 有 `XxxNo`，**没有 `ID` 字段** |
| req | 路径参数叫 `:no`，字段 `XxxNo string \`uri:"no" binding:"required"\`` |
| URL | `/sweeps/:no` |

### 给存量表加编号

加列本身是 §十 允许的（加列），但**回填是数据变更，不能进 `AutoMigrate`**。而且顺序错了会
直接启动失败：新版 entity 上带 `uniqueIndex`，`AutoMigrate` 会在一张所有行编号都是 `''`
的表上建唯一索引，第二行就撞 Duplicate entry。

**必须先执行变更单，再发版**。变更单放 `sql/<上线日期>/`，样板见
`20260819/01-llm_training_sweeps-sweep_no.sql`：加可空列 → 回填（时间段取该行真实的
`created_at`，不是执行时间）→ 校验空值与重复都为 0 → 收紧 `NOT NULL` + 建唯一索引。
索引名要与 GORM 的默认命名一致（`idx_<表名>_<列名>`），否则 `AutoMigrate` 会再建一个。

### ⚠ TiDB 不能改主键，只能重建表

多对多关联表的主键是两个外键列的组合（`(role_id, permission_id)`），把其中一列换成编号就要
动主键。MySQL 的写法在 TiDB 上直接报错：

```
8200 - Unsupported drop primary key when the table is using clustered index
```

TiDB 的主键默认是**聚簇索引**，删不掉。唯一可行的路径是**建新表 → `INSERT ... SELECT` 灌数据
→ 校验新旧行数一致 → `DROP` 旧表 + `RENAME`**，样板见
`20260814-system-域业务编号.sql` B 段。这条也意味着：

- **关联表的改造 `AutoMigrate` 永远做不到**（它只加列不删列、更不动主键）。漏跑变更单的症状
  不是报错，是**关联查出来全是空**——角色没权限、用户没角色，页面一片空白且无任何日志。
- 新表**不要重建外键**：`db.go` 设了 `DisableForeignKeyConstraintWhenMigrating: true`，
  全新库的关联表一条外键都没有；保留外键会让存量库与全新库的 schema 分叉。真要留，
  记得换约束名——**外键名在库内必须唯一**，旧表还占着原来那个。

### 外键也是编号

**编号不只是对外标识，也是表间外键。** `ServingModel.ModelNo` 引用 `RegisteredModel.ModelNo`，
`TrainingRun.SweepNo` 引用 `TrainingSweep.SweepNo`，以此类推。自增 ID 只剩「当主键」这一个
用途，不出所属的那张表。

这条是有代价的、也是明知代价选的：`llm_dataset_items` 是全域唯一可能到百万行的表，两个外键
从 `bigint` 换成 `varchar(64)` 会让复合索引膨胀数倍。其余表数据量都很小，无所谓。

外键换类型是**破坏性 DDL**，`AutoMigrate` 碰不了，而且父子表必须同窗口改完——中间任何一刻
出现「代码读 `dataset_no` 而列还是 `dataset_id`」，请求就是直接 500。样板见
`sql/<上线日期>/`。

### 存量情况（2026-08-14，LLM 域全量编号化之后）

| 实体 | 编号 | 状态 |
|---|---|---|
| `TrainingSweep` / `Experiment` / `TrainingRun` / `Cluster` / `TrainingParamSet` | `SweepNo` / `ExperimentNo` / `RunNo` / `ClusterNo` / `ParamSetNo` | ✅ |
| `ServingModel` / `BenchmarkRun` | `ServingNo` / `BenchmarkNo` | ✅ |
| `Dataset` / `DatasetVersion` / `DatasetItem` / `DatasetJob` | `DatasetNo` / `DatasetVersionNo` / `ItemNo` / `JobNo` | ✅ |
| `RegisteredModel` | `ModelNo` | ⚠ 新建走新格式，**存量行仍是 `m-`+10 位随机**。不回填：它被 serving 的外键引用，也可能已经被人写进文档。唯一索引只要求唯一，不要求同构 |
| `Experiment.Name` | — | ⚠ 仍是唯一索引且与 MLflow 实验名绑定。它现在是**展示名**，不再是外键 |
| `TrainingRun.WorkflowName` | — | ⚠ 仍是 `{stage}-run{id}`，**自增 id 嵌在字符串里**。它是 Argo 侧的工作流名，存量 run 在 Argo/MLflow 里都叫这个，改动牵执行侧，未做 |
| OA 招聘各表 | — | ❌ 未改造，下一轮 |

### 两个只在运行时才炸的坑

1. **批量插入的编号会撞唯一索引。** 一次导入最多十万行样本，全落在同一秒，默认 4 位随机
   只有 36⁴≈168 万种，按生日问题算必然重复。`DatasetItem` 因此单独用 12 位随机
   （`generateNoUtil.New(prefix, 12)`）。**只有会批量插入的实体才需要加长。**
2. **拷贝行时不能沿用来源行的编号。** `runDerive` 派生新版本是新建行，逐字段拷贝的写法
   会把 `ItemNo` 一起拷过去，第一行就撞唯一索引。
