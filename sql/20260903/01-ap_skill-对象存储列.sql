-- B4 技能存储改造：正文迁 MinIO，ap_skill 只留元数据（提货单三件套）。
-- object_key 为 NULL = 尚未上传对象存储，网关回退下发 content 大字段（迁移期兼容）。
-- key 规则见 docs 仓 STORAGE.md：{skill_no}/{version}.md，桶 ap-skills。
ALTER TABLE ap_skill
  ADD COLUMN object_key     VARCHAR(255) NULL COMMENT '对象存储 key，上传成功后回写；NULL=未上传',
  ADD COLUMN content_sha256 CHAR(64)     NULL COMMENT '正文 SHA-256（hex），worker 拉取后端到端校验',
  ADD COLUMN size_bytes     BIGINT       NULL COMMENT '正文字节数';
