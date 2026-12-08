-- 已建库环境的迭代 SQL：新增 ap_mcp 表（与 sql/init/01-建表.sql 中的定义一致）。
-- 背景：网关组装快照时要把绑定 MCP 的工具清单缓存展开进 toolSpecs（type=mcp），
-- 见 internal/service/gateway.go 的 buildMcpToolSpecs。CRUD 与 tools/list 探测下期做，
-- 本期 tools 列由种子/手工灌入。

CREATE TABLE IF NOT EXISTS `ap_mcp` (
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
