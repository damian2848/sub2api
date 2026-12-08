<template>
  <section
    class="plaza-group-card group/card relative overflow-hidden rounded-3xl border bg-white/85 backdrop-blur-2xl transition-all duration-300 dark:bg-[#0c1322]/80"
    :style="cardStyle"
  >
    <!-- 顶部棱镜流光细带 -->
    <div class="plaza-card-beam pointer-events-none absolute inset-x-0 top-0 h-[2px]" aria-hidden="true"></div>

    <!-- 头部角部氛围光晕 -->
    <div class="plaza-card-aura pointer-events-none absolute -left-16 -top-20 h-48 w-72 rounded-full blur-3xl" aria-hidden="true"></div>

    <!-- 分组头部 -->
    <header class="relative border-b border-gray-200/60 px-5 py-4 transition-colors dark:border-white/[0.06] sm:px-6 sm:py-5">
      <div class="flex items-start justify-between gap-4">
        <div class="flex min-w-0 items-start gap-3.5">
          <!-- 平台琉璃徽章 -->
          <div
            class="plaza-platform-orb mt-0.5 hidden h-10 w-10 shrink-0 items-center justify-center rounded-2xl transition-transform duration-300 group-hover/card:scale-105 sm:flex"
            aria-hidden="true"
          >
            <PlatformIcon :platform="group.platform as GroupPlatform" size="md" />
          </div>

          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <GroupBadge
                :name="group.name"
                :platform="group.platform as GroupPlatform"
                :subscription-type="(group.subscription_type || 'standard') as SubscriptionType"
                :rate-multiplier="group.rate_multiplier"
                :user-rate-multiplier="group.user_rate_multiplier ?? null"
                :peak-rate-enabled="group.peak_rate_enabled"
                :peak-start="group.peak_start"
                :peak-end="group.peak_end"
                :peak-rate-multiplier="group.peak_rate_multiplier"
                always-show-rate
              />

              <span
                class="inline-flex items-center gap-1 rounded-full border border-gray-200/80 bg-gray-100/75 px-2.5 py-0.5 text-[11px] font-medium text-gray-500 dark:border-white/[0.08] dark:bg-white/[0.045] dark:text-dark-300"
              >
                <Icon name="cube" size="xs" class="h-3 w-3 opacity-70" />
                {{ t('modelPlaza.badges.modelCount', { count: group.models.length }) }}
              </span>

              <span
                v-if="group.is_exclusive"
                class="inline-flex items-center gap-1 rounded-full border border-purple-400/30 bg-purple-500/10 px-2.5 py-0.5 text-[11px] font-medium text-purple-600 dark:border-purple-400/25 dark:bg-purple-500/15 dark:text-purple-300"
              >
                <Icon name="shield" size="xs" class="h-3 w-3" />
                {{ t('modelPlaza.badges.exclusive') }}
              </span>

              <span
                v-if="group.subscription_type === 'subscription'"
                class="inline-flex items-center rounded-full border border-violet-400/30 bg-violet-500/10 px-2.5 py-0.5 text-[11px] font-medium text-violet-600 dark:border-violet-400/25 dark:bg-violet-500/15 dark:text-violet-300"
              >
                {{ t('modelPlaza.badges.subscription') }}
              </span>
            </div>

            <p
              v-if="group.description"
              class="mt-2 text-[13.5px] leading-relaxed text-gray-600 dark:text-dark-300"
            >
              {{ group.description }}
            </p>

            <!-- 附加提示条(高峰 / 长上下文) -->
            <div v-if="peakNote || longContextNote" class="mt-2.5 flex flex-wrap items-center gap-2">
              <p
                v-if="peakNote"
                class="inline-flex items-center gap-1.5 rounded-xl border border-amber-400/25 bg-amber-500/10 px-2.5 py-1 text-xs font-medium text-amber-700 dark:border-amber-400/20 dark:bg-amber-500/10 dark:text-amber-300"
              >
                <Icon name="clock" size="xs" class="h-3.5 w-3.5 shrink-0" />
                <span>{{ peakNote }}</span>
              </p>
              <p
                v-if="longContextNote"
                class="inline-flex items-center gap-1.5 rounded-xl border border-gray-200/80 bg-gray-100/75 px-2.5 py-1 text-xs text-gray-600 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-dark-300"
              >
                <Icon name="infoCircle" size="xs" class="h-3.5 w-3.5 shrink-0 text-primary-500 dark:text-primary-400" />
                <span>{{ longContextNote }}</span>
              </p>
            </div>
          </div>
        </div>

        <!-- 折叠/展开按钮 -->
        <button
          type="button"
          class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-gray-200/70 bg-white/70 text-gray-400 transition-all duration-200 hover:border-gray-300 hover:bg-white hover:text-gray-700 active:scale-95 dark:border-white/[0.07] dark:bg-white/[0.04] dark:text-dark-400 dark:hover:border-white/[0.15] dark:hover:bg-white/[0.08] dark:hover:text-white"
          :aria-expanded="!collapsed"
          @click="$emit('toggle-collapse', group.id)"
        >
          <Icon
            name="chevronDown"
            size="sm"
            class="transition-transform duration-300 ease-out"
            :class="{ '-rotate-90': collapsed }"
          />
        </button>
      </div>
    </header>

    <!-- 模型价格表(平滑网格折叠动效) -->
    <div class="plaza-collapse" :class="{ 'is-collapsed': collapsed }">
      <div class="min-h-0 overflow-hidden">
        <PlazaModelPricingTable
          v-if="group.models.length > 0"
          :models="group.models"
          :platform="group.platform"
          :rate-multiplier="group.rate_multiplier"
          :user-rate-multiplier="group.user_rate_multiplier ?? null"
          :image-rate-independent="group.image_rate_independent"
          :image-rate-multiplier="group.image_rate_multiplier"
          :video-rate-independent="group.video_rate_independent"
          :video-rate-multiplier="group.video_rate_multiplier"
          :peak-window="peakWindow"
          :peak-rate-multiplier="group.peak_rate_multiplier"
        />
        <p v-else class="px-6 py-8 text-center text-sm text-gray-400 dark:text-dark-400">
          {{ t('modelPlaza.detail.noModels') }}
        </p>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import PlazaModelPricingTable from './PlazaModelPricingTable.vue'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import type { GroupPlatform, SubscriptionType } from '@/types'
import { platformAccentColor } from '@/utils/platformColors'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import { useAppStore } from '@/stores/app'

const props = withDefaults(
  defineProps<{
    group: ModelPlazaGroup
    collapsed?: boolean
  }>(),
  {
    collapsed: false
  }
)

defineEmits<{
  'toggle-collapse': [groupId: number]
}>()

const { t } = useI18n()
const appStore = useAppStore()

const cardStyle = computed(() => ({
  '--plaza-accent': platformAccentColor(props.group.platform)
}))

/** 高峰窗口描述(含倍率与服务器时区标注);分组未启用高峰为空串。 */
const peakWindow = computed(() => {
  if (!hasPeakRate(props.group)) return ''
  return formatPeakRateWindow(
    props.group,
    serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset)
  )
})

const peakNote = computed(() => {
  if (!peakWindow.value) return ''
  return t('modelPlaza.detail.peakNote', {
    window: peakWindow.value,
    multiplier: props.group.peak_rate_multiplier
  })
})

/**
 * 分组关闭了长上下文阶梯、但组内有模型官方带阶梯时提示:实付列只展示基础档,
 * 官方阶梯仅供参考。字段缺失(旧后端)不提示。
 */
const longContextNote = computed(() => {
  if (props.group.long_context_pricing_enabled !== false) return ''
  const hasOfficialLadder = props.group.models.some(
    (m) => (m.official_pricing?.intervals?.length ?? 0) > 1
  )
  return hasOfficialLadder ? t('modelPlaza.detail.longContextDisabledNote') : ''
})
</script>

<style scoped>
.plaza-group-card {
  border-color: color-mix(in srgb, var(--plaza-accent) 22%, rgba(226, 232, 240, 0.9));
  box-shadow:
    0 12px 36px -18px rgba(15, 23, 42, 0.12),
    0 0 0 1px color-mix(in srgb, var(--plaza-accent) 6%, transparent),
    inset 0 1px 0 rgba(255, 255, 255, 0.9);
}

.plaza-group-card:hover {
  border-color: color-mix(in srgb, var(--plaza-accent) 36%, rgba(226, 232, 240, 0.9));
  box-shadow:
    0 20px 44px -20px color-mix(in srgb, var(--plaza-accent) 24%, rgba(15, 23, 42, 0.16)),
    0 0 0 1px color-mix(in srgb, var(--plaza-accent) 12%, transparent),
    inset 0 1px 0 rgba(255, 255, 255, 0.95);
}

.dark .plaza-group-card {
  border-color: color-mix(in srgb, var(--plaza-accent) 22%, rgba(255, 255, 255, 0.07));
  box-shadow:
    0 20px 50px -24px rgba(0, 0, 0, 0.72),
    inset 0 1px 0 rgba(255, 255, 255, 0.06);
}

.dark .plaza-group-card:hover {
  border-color: color-mix(in srgb, var(--plaza-accent) 38%, rgba(255, 255, 255, 0.1));
  box-shadow:
    0 24px 60px -24px rgba(0, 0, 0, 0.8),
    0 0 32px -16px color-mix(in srgb, var(--plaza-accent) 32%, transparent),
    inset 0 1px 0 rgba(255, 255, 255, 0.08);
}

.plaza-card-beam {
  background: linear-gradient(
    90deg,
    transparent 0%,
    color-mix(in srgb, var(--plaza-accent) 75%, transparent) 22%,
    color-mix(in srgb, var(--plaza-accent) 95%, white 18%) 50%,
    color-mix(in srgb, var(--plaza-accent) 75%, transparent) 78%,
    transparent 100%
  );
  opacity: 0.72;
  transition: opacity 300ms ease;
}

.plaza-group-card:hover .plaza-card-beam {
  opacity: 1;
}

.plaza-card-aura {
  background: radial-gradient(circle, color-mix(in srgb, var(--plaza-accent) 22%, transparent), transparent 70%);
  opacity: 0.45;
  transition: opacity 350ms ease;
}

.dark .plaza-card-aura {
  opacity: 0.32;
}

.plaza-group-card:hover .plaza-card-aura {
  opacity: 0.65;
}

.plaza-platform-orb {
  color: var(--plaza-accent);
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--plaza-accent) 16%, rgba(255, 255, 255, 0.8)),
    color-mix(in srgb, var(--plaza-accent) 6%, rgba(255, 255, 255, 0.4))
  );
  box-shadow:
    inset 0 0 0 1px color-mix(in srgb, var(--plaza-accent) 26%, transparent),
    0 8px 18px -8px color-mix(in srgb, var(--plaza-accent) 45%, transparent);
}

.dark .plaza-platform-orb {
  color: color-mix(in srgb, var(--plaza-accent) 78%, white);
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--plaza-accent) 20%, rgba(15, 23, 42, 0.7)),
    color-mix(in srgb, var(--plaza-accent) 7%, rgba(15, 23, 42, 0.4))
  );
  box-shadow:
    inset 0 0 0 1px color-mix(in srgb, var(--plaza-accent) 30%, rgba(255, 255, 255, 0.06)),
    0 8px 20px -8px color-mix(in srgb, var(--plaza-accent) 50%, transparent);
}

.plaza-collapse {
  display: grid;
  grid-template-rows: 1fr;
  opacity: 1;
  transition:
    grid-template-rows 320ms cubic-bezier(0.22, 1, 0.36, 1),
    opacity 240ms ease;
}

.plaza-collapse.is-collapsed {
  grid-template-rows: 0fr;
  opacity: 0;
}
</style>
