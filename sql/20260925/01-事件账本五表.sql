-- 事件账本五表（T1，2026-09-25）。设计详见 agent-platform-docs/事件记录与任务卡设计.html。
-- 两组账 + 一份记忆：
--   聊天记录账 ap_conversation / ap_message —— 恢复聊天界面、上下文组装的数据源
--   执行过程账 ap_run / ap_run_step        —— B7 监控数据源、C2 断点恢复的预写账（WAL）
--   记忆       ap_summary                  —— 任务卡/阶段摘要，append-only 版本化
-- 写入方唯一：backend /internal/run-events（worker reporter 上报）。
-- 幂等口径：ap_run.last_event_idx 是该 run 已处理的事件序号水位——
-- 同一 run 的事件由 worker 单点按 idx 递增上报，落库只处理 idx > 水位的事件，
-- 整批重发天然去重，不需要事件明细表。

SET NAMES utf8mb4;

CREATE TABLE `ap_conversation` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `conversation_no` varchar(64)  NOT NULL                   COMMENT '会话编号，前端生成，业务主键',
  `agent_no`        varchar(64)  NOT NULL                   COMMENT '归属智能体编号',
  `title`           varchar(255) NOT NULL DEFAULT ''        COMMENT '会话标题，默认取首条用户消息截断',
  `created_by`      varchar(64)  NOT NULL DEFAULT ''        COMMENT '创建人：一期=token 主体，登录后=user_id',
  `last_seq`        int          NOT NULL DEFAULT 0         COMMENT '会话内消息序号水位，分配 seq 用（原子自增）',
  `total_tokens`    bigint       NOT NULL DEFAULT 0         COMMENT '累计 token，压缩/出卡的水位判断直接读它',
  `status`          varchar(16)  NOT NULL DEFAULT 'active'  COMMENT '状态：active=活跃，archived=归档',
  `created_at`      datetime(3)  NULL                       COMMENT '创建时间',
  `updated_at`      datetime(3)  NULL                       COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_conversation_conversation_no` (`conversation_no`),
  KEY `idx_ap_conversation_agent_no` (`agent_no`, `updated_at`) COMMENT '按智能体列会话，最近优先'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='会话头';


CREATE TABLE `ap_message` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `conversation_no` varchar(64)  NOT NULL                   COMMENT '会话编号',
  `seq`             int          NOT NULL                   COMMENT '会话内严格递增序号，落库时由 last_seq 分配；全系统共用坐标（任务卡引用/摘要区间/回取）',
  `run_no`          varchar(64)  NOT NULL                   COMMENT '产生本消息的运行编号',
  `role`            varchar(16)  NOT NULL                   COMMENT '角色：user / assistant / tool_result',
  `content`         mediumtext   NOT NULL                   COMMENT 'content 块数组 JSON（assistant 含 text/thinking/toolCall 块；user 为纯文本包装）。append-only，永不改写',
  `tool_call_id`    varchar(64)  NOT NULL DEFAULT ''        COMMENT 'tool_result 专用：与 toolCall 配对的调用 ID',
  `tool_name`       varchar(128) NOT NULL DEFAULT ''        COMMENT 'tool_result 专用：工具名',
  `is_error`        tinyint(1)   NOT NULL DEFAULT 0         COMMENT 'tool_result 专用：是否失败结果',
  `token_count`     int          NOT NULL DEFAULT 0         COMMENT '本条消息估算 token 数，落库时算好，组装/水位是一次 SUM',
  `created_at`      datetime(3)  NULL                       COMMENT '落库时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_message_conversation_no_seq` (`conversation_no`, `seq`),
  KEY `idx_ap_message_run_no` (`run_no`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='逐条消息（append-only，压缩是视图不是删除）';


CREATE TABLE `ap_run` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `run_no`          varchar(64)  NOT NULL                   COMMENT '运行编号，网关生成，同时用作 SSE 流 id 与上报关联键',
  `conversation_no` varchar(64)  NOT NULL                   COMMENT '归属会话编号',
  `agent_no`        varchar(64)  NOT NULL DEFAULT ''        COMMENT '智能体编号',
  `model_id`        varchar(191) NOT NULL DEFAULT ''        COMMENT '实际使用的模型 ID',
  `trace_id`        varchar(64)  NOT NULL DEFAULT ''        COMMENT '链路追踪 ID',
  `status`          varchar(16)  NOT NULL DEFAULT 'running' COMMENT '状态：running=进行中，done=完成，aborted=用户取消，error=异常。running 且 updated_at 长期不动=崩溃悬案（C2 恢复入口）',
  `stop_reason`     varchar(32)  NOT NULL DEFAULT ''        COMMENT '模型终止原因：stop / toolUse / length / error / aborted',
  `usage_input`     int          NOT NULL DEFAULT 0         COMMENT '输入 token 汇总（agent_end 回填）',
  `usage_output`    int          NOT NULL DEFAULT 0         COMMENT '输出 token 汇总',
  `usage_total`     int          NOT NULL DEFAULT 0         COMMENT '总 token（监控页 A5 数据源）',
  `last_event_idx`  int          NOT NULL DEFAULT 0         COMMENT '已处理事件序号水位：只处理 idx>水位 的事件，整批重发天然幂等',
  `error_message`   text         NULL                       COMMENT '异常信息（status=error 时）',
  `started_at`      datetime(3)  NULL                       COMMENT '开始时间',
  `finished_at`     datetime(3)  NULL                       COMMENT '结束时间',
  `updated_at`      datetime(3)  NULL                       COMMENT '最后写入时间（悬案检测用）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_run_run_no` (`run_no`),
  KEY `idx_ap_run_conversation_no` (`conversation_no`),
  KEY `idx_ap_run_status` (`status`, `updated_at`) COMMENT '悬案扫描'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='一次运行（一条用户消息触发的一次 worker 执行）';


CREATE TABLE `ap_run_step` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `run_no`          varchar(64)  NOT NULL                   COMMENT '运行编号',
  `step_no`         int          NOT NULL DEFAULT 0         COMMENT '运行内步骤序号',
  `tool_call_id`    varchar(64)  NOT NULL                   COMMENT '模型发起的调用 ID，与 ap_message 的 tool_result 行配对',
  `tool_name`       varchar(128) NOT NULL                   COMMENT '工具名',
  `args`            mediumtext   NULL                       COMMENT '调用参数 JSON（模型生成，调试与重放的最高价值信息）',
  `idempotency_key` varchar(64)  NOT NULL DEFAULT ''        COMMENT '幂等键（仅副作用工具）：idem_+sha256(runId:toolCallId) 前32位，恢复重放凭它去重',
  `side_effect`     tinyint(1)   NOT NULL DEFAULT 0         COMMENT '是否副作用工具',
  `status`          varchar(16)  NOT NULL DEFAULT 'dispatched' COMMENT '状态：dispatched=已派发（执行前先记，WAL 语义），done=成功，failed=失败。恢复时 dispatched 悬案按三分流处置',
  `error_code`      varchar(64)  NOT NULL DEFAULT ''        COMMENT '失败错误码（toolbus 口径）',
  `duration_ms`     int          NOT NULL DEFAULT 0         COMMENT '执行耗时毫秒',
  `attempt`         int          NOT NULL DEFAULT 1         COMMENT '第几次尝试',
  `truncated`       tinyint(1)   NOT NULL DEFAULT 0         COMMENT '结果是否被 32KB 截断',
  `result_bytes`    int          NOT NULL DEFAULT 0         COMMENT '结果原始字节数',
  `result_preview`  varchar(1024) NOT NULL DEFAULT ''       COMMENT '结果截断摘要（完整结果在 ap_message 的 tool_result 行，不重复存）',
  `dispatched_at`   datetime(3)  NULL                       COMMENT '派发时间',
  `finished_at`     datetime(3)  NULL                       COMMENT '完成时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_run_step_run_no_tool_call_id` (`run_no`, `tool_call_id`),
  KEY `idx_ap_run_step_status` (`status`, `dispatched_at`) COMMENT 'dispatched 悬案扫描'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='工具执行预写账（WAL）';


CREATE TABLE `ap_summary` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `conversation_no` varchar(64)  NOT NULL                   COMMENT '会话编号',
  `type`            varchar(16)  NOT NULL                   COMMENT '类型：task_card=任务卡，stage_summary=阶段摘要',
  `version`         int          NOT NULL                   COMMENT '版本号，每次更新插新行（append-only）；唯一键兼作并发乐观锁',
  `covers_to_seq`   int          NOT NULL DEFAULT 0         COMMENT '水位：本摘要已消化到哪条消息（ap_message.seq）',
  `content`         mediumtext   NOT NULL                   COMMENT 'task_card=六字段 YAML；stage_summary=区间总结文本',
  `ops`             mediumtext   NULL                       COMMENT '本次变更操作列表 JSON 原文（审计：每笔变化可对回去）',
  `source_hash`     char(64)     NOT NULL DEFAULT ''        COMMENT '输入内容 sha256（原文不可变→摘要可重算可缓存）',
  `token_count`     int          NOT NULL DEFAULT 0         COMMENT '本摘要体积（任务卡硬顶 800）',
  `status`          varchar(16)  NOT NULL DEFAULT 'active'  COMMENT '状态：active=生效，invalid=抽查不合格已失效',
  `audit_score`     tinyint      NULL                       COMMENT '抽查得分 0-100（护栏④每日抽查作业回填，NULL=未抽到）',
  `audited_at`      datetime(3)  NULL                       COMMENT '抽查时间',
  `created_at`      datetime(3)  NULL                       COMMENT '生成时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ap_summary_conversation_no_type_version` (`conversation_no`, `type`, `version`),
  KEY `idx_ap_summary_audit` (`type`, `audited_at`) COMMENT '抽查作业取样'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='任务卡/阶段摘要（append-only 版本化）';
