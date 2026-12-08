-- 二期 B1 + B5（2026-12-08）：工具副作用标记 + 智能体权限模式。
-- 发版顺序：先执行本文件，再发代码（新代码读这三列）。
--
-- side_effect：工具会不会改外部状态（写库/发券/扣款/发消息）。worker 据此决定：
--   有副作用 → 不自动重试、带幂等键、ask 模式先问用户、readonly 模式不进工具清单。
--   注册规范：标了 side_effect=1 的工具，其服务端必须按 X-Idempotency-Key 去重（见 TOOL_PROTOCOL）。
-- tool_type：工具调用通道，目前只有 http（MCP 工具在 ap_mcp，不在本表）。
-- permission_mode：auto=直接执行；ask=有副作用的工具先停下来等用户确认；readonly=有副作用的工具不给模型。

SET NAMES utf8mb4;

ALTER TABLE `ap_tool`
  ADD COLUMN `side_effect` tinyint(1)  NOT NULL DEFAULT 0      COMMENT '是否有副作用（会修改外部数据）：1=有，0=只读' AFTER `image`,
  ADD COLUMN `tool_type`   varchar(16) NOT NULL DEFAULT 'http' COMMENT '调用通道：http' AFTER `side_effect`;

ALTER TABLE `ap_agent`
  ADD COLUMN `permission_mode` varchar(16) NOT NULL DEFAULT 'auto' COMMENT '权限模式：auto=直接执行，ask=副作用工具先确认，readonly=禁用副作用工具' AFTER `thinking_mode`;

-- 存量标记：已知会写外部数据的工具
UPDATE `ap_tool` SET `side_effect` = 1 WHERE `name` IN ('python_exec');
