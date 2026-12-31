<template>
  <div class="space-y-4">
    <!-- Step 1: Payment Method -->
    <div>
      <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t('payment.paymentMethod') }}
      </label>
      <div
        data-testid="payment-method-grid"
        class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4"
      >
        <button
          v-for="group in methodGroups"
          :key="group.key"
          type="button"
          :title="group.label"
          :disabled="!group.available"
          :data-testid="`payment-method-group-${group.key}`"
          :class="[
            'relative flex h-[60px] min-w-0 flex-col items-center justify-center rounded-lg border px-3 transition-all',
            !group.available
              ? 'cursor-not-allowed border-gray-200 bg-gray-50 opacity-50 dark:border-dark-700 dark:bg-dark-800/50'
              : activeGroupKey === group.key
                ? groupSelectedClass(group.key)
                : 'border-gray-300 bg-white text-gray-700 hover:border-gray-400 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-dark-500',
          ]"
          @click="handleGroupClick(group)"
        >
          <span class="flex w-full min-w-0 items-center justify-center gap-2">
            <img :src="group.icon" :alt="group.label" class="h-7 w-7 shrink-0 object-contain" />
            <span class="flex min-w-0 flex-col items-start leading-none">
              <span data-testid="payment-method-label" class="block w-full truncate text-base font-semibold">
                {{ group.label }}
              </span>
              <span
                v-if="!group.showChannelRow && group.channels[0]?.fee_rate > 0"
                class="text-[10px] tracking-wide text-gray-500 dark:text-dark-400"
              >
                {{ t('payment.fee') }} {{ group.channels[0].fee_rate }}%
              </span>
            </span>
          </span>
        </button>
      </div>
    </div>

    <!-- Step 2: Payment Channel -->
    <div v-if="activeGroup && activeGroup.showChannelRow" data-testid="payment-channel-section">
      <label class="mb-2 block text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t('payment.paymentChannel') }}
      </label>
      <div
        data-testid="payment-channel-grid"
        class="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4"
      >
        <button
          v-for="channel in activeGroup.channels"
          :key="channel.key"
          type="button"
          :title="channel.label"
          :disabled="!channel.available"
          :data-testid="`payment-channel-${channel.key}`"
          :class="[
            'relative flex h-[52px] min-w-0 flex-col items-center justify-center rounded-lg border px-3 transition-all',
            !channel.available
              ? 'cursor-not-allowed border-gray-200 bg-gray-50 opacity-50 dark:border-dark-700 dark:bg-dark-800/50'
              : isChannelSelected(channel)
                ? channelSelectedClass(channel.type)
                : 'border-gray-300 bg-white text-gray-700 hover:border-gray-400 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-dark-500',
          ]"
          @click="handleChannelClick(channel)"
        >
          <span class="flex w-full min-w-0 items-center justify-center gap-2">
            <img :src="channel.icon" :alt="channel.label" class="h-5 w-5 shrink-0 object-contain" />
            <span class="flex min-w-0 flex-col items-start leading-none">
              <span data-testid="payment-channel-label" class="block w-full truncate text-sm font-semibold">
                {{ channel.label }}
              </span>
              <span
                v-if="channel.fee_rate > 0"
                class="mt-0.5 text-[10px] tracking-wide text-gray-500 dark:text-dark-400"
              >
                {{ t('payment.fee') }} {{ channel.fee_rate }}%
              </span>
            </span>
          </span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  METHOD_ORDER,
  isBuiltInAlipayMethod,
  isBuiltInWxpayMethod,
  isUsdtMethod,
  isBinancePayMethod,
} from './providerConfig'
import type { StripeVisibleMethod } from './paymentFlow'
import alipayIcon from '@/assets/icons/alipay.svg'
import wxpayIcon from '@/assets/icons/wxpay.svg'
import stripeIcon from '@/assets/icons/stripe.svg'
import airwallexIcon from '@/assets/icons/airwallex.svg'
import usdtIcon from '@/assets/icons/usdt.svg'
import binancePayIcon from '@/assets/icons/binancepay.svg'
import paymentIcon from '@/assets/icons/payment.svg'

export interface PaymentMethodOption {
  type: string
  display_name?: string
  sub_methods?: string[]
  fee_rate: number
  available: boolean
}

export interface ChannelSelectionPayload {
  type: string
  stripeMethod?: StripeVisibleMethod | ''
}

interface PaymentChannelItem {
  key: string
  type: string
  stripeMethod?: StripeVisibleMethod | ''
  label: string
  icon: string
  fee_rate: number
  available: boolean
}

interface PaymentMethodGroup {
  key: string
  label: string
  icon: string
  available: boolean
  showChannelRow: boolean
  channels: PaymentChannelItem[]
}

const props = withDefaults(defineProps<{
  methods: PaymentMethodOption[]
  selected: string
  selectedStripeMethod?: StripeVisibleMethod | ''
}>(), {
  selectedStripeMethod: '',
})

const emit = defineEmits<{
  select: [type: string]
  selectChannel: [payload: ChannelSelectionPayload]
}>()

const { t } = useI18n()

const METHOD_ICONS: Record<string, string> = {
  alipay: alipayIcon,
  wxpay: wxpayIcon,
  stripe: stripeIcon,
  airwallex: airwallexIcon,
  usdt_trc20: usdtIcon,
  usdt_bep20: usdtIcon,
  usdt_polygon: usdtIcon,
  binancepay: binancePayIcon,
  credit_card: paymentIcon,
}

const sortedMethods = computed(() => {
  const order: readonly string[] = METHOD_ORDER
  return [...props.methods].sort((a, b) => {
    const ai = order.indexOf(a.type)
    const bi = order.indexOf(b.type)
    return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
  })
})

function methodIcon(type: string): string {
  if (isBuiltInAlipayMethod(type)) return METHOD_ICONS.alipay
  if (isBuiltInWxpayMethod(type)) return METHOD_ICONS.wxpay
  if (type === 'airwallex') return METHOD_ICONS.airwallex
  if (isUsdtMethod(type)) return usdtIcon
  if (isBinancePayMethod(type)) return binancePayIcon
  return METHOD_ICONS[type] || paymentIcon
}

function methodLabel(method: PaymentMethodOption): string {
  return method.display_name || t(`payment.methods.${method.type}`, method.type)
}

function stripeSubMethodsSet(method?: PaymentMethodOption): Set<string> {
  const subs = method?.sub_methods || []
  return new Set(subs.map((s) => s.trim().toLowerCase()).filter(Boolean))
}

const methodGroups = computed<PaymentMethodGroup[]>(() => {
  const methods = sortedMethods.value
  const stripeMethod = methods.find((m) => m.type === 'stripe')
  const stripeSubs = stripeSubMethodsSet(stripeMethod)
  const stripeHasExplicitSubs = stripeSubs.size > 0

  const groups: PaymentMethodGroup[] = []

  // 1. Alipay group (direct/easypay alipay + stripe alipay)
  const alipayChannels: PaymentChannelItem[] = []
  for (const m of methods) {
    if (isBuiltInAlipayMethod(m.type)) {
      alipayChannels.push({
        key: m.type,
        type: m.type,
        stripeMethod: '',
        label: methodLabel(m),
        icon: alipayIcon,
        fee_rate: m.fee_rate,
        available: m.available,
      })
    }
  }
  if (stripeMethod && stripeSubs.has('alipay')) {
    alipayChannels.push({
      key: 'stripe:alipay',
      type: 'stripe',
      stripeMethod: 'alipay',
      label: methodLabel(stripeMethod),
      icon: stripeIcon,
      fee_rate: stripeMethod.fee_rate,
      available: stripeMethod.available,
    })
  }
  if (alipayChannels.length > 0) {
    groups.push({
      key: 'alipay',
      label: t('payment.methodGroups.alipay', 'Alipay'),
      icon: alipayIcon,
      available: alipayChannels.some((c) => c.available),
      showChannelRow: alipayChannels.length > 1 || alipayChannels[0].type === 'stripe',
      channels: alipayChannels,
    })
  }

  // 2. WeChat Pay group (direct/easypay wxpay + stripe wechat_pay)
  const wxpayChannels: PaymentChannelItem[] = []
  for (const m of methods) {
    if (isBuiltInWxpayMethod(m.type)) {
      wxpayChannels.push({
        key: m.type,
        type: m.type,
        stripeMethod: '',
        label: methodLabel(m),
        icon: wxpayIcon,
        fee_rate: m.fee_rate,
        available: m.available,
      })
    }
  }
  if (stripeMethod && (stripeSubs.has('wxpay') || stripeSubs.has('wechat_pay'))) {
    wxpayChannels.push({
      key: 'stripe:wechat_pay',
      type: 'stripe',
      stripeMethod: 'wechat_pay',
      label: methodLabel(stripeMethod),
      icon: stripeIcon,
      fee_rate: stripeMethod.fee_rate,
      available: stripeMethod.available,
    })
  }
  if (wxpayChannels.length > 0) {
    groups.push({
      key: 'wxpay',
      label: t('payment.methodGroups.wxpay', 'WeChat Pay'),
      icon: wxpayIcon,
      available: wxpayChannels.some((c) => c.available),
      showChannelRow: wxpayChannels.length > 1 || wxpayChannels[0].type === 'stripe',
      channels: wxpayChannels,
    })
  }

  // 3. Crypto group (Binance Pay + USDT networks)
  const cryptoChannels: PaymentChannelItem[] = []
  for (const m of methods) {
    if (isBinancePayMethod(m.type) || isUsdtMethod(m.type)) {
      cryptoChannels.push({
        key: m.type,
        type: m.type,
        stripeMethod: '',
        label: methodLabel(m),
        icon: methodIcon(m.type),
        fee_rate: m.fee_rate,
        available: m.available,
      })
    }
  }
  if (cryptoChannels.length > 0) {
    groups.push({
      key: 'crypto',
      label: t('payment.methodGroups.crypto', 'Crypto'),
      icon: usdtIcon,
      available: cryptoChannels.some((c) => c.available),
      showChannelRow: true,
      channels: cryptoChannels,
    })
  }

  // 4. Bank Card group (Stripe card/link + Airwallex)
  const cardChannels: PaymentChannelItem[] = []
  if (stripeMethod && (!stripeHasExplicitSubs || stripeSubs.has('card') || stripeSubs.has('link'))) {
    cardChannels.push({
      key: 'stripe:card',
      type: 'stripe',
      stripeMethod: stripeHasExplicitSubs ? 'card' : '',
      label: methodLabel(stripeMethod),
      icon: stripeIcon,
      fee_rate: stripeMethod.fee_rate,
      available: stripeMethod.available,
    })
  }
  for (const m of methods) {
    if (m.type === 'airwallex') {
      cardChannels.push({
        key: m.type,
        type: m.type,
        stripeMethod: '',
        label: methodLabel(m),
        icon: airwallexIcon,
        fee_rate: m.fee_rate,
        available: m.available,
      })
    }
  }
  if (cardChannels.length > 0) {
    groups.push({
      key: 'card',
      label: t('payment.methodGroups.card', 'Bank Card'),
      icon: stripeMethod ? stripeIcon : airwallexIcon,
      available: cardChannels.some((c) => c.available),
      showChannelRow: true,
      channels: cardChannels,
    })
  }

  // 5. Custom methods (e.g. EasyPay custom types) as standalone top-level buttons
  for (const m of methods) {
    if (
      isBuiltInAlipayMethod(m.type) ||
      isBuiltInWxpayMethod(m.type) ||
      isBinancePayMethod(m.type) ||
      isUsdtMethod(m.type) ||
      m.type === 'stripe' ||
      m.type === 'airwallex'
    ) {
      continue
    }
    groups.push({
      key: m.type,
      label: methodLabel(m),
      icon: methodIcon(m.type),
      available: m.available,
      showChannelRow: false,
      channels: [
        {
          key: m.type,
          type: m.type,
          stripeMethod: '',
          label: methodLabel(m),
          icon: methodIcon(m.type),
          fee_rate: m.fee_rate,
          available: m.available,
        },
      ],
    })
  }

  return groups
})

function resolveGroupKeyFromSelection(
  groups: PaymentMethodGroup[],
  selectedType: string,
  stripeMethod: StripeVisibleMethod | '',
): string {
  if (!selectedType) return groups[0]?.key || ''
  if (selectedType === 'stripe') {
    if (stripeMethod === 'alipay' && groups.some((g) => g.key === 'alipay')) return 'alipay'
    if (stripeMethod === 'wechat_pay' && groups.some((g) => g.key === 'wxpay')) return 'wxpay'
    if (groups.some((g) => g.key === 'card' && g.channels.some((c) => c.type === 'stripe'))) return 'card'
    const fallback = groups.find((g) => g.channels.some((c) => c.type === 'stripe'))
    if (fallback) return fallback.key
  }
  const match = groups.find((g) => g.channels.some((c) => c.type === selectedType))
  return match?.key || groups[0]?.key || ''
}

const activeGroupKey = ref<string>('')

watch(
  [methodGroups, () => props.selected, () => props.selectedStripeMethod],
  ([groups, selected, stripeMethod]) => {
    const resolved = resolveGroupKeyFromSelection(groups, selected, stripeMethod)
    if (resolved) {
      activeGroupKey.value = resolved
    }
  },
  { immediate: true },
)

const activeGroup = computed(() =>
  methodGroups.value.find((g) => g.key === activeGroupKey.value) || methodGroups.value[0] || null,
)

function isChannelSelected(channel: PaymentChannelItem): boolean {
  if (props.selected !== channel.type) return false
  if (channel.type === 'stripe') {
    if (!props.selectedStripeMethod) {
      return activeGroupKey.value === 'card'
        ? (channel.stripeMethod === 'card' || channel.stripeMethod === '')
        : true
    }
    return props.selectedStripeMethod === channel.stripeMethod
  }
  return true
}

function emitSelection(channel: PaymentChannelItem) {
  emit('select', channel.type)
  emit('selectChannel', {
    type: channel.type,
    stripeMethod: channel.stripeMethod || '',
  })
}

function handleGroupClick(group: PaymentMethodGroup) {
  if (!group.available) return
  activeGroupKey.value = group.key
  const alreadyInGroup = group.channels.find((c) => isChannelSelected(c) && c.available)
  if (alreadyInGroup) {
    emitSelection(alreadyInGroup)
    return
  }
  const firstAvailable = group.channels.find((c) => c.available)
  if (firstAvailable) {
    emitSelection(firstAvailable)
  }
}

function handleChannelClick(channel: PaymentChannelItem) {
  if (!channel.available) return
  emitSelection(channel)
}

function groupSelectedClass(groupKey: string): string {
  if (groupKey === 'alipay') return 'border-[#02A9F1] bg-blue-50 text-gray-900 shadow-sm dark:bg-blue-950 dark:text-gray-100'
  if (groupKey === 'wxpay') return 'border-[#09BB07] bg-green-50 text-gray-900 shadow-sm dark:bg-green-950 dark:text-gray-100'
  if (groupKey === 'crypto') return 'border-[#26A17B] bg-emerald-50 text-gray-900 shadow-sm dark:border-[#26A17B] dark:bg-emerald-950 dark:text-gray-100'
  if (groupKey === 'card') return 'border-[#676BE5] bg-indigo-50 text-gray-900 shadow-sm dark:bg-indigo-950 dark:text-gray-100'
  return channelSelectedClass(groupKey)
}

function channelSelectedClass(type: string): string {
  if (isBuiltInAlipayMethod(type)) return 'border-[#02A9F1] bg-blue-50 text-gray-900 shadow-sm dark:bg-blue-950 dark:text-gray-100'
  if (isBuiltInWxpayMethod(type)) return 'border-[#09BB07] bg-green-50 text-gray-900 shadow-sm dark:bg-green-950 dark:text-gray-100'
  if (type === 'stripe') return 'border-[#676BE5] bg-indigo-50 text-gray-900 shadow-sm dark:bg-indigo-950 dark:text-gray-100'
  if (type === 'airwallex') return 'border-[#FF6B3D] bg-orange-50 text-gray-900 shadow-sm dark:border-[#FF8E3C] dark:bg-orange-950 dark:text-gray-100'
  if (isUsdtMethod(type)) return 'border-[#26A17B] bg-emerald-50 text-gray-900 shadow-sm dark:border-[#26A17B] dark:bg-emerald-950 dark:text-gray-100'
  if (isBinancePayMethod(type)) return 'border-[#F0B90B] bg-amber-50 text-gray-900 shadow-sm dark:border-[#F0B90B] dark:bg-amber-950 dark:text-gray-100'
  return 'border-primary-500 bg-primary-50 text-gray-900 shadow-sm dark:bg-primary-950 dark:text-gray-100'
}
</script>
