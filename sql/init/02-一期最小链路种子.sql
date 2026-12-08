-- 一期最小链路的演示数据：一个模型、两个工具（指向 extra）、一个技能、
-- 一个绑齐三者的演示智能体。表是 01-建表.sql 里的 ap_* 五张（能力层负责人）。
-- **幂等**：唯一键冲突就跳过（INSERT IGNORE），可反复执行；
-- ap_agent_capability 没有唯一键，用 NOT EXISTS 防重。
-- 工具 endpoint 里的主机按部署环境改：本机联调是 127.0.0.1:8200，联调机换成它的内网 IP。

INSERT IGNORE INTO `ap_model`
  (model_no, name, provider, model_id, endpoint, api_key, context_window,
   supports_tools, is_default, description, status, created_by, created_at, updated_at)
VALUES
  ('md-20260825000000-seed01', 'deepseek-v4-flash-0731', 'custom', 'deepseek-v4-flash-0731',
   'http://127.0.0.1:8000/v1', 'EMPTY', 128000,
   1, 1, 'OpenAI 兼容端点（vLLM / ollama 等），按实际部署改 endpoint；平台默认。', 'enabled', 'dev', NOW(3), NOW(3));

INSERT IGNORE INTO `ap_tool`
  (tool_no, name, endpoint, param_schema, description, sandbox, image,
   status, created_by, created_at, updated_at)
VALUES
  ('tl-20260825000000-seed01', 'sql_query', 'http://127.0.0.1:8200/invoke/sql_query',
   '{"type":"object","properties":{"sql":{"type":"string","description":"只读 SELECT 语句"}},"required":["sql"]}',
   '只读查询数据仓库（TiDB / MySQL 语法）。可用 SELECT table_name, column_name, column_type FROM information_schema.columns WHERE table_schema = DATABASE() 查看表结构。只允许 SELECT，超时 30s。',
   0, '', 'enabled', 'dev', NOW(3), NOW(3)),
  ('tl-20260825000000-seed02', 'web_search', 'http://127.0.0.1:8200/invoke/web_search',
   '{"type":"object","properties":{"query":{"type":"string","description":"搜索关键词"},"top_n":{"type":"number","description":"返回条数，默认 3"}},"required":["query"]}',
   '联网搜索，返回前 N 条结果的标题与摘要。',
   0, '', 'enabled', 'dev', NOW(3), NOW(3));

INSERT IGNORE INTO `ap_skill`
  (skill_no, name, description, version, content, has_scripts,
   status, created_by, created_at, updated_at)
VALUES
  ('sk-20260825000000-seed01', 'sql_review', '审查 SQL 变更单、评估 DDL 风险时使用', 'v1',
   '---\nname: sql_review\ndescription: 审查 SQL 变更单、评估 DDL 风险时使用\nversion: v1\n---\n\n# SQL 变更单审查规程\n\n收到 SQL 变更单（DDL/DML）后，按以下步骤执行，不要跳步：\n\n1. **先查现状**：用 sql_query 工具执行\n   `SELECT table_name, column_name, column_type FROM information_schema.columns WHERE table_schema = DATABASE() ORDER BY table_name, ordinal_position`，\n   确认变更涉及的表当前结构；再用一条 SELECT 抽样确认该表/字段确有数据。\n2. **排查影响**：判断被改动的字段是否是常用统计口径（如 conversions 之于 ROI），\n   必要时用 web_search 查该类变更的已知风险与最佳实践。\n3. **输出报告**，固定三段、段首用【】标注：\n   - 【风险等级】高 / 中 / 低，一句话定性；\n   - 【依据】列出第 1、2 步查到的事实（表结构、数据量级、下游依赖、检索到的实践）；\n   - 【建议】给出可执行的替代方案或上线窗口建议。\n\n红线：破坏性变更（DROP TABLE / DROP COLUMN / TRUNCATE）一律不低于【中】风险；\n涉及统计口径字段的删除一律【高】风险。\n',
   0, 'enabled', 'dev', NOW(3), NOW(3));

-- 技能依赖拆到关联表（ap_skill 已无 requires 列）
INSERT IGNORE INTO `ap_skill_requirement`
  (skill_no, version, ref_type, ref_no, created_at)
VALUES
  ('sk-20260825000000-seed01', 'v1', 'tool', 'tl-20260825000000-seed01', NOW(3)),
  ('sk-20260825000000-seed01', 'v1', 'tool', 'tl-20260825000000-seed02', NOW(3));

INSERT IGNORE INTO `ap_agent`
  (agent_no, name, description, token, system_prompt, model_no,
   status, created_by, created_at, updated_at)
VALUES
  ('ag-20260825000000-seed01', 'SQL 审查助手（演示）', '一期最小链路验收用：绑 sql_review 技能与双工具。',
   'ak-dev-demo-000000000001',
   '你是数据团队的 SQL 审查助手，回答有理有据，不编造数据。',
   'md-20260825000000-seed01',
   'running', 'dev', NOW(3), NOW(3));

-- 绑定关系：两个工具 + 一个技能（关系表没唯一键，NOT EXISTS 防重）
INSERT INTO `ap_agent_capability` (agent_no, ref_type, ref_no, created_at)
SELECT 'ag-20260825000000-seed01', t.ref_type, t.ref_no, NOW(3)
FROM (SELECT 'tool'  AS ref_type, 'tl-20260825000000-seed01' AS ref_no
      UNION ALL SELECT 'tool',  'tl-20260825000000-seed02'
      UNION ALL SELECT 'skill', 'sk-20260825000000-seed01') t
WHERE NOT EXISTS (
  SELECT 1 FROM `ap_agent_capability` c
  WHERE c.agent_no = 'ag-20260825000000-seed01'
    AND c.ref_type = t.ref_type AND c.ref_no = t.ref_no
);
