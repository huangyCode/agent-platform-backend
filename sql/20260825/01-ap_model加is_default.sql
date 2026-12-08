-- ap_model 补 is_default 列：平台默认模型（全局只有一个）。
-- 网关三级取值的第三级靠它：请求没指定模型、智能体也没配默认模型时兜底。
-- 设默认的接口（能力层负责人 CRUD）要在事务里「先清后设」，保证全局唯一。

ALTER TABLE `ap_model`
  ADD COLUMN `is_default` tinyint(1) NOT NULL DEFAULT 0
  COMMENT '平台默认模型，1=是；全局只允许一个，设默认时先清后设'
  AFTER `supports_tools`;

-- 联调库存量数据：把演示模型设为默认
UPDATE `ap_model` SET is_default = 1 WHERE model_no = 'md-20260825000000-seed01';
