-- 模型指纹特征测试（Dubias）：扩展展示表以区分测试题型（pelican / fingerprint）
-- 并保存紧凑的结果摘要，便于结果页卡片即时展示指纹预测结论。
ALTER TABLE pelican_showcase_items
    ADD COLUMN IF NOT EXISTS question_kind TEXT NOT NULL DEFAULT 'pelican',
    ADD COLUMN IF NOT EXISTS result_summary JSONB;

COMMENT ON COLUMN pelican_showcase_items.question_kind IS
    '测试类型：pelican（鹈鹕骑自行车 HTML）或 fingerprint（模型指纹特征测试）';
COMMENT ON COLUMN pelican_showcase_items.result_summary IS
    '紧凑结果摘要（如指纹测试的预测模型、家族、置信度、Top 候选等），用于展示页卡片快速渲染';
