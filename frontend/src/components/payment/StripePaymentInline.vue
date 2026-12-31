<template>
  <div class="space-y-4">
    <div v-if="loading" class="flex items-center justify-center py-12">
      <div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
    </div>
    <div v-else-if="initError" class="card p-6 text-center">
      <p class="text-sm text-red-600 dark:text-red-400">{{ initError }}</p>
      <button class="btn btn-secondary mt-4" @click="$emit('back')">{{ t('payment.result.backToRecharge') }}</button>
    </div>
    <!-- Success -->
    <template v-else-if="success">
      <div class="card p-6">
        <div class="flex flex-col items-center space-y-4 py-4">
          <div class="flex h-16 w-16 items-center justify-center rounded-full bg-green-100 dark:bg-green-900/30">
            <Icon name="check" size="lg" class="text-green-500" />
          </div>
          <p class="text-lg font-bold text-gray-900 dark:text-white">{{ t('payment.result.success') }}</p>
          <div class="w-full rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
            <div class="space-y-2 text-sm">
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderId') }}</span>
                <span class="font-medium text-gray-900 dark:text-white">#{{ orderId }}</span>
              </div>
              <div v-if="amount > 0" class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.amount') }}</span>
                <span class="font-medium text-gray-900 dark:text-white">{{ creditedAmountSymbol }}{{ amount.toFixed(2) }}</span>
              </div>
              <div class="flex justify-between">
                <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.payAmount') }}</span>
                <span class="font-medium text-gray-900 dark:text-white">{{ paymentAmountSymbol }}{{ payAmount.toFixed(2) }}</span>
              </div>
            </div>
          </div>
          <button class="btn btn-primary" @click="$emit('done')">{{ t('common.confirm') }}</button>
        </div>
      </div>
    </template>
    <template v-else>
      <!-- Amount -->
      <div class="card overflow-hidden">
        <div :class="['px-6 py-5 text-center', headerGradientClass]">
          <p class="text-sm font-medium text-white/80">{{ t('payment.actualPay') }}</p>
          <p class="mt-1 text-3xl font-bold text-white">{{ paymentAmountSymbol }}{{ payAmount.toFixed(2) }}</p>
        </div>
      </div>
      <!-- Inline Alipay via Stripe (same-tab redirect, no popup) -->
      <div v-if="stripeMethod === 'alipay'" class="card p-6 text-center space-y-4">
        <p class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.stripeAlipayInlineTitle') }}</p>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.stripeAlipayInlineHint') }}</p>
        <p v-if="error" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
        <button class="btn btn-alipay w-full py-3 text-base" :disabled="submitting" @click="confirmStripeAlipay">
          <span v-if="submitting" class="flex items-center justify-center gap-2">
            <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
            {{ t('common.processing') }}
          </span>
          <span v-else>{{ t('payment.stripeAlipayInlineAction') }}</span>
        </button>
      </div>
      <!-- Inline WeChat Pay via Stripe (Stripe in-page QR modal + polling, no popup) -->
      <div v-else-if="stripeMethod === 'wechat_pay'" class="card p-6 text-center space-y-4">
        <p class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.qr.scanWxpay') }}</p>
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.qr.scanWxpayHint') }}</p>
        <p v-if="error" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
        <button class="btn btn-wxpay w-full py-3 text-base" :disabled="submitting" @click="confirmStripeWechatPay">
          <span v-if="submitting" class="flex items-center justify-center gap-2">
            <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
            {{ t('common.processing') }}
          </span>
          <span v-else>{{ t('payment.qr.scanWxpay') }}</span>
        </button>
        <p class="text-xs text-gray-400 dark:text-gray-500">{{ t('payment.qr.waitingPayment') }}</p>
      </div>
      <!-- Stripe Payment Element (Card / Link / full element) -->
      <div v-else class="card p-6">
        <div ref="stripeMount" class="min-h-[200px]"></div>
        <p v-if="error" class="mt-4 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
        <button class="btn btn-stripe mt-6 w-full py-3 text-base" :disabled="submitting || !ready" @click="handlePay">
          <span v-if="submitting" class="flex items-center justify-center gap-2">
            <span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>
            {{ t('common.processing') }}
          </span>
          <span v-else>{{ t('payment.stripePay') }}</span>
        </button>
      </div>
      <!-- Cancel order -->
      <button class="btn btn-secondary w-full" :disabled="cancelling" @click="handleCancel">
        {{ cancelling ? t('common.processing') : t('payment.qr.cancelOrder') }}
      </button>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { extractApiErrorCode, extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import { paymentAPI } from '@/api/payment'
import { usePaymentStore } from '@/stores/payment'
import { useAppStore } from '@/stores'
import { currencySymbol } from '@/components/payment/currency'
import type { StripeVisibleMethod } from '@/components/payment/paymentFlow'
import type { Stripe, StripeElements } from '@stripe/stripe-js'
import Icon from '@/components/icons/Icon.vue'

interface StripeWithWechatPay {
  confirmWechatPayPayment(
    clientSecret: string,
    options: Record<string, unknown>,
  ): Promise<{ error?: { message?: string }; paymentIntent?: { status: string } }>
}

const props = defineProps<{
  orderId: number
  amount: number
  clientSecret: string
  orderType?: 'balance' | 'subscription'
  publishableKey: string
  payAmount: number
  currency?: string
  stripeMethod?: StripeVisibleMethod | ''
  outTradeNo?: string
  resumeToken?: string
}>()

const emit = defineEmits<{
  success: []
  done: []
  back: []
  settled: [outcome: 'success' | 'cancelled' | 'expired']
}>()

const { t } = useI18n()
const paymentStore = usePaymentStore()
const appStore = useAppStore()

const stripeMount = ref<HTMLElement | null>(null)
const loading = ref(true)
const initError = ref('')
const error = ref('')
const submitting = ref(false)
const cancelling = ref(false)
const success = ref(false)
const ready = ref(false)
const selectedType = ref('')
const creditedAmountSymbol = currencySymbol('USD')
const paymentAmountSymbol = computed(() => currencySymbol(props.currency))
const headerGradientClass = computed(() => {
  if (props.stripeMethod === 'alipay') return 'bg-gradient-to-br from-[#00AEEF] to-[#008cbe]'
  if (props.stripeMethod === 'wechat_pay') return 'bg-gradient-to-br from-[#2BB741] to-[#1d8a2f]'
  return 'bg-gradient-to-br from-[#635bff] to-[#4f46e5]'
})

let stripeInstance: Stripe | null = null
let elementsInstance: StripeElements | null = null
let pollTimer: ReturnType<typeof setInterval> | null = null
let pollInFlight = false

function buildReturnUrl(): string {
  const params = new URLSearchParams({
    order_id: String(props.orderId),
    status: 'success',
  })
  if (props.outTradeNo) params.set('out_trade_no', props.outTradeNo)
  if (props.resumeToken) params.set('resume_token', props.resumeToken)
  return `${window.location.origin}/payment/result?${params.toString()}`
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

async function pollOrderOnce(): Promise<boolean> {
  if (pollInFlight || success.value || !props.orderId) return false
  if (typeof paymentStore.pollOrderStatus !== 'function') return false
  pollInFlight = true
  try {
    const order = await paymentStore.pollOrderStatus(props.orderId)
    if (!order || success.value) return false
    if (order.status === 'COMPLETED' || order.status === 'PAID' || order.status === 'RECHARGING') {
      stopPolling()
      success.value = true
      emit('settled', 'success')
      emit('success')
      return true
    }
    if (order.status === 'CANCELLED') {
      stopPolling()
      emit('settled', 'cancelled')
      emit('back')
      return true
    }
    if (order.status === 'EXPIRED' || order.status === 'FAILED') {
      stopPolling()
      emit('settled', 'expired')
      emit('back')
      return true
    }
    return false
  } catch {
    return false
  } finally {
    pollInFlight = false
  }
}

function startPolling() {
  if (pollTimer || success.value) return
  pollTimer = setInterval(() => {
    void pollOrderOnce()
  }, 3000)
}

onMounted(async () => {
  try {
    const alreadySettled = await pollOrderOnce()
    if (alreadySettled) return

    const { loadStripe } = await import('@stripe/stripe-js/pure')
    const stripe = await loadStripe(props.publishableKey)
    if (!stripe) { initError.value = t('payment.stripeLoadFailed'); return }

    stripeInstance = stripe
    loading.value = false
    await nextTick()
    startPolling()

    if (props.stripeMethod === 'alipay') {
      ready.value = true
      return
    }
    if (props.stripeMethod === 'wechat_pay') {
      ready.value = true
      await confirmStripeWechatPay()
      return
    }

    if (!stripeMount.value) return

    const isDark = document.documentElement.classList.contains('dark')
    const elements = stripe.elements({
      clientSecret: props.clientSecret,
      appearance: { theme: isDark ? 'night' : 'stripe', variables: { borderRadius: '8px' } },
    })
    elementsInstance = elements
    const paymentElement = elements.create('payment', {
      layout: 'tabs',
      paymentMethodOrder: props.stripeMethod === 'card'
        ? ['card', 'link']
        : ['card', 'link', 'alipay', 'wechat_pay'],
    } as Record<string, unknown>)
    paymentElement.mount(stripeMount.value)
    paymentElement.on('ready', () => { ready.value = true })
    paymentElement.on('change', (event: { value: { type: string } }) => {
      selectedType.value = event.value.type
    })
  } catch (err: unknown) {
    initError.value = extractI18nErrorMessage(err, t, 'payment.errors', t('payment.stripeLoadFailed'))
  } finally {
    loading.value = false
  }
})

onUnmounted(() => {
  stopPolling()
})

async function confirmStripeAlipay() {
  if (!stripeInstance || submitting.value) return
  submitting.value = true
  error.value = ''
  try {
    const { error: stripeError } = await stripeInstance.confirmAlipayPayment(props.clientSecret, {
      return_url: buildReturnUrl(),
    })
    if (stripeError) {
      const settled = await pollOrderOnce()
      if (settled) return
      error.value = stripeError.message || t('payment.result.failed')
    }
  } catch (err: unknown) {
    const settled = await pollOrderOnce()
    if (settled) return
    error.value = extractI18nErrorMessage(err, t, 'payment.errors', t('payment.result.failed'))
  } finally {
    submitting.value = false
  }
}

async function confirmStripeWechatPay() {
  if (!stripeInstance || submitting.value) return
  submitting.value = true
  error.value = ''
  try {
    const result = await (stripeInstance as unknown as StripeWithWechatPay).confirmWechatPayPayment(
      props.clientSecret,
      {
        payment_method_options: {
          wechat_pay: { client: isMobileDevice() ? 'mobile_web' : 'web' },
        },
      },
    )
    if (result.error) {
      error.value = result.error.message || t('payment.result.failed')
    } else if (result.paymentIntent?.status === 'succeeded') {
      stopPolling()
      success.value = true
      emit('settled', 'success')
      emit('success')
    } else {
      startPolling()
    }
  } catch (err: unknown) {
    error.value = extractI18nErrorMessage(err, t, 'payment.errors', t('payment.result.failed'))
  } finally {
    submitting.value = false
  }
}

async function handlePay() {
  if (!stripeInstance || !elementsInstance || submitting.value) return

  if (selectedType.value === 'alipay') {
    await confirmStripeAlipay()
    return
  }
  if (selectedType.value === 'wechat_pay') {
    await confirmStripeWechatPay()
    return
  }

  // Card / Link: confirm inline
  submitting.value = true
  error.value = ''
  try {
    const { error: stripeError } = await stripeInstance.confirmPayment({
      elements: elementsInstance,
      confirmParams: {
        return_url: buildReturnUrl(),
      },
      redirect: 'if_required',
    })
    if (stripeError) {
      error.value = stripeError.message || t('payment.result.failed')
    } else {
      stopPolling()
      success.value = true
      emit('settled', 'success')
      emit('success')
    }
  } catch (err: unknown) {
    error.value = extractI18nErrorMessage(err, t, 'payment.errors', t('payment.result.failed'))
  } finally {
    submitting.value = false
  }
}

async function handleCancel() {
  if (!props.orderId || cancelling.value) return
  cancelling.value = true
  try {
    await paymentAPI.cancelOrder(props.orderId)
    stopPolling()
    emit('settled', 'cancelled')
    emit('back')
  } catch (err: unknown) {
    const code = extractApiErrorCode(err)
    if (code === 'INVALID_STATUS' || code === 'NOT_FOUND') {
      stopPolling()
      emit('settled', 'cancelled')
      emit('back')
      return
    }
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    cancelling.value = false
  }
}
</script>
