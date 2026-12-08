-- ap_skill 增加 enforcement 列：技能的执行纪律，由技能作者声明。
--   optional（默认）：清单里保持条件式措辞，读不读规程由模型自主判断；
--   required：清单里升格为强制措辞——任务匹配时必须先 read_skill 取规程，
--             未取得规程不得作答。适用于审计规程类"跳过即违约"的技能。
-- 背景：qwen3:14b 实测约一半概率跳过 read_skill 直接作答（服从性问题），
-- 但一刀切强制会误伤参考类技能与强模型场景，故做成技能级属性（2026-09-10 定）。
-- 网关按该列把技能清单拼成"必须遵守的规程"/"可用技能"两段，见
-- internal/service/gateway.go skillListFragment。

ALTER TABLE ap_skill
  ADD COLUMN enforcement VARCHAR(16) NOT NULL DEFAULT 'optional'
    COMMENT '执行纪律: optional=模型自主判断 / required=必须先read_skill取规程'
    AFTER has_scripts;
