-- 全新库的初始建表语句。**生产库就是靠这份 SQL 建起来的**，代码不碰表结构。
--
-- 与 internal/dao/entity/*.go 一一对应：列名、类型、长度、索引都要对得上。
-- 改了 entity 就要在 sql/<上线日期>/ 下补一份迭代 SQL，不要回头改这个文件——
-- 已经建过库的环境不会再执行它。
--
-- 索引名沿用 GORM 的默认命名（idx_<表名>_<列名>），否则 dev 的 AutoMigrate
-- 会再建一个重名不同的，两个库的 schema 就分叉了。
--
-- ⚠ 本项目目前只有智能体平台域这一个样例，**没有身份权限子系统的表**（system_users /
-- system_roles / system_permissions 等）。那套东西会从 mlops/console 的后端提取成独立的
-- user / system 服务后再接进来，接进来时照 console 的 sql/init/01-建表.sql 补一份，
-- 不要在这个项目里重新设计一遍表结构。

SET NAMES utf8mb4;

-- ========== 智能体平台域 ==========
-- 这是本仓库唯一的样例代码，字段对齐 agent-platform-frontend 的 Agent 接口
-- （agent-platform-frontend/src/service/agent.ts），没有草稿/发布/版本这套东西——
-- 智能体一建好就是可调用的，生命周期只有 running / stopped 两态。

CREATE TABLE `ap_agent` (
  `id`            bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `agent_no`      varchar(64)  NOT NULL                   COMMENT '智能体编号，业务主键',
  `name`          varchar(191) NOT NULL                   COMMENT '智能体名称',
  `description`   varchar(512) NOT NULL DEFAULT ''        COMMENT '智能体描述',
  `token`         varchar(64)  NOT NULL                   COMMENT '调用凭证',
  `system_prompt` text                                    COMMENT '系统提示词',
  `model_no`      varchar(64)  NOT NULL DEFAULT ''        COMMENT '默认模型编号',
  `status`        varchar(16)  NOT NULL DEFAULT 'stopped' COMMENT '运行状态：running=运行中，stopped=已停止',
  `created_by`    varchar(64)  NOT NULL                   COMMENT '创建人标识',
  `created_at`    datetime(3)  NULL                       COMMENT '创建时间',
  `updated_at`    datetime(3)  NULL                       COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_agent_agent_no` (`agent_no`),
  UNIQUE KEY `idx_ap_agent_token` (`token`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='智能体';


CREATE TABLE `ap_agent_capability` (
  `id`          bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `agent_no`    varchar(64) NOT NULL                    COMMENT '智能体编号',
  `ref_type`    varchar(16) NOT NULL                    COMMENT '能力类型：model=模型，tool=工具，mcp=MCP，skill=技能',
  `ref_no`      varchar(64) NOT NULL                    COMMENT '能力编号',
  `version`     varchar(32) NOT NULL DEFAULT ''         COMMENT '版本',
  `created_at`  datetime(3) NULL                        COMMENT '绑定时间',
  PRIMARY KEY (`id`),
  KEY `idx_ap_agent_capability_agent_no` (`agent_no`) COMMENT '正查',
  KEY `idx_ap_agent_capability_ref_type_ref_no` (`ref_type`, `ref_no`) COMMENT '反查'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='智能体-能力绑定关系';


CREATE TABLE `ap_model` (
  `id`             bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `model_no`       varchar(64)  NOT NULL                   COMMENT '模型编号',
  `name`           varchar(191) NOT NULL                   COMMENT '平台内模型名',
  `provider`       varchar(16)  NOT NULL                   COMMENT '供应商：anthropic / openai / custom（自建或兼容接口）',
  `model_id`       varchar(191) NOT NULL                   COMMENT '供应商侧真实模型 ID，转发时用它替换 name',
  `endpoint`       varchar(512) NOT NULL                   COMMENT 'API 基础地址',
  `api_key`        varchar(512) NOT NULL                   COMMENT 'API 密钥',
  `context_window` int unsigned NOT NULL DEFAULT 0         COMMENT '上下文窗口大小，单位 token',
  `supports_tools` tinyint(1)   NOT NULL DEFAULT 1         COMMENT '是否支持工具调用，0=不支持，绑了工具的智能体用它会调不起来',
  `description`    varchar(512) NOT NULL DEFAULT ''        COMMENT '模型描述，说明适用场景，选模型的人靠它判断',
  `status`         varchar(16)  NOT NULL DEFAULT 'enabled' COMMENT '状态：enabled=可用，disabled=已禁用；',
  `created_by`     varchar(64)  NOT NULL                   COMMENT '创建人标识',
  `created_at`     datetime(3)  NULL                       COMMENT '创建时间',
  `updated_at`     datetime(3)  NULL                       COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_model_model_no` (`model_no`),
  UNIQUE KEY `idx_ap_model_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='模型';

CREATE TABLE `ap_tool` (
  `id`           bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `tool_no`      varchar(64)  NOT NULL                   COMMENT '工具编号',
  `name`         varchar(191) NOT NULL                   COMMENT '工具名',
  `endpoint`     varchar(512) NOT NULL                   COMMENT '工具调用地址',
  `param_schema` text                                    COMMENT '请求参数的 JSON Schema 原文',
  `description`  varchar(512) NOT NULL DEFAULT ''        COMMENT '工具描述',
  `sandbox`      tinyint(1)   NOT NULL DEFAULT 1         COMMENT '运行环境是否为沙箱，1=沙箱',
  `image`        varchar(512) NOT NULL DEFAULT ''        COMMENT '承载该工具的容器镜像地址',
  `status`       varchar(16)  NOT NULL DEFAULT 'enabled' COMMENT '状态：enabled=可用，disabled=已禁用',
  `created_by`   varchar(64)  NOT NULL                   COMMENT '创建人标识',
  `created_at`   datetime(3)  NULL                       COMMENT '创建时间',
  `updated_at`   datetime(3)  NULL                       COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_tool_tool_no` (`tool_no`),
  UNIQUE KEY `idx_ap_tool_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='工具';

CREATE TABLE `ap_mcp` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `mcp_no`          varchar(64)  NOT NULL                   COMMENT 'MCP 编号',
  `name`            varchar(191) NOT NULL                   COMMENT 'MCP Server 名',
  `endpoint`        varchar(512) NOT NULL                   COMMENT 'MCP 调用地址（SSE / streamable HTTP 端点）',
  `param_schema`    text                                    COMMENT '初始化 MCP Server 时透传的配置 JSON',
  `description`     varchar(512) NOT NULL DEFAULT ''        COMMENT 'MCP 描述',
  `sandbox`         tinyint(1)   NOT NULL DEFAULT 1         COMMENT '运行环境是否为沙箱，1=沙箱',
  `image`           varchar(512) NOT NULL                   COMMENT '承载该 MCP Server 的容器镜像地址',
  `tools`           mediumtext                              COMMENT '工具清单缓存（JSON 数组：{name,description,inputSchema}）。不是人填的——平台连 server 调 tools/list 探测后写入（探测下期做，本期种子/手工灌）；网关组装快照时展开进 toolSpecs',
  `tools_synced_at` datetime(3)  NULL                       COMMENT '上次探测时间，NULL=还没探测过',
  `status`          varchar(16)  NOT NULL DEFAULT 'enabled' COMMENT '状态：enabled=可用，disabled=已禁用',
  `created_by`      varchar(64)  NOT NULL                   COMMENT '创建人标识',
  `created_at`      datetime(3)  NULL                       COMMENT '创建时间',
  `updated_at`      datetime(3)  NULL                       COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_mcp_mcp_no` (`mcp_no`),
  UNIQUE KEY `idx_ap_mcp_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='MCP Server';

CREATE TABLE `ap_skill` (
  `id`          bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `skill_no`    varchar(64)  NOT NULL                   COMMENT '技能编号',
  `name`        varchar(191) NOT NULL                   COMMENT '技能名',
  `description` varchar(512) NOT NULL                   COMMENT '技能描述',
  `version`     varchar(32)  NOT NULL                   COMMENT '版本号',
  `content`     mediumtext                              COMMENT 'SKILL.md ',
  `has_scripts` tinyint(1)   NOT NULL DEFAULT 0         COMMENT '包内是否含可执行脚本，1=含，网关会额外注入 run_skill 工具',
  `status`      varchar(16)  NOT NULL DEFAULT 'enabled' COMMENT '状态：enabled=可用，disabled=已禁用',
  `created_by`  varchar(64)  NOT NULL                   COMMENT '创建人标识',
  `created_at`  datetime(3)  NULL                       COMMENT '创建时间',
  `updated_at`  datetime(3)  NULL                       COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ap_skill_skill_no_version` (`skill_no`, `version`) COMMENT '智能体绑定的 (skillNo, version) ',
  UNIQUE KEY `uk_ap_skill_name_version` (`name`, `version`) COMMENT '技能名对模型可见，同名同版本不允许重复'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='技能';


CREATE TABLE IF NOT EXISTS `ap_skill_requirement` (
  `id`         bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `skill_no`   varchar(64)  NOT NULL COMMENT '技能编号',
  `version`    varchar(32)  NOT NULL COMMENT '技能版本号，对应 ap_skill 的 (skill_no, version)',
  `ref_type`   varchar(16)  NOT NULL COMMENT '依赖类型：tool=工具，mcp=MCP',
  `ref_no`     varchar(64)  NOT NULL COMMENT '依赖的工具/MCP 编号',
  `created_at` datetime(3)  NULL     COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ap_skill_requirement` (`skill_no`, `version`, `ref_type`, `ref_no`) COMMENT '正查',
  KEY `idx_ap_skill_requirement_ref` (`ref_type`, `ref_no`) COMMENT '反查'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='技能依赖的工具/MCP';
