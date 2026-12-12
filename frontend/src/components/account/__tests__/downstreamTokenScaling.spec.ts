import { describe, expect, it } from 'vitest'
import {
  DEFAULT_DOWNSTREAM_TOKEN_SCALING,
  mergeDownstreamTokenScaling,
  readDownstreamTokenScaling
} from '../downstreamTokenScaling'

describe('downstream token scaling serialization', () => {
  it('defaults disabled and merges partial stored values without mutating extra', () => {
    const existing = { untouched: 'keep', downstream_token_scaling: { enabled: true, input_multiplier: 2 } }
    const state = readDownstreamTokenScaling(existing)
    expect(state).toEqual({ ...DEFAULT_DOWNSTREAM_TOKEN_SCALING, enabled: true, input_multiplier: 2 })
    state.enabled = false
    expect(existing.downstream_token_scaling.enabled).toBe(true)
    expect(mergeDownstreamTokenScaling(existing, state)).toEqual({
      untouched: 'keep', downstream_token_scaling: { ...state }
    })
  })

  it('falls back to disabled for invalid existing settings and rejects invalid submission', () => {
    expect(readDownstreamTokenScaling({ downstream_token_scaling: { enabled: true, input_multiplier: 101 } }))
      .toEqual(DEFAULT_DOWNSTREAM_TOKEN_SCALING)
    expect(mergeDownstreamTokenScaling({}, { ...DEFAULT_DOWNSTREAM_TOKEN_SCALING, output_threshold: 0.5 }))
      .toBeNull()
    expect(mergeDownstreamTokenScaling({}, { ...DEFAULT_DOWNSTREAM_TOKEN_SCALING, enabled: 'yes' as unknown as boolean }))
      .toBeNull()
  })
})
