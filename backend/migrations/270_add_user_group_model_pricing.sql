-- 在用户专属分组配置表上扩展 model_pricing 列，支持管理员为特定用户在特定分组
-- 配置模型级专属定价（按次 / 图片 / 视频 / Token 等，复用 ChannelModelPricing 结构）。
-- 语义：
--   - model_pricing NULL 或空数组 → 该用户在此分组沿用分组/渠道/默认定价
--   - model_pricing 非空 → 命中的模型直接按专属定价实收（视为 1x，不叠乘分组或用户专属倍率）；
--                          未命中的模型仍沿用分组/渠道定价及原有倍率。
ALTER TABLE user_group_rate_multipliers
    ADD COLUMN IF NOT EXISTS model_pricing jsonb NULL;

COMMENT ON COLUMN user_group_rate_multipliers.model_pricing IS '用户×分组专属模型定价列表（JSON 数组，结构同 ChannelModelPricing）；NULL 表示沿用分组/渠道定价。';
