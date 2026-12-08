# agent-platform-backend

智能体平台的后端。Go + gin + gorm，分层、命名、约束**与 mlops/console 的后端保持一致**——
这是一个刻意的决定：跨项目看代码的人不用学第二套结构。

> ⚠ **不做鉴权，不做用户/系统管理。** 这两块功能会从 console 的后端提取成独立的
> user / system 服务后再接进来——console 那边已经有完整实现（本地账号密码登录 + JWT +
> 数据驱动 RBAC + 操作日志审计 + 用户/角色/权限/应用/系统配置管理），现在没必要重做一遍。
> 所有接口当前是 `default-allow`：只要能连到服务就能调，**不要把这个仓库部署到公网**。
> 接入方式与改动点见下面「等 user/system 服务接进来」。

> ⚠ **分层与编码的权威是 [docs/开发规范/后端Go开发规范.md](docs/开发规范/后端Go开发规范.md)。**
> 动架构性的东西之前先看那份，本文件只讲「这个仓库怎么跑起来」。

## 这个仓库现在有什么

**智能体（agent）资源**——增删改查 + 启停 + 复制，`/api/agent*`。字段与接口形状对齐
[`agent-platform-frontend`](../agent-platform-frontend) 的 Agent 功能
（`agent-platform-frontend/src/service/agent.ts`）：那边的路由模板和出入参类型
已经按真实接口的形状写好了（注释原话："后端接上后整个 mock 目录删掉，各 service 文件里
把方法体从 table 操作换成 request(xxxRoutes.yyy)"），后端照着实现，字段名不能自创。

它是**这个仓库唯一的样例代码**，新增业务资源照抄它的四层结构：

```
internal/api/agentplatform/agent_api.go       controller：一行转发
internal/biz/agentplatform/agent.go           编排：req → dto.In，调 service，dto.Out → resp
internal/service/agent.go                     领域逻辑：业务编号/凭证生成、状态机、校验
internal/dao/mapper/agent.go                  唯一允许写 gorm 查询的地方
internal/dao/entity/agent.go                  GORM 模型
internal/model/{req,resp,dto,convert}/agent_*.go   各层出入参与类型转换
```

**没有草稿/发布/版本这套东西**：前端的智能体一建好就是可调用的（`POST /agent` 默认
`status: running`），生命周期只有 `running` / `stopped` 两态，改配置直接原地生效。

**两个必须用到的工具**，新资源也要用：

- **`internal/util/bean`**：结构体之间按字段名拷贝（`jinzhu/copier` 的薄封装）。
  任何"把一个结构体变成另一个结构体"都走它，不手写字段赋值——同名字段一行 `bean.New[D](src)`
  拷完，接不上的字段用 `after` 回调补一行。看 `internal/model/convert/agent_*.go` 的写法。
- **`internal/util/generateNoUtil`**：业务编号生成。**对外一律用编号寻址，自增主键不出表**
  （`AGT20260824153045k3m9` 这种形状）。新实体先在 `internal/enum/no_prefix.go` 占一个
  三位大写前缀，再 `generateNoUtil.New(enum.NoPrefixXxx)` 生成，**不要手写字符串**。

  **秘密凭证不用这个生成器**：`Agent.Token`（网关鉴权凭证）走独立的
  `internal/util/token`（`crypto/rand` + 十六进制，`ak-` 前缀）——业务编号可预测不构成
  安全问题，凭证可预测就是真的漏洞，两类生成器不能混用，见开发规范 §十四那条新加的小节。

这两条都是从 console 抄过来的约定，规则细节见开发规范 §三（bean）与 §十四（业务编号）。

## 技术栈

- Go 1.26，单二进制部署
- Web：`gin`；ORM：`gorm`（MySQL / TiDB）
- 结构体拷贝：`jinzhu/copier`（封装在 [`internal/util/bean`](internal/util/bean/copy.go)）
- 切片转换：[`internal/util/slice`](internal/util/slice/slice.go)（泛型 `Map` / `KeyBy`，编译期检查）

## 跑起来

**`APP_ENV` 必须显式指定 `dev` 或 `prod`**（决定加载哪份 `.env.<env>`，即连哪个库），
不指定直接启动失败——避免静默落到 `config.go` 的开发默认值、在生产机上连错库。

```bash
# 1. 建库
mysql -u root -p -e "CREATE DATABASE agent_platform DEFAULT CHARSET utf8mb4"
mysql -u root -p agent_platform < sql/init/01-建表.sql

# 2. 改 .env.dev 里的数据库连接，然后起服务
APP_ENV=dev go run ./cmd/server      # :8080

# 3. 直接调用，不用登录
curl -X POST http://127.0.0.1:8080/api/agent \
  -H 'Content-Type: application/json' \
  -d '{"name":"研发助手","description":"查代码、查文档",
       "systemPrompt":"你是一名研发助手","toolNos":[],"mcpNos":[],"skills":[],
       "multiAgent":false,"subAgentNos":[],"createdBy":"dev"}'

curl "http://127.0.0.1:8080/api/agent?pageNum=1&pageSize=20"

# 停用 / 启动
curl -X POST http://127.0.0.1:8080/api/agent/<agentNo>/status \
  -H 'Content-Type: application/json' -d '{"status":"stopped"}'

# 复制一份（强制 stopped，见 service.AgentCopy 的注释）
curl -X POST http://127.0.0.1:8080/api/agent/<agentNo>/copy
```

`createdBy` 目前是请求体里的一个普通字段——没有登录态可用，所以调用方自己声明是谁。
这是临时状态，见下一节。

## 接口一览

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/agent` | 分页列表，query：`pageNum`/`pageSize`/`search`/`status` |
| GET | `/agent/:no` | 详情 |
| POST | `/agent` | 新建，默认 `status: running` |
| PUT | `/agent/:no` | 编辑配置，原地生效 |
| DELETE | `/agent/:no` | 删除；被别的智能体设为子智能体时拒绝 |
| POST | `/agent/:no/status` | 启动 / 停止，body `{"status": "running"\|"stopped"}` |
| POST | `/agent/:no/copy` | 复制一份，新编号 + 新凭证，强制 `stopped` |

⚠ 这组 URL **不带 `/agent-platform` 前缀**、也不遵循本项目其余接口「资源段单数 +
`-list`/`-page` 后缀」的默认约定——因为它对接的是 agent-platform-frontend 已经写死的
路由模板，不是自由设计。这是文档里唯一一处这样的例外，新增没有外部契约约束的业务域
仍按默认约定来，见开发规范 §三与§十三。

## 等 user/system 服务接进来

需要改的地方都在代码里留了注释（搜 `⚠` 或 `不做鉴权`），这里列一遍，照 console 的写法抄：

| 文件 | 现在 | 接入后 |
|---|---|---|
| `internal/api/router.go` | `/api` 分组不挂中间件 | 挂 `auth.Middleware / auth.Authz / auth.OperationLog`，照抄 console 的 `router.go` |
| `internal/api/agentplatform/agent_api.go` | `AgentCreate(c, r)` | `AgentCreate(c, auth.CurrentUser(c), r)`——api 只传登录用户对象，biz 决定用它的什么字段 |
| `internal/model/req/agent_create.go` | `CreatedBy` 是请求体字段 | 删掉这个字段，biz 从 `entity.User` 派生 |
| `internal/dao/entity/agent.go` | `CreatedBy` 存请求体传来的原始值 | 改存 `user_no`；列表/详情要展示姓名的话，`service` 批量查用户表补（不加冗余姓名列，参考 console 的 `userNames` 写法） |
| `internal/config/config.go` | 没有 `JWTSecret` / `AdminPassword` | 照抄 console 的 `Config` 补上 |
| `internal/init/` | 只有 `db.go`，没有 `seed.go` | 补一份幂等种子数据（权限目录、内置角色、初始管理员），照抄 console 的 `seed.go` |
| `sql/init/01-建表.sql` | 只有 `agent` 一张表 | 补身份权限子系统的表，照抄 console 的 `sql/init/01-建表.sql` |

## 前端还没落地、后端也没做的部分

对照 agent-platform-frontend 探索出来的完整清单，明确"没做"是为了不让人以为漏了：

- **网关注入预览**（`GET /agent/:no/preview`）：前端声明了这个路由但没接权限、没绑到任何
  按钮上；要算出"最终会注入网关的内容"需要解析 `modelNo`/`toolNos`/`mcpNos`/`skills`
  引用的 Model/Tool/Mcp/Skill 记录，而这几个域都还没建表，暂不实现
  ——等它们接进来再补这个接口
- **Model / Tool / Mcp / Skill 四个引用域**：Agent 上的 `modelNo`/`toolNos`/`mcpNos`/
  `skills` 目前都是**不做存在性校验的裸值**（`subAgentNos` 例外——它引用 Agent 自己，
  backend 有源头可查，已经校验），等对应的表建起来再补校验，写法照抄
  `AgentService.validateSubAgents`
- **调试/试跑（`/debug/*`）、探索（`/explore/*`）**：前端里是跟 Agent 平级的两个独立功能，
  不是 Agent CRUD 的一部分，本仓库不做

## 目录结构

```
cmd/server/main.go     启动入口：读配置 → 建 DB → 手工 DI 组装 → 建 router → 起定时任务 → 监听
internal/
  api/                 controller：收 Req、给 Resp，处理 gin 相关的事；不含业务判断
    router.go          /api 分组，新增域在这里加一行
    agentplatform/     /api/agent*  智能体（唯一的业务域）
  biz/                 接口编排：Req → 领域调用 → Resp；不认识 gin
  service/             领域逻辑：不认识 Req/Resp，不认识 HTTP
  dao/mapper/          数据访问层，唯一允许写 gorm 查询的地方
  dao/entity/          GORM 模型：只有字段和 TableName()
  model/{req,resp,dto,convert}   各层出入参与类型转换（见规范 §三、§五）
  common/api/          统一响应包装 Result、错误类型、泛型注册函数
  enum/                领域枚举（带类型的 string 常量）+ 业务编号前缀登记表
  config/              环境变量配置，默认值只写在这里
  init/                建连接 + AutoMigrate（仅 dev）
  scheduler/           定时任务统一注册处
  util/                bean（按字段名拷贝）、slice、业务编号生成、凭证生成
sql/                   建表与发版迭代 SQL —— **生产库的表结构只由它决定**
docs/开发规范/          分层与编码规范（权威）
```

## 提交前检查

```bash
gofmt -l . && go vet ./... && go build ./...
```

- 改了 entity：**必须同时往 `sql/<上线日期>/` 写这次发版的迭代 SQL**，和代码进同一个 commit。
  漏写没有任何提示，生产上表现为运行时 `Unknown column`
- 改了 agent 相关的字段名/路径：去 agent-platform-frontend 的 `src/service/agent.ts`
  对一下，那边的类型定义就是契约，不是各自发挥
- 仓库里目前没有 `*_test.go`，CI 也不跑测试。要加就在同目录建 `_test.go`，不需要额外脚手架
