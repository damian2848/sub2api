<template>
  <div class="plaza-pricing-table overflow-x-auto" :style="accentStyle">
    <table class="w-full min-w-[980px] table-auto border-collapse text-sm tabular-nums">
      <colgroup>
        <col class="w-[26%]" />
        <col class="w-[10.5%]" />
        <col class="w-[9.5%]" />
        <col class="w-[15%]" />
        <col class="w-[10%]" />
        <col class="w-[8.5%]" />
        <col class="w-[13.5%]" />
        <col class="w-[7%]" />
      </colgroup>
      <thead>
        <tr
          class="bg-gray-50/75 text-[11px] font-semibold uppercase tracking-[0.07em] text-gray-500 dark:bg-white/[0.02] dark:text-dark-400"
        >
          <th
            rowspan="2"
            class="border-b border-r border-gray-200/60 py-3 pl-6 pr-4 text-left align-middle dark:border-white/[0.06]"
          >
            {{ t('modelPlaza.table.model') }}
          </th>
          <th colspan="3" class="pz-bg pz-header-top pt-2.5 text-center">
            <div class="pz-title mx-3 flex items-center justify-center gap-1.5 border-b pb-2 font-semibold">
              <span class="pz-dot h-1.5 w-1.5 rounded-full" aria-hidden="true"></span>
              <span>{{ t('modelPlaza.table.paidPrice') }}</span>
              <span
                class="pz-unit rounded-md px-1.5 py-0.5 font-mono text-[10px] font-normal normal-case tracking-normal"
              >
                {{ t('modelPlaza.table.unitPerMillion') }}
              </span>
            </div>
          </th>
          <th
            colspan="3"
            class="border-l border-gray-200/60 pt-2.5 text-center dark:border-white/[0.06]"
          >
            <div
              class="mx-3 flex items-center justify-center gap-1.5 border-b border-gray-200/70 pb-2 text-gray-400 dark:border-white/[0.07] dark:text-dark-400"
            >
              <span>{{ t('modelPlaza.table.officialPrice') }}</span>
              <span
                class="rounded-md bg-gray-200/60 px-1.5 py-0.5 font-mono text-[10px] font-normal normal-case tracking-normal text-gray-400 dark:bg-white/[0.04] dark:text-dark-400"
              >
                {{ t('modelPlaza.table.unitPerMillion') }}
              </span>
            </div>
          </th>
          <th
            rowspan="2"
            class="border-b border-l border-gray-200/60 py-3 pl-3 pr-6 text-right align-middle dark:border-white/[0.06]"
          >
            {{ t('modelPlaza.table.rate') }}
          </th>
        </tr>
        <tr
          class="border-b border-gray-200/70 bg-gray-50/75 text-left text-[10.5px] font-medium uppercase leading-4 tracking-[0.06em] text-gray-400 dark:border-white/[0.06] dark:bg-white/[0.02] dark:text-dark-400"
        >
          <th class="pz-bg px-3.5 py-2 font-medium">{{ t('modelPlaza.table.input') }}</th>
          <th class="pz-bg px-3.5 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
          <th class="pz-bg px-3.5 py-2 font-medium">{{ t('modelPlaza.table.cache') }}</th>
          <th class="border-l border-gray-200/60 px-3.5 py-2 font-medium dark:border-white/[0.06]">
            {{ t('modelPlaza.table.input') }}
          </th>
          <th class="px-3.5 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
          <th class="px-3.5 py-2 font-medium">{{ t('modelPlaza.table.cache') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="{ model: m, period, key } in rows"
          :key="key"
          class="plaza-row group/row border-b border-gray-100/90 transition-colors duration-200 last:border-b-0 hover:bg-gray-50/80 dark:border-white/[0.045] dark:hover:bg-white/[0.028]"
        >
          <!-- 模型名 + 非 token 计费模式徽章;分时时段行额外标注时段 -->
          <td
            class="plaza-model-cell relative border-r border-gray-100/90 py-3.5 pl-6 pr-4 align-middle dark:border-white/[0.05]"
          >
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="inline-flex min-w-0 items-center gap-1.5">
                <span
                  class="min-w-0 break-words text-[13.5px] font-semibold tracking-[-0.01em] text-gray-900 transition-colors duration-150 group-hover/row:text-gray-950 dark:text-gray-100 dark:group-hover/row:text-white"
                >{{ m.name }}</span>
                <button
                  type="button"
                  class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border border-transparent text-gray-400 opacity-75 transition-all duration-200 hover:border-gray-200/80 hover:bg-white hover:text-primary-600 hover:opacity-100 hover:shadow-sm focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 active:scale-90 group-hover/row:opacity-100 dark:text-dark-400 dark:hover:border-white/[0.12] dark:hover:bg-white/[0.08] dark:hover:text-primary-400"
                  :class="{ '!border-emerald-500/30 !bg-emerald-500/10 !text-emerald-500 !opacity-100 dark:!text-emerald-400': copiedKey === key }"
                  :title="t('modelPlaza.table.copyModelId', { model: m.name })"
                  :aria-label="t('modelPlaza.table.copyModelId', { model: m.name })"
                  @click="handleCopy(key, m.name)"
                >
                  <Icon v-if="copiedKey === key" name="check" size="xs" class="h-3.5 w-3.5" aria-hidden="true" />
                  <Icon v-else name="copy" size="xs" class="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </span>
              <!-- 时段徽章紧跟模型名,其余徽章排在后面,空间不足时先换行的是它们 -->
              <span
                v-if="period"
                class="inline-flex items-center whitespace-nowrap rounded-md border border-primary-500/20 bg-primary-500/10 px-1.5 py-0.5 font-mono text-[10px] font-medium text-primary-700 dark:border-primary-400/20 dark:bg-primary-400/10 dark:text-primary-300"
                :title="timePricingRowHint(m)"
              >
                <span v-if="m.time_pricing?.weekdays_only" class="mr-1 font-sans">{{
                  t('modelPlaza.table.timePricingWeekdays')
                }}</span>
                {{ formatTimeWindow(period) }}
              </span>
              <span
                v-if="platform && m.platform !== platform"
                :class="[
                  'inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                  platformBadgeLightClass(m.platform)
                ]"
              >
                {{ platformLabel(m.platform) }}
              </span>
              <span
                v-if="billingMode(m) !== BILLING_MODE_TOKEN"
                class="rounded-md border border-gray-200/80 bg-gray-100/80 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-dark-300"
              >
                {{ billingModeLabel(m) }}
              </span>
              <span
                v-if="m.long_context_basis === 'marginal'"
                class="rounded-md border border-gray-200/80 bg-gray-100/80 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-dark-300"
                :title="t('modelPlaza.table.tierHintMarginal')"
              >
                {{ t('modelPlaza.table.marginalBadge') }}
              </span>
              <span
                v-for="([effort, multiplier]) in reasoningEffortMultipliers(m)"
                :key="effort"
                class="rounded-md border border-amber-400/25 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:border-amber-400/20 dark:bg-amber-500/15 dark:text-amber-300"
                :title="t('modelPlaza.table.reasoningMultiplierHint', { effort, multiplier })"
                :data-reasoning-effort="effort"
              >
                {{ t('modelPlaza.table.reasoningMultiplierBadge', { effort, multiplier }) }}
              </span>
            </div>
          </td>

          <!-- token 计费:输入 / 输出 / 缓存(写/读),有阶梯时每档一行;档位标签只放输入列,其余列按行对齐 -->
          <template v-if="billingMode(m) === BILLING_MODE_TOKEN">
            <td class="pz-cell px-3.5 py-3.5 align-middle font-mono text-[13.5px] font-semibold text-gray-900 dark:text-white">
              <template v-if="tokenIntervals(m).length">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap text-[12.5px] leading-5"
                  :class="{ 'mt-1': idx > 0 }"
                >
                  <span
                    class="plaza-tier-chip mr-1.5 inline-block rounded-md px-1.5 py-px font-sans text-[10.5px] font-medium"
                    :title="tierHint(m)"
                  >{{ tierLabel(iv) }}</span>
                  {{ paidPerMillion(iv.input_price, period) }}
                </div>
              </template>
              <template v-else>{{ paidPerMillion(m.pricing?.input_price, period) }}</template>
            </td>
            <td class="pz-cell px-3.5 py-3.5 align-middle font-mono text-[13.5px] font-semibold text-gray-900 dark:text-white">
              <template v-if="tokenIntervals(m).length">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap text-[12.5px] leading-5"
                  :class="{ 'mt-1': idx > 0 }"
                  :title="tierHint(m)"
                >
                  {{ paidPerMillion(iv.output_price, period) }}
                </div>
              </template>
              <template v-else>{{ paidPerMillion(m.pricing?.output_price, period) }}</template>
            </td>
            <td class="pz-cell px-3.5 py-3.5 align-middle">
              <template v-if="hasTierCachePricing(tokenIntervals(m))">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap font-mono text-[12px] leading-5 text-gray-700 dark:text-gray-200"
                  :class="{ 'mt-1': idx > 0 }"
                  :title="tierHint(m)"
                >
                  <template v-if="iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null">
                    <span class="plaza-cache-tag">{{ t('modelPlaza.table.cacheWriteShort') }}</span>
                    {{ paidPerMillion(iv.cache_write_price, period) }}
                    <template v-if="iv.cache_write_1h_price != null"
                      ><span class="font-sans font-normal text-gray-400 dark:text-dark-400"> (1h </span>{{ paidPerMillion(iv.cache_write_1h_price, period)
                      }}<span class="font-sans font-normal text-gray-400 dark:text-dark-400">)</span></template
                    ><template v-if="iv.cache_write_12h_price != null"
                      ><span class="font-sans font-normal text-gray-400 dark:text-dark-400"> (12h </span>{{ paidPerMillion(iv.cache_write_12h_price, period)
                      }}<span class="font-sans font-normal text-gray-400 dark:text-dark-400">)</span></template
                    >
                    <span class="plaza-cache-tag ml-1.5">{{ t('modelPlaza.table.cacheReadShort') }}</span>
                    {{ paidPerMillion(iv.cache_read_price, period) }}
                  </template>
                  <span v-else class="text-gray-300 dark:text-dark-600">-</span>
                </div>
              </template>
              <div
                v-else-if="hasCachePricing(m)"
                class="space-y-1 font-mono text-[12px] text-gray-700 dark:text-gray-200"
              >
                <div>
                  <span class="plaza-cache-tag mr-1">{{ t('modelPlaza.table.cacheWrite') }}</span>
                  {{ paidPerMillion(m.pricing?.cache_write_price, period)
                  }}<template v-if="m.pricing?.cache_write_1h_price != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-400"> (1h </span>{{ paidPerMillion(m.pricing.cache_write_1h_price, period)
                    }}<span class="font-sans font-normal text-gray-400 dark:text-dark-400">)</span></template
                  ><template v-if="m.pricing?.cache_write_12h_price != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-400"> (12h </span>{{ paidPerMillion(m.pricing.cache_write_12h_price, period)
                    }}<span class="font-sans font-normal text-gray-400 dark:text-dark-400">)</span></template
                  >
                </div>
                <div>
                  <span class="plaza-cache-tag mr-1">{{ t('modelPlaza.table.cacheRead') }}</span>
                  {{ paidPerMillion(m.pricing?.cache_read_price, period) }}
                </div>
              </div>
              <span v-else class="text-gray-300 dark:text-dark-600">-</span>
            </td>
          </template>

          <!-- 按次 / 按图片计费:实付区整体合并,阶梯芯片或单一按次价 -->
          <template v-else>
            <td colspan="3" class="pz-cell px-3.5 py-3.5 align-middle">
              <div
                v-if="requestIntervals(m).length"
                class="flex flex-wrap items-center gap-1.5"
              >
                <span
                  v-for="(iv, idx) in requestIntervals(m)"
                  :key="idx"
                  class="inline-flex items-center gap-1.5 rounded-lg border border-gray-200/80 bg-white/80 px-2.5 py-1 font-mono text-xs font-medium text-gray-800 shadow-sm dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-gray-100"
                >
                  <span class="font-sans text-[11px] text-gray-400 dark:text-dark-400">{{ tierLabel(iv) }}</span>
                  <span>{{ paidRequestPrice(m, iv.per_request_price) }}</span><span class="font-sans text-[11px] font-normal text-gray-400 dark:text-dark-400">{{ perUnitSuffix(m) }}</span>
                </span>
              </div>
              <template v-else-if="m.pricing?.per_request_price != null">
                <span class="font-mono text-[13.5px] font-semibold text-gray-900 dark:text-white">
                  {{ paidRequestPrice(m, m.pricing.per_request_price) }}
                </span>
                <span class="ml-1 text-xs text-gray-400 dark:text-dark-400">{{ perUnitSuffix(m) }}</span>
              </template>
              <span v-else class="text-gray-300 dark:text-dark-600">-</span>
            </td>
          </template>

          <!-- 官方价格(参考价,不乘倍率;官方有阶梯时每档一行) -->
          <td
            class="border-l border-gray-100/90 px-3.5 py-3.5 align-middle font-mono text-xs text-gray-500 dark:border-white/[0.05] dark:text-dark-400"
          >
            <template v-if="officialIntervals(m).length">
              <div
                v-for="(iv, idx) in officialIntervals(m)"
                :key="idx"
                class="whitespace-nowrap leading-5"
                :class="{ 'mt-1': idx > 0 }"
              >
                <span
                  class="plaza-tier-chip-muted mr-1.5 inline-block rounded-md px-1.5 py-px font-sans text-[10.5px]"
                  :title="t('modelPlaza.table.tierHint')"
                >{{ tierLabel(iv) }}</span>
                {{ official(iv.input_price) }}
              </div>
            </template>
            <template v-else>{{ official(m.official_pricing?.input_price) }}</template>
          </td>
          <td class="px-3.5 py-3.5 align-middle font-mono text-xs text-gray-500 dark:text-dark-400">
            <template v-if="officialIntervals(m).length">
              <div
                v-for="(iv, idx) in officialIntervals(m)"
                :key="idx"
                class="whitespace-nowrap leading-5"
                :class="{ 'mt-1': idx > 0 }"
                :title="t('modelPlaza.table.tierHint')"
              >
                {{ official(iv.output_price) }}
              </div>
            </template>
            <template v-else>{{ official(m.official_pricing?.output_price) }}</template>
          </td>
          <td class="px-3.5 py-3.5 align-middle">
            <template v-if="hasTierCachePricing(officialIntervals(m))">
              <div
                v-for="(iv, idx) in officialIntervals(m)"
                :key="idx"
                class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400"
                :class="{ 'mt-1': idx > 0 }"
                :title="t('modelPlaza.table.tierHint')"
              >
                <template v-if="iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null">
                  <span class="plaza-cache-tag-muted">{{ t('modelPlaza.table.cacheWriteShort') }}</span>
                  {{ official(iv.cache_write_price) }}
                  <template v-if="iv.cache_write_1h_price != null"
                    ><span class="font-sans text-gray-400 dark:text-dark-500"> (1h </span>{{ official(iv.cache_write_1h_price)
                    }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                  ><template v-if="iv.cache_write_12h_price != null"
                    ><span class="font-sans text-gray-400 dark:text-dark-500"> (12h </span>{{ official(iv.cache_write_12h_price)
                    }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                  >
                  <span class="plaza-cache-tag-muted ml-1.5">{{ t('modelPlaza.table.cacheReadShort') }}</span>
                  {{ official(iv.cache_read_price) }}
                </template>
                <span v-else class="text-gray-300 dark:text-dark-600">-</span>
              </div>
            </template>
            <div
              v-else-if="m.official_pricing && hasOfficialCache(m.official_pricing)"
              class="space-y-1 font-mono text-xs text-gray-500 dark:text-dark-400"
            >
              <div>
                <span class="plaza-cache-tag-muted mr-1">{{ t('modelPlaza.table.cacheWrite') }}</span>
                {{ official(m.official_pricing.cache_write_price)
                }}<template v-if="m.official_pricing.cache_write_1h_price != null"
                  ><span class="font-sans text-gray-400 dark:text-dark-500"> (1h </span>{{ official(m.official_pricing.cache_write_1h_price)
                  }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                ><template v-if="m.official_pricing.cache_write_12h_price != null"
                  ><span class="font-sans text-gray-400 dark:text-dark-500"> (12h </span>{{ official(m.official_pricing.cache_write_12h_price)
                  }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                >
              </div>
              <div>
                <span class="plaza-cache-tag-muted mr-1">{{ t('modelPlaza.table.cacheRead') }}</span>
                {{ official(m.official_pricing.cache_read_price) }}
              </div>
            </div>
            <span v-else class="text-gray-300 dark:text-dark-600">-</span>
          </td>

          <!-- 折扣倍率(分时时段行展示 生效倍率×时段倍率;生图独立倍率行展示独立倍率;专属倍率划线展示原倍率) -->
          <td
            class="border-l border-gray-100/90 py-3.5 pl-3 pr-6 text-right align-middle font-mono text-xs dark:border-white/[0.05]"
          >
            <span
              v-if="period"
              class="inline-flex items-center justify-center rounded-full border border-primary-500/30 bg-primary-500/15 px-2.5 py-0.5 font-bold text-primary-600 dark:border-primary-400/25 dark:bg-primary-400/15 dark:text-primary-300"
              :title="t('modelPlaza.table.timePricingRateHint', { rate: effectiveRate, multiplier: period.multiplier })"
              >{{ periodRate(period) }}x</span
            >
            <span
              v-else-if="usesIndependentMediaRate(m)"
              class="plaza-rate-pill inline-flex items-center justify-center rounded-full px-2.5 py-0.5 font-bold"
              >{{ requestRate(m) }}x</span
            >
            <template v-else-if="hasCustomRate">
              <span class="mr-1.5 text-gray-400 line-through dark:text-dark-500">{{ rateMultiplier }}x</span>
              <span
                class="inline-flex items-center justify-center rounded-full border border-primary-500/30 bg-primary-500/15 px-2.5 py-0.5 font-bold text-primary-600 dark:border-primary-400/25 dark:bg-primary-400/15 dark:text-primary-300"
                >{{ effectiveRate }}x</span
              >
            </template>
            <span
              v-else
              class="plaza-rate-pill inline-flex items-center justify-center rounded-full px-2.5 py-0.5 font-bold"
              >{{ effectiveRate }}x</span
            >
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { formatScaled, resolveIntervalPrices } from '@/utils/pricing'
import { platformAccentColor, platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_IMAGE,
  BILLING_MODE_VIDEO,
  REASONING_EFFORT_LEVELS,
  type BillingMode
} from '@/constants/channel'
import type { PlazaModel, PlazaTimePricingPeriod } from '@/api/modelPlaza'
import type { UserPricingInterval } from '@/api/channels'

function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap(effort => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

const props = defineProps<{
  models: PlazaModel[]
  /** 分组平台;实付分区底色随平台着色,未知平台回退品牌青。 */
  platform?: string
  /** 分组默认倍率。 */
  rateMultiplier: number
  /** 用户专属倍率;与默认不同,实付价按此计算并划线展示原倍率。 */
  userRateMultiplier?: number | null
  /** 生图独立倍率:true 时图片计费模型的实付倍率取 imageRateMultiplier,不取分组/专属倍率。 */
  imageRateIndependent?: boolean
  imageRateMultiplier?: number | null
  /** 视频独立倍率开启时，覆盖分组/用户专属倍率，与后端视频计费保持一致。 */
  videoRateIndependent?: boolean
  videoRateMultiplier?: number | null
  /**
   * 高峰窗口描述(含倍率与服务器时区标注),空串/缺省 = 分组未启用高峰。
   * 表格所有价格均为不含高峰因子的口径,该窗口仅用于分时时段行的 tooltip 披露:
   * 与高峰重叠的部分实付还会再乘高峰倍率。
   */
  peakWindow?: string
  peakRateMultiplier?: number | null
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()

const copiedKey = ref<string | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

async function handleCopy(rowKey: string, modelName: string) {
  await copyToClipboard(modelName)
  copiedKey.value = rowKey
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => {
    if (copiedKey.value === rowKey) {
      copiedKey.value = null
    }
  }, 1600)
}

onBeforeUnmount(() => {
  if (copiedTimer) clearTimeout(copiedTimer)
})

/** 实付分区只从平台拿一个主色,浅底/标题/下划线全部由 scoped CSS 用 color-mix 派生。 */
const accentStyle = computed(() => ({ '--plaza-accent': platformAccentColor(props.platform ?? '') }))

const PER_MILLION = 1_000_000

/**
 * 展示顺序:
 * 1. token 计费的排在前,按图/按次计费的沉到末尾——它们的官方 token 价与实付的按张/按次价不同量纲,混排无意义;
 * 2. 组内按官方输出价从高到低,无官方价的排最后;
 * 3. 同价按名称降序(新版本号在前,如 gpt-5.6 先于 gpt-5.5)。
 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    const pa = a.official_pricing?.output_price ?? null
    const pb = b.official_pricing?.output_price ?? null
    if (pa != null && pb != null && pa !== pb) return pb - pa
    if (pa != null && pb == null) return -1
    if (pa == null && pb != null) return 1
    return b.name.localeCompare(a.name)
  })
})

const effectiveRate = computed(() => props.userRateMultiplier ?? props.rateMultiplier)
const hasCustomRate = computed(
  () => props.userRateMultiplier != null && props.userRateMultiplier !== props.rateMultiplier
)

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
}

function billingModeLabel(m: PlazaModel): string {
  return billingMode(m) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perImage')
    : t('modelPlaza.table.perRequest')
}

/** 价格统一保底 2 位小数,更长的有效小数原样保留。 */
const MIN_DECIMALS = 2

/** 表格行:每个模型一行标准价;配置了分时倍率的模型再按时段各加一行。 */
interface PlazaRow {
  model: PlazaModel
  period: PlazaTimePricingPeriod | null
  key: string
}

const rows = computed<PlazaRow[]>(() =>
  sortedModels.value.flatMap((m) => {
    const base: PlazaRow = { model: m, period: null, key: `${m.platform}:${m.name}` }
    const periodRows = timePeriods(m).map<PlazaRow>((p, idx) => ({
      model: m,
      period: p,
      key: `${m.platform}:${m.name}:${idx}`
    }))
    return [base, ...periodRows]
  })
)

/** 时段行的生效倍率 = 生效倍率 × 时段倍率(去掉浮点噪声)。 */
function periodRate(period: PlazaTimePricingPeriod): number {
  return Math.round(effectiveRate.value * period.multiplier * 1000) / 1000
}

/** 实付价 = 渠道单价 × 生效倍率(时段行再乘时段倍率),按 $/1M token 展示。 */
function paidPerMillion(value: number | null | undefined, period: PlazaTimePricingPeriod | null = null): string {
  if (value == null) return '-'
  const rate = period ? periodRate(period) : effectiveRate.value
  return formatScaled(value * rate, PER_MILLION, MIN_DECIMALS)
}

/** 图片和视频分别使用对应的独立倍率开关。 */
function usesIndependentMediaRate(m: PlazaModel): boolean {
  return (billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true) ||
    (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true)
}

/** 非 token 行的生效倍率，图片和视频可分别覆盖通用倍率。 */
function requestRate(m: PlazaModel): number {
  if (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true) {
    return Math.max(0, props.videoRateMultiplier ?? 1)
  }
  return billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true
    ? (props.imageRateMultiplier ?? 1)
    : effectiveRate.value
}

/** 非 token 单价乘该行生效倍率，不换算为每百万 token。 */
function paidRequestPrice(m: PlazaModel, value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value * requestRate(m), 1, MIN_DECIMALS)
}

/** 官方参考价不乘倍率。 */
function official(value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value, PER_MILLION, MIN_DECIMALS)
}

/** 非 token 计费的单位后缀:按图片 → “/ 张”,按次 → “/ 次”。 */
function perUnitSuffix(m: PlazaModel): string {
  return billingMode(m) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perUnitImage')
    : t('modelPlaza.table.perUnitRequest')
}

function hasCachePricing(m: PlazaModel): boolean {
  return m.pricing?.cache_write_price != null || m.pricing?.cache_write_1h_price != null || m.pricing?.cache_write_12h_price != null || m.pricing?.cache_read_price != null
}

function hasOfficialCache(o: NonNullable<PlazaModel['official_pricing']>): boolean {
  return o.cache_write_price != null || o.cache_read_price != null || o.cache_write_1h_price != null || o.cache_write_12h_price != null
}

/** 分时倍率时段(后端只给出倍率 ≠ 1 的时段,已升序)。 */
function timePeriods(m: PlazaModel): PlazaTimePricingPeriod[] {
  return m.time_pricing?.periods ?? []
}

/**
 * 时段行 tooltip:仅工作日生效的配置换用带周末回落说明的文案;
 * 分组启用高峰倍率时追加披露——本行价格不含高峰因子,与高峰窗口重叠的部分实付再乘高峰倍率。
 */
function timePricingRowHint(m: PlazaModel): string {
  const key = m.time_pricing?.weekdays_only
    ? 'modelPlaza.table.timePricingRowHintWeekdays'
    : 'modelPlaza.table.timePricingRowHint'
  let hint = t(key, { timezone: m.time_pricing?.timezone })
  if (props.peakWindow) {
    hint += t('modelPlaza.table.timePricingRowHintPeak', {
      window: props.peakWindow,
      multiplier: props.peakRateMultiplier ?? 1
    })
  }
  return hint
}

/** “00:30–08:30”;整分钟的 HH:mm:ss 省略秒。 */
function formatTimeWindow(p: PlazaTimePricingPeriod): string {
  const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, '$1')
  return `${clock(p.start_time)}–${clock(p.end_time)}`
}

/** 上下文档位按下限升序展示(后端已升序,此处兜底)。 */
function sortByContext(intervals: UserPricingInterval[]): UserPricingInterval[] {
  return [...intervals].sort((a, b) => a.min_tokens - b.min_tokens)
}

/** token 模式的阶梯定价(内联进输入/输出/缓存列)。 */
function tokenIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext(m.pricing?.intervals ?? []).map(iv => resolveIntervalPrices(iv, m.pricing!))
}

/** 官方阶梯(后端按目录规则合成,不受分组开关影响)。 */
function officialIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext(m.official_pricing?.intervals ?? [])
}

/** 任一档带缓存价才按档渲染缓存列;否则沿用平价的写入/读取两行。 */
function hasTierCachePricing(intervals: UserPricingInterval[]): boolean {
  return intervals.some((iv) =>
    iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null ||
    iv.cache_write_multiplier != null || iv.cache_read_multiplier != null
  )
}

/** 档位说明:整单按档计价,或(平台旧规则)仅超出部分按档计价。 */
function tierHint(m: PlazaModel): string {
  return m.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
}

/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
function requestIntervals(m: PlazaModel): UserPricingInterval[] {
  return (m.pricing?.intervals ?? []).filter((iv) => iv.per_request_price != null)
}

/**
 * 档位标签:优先后端/管理员给出的 tier_label,否则按区间生成统一形态——
 * 有上限为「≤上限」,末档为「>下限」;档位升序排列,相邻的 ≤100K / ≤200K 即表示 (100K,200K]。
 */
function tierLabel(iv: UserPricingInterval): string {
  if (iv.tier_label) return iv.tier_label
  const { min_tokens: min, max_tokens: max } = iv
  return max == null ? `>${formatTokenCount(min)}` : `≤${formatTokenCount(max)}`
}

function formatTokenCount(n: number): string {
  if (n >= 1_000_000) return `${trimZero(n / 1_000_000)}M`
  if (n >= 1_000) return `${trimZero(n / 1_000)}K`
  return String(n)
}

function trimZero(n: number): string {
  return String(Math.round(n * 100) / 100)
}
</script>

<style scoped>
/* 实付分区采用轻盈通透的琉璃淡色，避免沉闷脏绿感 */
.plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 82%, #0f172a);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 3.8%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 8.5%, transparent);
}

.dark .plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 72%, #f8fafc);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 4.2%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 9%, transparent);
}

.pz-bg,
.pz-cell {
  background-color: var(--pz-bg);
}

.pz-cell {
  transition: background-color 200ms cubic-bezier(0.22, 1, 0.36, 1);
}

tbody tr:hover .pz-cell {
  background-color: var(--pz-bg-hover);
}

/* 行悬浮左侧流光指示条 */
.plaza-model-cell::before {
  content: '';
  position: absolute;
  left: 0;
  top: 20%;
  bottom: 20%;
  width: 2.5px;
  border-radius: 0 9999px 9999px 0;
  background-color: var(--plaza-accent);
  box-shadow: 0 0 10px color-mix(in srgb, var(--plaza-accent) 70%, transparent);
  opacity: 0;
  transform: scaleY(0.45);
  transition:
    opacity 200ms ease,
    transform 240ms cubic-bezier(0.22, 1, 0.36, 1);
}

tbody tr:hover .plaza-model-cell::before {
  opacity: 1;
  transform: scaleY(1);
}

.pz-dot {
  background-color: var(--plaza-accent);
  box-shadow: 0 0 8px color-mix(in srgb, var(--plaza-accent) 75%, transparent);
}

.pz-title {
  color: var(--plaza-accent);
  color: var(--pz-title);
  border-color: color-mix(in srgb, var(--plaza-accent) 26%, transparent);
}

.pz-unit {
  color: color-mix(in srgb, var(--pz-title) 75%, transparent);
  background-color: color-mix(in srgb, var(--plaza-accent) 9%, transparent);
}

/* 档位微型玻璃标签 */
.plaza-tier-chip {
  color: color-mix(in srgb, var(--plaza-accent) 68%, #334155);
  background-color: color-mix(in srgb, var(--plaza-accent) 9%, rgba(241, 245, 249, 0.85));
}

.dark .plaza-tier-chip {
  color: color-mix(in srgb, var(--plaza-accent) 52%, #e2e8f0);
  background-color: color-mix(in srgb, var(--plaza-accent) 12%, rgba(255, 255, 255, 0.05));
}

.plaza-tier-chip-muted {
  color: #64748b;
  background-color: rgba(148, 163, 184, 0.14);
}

.dark .plaza-tier-chip-muted {
  color: #94a3b8;
  background-color: rgba(255, 255, 255, 0.05);
}

/* 缓存 写/读 轻胶囊 */
.plaza-cache-tag {
  display: inline-block;
  border-radius: 0.25rem;
  padding: 0 0.28rem;
  font-family: ui-sans-serif, system-ui, sans-serif;
  font-size: 10px;
  font-weight: 500;
  color: color-mix(in srgb, var(--plaza-accent) 62%, #475569);
  background-color: color-mix(in srgb, var(--plaza-accent) 10%, rgba(148, 163, 184, 0.12));
}

.dark .plaza-cache-tag {
  color: color-mix(in srgb, var(--plaza-accent) 55%, #cbd5e1);
  background-color: color-mix(in srgb, var(--plaza-accent) 12%, rgba(255, 255, 255, 0.06));
}

.plaza-cache-tag-muted {
  display: inline-block;
  border-radius: 0.25rem;
  padding: 0 0.28rem;
  font-family: ui-sans-serif, system-ui, sans-serif;
  font-size: 10px;
  font-weight: 500;
  color: #94a3b8;
  background-color: rgba(148, 163, 184, 0.12);
}

.dark .plaza-cache-tag-muted {
  color: #64748b;
  background-color: rgba(255, 255, 255, 0.045);
}

/* 倍率琉璃胶囊 */
.plaza-rate-pill {
  color: color-mix(in srgb, var(--plaza-accent) 82%, #0f172a);
  background-color: color-mix(in srgb, var(--plaza-accent) 11%, transparent);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--plaza-accent) 26%, transparent);
  transition: transform 180ms ease, background-color 180ms ease;
}

.dark .plaza-rate-pill {
  color: color-mix(in srgb, var(--plaza-accent) 75%, #f8fafc);
  background-color: color-mix(in srgb, var(--plaza-accent) 13%, transparent);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--plaza-accent) 30%, transparent);
}

tbody tr:hover .plaza-rate-pill {
  transform: scale(1.04);
  background-color: color-mix(in srgb, var(--plaza-accent) 18%, transparent);
}
</style>
