import { describe, expect, it } from 'vitest'
import { computeCacheHitRate, formatCacheHitRate } from '../cacheHitRate'

describe('cacheHitRate', () => {
  it('computes cache hit rate matching reference usage rows', () => {
    expect(formatCacheHitRate({ input_tokens: 57, cache_read_tokens: 64800, cache_creation_tokens: 434 })).toBe('99.2%')
    expect(formatCacheHitRate({ input_tokens: 30, cache_read_tokens: 64600, cache_creation_tokens: 191 })).toBe('99.7%')
    expect(formatCacheHitRate({ input_tokens: 1045, cache_read_tokens: 63300, cache_creation_tokens: 242 })).toBe('98.0%')
    expect(formatCacheHitRate({ input_tokens: 44, cache_read_tokens: 62700, cache_creation_tokens: 560 })).toBe('99.0%')
  })

  it('handles 0.0% and 100.0% boundary rates', () => {
    const zero = computeCacheHitRate({ input_tokens: 1000, cache_read_tokens: 0, cache_creation_tokens: 200 })
    expect(zero).toEqual({
      input: 1000,
      read: 0,
      write: 200,
      totalPrompt: 1200,
      percent: 0,
    })
    expect(formatCacheHitRate({ input_tokens: 1000, cache_read_tokens: 0, cache_creation_tokens: 200 })).toBe('0.0%')

    const full = computeCacheHitRate({ input_tokens: 0, cache_read_tokens: 5000, cache_creation_tokens: 0 })
    expect(full).toEqual({
      input: 0,
      read: 5000,
      write: 0,
      totalPrompt: 5000,
      percent: 100,
    })
    expect(formatCacheHitRate({ input_tokens: 0, cache_read_tokens: 5000, cache_creation_tokens: 0 })).toBe('100.0%')
  })

  it('returns null for zero prompt tokens, image billing, null input, or invalid numbers', () => {
    expect(computeCacheHitRate(null)).toBeNull()
    expect(computeCacheHitRate(undefined)).toBeNull()
    expect(formatCacheHitRate({ input_tokens: 0, cache_read_tokens: 0, cache_creation_tokens: 0 })).toBeNull()
    expect(formatCacheHitRate({
      input_tokens: 100,
      cache_read_tokens: 50,
      cache_creation_tokens: 0,
      billing_mode: 'image',
      image_count: 2,
    })).toBeNull()
    expect(formatCacheHitRate({ input_tokens: -1, cache_read_tokens: 10, cache_creation_tokens: 0 })).toBeNull()
    expect(formatCacheHitRate({ input_tokens: Number.NaN, cache_read_tokens: 10, cache_creation_tokens: 0 })).toBeNull()
  })

  it('computes rate for token-billed rows even when image_count > 0', () => {
    expect(formatCacheHitRate({
      input_tokens: 200,
      cache_read_tokens: 800,
      cache_creation_tokens: 0,
      billing_mode: 'token',
      image_count: 1,
    })).toBe('80.0%')
  })
})
