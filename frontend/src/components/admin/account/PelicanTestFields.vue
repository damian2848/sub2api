<template>
  <div class="space-y-3">
    <label class="block text-xs">{{ t('admin.accounts.pelicanTest.question') }}</label>
    <Select :model-value="modelValue.question_kind || 'pelican'" :options="questionOptions" @update:model-value="selectQuestion" />
    <p v-if="isProbe" class="text-xs text-gray-500 dark:text-gray-400" data-testid="state-probe-hint">{{ t('admin.accounts.pelicanTest.stateProbeHint') }}</p>
    <template v-else-if="isFingerprint">
      <p class="rounded-lg border border-violet-200/80 bg-violet-50/70 px-3 py-2 text-xs leading-relaxed text-violet-900 dark:border-violet-800/60 dark:bg-violet-950/30 dark:text-violet-100" data-testid="fingerprint-hint">
        {{ t('admin.accounts.pelicanTest.fingerprintHint') }}
      </p>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="mb-1 block text-xs text-gray-600 dark:text-gray-400">{{ t('admin.accounts.pelicanTest.reasoning') }}</label>
          <Select :model-value="modelValue.reasoning_effort || ''" :options="fingerprintReasoningOptions" @update:model-value="update('reasoning_effort', $event)" />
        </div>
        <Input :model-value="String(modelValue.parallel_count)" type="number" :label="t('admin.accounts.pelicanTest.parallel')" :hint="t('admin.accounts.pelicanTest.fingerprintParallelHint')" @update:model-value="update('parallel_count', Math.min(3, Math.max(1, Number($event) || 1)))" />
      </div>
    </template>
    <template v-else>
      <TextArea :model-value="modelValue.prompt" :label="t('admin.accounts.pelicanTest.promptLabel')" :rows="3" @update:model-value="update('prompt', $event)" />
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="mb-1 block text-xs text-gray-600 dark:text-gray-400">{{ t('admin.accounts.pelicanTest.reasoning') }}</label>
          <Select :model-value="modelValue.reasoning_effort" :options="reasoningOptions" @update:model-value="update('reasoning_effort', $event)" />
        </div>
        <Input :model-value="String(modelValue.parallel_count)" type="number" :label="t('admin.accounts.pelicanTest.parallel')" :hint="t('admin.accounts.pelicanTest.parallelHint')" @update:model-value="update('parallel_count', Number($event))" />
      </div>
    </template>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { FINGERPRINT_QUESTION, questionPrompt, STATE_PROBE_QUESTION } from '@/utils/intelligenceTest'
import { isFingerprintKind } from '@/utils/fingerprintTest'
import { useI18n } from 'vue-i18n'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import TextArea from '@/components/common/TextArea.vue'
import type { PelicanTestConfig } from '@/types'
const props = defineProps<{ modelValue: PelicanTestConfig }>()
const emit = defineEmits<{ 'update:modelValue': [value: PelicanTestConfig] }>()
const { t } = useI18n()
const isProbe = computed(() => props.modelValue.question_kind === STATE_PROBE_QUESTION)
const isFingerprint = computed(() => isFingerprintKind(props.modelValue.question_kind))
const reasoningOptions = computed(() => ['low', 'medium', 'high', 'xhigh'].map(value => ({ value, label: t(`admin.accounts.pelicanTest.reasoning${value[0].toUpperCase()}${value.slice(1)}`) })))
const fingerprintReasoningOptions = computed(() => [
  { value: '', label: t('admin.accounts.pelicanTest.reasoningDefault') },
  ...reasoningOptions.value,
])
const questionOptions = computed(() => [
  ...['candy', 'pelican', FINGERPRINT_QUESTION].map(value => ({ value, label: t(`admin.accounts.pelicanTest.${value}Question`) }))
])
function selectQuestion(value: string | number | boolean | null) {
  if (value === STATE_PROBE_QUESTION) {
    // 探针不需要题目；同一账号同一时刻只能跑一次探针，并行固定为 1。
    emit('update:modelValue', { ...props.modelValue, question_kind: STATE_PROBE_QUESTION, prompt: '', parallel_count: 1, reasoning_effort: props.modelValue.reasoning_effort || 'medium' })
    return
  }
  if (value === FINGERPRINT_QUESTION) {
    emit('update:modelValue', {
      ...props.modelValue,
      question_kind: FINGERPRINT_QUESTION,
      prompt: '',
      parallel_count: Math.min(3, Math.max(1, Number(props.modelValue.parallel_count) || 1)),
      reasoning_effort: props.modelValue.reasoning_effort || '',
    })
    return
  }
  if (value !== 'candy' && value !== 'pelican') return
  emit('update:modelValue', {
    ...props.modelValue,
    question_kind: value,
    prompt: questionPrompt(value),
    reasoning_effort: props.modelValue.reasoning_effort || 'medium',
  })
}
function update(key: keyof PelicanTestConfig, value: string | number | boolean | null) {
  emit('update:modelValue', { ...props.modelValue, [key]: value })
}
</script>
