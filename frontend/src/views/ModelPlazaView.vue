<template>
  <!-- 后台内嵌形态:?embedded=1 且已登录,套完整后台布局 -->
  <AppLayout v-if="isEmbedded">
    <ModelPlazaContent :response="data" :loading="loading" :error="loadFailed" embedded />
  </AppLayout>

  <!-- 独立形态:唯美流光氛围画布 + 玻璃态导航条 -->
  <div
    v-else
    class="plaza-standalone relative min-h-screen overflow-x-clip bg-[#f7f9fc] text-gray-900 dark:bg-[#060913] dark:text-gray-100"
  >
    <!-- 氛围流光背景层 -->
    <div class="pointer-events-none fixed inset-0 overflow-hidden" aria-hidden="true">
      <div class="plaza-orb plaza-orb-1"></div>
      <div class="plaza-orb plaza-orb-2"></div>
      <div class="plaza-orb plaza-orb-3"></div>
      <div class="plaza-grid-veil"></div>
    </div>

    <PlazaNavBar />

    <main class="relative z-10 mx-auto max-w-[1380px] px-4 pb-16 pt-6 sm:px-6 lg:px-8 lg:pt-10">
      <ModelPlazaContent :response="data" :loading="loading" :error="loadFailed" />
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import PlazaNavBar from '@/components/modelPlaza/PlazaNavBar.vue'
import ModelPlazaContent from '@/components/modelPlaza/ModelPlazaContent.vue'
import { getModelPlaza, type ModelPlazaResponse } from '@/api/modelPlaza'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()

// embedded=1 但未登录(如转发的链接)自动降级为独立形态。
const isEmbedded = computed(() => route.query.embedded === '1' && authStore.isAuthenticated)

const data = ref<ModelPlazaResponse | null>(null)
const loading = ref(true)
const loadFailed = ref(false)

onMounted(async () => {
  // 独立形态导航条需要站点名/Logo;有 __APP_CONFIG__ 注入时同步命中缓存。
  void appStore.fetchPublicSettings()
  try {
    data.value = await getModelPlaza()
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
})
</script>

<style scoped>
.plaza-orb {
  position: absolute;
  border-radius: 9999px;
  filter: blur(96px);
  will-change: transform, opacity;
  opacity: 0.45;
}

.dark .plaza-orb {
  opacity: 0.28;
}

.plaza-orb-1 {
  top: -14rem;
  left: -8rem;
  width: 36rem;
  height: 36rem;
  background: radial-gradient(circle, rgba(20, 184, 166, 0.42) 0%, rgba(6, 182, 212, 0.14) 55%, transparent 75%);
  animation: plaza-drift-1 22s ease-in-out infinite alternate;
}

.plaza-orb-2 {
  top: -10rem;
  right: -10rem;
  width: 34rem;
  height: 34rem;
  background: radial-gradient(circle, rgba(99, 102, 241, 0.36) 0%, rgba(168, 85, 247, 0.14) 55%, transparent 75%);
  animation: plaza-drift-2 26s ease-in-out infinite alternate;
}

.plaza-orb-3 {
  bottom: -16rem;
  left: 35%;
  width: 38rem;
  height: 38rem;
  background: radial-gradient(circle, rgba(56, 189, 248, 0.24) 0%, rgba(20, 184, 166, 0.1) 55%, transparent 75%);
  animation: plaza-drift-3 30s ease-in-out infinite alternate;
}

.plaza-grid-veil {
  position: absolute;
  inset: 0;
  background-image: radial-gradient(rgba(148, 163, 184, 0.24) 1px, transparent 1px);
  background-size: 28px 28px;
  mask-image: radial-gradient(ellipse 80% 55% at 50% 0%, black 15%, transparent 80%);
  -webkit-mask-image: radial-gradient(ellipse 80% 55% at 50% 0%, black 15%, transparent 80%);
}

.dark .plaza-grid-veil {
  background-image: radial-gradient(rgba(148, 163, 184, 0.11) 1px, transparent 1px);
}

@keyframes plaza-drift-1 {
  0% {
    transform: translate3d(0, 0, 0) scale(1);
  }
  100% {
    transform: translate3d(4rem, 2.5rem, 0) scale(1.08);
  }
}

@keyframes plaza-drift-2 {
  0% {
    transform: translate3d(0, 0, 0) scale(1);
  }
  100% {
    transform: translate3d(-3.5rem, 3rem, 0) scale(1.06);
  }
}

@keyframes plaza-drift-3 {
  0% {
    transform: translate3d(0, 0, 0) scale(1);
  }
  100% {
    transform: translate3d(2.5rem, -2rem, 0) scale(1.1);
  }
}

@media (prefers-reduced-motion: reduce) {
  .plaza-orb {
    animation: none;
  }
}
</style>
