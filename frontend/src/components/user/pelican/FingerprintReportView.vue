<template>
  <div class="h-full overflow-y-auto bg-gray-50/70 p-4 dark:bg-dark-950/60 sm:p-6" data-testid="fingerprint-report-view">
    <div v-if="!report && !fallbackSummary" class="flex h-full items-center justify-center p-8 text-sm text-gray-500 dark:text-gray-400">
      {{ t('pelicanShowcase.fingerprint.emptyReport') }}
    </div>

    <div v-else class="mx-auto max-w-5xl space-y-5">
      <!-- Top KPI cards -->
      <section class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-xl border border-gray-200/80 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800">
          <p class="text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('pelicanShowcase.fingerprint.predictedModel') }}</p>
          <p class="mt-1.5 truncate text-lg font-bold text-gray-900 dark:text-white" :title="predictionLabel">
            {{ predictionLabel }}
          </p>
          <p v-if="predictionId && predictionId !== predictionLabel" class="mt-0.5 truncate font-mono text-xs text-gray-500 dark:text-gray-400">
            {{ predictionId }}
          </p>
        </div>

        <div class="rounded-xl border border-gray-200/80 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800">
          <p class="text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('pelicanShowcase.fingerprint.family') }}</p>
          <p class="mt-1.5 truncate text-lg font-bold text-gray-900 dark:text-white">
            {{ familyLabel || '—' }}
          </p>
          <p v-if="claimedModel" class="mt-0.5 truncate text-xs text-gray-500 dark:text-gray-400">
            {{ t('pelicanShowcase.fingerprint.claimedModel') }}：<code class="font-mono">{{ claimedModel }}</code>
          </p>
        </div>

        <div class="rounded-xl border border-gray-200/80 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800">
          <p class="text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('pelicanShowcase.fingerprint.confidence') }}</p>
          <p class="mt-1.5 text-lg font-bold tabular-nums" :class="confidenceColorClass">
            {{ confidenceHeadline }}
          </p>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
            {{ decisionLabel }}
          </p>
        </div>

        <div class="rounded-xl border border-gray-200/80 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800">
          <p class="text-xs font-medium text-gray-400 dark:text-gray-500">{{ t('pelicanShowcase.fingerprint.samples') }}</p>
          <p class="mt-1.5 text-lg font-bold tabular-nums text-gray-900 dark:text-white">
            {{ t('pelicanShowcase.fingerprint.samplesRatio', { used: usedOutputs, total: totalSamples }) }}
          </p>
          <p class="mt-0.5 text-xs" :class="sequenceClass">
            {{ sequenceLabel }}
          </p>
        </div>
      </section>

      <!-- Evidence / note banner -->
      <section
        v-if="evidenceText"
        class="rounded-xl border border-sky-200/80 bg-sky-50/80 px-4 py-3 text-xs leading-relaxed text-sky-900 dark:border-sky-800/60 dark:bg-sky-950/30 dark:text-sky-100"
      >
        <p class="font-medium">{{ evidenceLabel }}</p>
        <p v-if="evidenceReason" class="mt-1 opacity-90">{{ evidenceReason }}</p>
      </section>

      <!-- Candidate ranking list -->
      <section class="overflow-hidden rounded-xl border border-gray-200/80 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-800">
        <header class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 px-4 py-3 dark:border-dark-700">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('pelicanShowcase.fingerprint.topCandidates') }}
          </h3>
          <span v-if="!hasCalibratedProbability && candidates.length" class="text-xs text-amber-600 dark:text-amber-400">
            {{ t('pelicanShowcase.fingerprint.probabilityUnavailable') }}
          </span>
        </header>

        <div v-if="!candidates.length" class="p-6 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('pelicanShowcase.fingerprint.noCandidates') }}
        </div>
        <ul v-else class="divide-y divide-gray-100 dark:divide-dark-700/80">
          <li
            v-for="(candidate, idx) in displayedCandidates"
            :key="candidate.model || idx"
            class="px-4 py-3"
          >
            <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
              <div class="flex min-w-0 items-center gap-2">
                <span
                  class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-md text-[11px] font-semibold tabular-nums"
                  :class="idx === 0
                    ? 'bg-violet-100 text-violet-700 dark:bg-violet-950/70 dark:text-violet-300'
                    : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'"
                >
                  {{ idx + 1 }}
                </span>
                <span class="truncate font-semibold text-gray-900 dark:text-gray-100">
                  {{ candidate.display_name || candidate.model }}
                </span>
                <code v-if="candidate.model && candidate.model !== candidate.display_name" class="hidden rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300 sm:inline">
                  {{ candidate.model }}
                </code>
                <span v-if="candidate.family_name || candidate.family" class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ candidate.family_name || candidate.family }}
                </span>
              </div>
              <div class="flex shrink-0 items-center gap-3 font-mono tabular-nums">
                <span v-if="typeof candidate.probability === 'number'" class="font-semibold text-violet-700 dark:text-violet-300">
                  {{ formatFingerprintProbability(candidate.probability) }}
                </span>
                <span class="text-gray-500 dark:text-gray-400">
                  {{ t('pelicanShowcase.fingerprint.candidateScore') }} {{ formatFingerprintScore(candidate.score) }}
                </span>
              </div>
            </div>
            <div class="mt-2 h-2 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
              <div
                class="h-full rounded-full transition-all"
                :class="idx === 0 ? 'bg-violet-500 dark:bg-violet-400' : 'bg-slate-400/70 dark:bg-slate-500/70'"
                :style="{ width: `${candidateBarWidth(candidate, displayedCandidates)}%` }"
              />
            </div>
          </li>
        </ul>
      </section>

      <!-- Per-challenge sample diagnostics -->
      <section v-if="samples.length" class="overflow-hidden rounded-xl border border-gray-200/80 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-800">
        <header class="border-b border-gray-100 px-4 py-3 dark:border-dark-700">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('pelicanShowcase.fingerprint.sampleDiagnostics') }}
          </h3>
        </header>
        <div class="divide-y divide-gray-100 dark:divide-dark-700/80">
          <div v-for="sample in samples" :key="sample.index" class="p-4">
            <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
              <div class="flex flex-wrap items-center gap-2">
                <strong class="text-gray-900 dark:text-white">
                  {{ t('pelicanShowcase.fingerprint.round', { index: sample.index + 1 }) }}
                </strong>
                <code v-if="sample.challenge_id" class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ sample.challenge_id }}
                </code>
                <span
                  class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                  :class="sample.accepted
                    ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300'
                    : 'bg-amber-50 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300'"
                >
                  {{ t(sample.accepted ? 'pelicanShowcase.fingerprint.accepted' : 'pelicanShowcase.fingerprint.rejected') }}
                </span>
              </div>
              <div class="flex flex-wrap items-center gap-3 text-gray-500 dark:text-gray-400">
                <span class="tabular-nums">
                  {{ t('pelicanShowcase.fingerprint.parsedCount', { parsed: sample.parsed_count, expected: sample.expected_count }) }}
                </span>
                <span v-if="sample.latency_ms > 0" class="tabular-nums">
                  {{ (sample.latency_ms / 1000).toFixed(1) }}s
                </span>
                <button
                  v-if="sample.raw_text"
                  type="button"
                  class="font-medium text-primary-600 hover:underline dark:text-primary-400"
                  @click="toggleRaw(sample.index)"
                >
                  {{ t(expandedRaw[sample.index] ? 'pelicanShowcase.fingerprint.hideRaw' : 'pelicanShowcase.fingerprint.showRaw') }}
                </button>
              </div>
            </div>
            <p v-if="sample.error" class="mt-1.5 text-xs text-red-500 dark:text-red-400">
              {{ sample.error }}
            </p>
            <pre
              v-if="sample.raw_text && expandedRaw[sample.index]"
              class="mt-2.5 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-gray-100 p-3 font-mono text-[11px] leading-relaxed text-gray-700 dark:bg-dark-900 dark:text-gray-300"
            >{{ sample.raw_text }}</pre>
          </div>
        </div>
      </section>

      <!-- Footer metadata -->
      <footer class="flex flex-wrap items-center justify-between gap-2 text-xs text-gray-400 dark:text-gray-500">
        <span v-if="report?.built_at">{{ t('pelicanShowcase.fingerprint.builtAt', { date: report.built_at }) }}</span>
        <span v-if="report?.analysis?.method" class="font-mono">{{ report.analysis.method }}</span>
      </footer>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  buildFingerprintSummary,
  candidateBarWidth,
  formatFingerprintProbability,
  formatFingerprintScore,
  type FingerprintSummary,
  type FingerprintTestReport,
} from '@/utils/fingerprintTest'

const props = defineProps<{
  report?: FingerprintTestReport | null
  fallbackSummary?: FingerprintSummary | null
  claimedModel?: string
}>()

const { t } = useI18n()
const expandedRaw = reactive<Record<number, boolean>>({})

const summary = computed(() => buildFingerprintSummary(props.report) || props.fallbackSummary || null)
const claimedModel = computed(() => props.report?.claimed_model || props.claimedModel || '')
const samples = computed(() => props.report?.samples || [])

const candidates = computed(() => {
  if (props.report?.analysis?.results?.length) return props.report.analysis.results
  return props.fallbackSummary?.top_results || []
})
const displayedCandidates = computed(() => candidates.value.slice(0, 10))
const hasCalibratedProbability = computed(() =>
  displayedCandidates.value.some((c) => typeof c.probability === 'number' && Number.isFinite(c.probability))
)

const predictionLabel = computed(() => {
  const s = summary.value
  if (!s) return '—'
  if (s.decision === 'not_model') return t('pelicanShowcase.fingerprint.decisionNotModel')
  return s.prediction_name || s.prediction || '—'
})
const predictionId = computed(() => (summary.value?.decision === 'not_model' ? '' : summary.value?.prediction || ''))
const familyLabel = computed(() => (summary.value?.decision === 'not_model' ? '' : summary.value?.family_prediction_name || summary.value?.family_prediction || ''))
const usedOutputs = computed(() => summary.value?.used_outputs ?? 0)
const totalSamples = computed(() => samples.value.length || summary.value?.total_samples || 3)

const decisionLabel = computed(() => {
  switch (summary.value?.decision) {
    case 'scored':
      return t('pelicanShowcase.fingerprint.decisionScored')
    case 'partial':
      return t('pelicanShowcase.fingerprint.decisionPartial')
    case 'not_model':
      return t('pelicanShowcase.fingerprint.decisionNotModel')
    default:
      return t('pelicanShowcase.fingerprint.decisionUnscorable')
  }
})

const confidenceHeadline = computed(() => {
  const s = summary.value
  if (!s) return '—'
  if (typeof s.probability === 'number' && Number.isFinite(s.probability)) {
    return formatFingerprintProbability(s.probability)
  }
  if (typeof s.ranking_score === 'number' && Number.isFinite(s.ranking_score)) {
    return formatFingerprintScore(s.ranking_score)
  }
  return '—'
})

const confidenceColorClass = computed(() => {
  const s = summary.value
  if (!s) return 'text-gray-900 dark:text-white'
  if (s.decision === 'not_model' || s.decision === 'unscorable') return 'text-amber-600 dark:text-amber-400'
  if (typeof s.probability === 'number' && s.probability >= 0.7) return 'text-emerald-600 dark:text-emerald-400'
  return 'text-violet-600 dark:text-violet-400'
})

const sequenceLabel = computed(() => {
  const modelLike = props.report?.analysis?.sequence?.model_like ?? summary.value?.model_like
  if (modelLike === true) return t('pelicanShowcase.fingerprint.modelLike')
  if (modelLike === false) return t('pelicanShowcase.fingerprint.notModelLike')
  return '—'
})

const sequenceClass = computed(() => {
  const modelLike = props.report?.analysis?.sequence?.model_like ?? summary.value?.model_like
  if (modelLike === true) return 'text-emerald-600 dark:text-emerald-400'
  if (modelLike === false) return 'text-amber-600 dark:text-amber-400'
  return 'text-gray-500 dark:text-gray-400'
})

const evidenceLabel = computed(() => props.report?.analysis?.evidence?.label || '')
const evidenceReason = computed(() => props.report?.analysis?.evidence?.reason || '')
const evidenceText = computed(() => Boolean(evidenceLabel.value || evidenceReason.value))

function toggleRaw(index: number) {
  expandedRaw[index] = !expandedRaw[index]
}
</script>
