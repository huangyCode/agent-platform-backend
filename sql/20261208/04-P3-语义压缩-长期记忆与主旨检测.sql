-- 二期 P3 语义压缩（2026-12-08）。发版顺序：先执行本文件，再发代码。
--
-- 1. 阶段摘要：不建新表，沿用 ap_summary（type='stage_summary'，append-only 版本化，covers_to_seq 为覆盖水位）。
-- 2. 长期记忆 ap_memory：按"用户 × 智能体"存跨会话记忆（偏好 / 事实）。独立提取作业提候选，代码守门（查重 / 替换），
--    提取作业的扫描水位也记在 ap_summary（type='memory_scan'，content 为空，ops 存候选与守门结果）。
--    开场全量注入；用户可查看、可删除（删除是软删，status=deleted）。
--    用户身份来自请求体的 OpenAI 标准字段 user（调用方自己的终端用户标识）；没带 user 的请求不读写长期记忆，
--    避免同一个智能体凭证下的不同终端用户串记忆。
-- 3. 主旨变更检测 ap_topic_verdict：用户消息到达时异步判断"继续 / 子任务 / 切换 / 回到之前"，每次裁决落一行，
--    规则初筛结果和模型裁决都留着，将来训练轻量分类模型直接用。

SET NAMES utf8mb4;

ALTER TABLE `ap_summary` MODIFY COLUMN `type` varchar(16) NOT NULL COMMENT '类型：task_card=任务卡，stage_summary=阶段摘要，memory_scan=长期记忆提取水位';

CREATE TABLE IF NOT EXISTS `ap_memory` (
  `id`                     bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `memory_no`              varchar(64)   NOT NULL COMMENT '记忆编号',
  `agent_no`               varchar(64)   NOT NULL COMMENT '智能体',
  `user_key`               varchar(128)  NOT NULL COMMENT '终端用户标识（请求体 user 字段）',
  `kind`                   varchar(16)   NOT NULL COMMENT '类型：preference=偏好/习惯，fact=关于用户的事实',
  `content`                varchar(512)  NOT NULL COMMENT '记忆内容（一句话）',
  `source_conversation_no` varchar(64)   NOT NULL DEFAULT '' COMMENT '来源会话',
  `source_seq`             int           NOT NULL DEFAULT 0 COMMENT '来源消息序号（用户原话）',
  `status`                 varchar(16)   NOT NULL DEFAULT 'active' COMMENT 'active=生效，superseded=被新记忆替换，deleted=用户删除，evicted=超出上限被淘汰',
  `superseded_by`          varchar(64)   NOT NULL DEFAULT '' COMMENT '替换它的记忆编号',
  `created_at`             datetime(3)   DEFAULT NULL COMMENT '创建时间',
  `updated_at`             datetime(3)   DEFAULT NULL COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ap_memory_no` (`memory_no`),
  KEY `idx_ap_memory_owner` (`agent_no`, `user_key`, `status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='长期记忆（用户×智能体，跨会话）';

CREATE TABLE IF NOT EXISTS `ap_topic_verdict` (
  `id`               bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `conversation_no`  varchar(64)   NOT NULL COMMENT '会话',
  `run_no`           varchar(64)   NOT NULL COMMENT '这条用户消息对应的运行',
  `agent_no`         varchar(64)   NOT NULL COMMENT '智能体',
  `message`          varchar(1024) NOT NULL COMMENT '用户消息（截断）',
  `main_task`        varchar(512)  NOT NULL DEFAULT '' COMMENT '判断时任务卡上的主任务',
  `prefilter_hit`    tinyint(1)    NOT NULL DEFAULT 0 COMMENT '规则初筛是否认为可能换了话题',
  `prefilter_reason` varchar(255)  NOT NULL DEFAULT '' COMMENT '初筛依据（命中的提示词 / 实体重合度）',
  `verdict`          varchar(16)   NOT NULL COMMENT 'continue=继续当前任务，subtask=当前任务的子任务/细化，switch=切换到新任务，return=回到之前的任务；skipped=初筛没命中未调模型',
  `reason`           varchar(512)  NOT NULL DEFAULT '' COMMENT '模型给的理由',
  `applied`          tinyint(1)    NOT NULL DEFAULT 0 COMMENT '是否据此归档了任务卡（影子模式只记不动）',
  `model_id`         varchar(128)  NOT NULL DEFAULT '' COMMENT '裁决模型',
  `latency_ms`       int           NOT NULL DEFAULT 0 COMMENT '裁决耗时',
  `created_at`       datetime(3)   DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ap_topic_verdict_run` (`run_no`),
  KEY `idx_ap_topic_verdict_conv` (`conversation_no`, `id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='主旨变更裁决日志';
