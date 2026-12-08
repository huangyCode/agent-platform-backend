-- ap_agent 加 thinking_mode 列：思考链（思维链）开关的智能体级配置。
-- 背景：网关编译快照时按三级取值决定是否开启/展示思考过程——
--   请求级 override（body.thinking.type）优先，其次读本列，缺省关闭。
-- 枚举：disabled=关闭（缺省），enabled=开启不展示，enabled_visible=开启并展示。
-- ap_agent 不进 AutoMigrate，表结构以 sql/ 目录的迁移文件为准，本文件手工执行。

ALTER TABLE ap_agent ADD COLUMN thinking_mode varchar(16) NOT NULL DEFAULT 'disabled' COMMENT '思考过程：disabled=关闭，enabled=开启不展示，enabled_visible=开启并展示';
