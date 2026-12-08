-- 多模态（2026-12-08）：文件表 + 模型"能看图"标记。
-- 发版顺序：先执行本文件，再发代码。对象存储桶 ap-files 由后端启动时自动创建（不存在才建）。
--
-- 文件正文存对象存储（MinIO / S3 协议），表里只记元数据和 object_key。
-- 沙箱与工具拿文件只用短时效预签名地址，不持有存储凭证。

SET NAMES utf8mb4;

CREATE TABLE IF NOT EXISTS `ap_file` (
  `id`              bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `file_no`         varchar(64)  NOT NULL COMMENT '文件编号，业务主键（模型和工具参数里引用的就是它）',
  `agent_no`        varchar(64)  NOT NULL DEFAULT '' COMMENT '所属智能体',
  `conversation_no` varchar(64)  NOT NULL DEFAULT '' COMMENT '所属会话，空=未绑定会话',
  `run_no`          varchar(64)  NOT NULL DEFAULT '' COMMENT '产出文件所属运行，上传文件为空',
  `source`          varchar(16)  NOT NULL COMMENT '来源：upload=用户上传，output=工具产出',
  `name`            varchar(255) NOT NULL COMMENT '原始文件名',
  `mime_type`       varchar(128) NOT NULL DEFAULT 'application/octet-stream' COMMENT '文件类型',
  `size_bytes`      bigint       NOT NULL DEFAULT 0 COMMENT '字节数',
  `sha256`          char(64)     NOT NULL DEFAULT '' COMMENT '内容哈希',
  `object_key`      varchar(512) NOT NULL COMMENT '对象存储 key',
  `created_by`      varchar(64)  NOT NULL DEFAULT '' COMMENT '上传人 / 产出工具名',
  `created_at`      datetime(3)  DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ap_file_file_no` (`file_no`),
  KEY `idx_ap_file_conversation` (`conversation_no`, `id`),
  KEY `idx_ap_file_agent` (`agent_no`, `id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='文件（上传与工具产出）';

ALTER TABLE `ap_model`
  ADD COLUMN `supports_vision` tinyint(1) NOT NULL DEFAULT 0 COMMENT '是否能看图：1=能（用户图片直接给它看），0=不能（图片走通用解析工具）' AFTER `supports_tools`;

-- 存量：本地 gemma4 带视觉能力
UPDATE `ap_model` SET `supports_vision` = 1 WHERE `model_id` LIKE 'gemma4%' OR `model_id` LIKE 'gemma3%' OR `model_id` LIKE '%-vl%' OR `model_id` LIKE '%vision%';
