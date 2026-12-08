<template>
  <div class="plaza-content relative space-y-6">
    <!-- 后台内嵌形态的柔和顶部光晕(独立形态已在 ModelPlazaView 铺设全屏流光) -->
    <div
      v-if="embedded"
      class="pointer-events-none absolute -top-12 left-1/2 -z-10 h-64 w-full max-w-4xl -translate-x-1/2 rounded-full bg-gradient-to-r from-primary-500/15 via-cyan-400/10 to-indigo-500/15 blur-3xl dark:from-primary-500/15 dark:via-cyan-400/10 dark:to-indigo-500/15"
      aria-hidden="true"
    ></div>

    <!-- 独立形态 Hero 页头 + 概览指标 -->
    <header
      v-if="!embedded"
      class="plaza-fade-up flex flex-col gap-5 lg:flex-row lg:items-end lg:justify-between"
    >
      <div class="space-y-2.5">
        <div
          class="inline-flex items-center gap-1.5 rounded-full border border-primary-500/25 bg-primary-500/10 px-3 py-1 text-xs font-medium text-primary-700 dark:border-primary-400/25 dark:bg-primary-400/10 dark:text-primary-300"
        >
          <Icon name="sparkles" size="xs" class="h-3.5 w-3.5" />
          <span>{{ t('modelPlaza.title') }}</span>
        </div>
        <h1
          class="bg-gradient-to-r from-gray-950 via-gray-800 to-primary-700 bg-clip-text text-3xl font-bold tracking-tight text-transparent dark:from-white dark:via-gray-100 dark:to-primary-300 sm:text-4xl"
        >
          {{ t('modelPlaza.title') }}
        </h1>
        <p class="max-w-2xl text-sm leading-relaxed text-gray-500 dark:text-dark-300 sm:text-[15px]">
          {{ t('modelPlaza.description') }}
        </p>
      </div>

      <!-- 实时数据概览胶囊 -->
      <div v-if="!loading && !error && totalGroupsCount > 0" class="flex flex-wrap items-center gap-2.5">
        <div class="plaza-stat-card">
          <span class="plaza-stat-value">{{ platforms.length }}</span>
          <span class="plaza-stat-label">{{ t('modelPlaza.stats.platforms') }}</span>
        </div>
        <div class="plaza-stat-card">
          <span class="plaza-stat-value">{{ totalGroupsCount }}</span>
          <span class="plaza-stat-label">{{ t('modelPlaza.stats.groups') }}</span>
        </div>
        <div class="plaza-stat-card">
          <span class="plaza-stat-value">{{ totalModelsCount }}</span>
          <span class="plaza-stat-label">{{ t('modelPlaza.stats.models') }}</span>
        </div>
      </div>
    </header>

    <!-- 公告说明 + 内嵌形态实时概览条 -->
    <div
      v-if="descriptionHtml || (embedded && !loading && !error && totalGroupsCount > 0)"
      class="plaza-fade-up flex flex-col gap-4 lg:flex-row lg:items-stretch"
      :style="{ animationDelay: '40ms' }"
    >
      <!-- 全局价格说明(管理员配置,Markdown) -->
      <div
        v-if="descriptionHtml"
        class="plaza-notice-card relative flex flex-1 items-start gap-3.5 overflow-hidden rounded-2xl border border-primary-500/20 bg-white/80 px-5 py-3.5 shadow-[0_8px_28px_-14px_rgba(20,184,166,0.20),inset_0_1px_0_rgba(255,255,255,0.9)] backdrop-blur-xl dark:border-primary-400/20 dark:bg-[#0c1322]/75 dark:shadow-[0_12px_32px_-16px_rgba(0,0,0,0.6),inset_0_1px_0_rgba(255,255,255,0.06)]"
      >
        <div
          class="pointer-events-none absolute inset-y-0 left-0 w-1 bg-gradient-to-b from-primary-400 via-teal-400 to-cyan-400"
          aria-hidden="true"
        ></div>
        <span
          class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-primary-500/15 to-cyan-500/15 text-primary-600 ring-1 ring-inset ring-primary-500/25 dark:from-primary-400/15 dark:to-cyan-400/15 dark:text-primary-300 dark:ring-primary-400/25"
          aria-hidden="true"
        >
          <Icon name="sparkles" size="sm" />
        </span>
        <div class="min-w-0 flex-1">
          <div
            class="mb-0.5 text-[11px] font-semibold uppercase tracking-[0.08em] text-primary-600/85 dark:text-primary-300/85"
          >
            {{ t('modelPlaza.noticeTitle') }}
          </div>
          <div class="plaza-description text-sm" v-html="descriptionHtml"></div>
        </div>
      </div>

      <!-- 后台内嵌形态的实时概览胶囊 -->
      <div
        v-if="embedded && !loading && !error && totalGroupsCount > 0"
        class="flex shrink-0 flex-wrap items-center gap-2.5 lg:flex-nowrap"
      >
        <div class="plaza-stat-card">
          <span class="plaza-stat-value">{{ platforms.length }}</span>
          <span class="plaza-stat-label">{{ t('modelPlaza.stats.platforms') }}</span>
        </div>
        <div class="plaza-stat-card">
          <span class="plaza-stat-value">{{ totalGroupsCount }}</span>
          <span class="plaza-stat-label">{{ t('modelPlaza.stats.groups') }}</span>
        </div>
        <div class="plaza-stat-card">
          <span class="plaza-stat-value">{{ totalModelsCount }}</span>
          <span class="plaza-stat-label">{{ t('modelPlaza.stats.models') }}</span>
        </div>
      </div>
    </div>

    <!-- 未登录提示 -->
    <div
      v-if="!isAuthenticated"
      class="plaza-fade-up inline-flex items-center gap-2 rounded-full border border-gray-200/75 bg-white/75 px-3.5 py-1.5 text-xs text-gray-500 shadow-sm backdrop-blur-lg dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-dark-300"
      :style="{ animationDelay: '70ms' }"
    >
      <Icon name="infoCircle" size="xs" class="h-3.5 w-3.5 text-primary-500 dark:text-primary-400" />
      <span>{{ t('modelPlaza.anonymousHint') }}</span>
    </div>

    <!-- 骨架屏加载态 -->
    <div v-if="loading" class="space-y-5" aria-busy="true">
      <div
        class="rounded-3xl border border-gray-200/70 bg-white/75 p-5 backdrop-blur-xl dark:border-white/[0.07] dark:bg-[#0c1322]/70"
      >
        <div class="plaza-skeleton h-10 w-full max-w-md rounded-2xl"></div>
        <div class="mt-4 space-y-3 border-t border-gray-200/50 pt-4 dark:border-white/[0.06]">
          <div class="flex flex-wrap gap-2">
            <div v-for="i in 6" :key="`sp-${i}`" class="plaza-skeleton h-8 w-20 rounded-xl"></div>
          </div>
          <div class="flex flex-wrap gap-2">
            <div v-for="i in 5" :key="`sg-${i}`" class="plaza-skeleton h-8 w-28 rounded-xl"></div>
          </div>
        </div>
      </div>

      <div
        v-for="card in 2"
        :key="`sk-card-${card}`"
        class="overflow-hidden rounded-3xl border border-gray-200/70 bg-white/75 backdrop-blur-xl dark:border-white/[0.07] dark:bg-[#0c1322]/70"
      >
        <div class="border-b border-gray-200/50 px-6 py-5 dark:border-white/[0.06]">
          <div class="flex items-center gap-3">
            <div class="plaza-skeleton h-10 w-10 rounded-2xl"></div>
            <div class="space-y-2">
              <div class="plaza-skeleton h-5 w-40 rounded-lg"></div>
              <div class="plaza-skeleton h-3.5 w-72 rounded-md"></div>
            </div>
          </div>
        </div>
        <div class="divide-y divide-gray-100/80 px-6 dark:divide-white/[0.04]">
          <div v-for="row in 4" :key="`sk-r-${card}-${row}`" class="flex items-center justify-between gap-6 py-4">
            <div class="plaza-skeleton h-4 w-44 rounded-md"></div>
            <div class="plaza-skeleton h-4 w-16 rounded-md"></div>
            <div class="plaza-skeleton h-4 w-16 rounded-md"></div>
            <div class="plaza-skeleton h-4 w-28 rounded-md"></div>
            <div class="plaza-skeleton h-5 w-12 rounded-full"></div>
          </div>
        </div>
      </div>
    </div>

    <!-- 错误态 -->
    <div
      v-else-if="error"
      class="plaza-fade-up flex flex-col items-center justify-center rounded-3xl border border-red-200/80 bg-red-50/80 px-6 py-14 text-center backdrop-blur-xl dark:border-red-500/25 dark:bg-red-500/[0.08]"
    >
      <span
        class="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-red-500/15 text-red-500 ring-1 ring-red-500/25 dark:text-red-400"
      >
        <Icon name="exclamationCircle" size="lg" />
      </span>
      <p class="text-sm font-medium text-red-600 dark:text-red-300">
        {{ t('modelPlaza.loadFailed') }}
      </p>
    </div>

    <template v-else>
      <!-- 筛选舱:平台 → 分组 → 倍率 → 搜索 -->
      <div class="plaza-fade-up" :style="{ animationDelay: '90ms' }">
        <PlazaFilterBar
          :platforms="platforms"
          :groups="groupOptions"
          :rates="rates"
          :platform="selectedPlatform"
          :group-id="selectedGroupId"
          :rate="selectedRate"
          :search="searchQuery"
          :filtered-group-count="filteredGroups.length"
          :filtered-model-count="filteredModelsCount"
          :show-collapse-toggle="filteredGroups.length > 1"
          :all-collapsed="allFilteredCollapsed"
          @update:platform="selectedPlatform = $event"
          @update:group-id="selectedGroupId = $event"
          @update:rate="selectedRate = $event"
          @update:search="searchQuery = $event"
          @reset="resetFilters"
          @toggle-collapse-all="toggleCollapseAll"
        />
      </div>

      <!-- 分组分节的模型清单(默认按生效倍率升序,带丝滑过渡动效) -->
      <TransitionGroup
        v-if="filteredGroups.length > 0"
        name="plaza-list"
        tag="div"
        class="space-y-6"
      >
        <div
          v-for="(g, idx) in filteredGroups"
          :key="g.id"
          class="plaza-stagger-item"
          :style="{ '--stagger-delay': `${Math.min(idx, 8) * 45}ms` }"
        >
          <PlazaGroupSection
            :group="g"
            :collapsed="collapsedGroupIds.has(g.id)"
            @toggle-collapse="toggleGroupCollapse"
          />
        </div>
      </TransitionGroup>

      <!-- 空态 -->
      <div
        v-else
        class="plaza-fade-up flex flex-col items-center justify-center rounded-3xl border border-dashed border-gray-300/80 bg-white/65 px-6 py-16 text-center backdrop-blur-xl dark:border-white/[0.12] dark:bg-[#0c1322]/60"
      >
        <span
          class="mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-primary-500/15 to-cyan-500/15 text-primary-500 ring-1 ring-primary-500/20 dark:text-primary-400"
        >
          <Icon :name="hasAnyFilter ? 'search' : 'inbox'" size="lg" />
        </span>
        <p class="text-sm font-medium text-gray-600 dark:text-dark-300">
          {{ searchActive ? t('modelPlaza.noSearchResult') : t('modelPlaza.empty') }}
        </p>
        <button
          v-if="hasAnyFilter"
          type="button"
          class="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-gradient-to-r from-primary-500 to-teal-500 px-4 py-2 text-xs font-semibold text-white shadow-md shadow-primary-500/25 transition-all duration-200 hover:-translate-y-px hover:shadow-lg hover:shadow-primary-500/35 active:scale-95"
          @click="resetFilters"
        >
          <Icon name="refresh" size="xs" class="h-3.5 w-3.5" />
          {{ t('modelPlaza.filters.reset') }}
        </button>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import PlazaFilterBar from './PlazaFilterBar.vue'
import PlazaGroupSection from './PlazaGroupSection.vue'
import type { ModelPlazaGroup, ModelPlazaResponse } from '@/api/modelPlaza'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{
  response: ModelPlazaResponse | null
  loading: boolean
  error?: boolean
  /** 后台内嵌形态(AppLayout 内):隐藏页头。 */
  embedded?: boolean
}>()

const { t } = useI18n()
const authStore = useAuthStore()
const isAuthenticated = computed(() => authStore.isAuthenticated)

const selectedPlatform = ref<string>('all')
const selectedGroupId = ref<number | 'all'>('all')
const selectedRate = ref<number | 'all'>('all')
const searchQuery = ref('')
const collapsedGroupIds = ref<Set<number>>(new Set())

const searchActive = computed(() => searchQuery.value.trim() !== '')
const hasAnyFilter = computed(
  () =>
    selectedPlatform.value !== 'all' ||
    selectedGroupId.value !== 'all' ||
    selectedRate.value !== 'all' ||
    searchActive.value
)

function resetFilters() {
  selectedPlatform.value = 'all'
  selectedGroupId.value = 'all'
  selectedRate.value = 'all'
  searchQuery.value = ''
}

function toggleGroupCollapse(groupId: number) {
  const next = new Set(collapsedGroupIds.value)
  if (next.has(groupId)) {
    next.delete(groupId)
  } else {
    next.add(groupId)
  }
  collapsedGroupIds.value = next
}

const allFilteredCollapsed = computed(
  () =>
    filteredGroups.value.length > 0 &&
    filteredGroups.value.every((g) => collapsedGroupIds.value.has(g.id))
)

function toggleCollapseAll() {
  if (allFilteredCollapsed.value) {
    collapsedGroupIds.value = new Set()
  } else {
    collapsedGroupIds.value = new Set(filteredGroups.value.map((g) => g.id))
  }
}

const descriptionHtml = computed(() => {
  const md = props.response?.description?.trim()
  if (!md) return ''
  return DOMPurify.sanitize(marked.parse(md) as string)
})

/** 生效倍率 = 用户专属倍率 ?? 分组默认倍率。 */
function effectiveRate(g: ModelPlazaGroup): number {
  return g.user_rate_multiplier ?? g.rate_multiplier
}

const totalGroupsCount = computed(() => (props.response?.groups ?? []).length)

const totalModelsCount = computed(() => {
  const unique = new Set<string>()
  for (const g of props.response?.groups ?? []) {
    for (const m of g.models) {
      unique.add(`${m.platform}:${m.name}`)
    }
  }
  return unique.size
})

const platforms = computed(() =>
  [...new Set((props.response?.groups ?? []).map((g) => g.platform).filter(Boolean))].sort()
)

const groupOptions = computed(() =>
  (props.response?.groups ?? []).map((g) => ({
    id: g.id,
    name: g.name,
    platform: g.platform,
    rate: effectiveRate(g)
  }))
)

/** 全量生效倍率;当前组合下不可用的项由 FilterBar 置灰而非隐藏。 */
const rates = computed(() =>
  [...new Set((props.response?.groups ?? []).map(effectiveRate))].sort((a, b) => a - b)
)

/** 数据刷新后选中的倍率可能不复存在,重置为全部。 */
watch(rates, (list) => {
  if (selectedRate.value !== 'all' && !list.includes(selectedRate.value)) {
    selectedRate.value = 'all'
  }
})

const filteredGroups = computed(() => {
  let groups = props.response?.groups ?? []
  if (selectedPlatform.value !== 'all') {
    groups = groups.filter((g) => g.platform === selectedPlatform.value)
  }
  if (selectedGroupId.value !== 'all') {
    groups = groups.filter((g) => g.id === selectedGroupId.value)
  }
  if (selectedRate.value !== 'all') {
    groups = groups.filter((g) => effectiveRate(g) === selectedRate.value)
  }
  // 模型名搜索:分组内只留命中的模型,整组无命中则隐藏该分组。
  const q = searchQuery.value.trim().toLowerCase()
  if (q) {
    groups = groups
      .map((g) => ({ ...g, models: g.models.filter((m) => m.name.toLowerCase().includes(q)) }))
      .filter((g) => g.models.length > 0)
  }
  // 专属倍率会改变生效值,不能只依赖后端按默认倍率的排序。
  return [...groups].sort(
    (a, b) => effectiveRate(a) - effectiveRate(b) || a.name.localeCompare(b.name)
  )
})

const filteredModelsCount = computed(() =>
  filteredGroups.value.reduce((sum, g) => sum + g.models.length, 0)
)
</script>

<style scoped>
/* 统计胶囊 */
.plaza-stat-card {
  @apply flex min-w-[84px] flex-col items-center justify-center rounded-2xl border border-gray-200/75 bg-white/80 px-4 py-2.5 backdrop-blur-xl transition-all duration-200 hover:-translate-y-0.5 dark:border-white/[0.08] dark:bg-[#0c1322]/75;
  box-shadow:
    0 8px 24px -14px rgba(15, 23, 42, 0.12),
    inset 0 1px 0 rgba(255, 255, 255, 0.9);
}

.dark .plaza-stat-card {
  box-shadow:
    0 10px 28px -16px rgba(0, 0, 0, 0.65),
    inset 0 1px 0 rgba(255, 255, 255, 0.06);
}

.plaza-stat-value {
  @apply bg-gradient-to-r from-gray-900 to-primary-600 bg-clip-text font-mono text-lg font-bold leading-tight text-transparent dark:from-white dark:to-primary-300;
}

.plaza-stat-label {
  @apply mt-0.5 text-[11px] font-medium text-gray-500 dark:text-dark-400;
}

/* 骨架流光 */
.plaza-skeleton {
  background: linear-gradient(
    90deg,
    rgba(226, 232, 240, 0.55) 25%,
    rgba(241, 245, 249, 0.95) 50%,
    rgba(226, 232, 240, 0.55) 75%
  );
  background-size: 200% 100%;
  animation: plaza-shimmer 1.8s ease-in-out infinite;
}

.dark .plaza-skeleton {
  background: linear-gradient(
    90deg,
    rgba(255, 255, 255, 0.04) 25%,
    rgba(255, 255, 255, 0.09) 50%,
    rgba(255, 255, 255, 0.04) 75%
  );
  background-size: 200% 100%;
}

@keyframes plaza-shimmer {
  0% {
    background-position: 200% 0;
  }
  100% {
    background-position: -200% 0;
  }
}

/* 进场淡入上浮 */
.plaza-fade-up {
  animation: plaza-fade-up 420ms cubic-bezier(0.22, 1, 0.36, 1) both;
}

.plaza-stagger-item {
  animation: plaza-fade-up 460ms cubic-bezier(0.22, 1, 0.36, 1) var(--stagger-delay, 0ms) both;
}

@keyframes plaza-fade-up {
  from {
    opacity: 0;
    transform: translateY(12px) scale(0.992);
  }
  to {
    opacity: 1;
    transform: translateY(0) scale(1);
  }
}

/* TransitionGroup 筛选丝滑过渡 */
.plaza-list-move {
  transition: transform 360ms cubic-bezier(0.22, 1, 0.36, 1);
}

.plaza-list-enter-active {
  transition:
    opacity 320ms cubic-bezier(0.22, 1, 0.36, 1),
    transform 320ms cubic-bezier(0.22, 1, 0.36, 1);
}

.plaza-list-leave-active {
  transition:
    opacity 200ms ease,
    transform 200ms ease;
}

.plaza-list-enter-from,
.plaza-list-leave-to {
  opacity: 0;
  transform: translateY(10px) scale(0.985);
}

@media (prefers-reduced-motion: reduce) {
  .plaza-fade-up,
  .plaza-stagger-item,
  .plaza-skeleton {
    animation: none;
  }
  .plaza-list-move,
  .plaza-list-enter-active,
  .plaza-list-leave-active {
    transition: none;
  }
}

/* Markdown 全局价格说明样式 */
.plaza-description {
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.plaza-description :deep(h1),
.plaza-description :deep(h2),
.plaza-description :deep(h3) {
  @apply mb-1.5 mt-2.5 font-semibold text-gray-900 first:mt-0 dark:text-white;
}

.plaza-description :deep(p) {
  @apply mb-1.5 text-gray-700 last:mb-0 dark:text-gray-200;
}

.plaza-description :deep(a) {
  @apply text-primary-600 underline decoration-primary-500/40 underline-offset-4 transition-colors hover:text-primary-700 hover:decoration-primary-600 dark:text-primary-300 dark:hover:text-primary-200;
}

.plaza-description :deep(ul) {
  @apply mb-2 list-disc pl-5;
}

.plaza-description :deep(ol) {
  @apply mb-2 list-decimal pl-5;
}

.plaza-description :deep(li) {
  @apply mb-0.5 text-gray-700 dark:text-gray-200;
}

.plaza-description :deep(code) {
  @apply rounded-md border border-gray-200/70 bg-gray-100/80 px-1.5 py-0.5 font-mono text-xs text-primary-700 dark:border-white/10 dark:bg-white/[0.06] dark:text-primary-300;
}

.plaza-description :deep(blockquote) {
  @apply my-2 border-l-2 border-primary-400/60 pl-3 text-gray-600 dark:text-dark-300;
}
</style>
