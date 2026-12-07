-- 账号在单个分组内是否禁用缓存计费。FALSE（默认）表示正常计价；
-- TRUE 表示将该分组下此账号的所有 token 按普通输入输出计价与显示，不按缓存价计费。
-- 旧版本二进制不读写该列，可继续运行。
ALTER TABLE account_groups
    ADD COLUMN IF NOT EXISTS disable_cache_billing BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN account_groups.disable_cache_billing IS
    '账号在该分组内是否禁用缓存计费（TRUE 时所有 token 按输入输出显示与计价，不按缓存价计费；默认 FALSE 正常计价）';
