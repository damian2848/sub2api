export const FINGERPRINT_QUESTION = 'fingerprint' as const

export interface FingerprintCandidateSummary {
  model: string
  display_name: string
  family: string
  family_name: string
  score: number
  probability?: number | null
}

export interface FingerprintSummary {
  decision: 'scored' | 'partial' | 'unscorable' | 'not_model' | string
  prediction: string
  prediction_name: string
  family_prediction: string
  family_prediction_name: string
  probability?: number | null
  probability_status: string
  ranking_score?: number | null
  used_outputs: number
  total_samples: number
  model_like?: boolean | null
  top_results?: FingerprintCandidateSummary[]
}

export interface FingerprintSampleResult {
  index: number
  challenge_id: string
  expected_count: number
  parsed_count: number
  accepted: boolean
  state: string
  latency_ms: number
  error?: string
  raw_text?: string
}

export interface FingerprintDiagnostic {
  index: number
  parsed_numbers: number
  minimum_numbers: number
  accepted: boolean
  raw_out_of_range_count: number
}

export interface FingerprintSequence {
  autocorrelation: number
  small_step_share: number
  model_like: boolean
}

export interface FingerprintEvidence {
  insufficient: boolean
  label: string
  reason: string
  threshold?: number | null
  method: string
}

export interface FingerprintCalibration {
  method: string
  run: string
  tau: number
  sha256?: string | null
}

export interface FingerprintAnalysis {
  decision: 'scored' | 'partial' | 'unscorable' | 'not_model' | string
  prediction: string
  prediction_name: string
  family_prediction: string
  family_prediction_name: string
  results: FingerprintCandidateSummary[]
  ranking_score?: number | null
  probability?: number | null
  probability_status: string
  probability_scope?: string | null
  calibration?: FingerprintCalibration | null
  used_outputs: number
  diagnostics?: FingerprintDiagnostic[]
  sequence?: FingerprintSequence | null
  method: string
  model_version?: { base_sha256?: string }
  evidence?: FingerprintEvidence
}

export interface FingerprintTestReport {
  version: number
  claimed_model: string
  built_at?: string
  analysis?: FingerprintAnalysis | null
  samples: FingerprintSampleResult[]
}

export function isFingerprintKind(kind?: string | null): boolean {
  return (kind || '').trim().toLowerCase() === FINGERPRINT_QUESTION
}

export function parseFingerprintReport(raw?: string | null): FingerprintTestReport | null {
  if (!raw || typeof raw !== 'string') return null
  const trimmed = raw.trim()
  if (!trimmed.startsWith('{')) return null
  try {
    const parsed = JSON.parse(trimmed) as Partial<FingerprintTestReport>
    if (!parsed || typeof parsed !== 'object') return null
    if (!parsed.analysis && !Array.isArray(parsed.samples)) return null
    return {
      version: typeof parsed.version === 'number' ? parsed.version : 1,
      claimed_model: typeof parsed.claimed_model === 'string' ? parsed.claimed_model : '',
      built_at: typeof parsed.built_at === 'string' ? parsed.built_at : undefined,
      analysis: parsed.analysis ?? null,
      samples: Array.isArray(parsed.samples) ? parsed.samples : [],
    }
  } catch {
    return null
  }
}

export function buildFingerprintSummary(report?: FingerprintTestReport | null): FingerprintSummary | null {
  const analysis = report?.analysis
  if (!report || !analysis) return null
  return {
    decision: analysis.decision || 'unscorable',
    prediction: analysis.prediction || '',
    prediction_name: analysis.prediction_name || analysis.prediction || '',
    family_prediction: analysis.family_prediction || '',
    family_prediction_name: analysis.family_prediction_name || analysis.family_prediction || '',
    probability: analysis.probability ?? null,
    probability_status: analysis.probability_status || 'unavailable',
    ranking_score: analysis.ranking_score ?? null,
    used_outputs: analysis.used_outputs ?? 0,
    total_samples: report.samples?.length ?? 0,
    model_like: analysis.sequence ? analysis.sequence.model_like : null,
    top_results: (analysis.results || []).slice(0, 5),
  }
}

export function formatFingerprintProbability(prob?: number | null): string {
  if (typeof prob !== 'number' || !Number.isFinite(prob)) return '—'
  const pct = prob * 100
  if (pct >= 99.95) return '99.9%'
  if (pct > 0 && pct < 0.1) return '<0.1%'
  return `${pct.toFixed(1)}%`
}

export function formatFingerprintScore(score?: number | null): string {
  if (typeof score !== 'number' || !Number.isFinite(score)) return '—'
  return score.toFixed(2)
}

/**
 * Computes a relative 0–100 bar width for candidate lists:
 * prefers calibrated probability when available, otherwise normalizes ranking scores.
 */
export function candidateBarWidth(candidate: FingerprintCandidateSummary, list: FingerprintCandidateSummary[]): number {
  if (typeof candidate.probability === 'number' && Number.isFinite(candidate.probability)) {
    return Math.min(100, Math.max(2, candidate.probability * 100))
  }
  const scores = list.map((item) => item.score).filter((v) => Number.isFinite(v))
  if (!scores.length) return 0
  const max = Math.max(...scores)
  const min = Math.min(...scores)
  if (max === min) return 100
  return Math.min(100, Math.max(8, ((candidate.score - min) / (max - min)) * 100))
}
