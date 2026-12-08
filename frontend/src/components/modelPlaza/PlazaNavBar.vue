<template>
  <header
    class="sticky top-0 z-30 border-b border-gray-200/60 bg-white/75 backdrop-blur-2xl transition-colors dark:border-white/[0.06] dark:bg-[#080d1a]/75"
  >
    <!-- 顶部微光细线 -->
    <div
      class="pointer-events-none absolute inset-x-0 bottom-0 h-px bg-gradient-to-r from-transparent via-primary-500/35 to-transparent"
      aria-hidden="true"
    ></div>

    <div class="mx-auto flex max-w-[1380px] items-center justify-between gap-4 px-4 py-3 sm:px-6 lg:px-8">
      <!-- 左:站点 logo + 名称 -->
      <RouterLink
        to="/"
        class="group flex min-w-0 items-center gap-3 rounded-xl py-0.5 pr-2 transition-opacity hover:opacity-95"
      >
        <template v-if="settings">
          <span
            class="relative flex h-9 w-9 flex-shrink-0 items-center justify-center overflow-hidden rounded-xl bg-white/90 shadow-sm ring-1 ring-gray-900/[0.06] transition-transform duration-300 group-hover:scale-105 dark:bg-white/[0.06] dark:ring-white/[0.12]"
          >
            <img :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain p-0.5" />
          </span>
          <span class="truncate text-[15px] font-semibold tracking-tight text-gray-950 dark:text-white">
            {{ siteName }}
          </span>
        </template>
        <template v-else>
          <span class="h-9 w-9 flex-shrink-0 animate-pulse rounded-xl bg-gray-200/80 dark:bg-white/10" aria-hidden="true"></span>
          <span class="h-5 w-28 animate-pulse rounded-md bg-gray-200/80 dark:bg-white/10" aria-hidden="true"></span>
        </template>
      </RouterLink>

      <!-- 右:语言 + 主题 + 登录/回后台 -->
      <div class="flex flex-shrink-0 items-center gap-2 sm:gap-2.5">
        <LocaleSwitcher />

        <button
          type="button"
          class="flex h-9 w-9 items-center justify-center rounded-xl border border-gray-200/70 bg-white/70 text-gray-500 shadow-sm transition-all duration-200 hover:-translate-y-px hover:border-gray-300 hover:bg-white hover:text-gray-900 active:scale-95 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-dark-300 dark:hover:border-white/[0.16] dark:hover:bg-white/[0.08] dark:hover:text-white"
          :title="isDark ? t('home.switchToLight') : t('home.switchToDark')"
          :aria-label="isDark ? t('home.switchToLight') : t('home.switchToDark')"
          @click="toggleTheme"
        >
          <Icon v-if="isDark" name="sun" size="sm" class="text-amber-400 transition-transform duration-300 hover:rotate-45" />
          <Icon v-else name="moon" size="sm" class="text-indigo-500 transition-transform duration-300 hover:-rotate-12" />
        </button>

        <RouterLink
          v-if="isAuthenticated"
          :to="backTarget"
          class="plaza-nav-cta group inline-flex flex-shrink-0 items-center justify-center gap-1.5 rounded-xl bg-gradient-to-r from-primary-500 via-teal-500 to-cyan-500 px-4 py-2 text-sm font-semibold text-white shadow-md shadow-primary-500/25 transition-all duration-200 hover:-translate-y-px hover:shadow-lg hover:shadow-primary-500/35 active:translate-y-0 active:scale-[0.98]"
        >
          <span>{{ t('modelPlaza.nav.backToDashboard') }}</span>
          <Icon name="arrowRight" size="xs" class="transition-transform duration-200 group-hover:translate-x-0.5" />
        </RouterLink>
        <RouterLink
          v-else
          :to="{ path: '/login', query: { redirect: '/model-plaza' } }"
          class="plaza-nav-cta group inline-flex flex-shrink-0 items-center justify-center gap-1.5 rounded-xl bg-gradient-to-r from-primary-500 via-teal-500 to-cyan-500 px-4 py-2 text-sm font-semibold text-white shadow-md shadow-primary-500/25 transition-all duration-200 hover:-translate-y-px hover:shadow-lg hover:shadow-primary-500/35 active:translate-y-0 active:scale-[0.98]"
        >
          <span>{{ t('modelPlaza.nav.login') }}</span>
          <Icon name="arrowRight" size="xs" class="transition-transform duration-200 group-hover:translate-x-0.5" />
        </RouterLink>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import { sanitizeUrl } from '@/utils/url'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()

const settings = computed(() => appStore.cachedPublicSettings)
const siteName = computed(() => settings.value?.site_name || 'Sub2API')
const siteLogo = computed(() =>
  sanitizeUrl(settings.value?.site_logo || '', { allowRelative: true, allowDataUrl: true })
)
const isAuthenticated = computed(() => authStore.isAuthenticated)
const backTarget = computed(() => (authStore.isAdmin ? '/admin/dashboard' : '/dashboard'))

const isDark = ref(typeof document !== 'undefined' && document.documentElement.classList.contains('dark'))

function toggleTheme() {
  isDark.value = !isDark.value
  document.documentElement.classList.toggle('dark', isDark.value)
  localStorage.setItem('theme', isDark.value ? 'dark' : 'light')
}
</script>

<style scoped>
.plaza-nav-cta {
  position: relative;
  overflow: hidden;
}

.plaza-nav-cta::after {
  content: '';
  position: absolute;
  inset: 0;
  background: linear-gradient(110deg, transparent 25%, rgba(255, 255, 255, 0.28) 50%, transparent 75%);
  transform: translateX(-120%);
  transition: transform 0.65s cubic-bezier(0.22, 1, 0.36, 1);
}

.plaza-nav-cta:hover::after {
  transform: translateX(120%);
}
</style>
