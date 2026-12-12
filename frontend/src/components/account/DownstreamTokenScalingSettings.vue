<template>
  <section class="border-t border-gray-200 pt-4 dark:border-dark-600" data-testid="downstream-token-scaling">
    <div class="flex items-center justify-between gap-4">
      <div>
        <label class="input-label mb-0">{{ t('admin.accounts.downstreamTokenScaling.title') }}</label>
        <p class="input-hint">{{ t('admin.accounts.downstreamTokenScaling.hint') }}</p>
      </div>
      <Toggle v-model="model.enabled" :aria-label="t('admin.accounts.downstreamTokenScaling.title')" />
    </div>
    <div v-if="model.enabled" class="mt-3 grid gap-3 sm:grid-cols-2">
      <div>
        <label class="input-label">{{ t('admin.accounts.downstreamTokenScaling.inputThreshold') }}</label>
        <input v-model.number="model.input_threshold" type="number" min="0" max="1000000000000" step="1" required class="input" data-testid="downstream-input-threshold" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.downstreamTokenScaling.inputMultiplier') }}</label>
        <input v-model.number="model.input_multiplier" type="number" min="1" max="100" step="any" required class="input" data-testid="downstream-input-multiplier" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.downstreamTokenScaling.outputThreshold') }}</label>
        <input v-model.number="model.output_threshold" type="number" min="0" max="1000000000000" step="1" required class="input" data-testid="downstream-output-threshold" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.downstreamTokenScaling.outputMultiplier') }}</label>
        <input v-model.number="model.output_multiplier" type="number" min="1" max="100" step="any" required class="input" data-testid="downstream-output-multiplier" />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import type { DownstreamTokenScaling } from './downstreamTokenScaling'

const model = defineModel<DownstreamTokenScaling>({ required: true })
const { t } = useI18n()
</script>
