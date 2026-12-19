<template>
  <div
    class="flex flex-col focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-primary-500 rounded-2xl"
    :tabindex="hasStack ? 0 : undefined"
    :role="hasStack ? 'region' : undefined"
    :aria-roledescription="hasStack ? 'carousel' : undefined"
    :aria-label="hasStack ? stackAriaLabel : undefined"
    :data-testid="hasStack ? 'pelican-model-stack' : 'pelican-model-single'"
    @keydown="onKeydown"
    @touchstart.passive="onTouchStart"
    @touchend.passive="onTouchEnd"
  >
    <!-- Reserve subtle bottom/right space when stacked so peeking card edges are never clipped. -->
    <div class="relative" :class="hasStack ? (layerCount >= 2 ? 'pb-3 pr-3' : 'pb-1.5 pr-1.5') : ''">
      <!-- Back stack layers for multi-result models -->
      <div
        v-if="layerCount >= 2"
        aria-hidden="true"
        class="pointer-events-none absolute bottom-3 left-0 right-3 top-0 translate-x-3 translate-y-3 rounded-2xl border border-gray-200/70 bg-white/45 shadow-sm transition-transform duration-300 dark:border-dark-700/50 dark:bg-dark-800/35"
        :class="nudgeClass"
      />
      <div
        v-if="layerCount >= 1"
        aria-hidden="true"
        class="pointer-events-none absolute left-0 top-0 translate-x-1.5 translate-y-1.5 rounded-2xl border border-gray-200/80 bg-white/65 shadow-sm transition-transform duration-300 dark:border-dark-700/65 dark:bg-dark-800/50"
        :class="[layerCount === 1 ? 'bottom-1.5 right-1.5' : 'bottom-3 right-3', nudgeClass]"
      />

      <!-- Active card with directional slide/tilt transition -->
      <div class="relative z-10">
        <Transition :name="transitionName">
          <PelicanShowcaseCard
            v-if="activeItem"
            :key="activeItem.id"
            :item="activeItem"
            :group-name="groupName"
            :body="bodies[activeItem.id]"
            @visible="emit('visible', activeItem.id)"
            @open="emit('open', activeItem)"
          />
        </Transition>
      </div>
    </div>

    <!-- Compact switcher bar for stacked models -->
    <div
      v-if="hasStack"
      class="mt-1.5 flex items-center justify-between gap-2 px-0.5"
      data-testid="pelican-model-stack-controls"
    >
      <span
        class="truncate font-mono text-[11px] font-medium text-gray-500 dark:text-gray-400"
        :title="displayModelLabel"
      >
        {{ displayModelLabel }}
      </span>
      <div class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          class="flex h-6 w-6 items-center justify-center rounded-md border border-gray-200/80 bg-white/80 text-gray-600 transition-colors hover:border-gray-300 hover:bg-gray-50 hover:text-gray-900 disabled:cursor-not-allowed disabled:opacity-35 dark:border-dark-700 dark:bg-dark-800/80 dark:text-gray-300 dark:hover:border-dark-600 dark:hover:bg-dark-700 dark:hover:text-white"
          :disabled="!canPrev"
          :title="t('pelicanShowcase.previousCard')"
          :aria-label="t('pelicanShowcase.previousCard')"
          data-testid="pelican-model-stack-prev"
          @click="goPrev"
        >
          <Icon name="chevronLeft" size="xs" />
        </button>
        <span
          class="min-w-[3.25rem] text-center text-[11px] font-medium tabular-nums text-gray-600 dark:text-gray-300"
          aria-live="polite"
          data-testid="pelican-model-stack-counter"
        >
          {{ activeIndex + 1 }} / {{ items.length }}
        </span>
        <button
          type="button"
          class="flex h-6 w-6 items-center justify-center rounded-md border border-gray-200/80 bg-white/80 text-gray-600 transition-colors hover:border-gray-300 hover:bg-gray-50 hover:text-gray-900 disabled:cursor-not-allowed disabled:opacity-35 dark:border-dark-700 dark:bg-dark-800/80 dark:text-gray-300 dark:hover:border-dark-600 dark:hover:bg-dark-700 dark:hover:text-white"
          :disabled="!canNext"
          :title="t('pelicanShowcase.nextCard')"
          :aria-label="t('pelicanShowcase.nextCard')"
          data-testid="pelican-model-stack-next"
          @click="goNext"
        >
          <Icon name="chevronRight" size="xs" />
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { PelicanShowcaseItem } from '@/api/pelicanShowcase'
import PelicanShowcaseCard from './PelicanShowcaseCard.vue'
import type { PelicanBody } from './pelicanShowcaseFormat'

const SWIPE_THRESHOLD_PX = 40

const props = defineProps<{
  modelId: string
  items: PelicanShowcaseItem[]
  groupName: string
  bodies: Record<number, PelicanBody>
}>()

const emit = defineEmits<{
  (e: 'visible', itemId: number): void
  (e: 'open', item: PelicanShowcaseItem): void
}>()

const { t } = useI18n()
const activeIndex = ref(0)
const direction = ref<'next' | 'prev'>('next')
const isShuffling = ref(false)
let shuffleTimer: ReturnType<typeof setTimeout> | undefined
let touchStartX: number | null = null
let touchStartY: number | null = null

const hasStack = computed(() => props.items.length > 1)
const remainingCount = computed(() => Math.max(0, props.items.length - 1 - activeIndex.value))
// Keep up to 2 background peek layers based on cards remaining behind the current one.
const layerCount = computed(() => {
  if (!hasStack.value) return 0
  if (remainingCount.value >= 2) return 2
  if (remainingCount.value === 1) return 1
  // When on the last (oldest) card, still show 1 subtle layer so the user sees it's a stack.
  return 1
})
const activeItem = computed(() => props.items[activeIndex.value])
const canPrev = computed(() => activeIndex.value > 0)
const canNext = computed(() => activeIndex.value < props.items.length - 1)
const transitionName = computed(() => (direction.value === 'next' ? 'pelican-stack-next' : 'pelican-stack-prev'))
const displayModelLabel = computed(() => props.modelId || '—')
const stackAriaLabel = computed(() =>
  `${props.groupName} · ${displayModelLabel.value} · ${t('pelicanShowcase.stackPosition', { current: activeIndex.value + 1, total: props.items.length })}`
)
const nudgeClass = computed(() => {
  if (!isShuffling.value) return ''
  return direction.value === 'next' ? 'scale-[0.985]' : 'scale-[1.01]'
})

watch(
  () => props.items.length,
  (len) => {
    if (len <= 0) {
      activeIndex.value = 0
      return
    }
    if (activeIndex.value >= len) {
      activeIndex.value = len - 1
    }
  }
)

function goTo(targetIndex: number) {
  const clamped = Math.min(props.items.length - 1, Math.max(0, targetIndex))
  if (clamped === activeIndex.value) return
  direction.value = clamped > activeIndex.value ? 'next' : 'prev'
  activeIndex.value = clamped
  isShuffling.value = true
  clearTimeout(shuffleTimer)
  shuffleTimer = setTimeout(() => {
    isShuffling.value = false
  }, 280)
  const nextItem = props.items[clamped]
  if (nextItem) {
    emit('visible', nextItem.id)
  }
}

function goPrev() {
  goTo(activeIndex.value - 1)
}

function goNext() {
  goTo(activeIndex.value + 1)
}

function onKeydown(event: KeyboardEvent) {
  if (!hasStack.value) return
  if (event.key === 'ArrowLeft') {
    event.preventDefault()
    goPrev()
  } else if (event.key === 'ArrowRight') {
    event.preventDefault()
    goNext()
  }
}

function onTouchStart(event: TouchEvent) {
  if (!hasStack.value || event.touches.length !== 1) return
  touchStartX = event.touches[0].clientX
  touchStartY = event.touches[0].clientY
}

function onTouchEnd(event: TouchEvent) {
  if (!hasStack.value || touchStartX === null || touchStartY === null || event.changedTouches.length !== 1) {
    touchStartX = null
    touchStartY = null
    return
  }
  const dx = event.changedTouches[0].clientX - touchStartX
  const dy = event.changedTouches[0].clientY - touchStartY
  touchStartX = null
  touchStartY = null
  if (Math.abs(dx) < SWIPE_THRESHOLD_PX || Math.abs(dx) <= Math.abs(dy)) return
  if (dx < 0) goNext()
  else goPrev()
}

onBeforeUnmount(() => {
  clearTimeout(shuffleTimer)
})
</script>

<style scoped>
.pelican-stack-next-enter-active,
.pelican-stack-next-leave-active,
.pelican-stack-prev-enter-active,
.pelican-stack-prev-leave-active {
  transition:
    transform 280ms cubic-bezier(0.22, 1, 0.36, 1),
    opacity 220ms ease;
  will-change: transform, opacity;
}

.pelican-stack-next-leave-active,
.pelican-stack-prev-leave-active {
  position: absolute;
  inset: 0;
  pointer-events: none;
  z-index: 20;
}

/* Moving forward (next / older card): current flies left, next rises from right. */
.pelican-stack-next-enter-from {
  opacity: 0;
  transform: translateX(22px) scale(0.95);
}

.pelican-stack-next-leave-to {
  opacity: 0;
  transform: translateX(-34px) rotate(-1.5deg) scale(0.96);
}

/* Moving backward (prev / newer card): previous flies back in from left, current recedes right. */
.pelican-stack-prev-enter-from {
  opacity: 0;
  transform: translateX(-34px) rotate(-1.5deg) scale(0.96);
}

.pelican-stack-prev-leave-to {
  opacity: 0;
  transform: translateX(22px) scale(0.95);
}

@media (prefers-reduced-motion: reduce) {
  .pelican-stack-next-enter-active,
  .pelican-stack-next-leave-active,
  .pelican-stack-prev-enter-active,
  .pelican-stack-prev-leave-active {
    transition: none;
  }
}
</style>
