import { isImageUsage } from '@/utils/billingMode'

export interface CacheHitRateInput {
  input_tokens?: number | null
  cache_read_tokens?: number | null
  cache_creation_tokens?: number | null
  billing_mode?: string | null
  image_count?: number | null
}

export interface CacheHitRateResult {
  input: number
  read: number
  write: number
  totalPrompt: number
  percent: number
}

function parseTokenCount(value: number | null | undefined): number | null {
  if (value == null) return 0
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) return null
  return value
}

/**
 * Compute prompt cache hit rate for a usage record:
 *   cache_read_tokens / (input_tokens + cache_read_tokens + cache_creation_tokens) * 100
 *
 * Returns null for image-billed records or records without prompt tokens so callers
 * can display a placeholder instead of a misleading 0.0%.
 */
export function computeCacheHitRate(
  row: CacheHitRateInput | null | undefined
): CacheHitRateResult | null {
  if (!row) return null
  if (isImageUsage({ image_count: row.image_count ?? 0, billing_mode: row.billing_mode })) {
    return null
  }
  const input = parseTokenCount(row.input_tokens)
  const read = parseTokenCount(row.cache_read_tokens)
  const write = parseTokenCount(row.cache_creation_tokens)
  if (input == null || read == null || write == null) return null
  const totalPrompt = input + read + write
  if (totalPrompt <= 0) return null
  const percent = Math.min(100, Math.max(0, (read / totalPrompt) * 100))
  if (!Number.isFinite(percent)) return null
  return { input, read, write, totalPrompt, percent }
}

/** Format cache hit rate to one decimal place (e.g. "99.2%"), or null when not applicable. */
export function formatCacheHitRate(row: CacheHitRateInput | null | undefined): string | null {
  const result = computeCacheHitRate(row)
  if (!result) return null
  return `${result.percent.toFixed(1)}%`
}
