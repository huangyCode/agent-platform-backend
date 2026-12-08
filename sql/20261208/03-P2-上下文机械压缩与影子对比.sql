-- 二期 P2 上下文机械压缩（2026-12-08）。发版顺序：先执行本文件，再发代码。
--
-- 网关给模型拼上下文从"原样转发调用方的全部历史"改成"系统提示 + 会话记忆 + 最近几轮原文"，
-- 尾窗内较早的工具结果折成一行（可用 recall_result 取回）。上线分三档，按智能体切：
--   full    = 全量，行为与改造前一致；
--   shadow  = 影子模式（缺省）：真发仍是全量，后台另拼一份压缩版做对比，结果记 ap_context_shadow；
--   compact = 压缩：真发压缩版。
-- 单个会话可一键回退全量（ap_conversation.context_mode='full'），不影响同智能体的其它会话。

SET NAMES utf8mb4;

ALTER TABLE `ap_agent`
  ADD COLUMN `context_mode` varchar(16) NOT NULL DEFAULT 'shadow' COMMENT '上下文模式：full=全量，shadow=影子对比（真发全量），compact=压缩' AFTER `permission_mode`;

ALTER TABLE `ap_conversation`
  ADD COLUMN `context_mode` varchar(16) NOT NULL DEFAULT '' COMMENT '会话级上下文模式：空=跟随智能体，full=本会话回退全量' AFTER `status`;

-- 大工具结果（>4KB）正文归档到对象存储，表里 content 只留开头一段 + 归档说明
ALTER TABLE `ap_message`
  ADD COLUMN `object_key` varchar(512) NOT NULL DEFAULT '' COMMENT '大结果归档的对象存储 key，空=正文就在 content 里' AFTER `token_count`,
  ADD COLUMN `content_bytes` int NOT NULL DEFAULT 0 COMMENT '完整正文字节数（归档前）' AFTER `object_key`,
  ADD COLUMN `content_sha256` char(64) NOT NULL DEFAULT '' COMMENT '完整正文哈希，取回时校验' AFTER `content_bytes`;

CREATE TABLE IF NOT EXISTS `ap_context_shadow` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `run_no`          varchar(64)  NOT NULL COMMENT '对应的运行',
  `conversation_no` varchar(64)  NOT NULL COMMENT '会话',
  `agent_no`        varchar(64)  NOT NULL COMMENT '智能体',
  `mode`            varchar(16)  NOT NULL COMMENT '当时的模式：shadow / compact',
  `turns_total`     int          NOT NULL DEFAULT 0 COMMENT '历史总轮数（不含本轮）',
  `turns_kept`      int          NOT NULL DEFAULT 0 COMMENT '原文保留的轮数',
  `folded_results`  int          NOT NULL DEFAULT 0 COMMENT '折叠成一行的工具结果条数',
  `full_tokens`     int          NOT NULL DEFAULT 0 COMMENT '全量回放估算 token：账本里全部历史原样（含全部工具结果，不含思考）+ 本轮',
  `client_tokens`   int          NOT NULL DEFAULT 0 COMMENT '调用方实际带来的 messages 估算 token（改造前真发的量）',
  `compact_tokens`  int          NOT NULL DEFAULT 0 COMMENT '压缩版估算 token',
  `facts_total`     int          NOT NULL DEFAULT 0 COMMENT '全量版里抽出的关键事实数（数字/编号/引号内容）',
  `facts_missing`   int          NOT NULL DEFAULT 0 COMMENT '压缩版里找不到的关键事实数',
  `missing_sample`  varchar(1024) NOT NULL DEFAULT '' COMMENT '缺失事实示例（前若干条），人工复核用',
  `created_at`      datetime(3)  DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ap_context_shadow_run` (`run_no`),
  KEY `idx_ap_context_shadow_agent` (`agent_no`, `id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='上下文压缩影子对比记录';
