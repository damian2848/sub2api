<template>
  <section
    class="plaza-filter-dock relative overflow-hidden rounded-3xl border border-gray-200/75 bg-white/80 p-4 shadow-[0_12px_40px_-16px_rgba(15,23,42,0.10),inset_0_1px_0_rgba(255,255,255,0.9)] backdrop-blur-2xl transition-all duration-300 dark:border-white/[0.08] dark:bg-[#0c1322]/75 dark:shadow-[0_18px_50px_-20px_rgba(0,0,0,0.65),inset_0_1px_0_rgba(255,255,255,0.06)] sm:p-5"
  >
    <!-- 顶部微光折线 -->
    <div
      class="pointer-events-none absolute inset-x-10 top-0 h-px bg-gradient-to-r from-transparent via-primary-400/50 to-transparent dark:via-primary-400/35"
      aria-hidden="true"
    ></div>

    <!-- 顶部栏: Spotlight 搜索框 + 结果统计 + 重置 / 展开收起 -->
    <div class="flex flex-col gap-3 pb-4 sm:flex-row sm:items-center sm:justify-between">
      <div class="relative flex-1 sm:max-w-md">
        <Icon
          name="search"
          size="sm"
          class="pointer-events-none absolute left-3.5 top-1/2 -translate-y-1/2 text-gray-400 transition-colors duration-200 dark:text-dark-400"
          :class="{ '!text-primary-500 dark:!text-primary-400': searchFocused || search }"
        />
        <input
          ref="searchInputRef"
          :value="search"
          type="text"
          :placeholder="t('modelPlaza.filters.searchPlaceholder')"
          class="w-full rounded-2xl border border-gray-200/80 bg-gray-50/75 py-2.5 pl-10 pr-16 text-sm text-gray-900 placeholder-gray-400 outline-none transition-all duration-200 hover:border-gray-300/90 focus:border-primary-500/60 focus:bg-white focus:ring-4 focus:ring-primary-500/15 dark:border-white/[0.08] dark:bg-white/[0.035] dark:text-white dark:placeholder-dark-400 dark:hover:border-white/[0.14] dark:focus:border-primary-400/50 dark:focus:bg-[#0f172a]/90 dark:focus:ring-primary-400/15"
          @focus="searchFocused = true"
          @blur="searchFocused = false"
          @input="$emit('update:search', ($event.target as HTMLInputElement).value)"
          @keydown.escape="handleEscape"
        />
        <div class="absolute right-2.5 top-1/2 flex -translate-y-1/2 items-center gap-1.5">
          <Transition name="plaza-pop">
            <button
              v-if="search"
              type="button"
              class="flex h-6 w-6 items-center justify-center rounded-full bg-gray-200/80 text-gray-500 transition-all duration-150 hover:scale-105 hover:bg-gray-300/90 hover:text-gray-800 active:scale-95 dark:bg-white/10 dark:text-dark-300 dark:hover:bg-white/20 dark:hover:text-white"
              @click="$emit('update:search', '')"
            >
              <Icon name="x" size="xs" class="h-3.5 w-3.5" />
            </button>
          </Transition>
          <kbd
            v-if="!search && !searchFocused"
            class="hidden rounded-md border border-gray-200/90 bg-white/90 px-1.5 py-0.5 font-mono text-[10px] font-medium text-gray-400 shadow-sm dark:border-white/[0.09] dark:bg-white/[0.04] dark:text-dark-400 sm:inline-block"
          >
            /
          </kbd>
        </div>
      </div>

      <!-- 右侧操作与筛选计数 -->
      <div class="flex flex-wrap items-center gap-2">
        <span
          v-if="filteredGroupCount !== undefined && filteredModelCount !== undefined"
          class="inline-flex items-center gap-2 rounded-full border border-gray-200/70 bg-gray-50/80 px-3 py-1.5 text-xs font-medium text-gray-600 dark:border-white/[0.07] dark:bg-white/[0.03] dark:text-dark-300"
        >
          <span class="relative flex h-2 w-2">
            <span class="absolute inline-flex h-full w-full animate-ping rounded-full bg-primary-400 opacity-60"></span>
            <span class="relative inline-flex h-2 w-2 rounded-full bg-primary-500"></span>
          </span>
          {{ t('modelPlaza.filters.resultSummary', { groups: filteredGroupCount, models: filteredModelCount }) }}
        </span>

        <Transition name="plaza-pop">
          <button
            v-if="hasActiveFilter"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-full border border-primary-500/30 bg-primary-500/10 px-3 py-1.5 text-xs font-medium text-primary-700 transition-all duration-200 hover:-translate-y-px hover:border-primary-500/50 hover:bg-primary-500/15 active:scale-95 dark:border-primary-400/30 dark:bg-primary-400/10 dark:text-primary-300 dark:hover:bg-primary-400/20"
            @click="$emit('reset')"
          >
            <Icon name="refresh" size="xs" class="h-3 w-3" />
            {{ t('modelPlaza.filters.reset') }}
          </button>
        </Transition>

        <button
          v-if="showCollapseToggle"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-full border border-gray-200/75 bg-white/80 px-3 py-1.5 text-xs font-medium text-gray-600 transition-all duration-200 hover:-translate-y-px hover:border-gray-300 hover:bg-white hover:text-gray-900 active:scale-95 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-dark-300 dark:hover:border-white/[0.16] dark:hover:bg-white/[0.08] dark:hover:text-white"
          @click="$emit('toggle-collapse-all')"
        >
          <Icon
            name="chevronDown"
            size="xs"
            class="h-3.5 w-3.5 transition-transform duration-300"
            :class="{ '-rotate-180': !allCollapsed }"
          />
          {{ allCollapsed ? t('modelPlaza.filters.expandAll') : t('modelPlaza.filters.collapseAll') }}
        </button>
      </div>
    </div>

    <!-- 筛选矩阵:平台 / 分组 / 倍率 -->
    <div class="divide-y divide-gray-200/50 border-t border-gray-200/60 dark:divide-white/[0.05] dark:border-white/[0.06]">
      <!-- 一级:平台 -->
      <div class="flex flex-col gap-2 py-3 sm:flex-row sm:items-start sm:gap-3">
        <span class="w-12 shrink-0 pt-1.5 text-[11px] font-semibold uppercase tracking-[0.08em] text-gray-400 dark:text-dark-400">
          {{ t('modelPlaza.filters.platformLabel') }}
        </span>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-for="p in ['all', ...platforms]"
            :key="`platform-${p}`"
            type="button"
            class="plaza-chip inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-[13px] font-medium transition-all duration-200 ease-out enabled:hover:-translate-y-[1px] enabled:active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-35 disabled:grayscale"
            :class="p === 'all' ? chipClass(platform === 'all') : platform === p ? 'chip-tinted-active' : 'chip-tinted'"
            :style="p === 'all' ? undefined : { '--chip-accent': platformAccentColor(p) }"
            :disabled="p !== 'all' && !platformEnabled(p)"
            @click="$emit('update:platform', p)"
          >
            <PlatformIcon v-if="p !== 'all'" :platform="p as GroupPlatform" size="xs" />
            <span>{{ p === 'all' ? t('modelPlaza.filters.all') : platformLabel(p) }}</span>
          </button>
        </div>
      </div>

      <!-- 二级:分组(按所属平台着色,当前组合下无结果的置灰) -->
      <div class="flex flex-col gap-2 py-3 sm:flex-row sm:items-start sm:gap-3">
        <span class="w-12 shrink-0 pt-1.5 text-[11px] font-semibold uppercase tracking-[0.08em] text-gray-400 dark:text-dark-400">
          {{ t('modelPlaza.filters.groupLabel') }}
        </span>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="plaza-chip rounded-xl px-3 py-1.5 text-[13px] font-medium transition-all duration-200 ease-out hover:-translate-y-[1px] active:scale-[0.97]"
            :class="chipClass(groupId === 'all')"
            @click="$emit('update:groupId', 'all')"
          >
            {{ t('modelPlaza.filters.all') }}
          </button>
          <button
            v-for="g in groups"
            :key="`group-${g.id}`"
            type="button"
            class="plaza-chip inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-[13px] font-medium transition-all duration-200 ease-out enabled:hover:-translate-y-[1px] enabled:active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-35 disabled:grayscale"
            :class="groupId === g.id ? 'chip-tinted-active' : 'chip-tinted'"
            :style="{ '--chip-accent': platformAccentColor(g.platform) }"
            :disabled="!groupEnabled(g)"
            @click="$emit('update:groupId', g.id)"
          >
            <span
              class="h-1.5 w-1.5 shrink-0 rounded-full transition-transform duration-200"
              :class="groupId === g.id ? 'bg-white scale-110' : 'chip-dot'"
              aria-hidden="true"
            ></span>
            <span>{{ g.name }}</span>
          </button>
        </div>
      </div>

      <!-- 三级:倍率(当前组合下不存在的置灰) -->
      <div class="flex flex-col gap-2 pt-3 sm:flex-row sm:items-start sm:gap-3">
        <span class="w-12 shrink-0 pt-1.5 text-[11px] font-semibold uppercase tracking-[0.08em] text-gray-400 dark:text-dark-400">
          {{ t('modelPlaza.filters.rateLabel') }}
        </span>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="plaza-chip rounded-xl px-3 py-1.5 text-[13px] font-medium transition-all duration-200 ease-out hover:-translate-y-[1px] active:scale-[0.97]"
            :class="chipClass(rate === 'all')"
            @click="$emit('update:rate', 'all')"
          >
            {{ t('modelPlaza.filters.all') }}
          </button>
          <button
            v-for="r in rates"
            :key="`rate-${r}`"
            type="button"
            class="plaza-chip rounded-xl px-3 py-1.5 font-mono text-[13px] font-medium transition-all duration-200 ease-out enabled:hover:-translate-y-[1px] enabled:active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-35 disabled:grayscale"
            :class="chipClass(rate === r)"
            :disabled="!rateEnabled(r)"
            @click="$emit('update:rate', r)"
          >
            {{ r }}x
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { platformAccentColor, platformLabel } from '@/utils/platformColors'
import type { GroupPlatform } from '@/types'

const props = defineProps<{
  /** 数据中出现的平台(去重排序后)。 */
  platforms: string[]
  /** 全量分组(含平台与生效倍率),三个维度的置灰联动由此推导。 */
  groups: Array<{ id: number; name: string; platform: string; rate: number }>
  /** 全量生效倍率去重升序。 */
  rates: number[]
  platform: string
  groupId: number | 'all'
  rate: number | 'all'
  /** 模型名搜索词(纯前端过滤)。 */
  search: string
  /** 当前筛选命中的分组/模型数，用于顶部统计胶囊。 */
  filteredGroupCount?: number
  filteredModelCount?: number
  /** 是否展示展开/收起全部按钮。 */
  showCollapseToggle?: boolean
  allCollapsed?: boolean
}>()

const emit = defineEmits<{
  'update:platform': [value: string]
  'update:groupId': [value: number | 'all']
  'update:rate': [value: number | 'all']
  'update:search': [value: string]
  reset: []
  'toggle-collapse-all': []
}>()

const { t } = useI18n()

const searchInputRef = ref<HTMLInputElement | null>(null)
const searchFocused = ref(false)

const hasActiveFilter = computed(
  () =>
    props.platform !== 'all' ||
    props.groupId !== 'all' ||
    props.rate !== 'all' ||
    props.search.trim() !== ''
)

function handleEscape() {
  if (props.search) {
    emit('update:search', '')
  } else {
    searchInputRef.value?.blur()
  }
}

function handleGlobalKeydown(e: KeyboardEvent) {
  if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
  const target = e.target as HTMLElement | null
  if (
    target &&
    (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)
  ) {
    return
  }
  e.preventDefault()
  searchInputRef.value?.focus()
}

onMounted(() => {
  window.addEventListener('keydown', handleGlobalKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleGlobalKeydown)
})

/**
 * 三个维度互为约束(faceted):某选项可点 ⟺ 在「其他两维」当前选择下仍有分组命中。
 * 「全部」永远可点,作为解除本维约束的出口;可点项组合恒有结果,无需选择修正。
 */
function platformEnabled(p: string): boolean {
  return props.groups.some(
    (g) =>
      g.platform === p &&
      (props.groupId === 'all' || g.id === props.groupId) &&
      (props.rate === 'all' || g.rate === props.rate)
  )
}

function groupEnabled(g: { platform: string; rate: number }): boolean {
  return (
    (props.platform === 'all' || g.platform === props.platform) &&
    (props.rate === 'all' || g.rate === props.rate)
  )
}

function rateEnabled(r: number): boolean {
  return props.groups.some(
    (g) =>
      g.rate === r &&
      (props.platform === 'all' || g.platform === props.platform) &&
      (props.groupId === 'all' || g.id === props.groupId)
  )
}

function chipClass(active: boolean): string {
  return active
    ? 'bg-gradient-to-r from-primary-500 via-teal-500 to-cyan-500 text-white shadow-[0_6px_18px_-4px_rgba(20,184,166,0.55)] ring-1 ring-inset ring-white/25'
    : 'bg-gray-100/75 text-gray-600 ring-1 ring-inset ring-gray-200/80 enabled:hover:bg-white enabled:hover:text-gray-950 enabled:hover:ring-gray-300 enabled:hover:shadow-sm dark:bg-white/[0.04] dark:text-dark-300 dark:ring-white/[0.08] dark:enabled:hover:bg-white/[0.09] dark:enabled:hover:text-white dark:enabled:hover:ring-white/[0.16]'
}
</script>

<style scoped>
/* 平台/分组 chip 的配色统一从 --chip-accent(平台主色)派生,新增平台无需扩展样式。 */
.chip-dot {
  background-color: var(--chip-accent);
  box-shadow: 0 0 8px color-mix(in srgb, var(--chip-accent) 65%, transparent);
}

.chip-tinted {
  color: color-mix(in srgb, var(--chip-accent) 78%, #0f172a);
  background-color: color-mix(in srgb, var(--chip-accent) 8%, rgba(255, 255, 255, 0.7));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--chip-accent) 22%, transparent);
}

.chip-tinted:not(:disabled):hover {
  background-color: color-mix(in srgb, var(--chip-accent) 14%, rgba(255, 255, 255, 0.9));
  box-shadow:
    inset 0 0 0 1px color-mix(in srgb, var(--chip-accent) 38%, transparent),
    0 6px 16px -6px color-mix(in srgb, var(--chip-accent) 35%, transparent);
}

.dark .chip-tinted {
  color: color-mix(in srgb, var(--chip-accent) 68%, #f8fafc);
  background-color: color-mix(in srgb, var(--chip-accent) 9%, rgba(15, 23, 42, 0.45));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--chip-accent) 24%, rgba(255, 255, 255, 0.05));
}

.dark .chip-tinted:not(:disabled):hover {
  background-color: color-mix(in srgb, var(--chip-accent) 17%, rgba(15, 23, 42, 0.6));
  box-shadow:
    inset 0 0 0 1px color-mix(in srgb, var(--chip-accent) 44%, transparent),
    0 6px 18px -6px color-mix(in srgb, var(--chip-accent) 40%, transparent);
}

.chip-tinted-active {
  color: #ffffff;
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--chip-accent) 92%, white),
    color-mix(in srgb, var(--chip-accent) 86%, black)
  );
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.28),
    0 8px 20px -6px color-mix(in srgb, var(--chip-accent) 60%, transparent);
}

.chip-tinted-active:not(:disabled):hover {
  filter: brightness(1.06);
}

.dark .chip-tinted-active {
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--chip-accent) 88%, white 10%),
    color-mix(in srgb, var(--chip-accent) 78%, black)
  );
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.25),
    0 8px 24px -5px color-mix(in srgb, var(--chip-accent) 55%, transparent);
}

.plaza-pop-enter-active,
.plaza-pop-leave-active {
  transition:
    opacity 180ms cubic-bezier(0.22, 1, 0.36, 1),
    transform 180ms cubic-bezier(0.22, 1, 0.36, 1);
}

.plaza-pop-enter-from,
.plaza-pop-leave-to {
  opacity: 0;
  transform: scale(0.9);
}
</style>
