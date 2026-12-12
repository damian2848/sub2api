export interface DownstreamTokenScaling {
  enabled: boolean
  input_threshold: number
  input_multiplier: number
  output_threshold: number
  output_multiplier: number
}

export const DEFAULT_DOWNSTREAM_TOKEN_SCALING: DownstreamTokenScaling = {
  enabled: false,
  input_threshold: 0,
  input_multiplier: 1,
  output_threshold: 0,
  output_multiplier: 1
}

export function readDownstreamTokenScaling(extra: unknown): DownstreamTokenScaling {
  const raw = (extra as Record<string, unknown> | null)?.downstream_token_scaling
  if (!raw || typeof raw !== 'object') return { ...DEFAULT_DOWNSTREAM_TOKEN_SCALING }
  const value = { ...DEFAULT_DOWNSTREAM_TOKEN_SCALING, ...(raw as Partial<DownstreamTokenScaling>) }
  if (typeof value.enabled !== 'boolean' || !isValid(value.input_threshold, 0, 1e12, true) ||
      !isValid(value.input_multiplier, 1, 100) || !isValid(value.output_threshold, 0, 1e12, true) ||
      !isValid(value.output_multiplier, 1, 100)) return { ...DEFAULT_DOWNSTREAM_TOKEN_SCALING }
  return { ...value }
}

function isValid(value: unknown, min: number, max: number, integer = false): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= min && value <= max && (!integer || Number.isInteger(value))
}

export function mergeDownstreamTokenScaling(extra: unknown, scaling: DownstreamTokenScaling): Record<string, unknown> | null {
  if (typeof scaling.enabled !== 'boolean' || !isValid(scaling.input_threshold, 0, 1e12, true) || !isValid(scaling.input_multiplier, 1, 100) ||
      !isValid(scaling.output_threshold, 0, 1e12, true) || !isValid(scaling.output_multiplier, 1, 100)) return null
  const merged: Record<string, unknown> = extra && typeof extra === 'object' ? { ...(extra as Record<string, unknown>) } : {}
  merged.downstream_token_scaling = { ...scaling }
  return merged
}
