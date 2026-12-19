<template>
  <div class="flex h-full w-full flex-col justify-between bg-gradient-to-br from-slate-50 via-white to-violet-50/70 p-3.5 text-left dark:from-dark-900 dark:via-dark-800/95 dark:to-violet-950/25">
    <!-- Top badges -->
    <div class="flex items-center justify-between gap-2">
      <span class="inline-flex items-center gap-1 rounded-md bg-violet-100/90 px-2 py-0.5 text-[11px] font-semibold text-violet-700 dark:bg-violet-950/70 dark:text-violet-300">
        <span class="h-1.5 w-1.5 rounded-full bg-violet-500" />
        {{ t('pelicanShowcase.fingerprint.badge') }}
      </span>
      <span
        v-if="summary"
        class="inline-flex items-center rounded-md px-2 py-0.5 text-[11px] font-semibold tabular-nums"
        :class="decisionBadgeClass"
      >
        {{ primaryMetricLabel }}
      </span>
    </div>

    <!-- Main prediction -->
    <div v-if="summary" class="my-auto py-1.5">
      <p class="text-[11px] font-medium text-gray-400 dark:text-gray-500">
        {{ t('pelicanShowcase.fingerprint.predictedModel') }}
      </p>
      <p
        class="mt-0.5 truncate text-base font-bold tracking-tight text-gray-900 dark:text-white"
        :title="predictionLabel"
      >
        {{ predictionLabel }}
      </p>
      <div class="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-gray-500 dark:text-gray-400">
        <span v-if="familyLabel" class="rounded bg-gray-100 px-1.5 py-0.5 font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300">
          {{ familyLabel }}
        </span>
        <span class="tabular-nums">
          {{ t('pelicanShowcase.fingerprint.samplesRatio', { used: summary.used_outputs, total: summary.total_samples || 3 }) }}
        </span>
      </div>
    </div>
    <div v-else class="my-auto text-center text-xs text-gray-400 dark:text-gray-500">
      {{ t('pelicanShowcase.fingerprint.emptyReport') }}
    </div>

    <!-- Mini top-3 distribution bars -->
    <div v-if="topThree.length" class="space-y-1.5 border-t border-gray-200/70 pt-2 dark:border-dark-700/80">
      <div v-for="(candidate, idx) in topThree" :key="candidate.model || idx" class="space-y-0.5">
        <div class="flex items-center justify-between gap-2 text-[11px]">
          <span
            class="truncate"
            :class="idx === 0 ? 'font-semibold text-gray-800 dark:text-gray-100' : 'text-gray-500 dark:text-gray-400'"
            :title="candidate.display_name || candidate.model"
          >
            {{ candidate.display_name || candidate.model }}
          </span>
          <span class="shrink-0 font-mono text-[10px] tabular-nums text-gray-500 dark:text-gray-400">
            {{ candidateMetric(candidate) }}
          </span>
        </div>
        <div class="h-1.5 w-full overflow-hidden rounded-full bg-gray-200/80 dark:bg-dark-700">
          <div
            class="h-full rounded-full transition-all"
            :class="idx === 0 ? 'bg-violet-500 dark:bg-violet-400' : 'bg-slate-400/70 dark:bg-slate-500/70'"
            :style="{ width: `${candidateBarWidth(candidate, topThree)}%` }"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  candidateBarWidth,
  formatFingerprintProbability,
  formatFingerprintScore,
  type FingerprintCandidateSummary,
  type FingerprintSummary,
} from '@/utils/fingerprintTest'

const props = defineProps<{
  summary?: FingerprintSummary | null
}>()

const { t } = useI18n()

const predictionLabel = computed(() => {
  const s = props.summary
  if (!s) return '—'
  if (s.decision === 'not_model') return t('pelicanShowcase.fingerprint.decisionNotModel')
  return s.prediction_name || s.prediction || '—'
})

const familyLabel = computed(() => {
  const s = props.summary
  if (!s || s.decision === 'not_model') return ''
  return s.family_prediction_name || s.family_prediction || ''
})

const topThree = computed(() => (props.summary?.top_results || []).slice(0, 3))

const primaryMetricLabel = computed(() => {
  const s = props.summary
  if (!s) return ''
  if (s.decision === 'not_model') return t('pelicanShowcase.fingerprint.decisionNotModel')
  if (s.decision === 'unscorable') return t('pelicanShowcase.fingerprint.decisionUnscorable')
  if (typeof s.probability === 'number' && Number.isFinite(s.probability)) {
    return `${t('pelicanShowcase.fingerprint.confidence')} ${formatFingerprintProbability(s.probability)}`
  }
  if (s.decision === 'partial') return t('pelicanShowcase.fingerprint.decisionPartial')
  if (typeof s.ranking_score === 'number' && Number.isFinite(s.ranking_score)) {
    return t('pelicanShowcase.fingerprint.rankingScore', { score: formatFingerprintScore(s.ranking_score) })
  }
  return t('pelicanShowcase.fingerprint.decisionScored')
})

const decisionBadgeClass = computed(() => {
  const s = props.summary
  if (!s) return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
  if (s.decision === 'not_model' || s.decision === 'unscorable') {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-950/60 dark:text-amber-300'
  }
  if (typeof s.probability === 'number' && s.probability >= 0.7) {
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300'
  }
  if (s.decision === 'partial') {
    return 'bg-sky-100 text-sky-700 dark:bg-sky-950/60 dark:text-sky-300'
  }
  return 'bg-violet-100 text-violet-700 dark:bg-violet-950/60 dark:text-violet-300'
})

function candidateMetric(candidate: FingerprintCandidateSummary): string {
  if (typeof candidate.probability === 'number' && Number.isFinite(candidate.probability)) {
    return formatFingerprintProbability(candidate.probability)
  }
  return formatFingerprintScore(candidate.score)
}
</script>
