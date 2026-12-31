import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, fallback?: string) => fallback ?? key,
  }),
}))

describe('PaymentMethodSelector', () => {
  it('wraps large custom method collections without letting labels widen the selector', () => {
    const methods = Array.from({ length: 12 }, (_, index) => ({
      type: `custom_${index}`,
      display_name: `CUSTOM_PAYMENT_METHOD_${index}`,
      fee_rate: 0,
      available: true,
    }))

    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'custom_0',
        methods,
      },
    })

    const grid = wrapper.get('[data-testid="payment-method-grid"]')
    expect(grid.classes()).toEqual(expect.arrayContaining(['grid', 'sm:grid-cols-3', 'lg:grid-cols-4']))
    expect(grid.classes()).not.toContain('sm:flex')

    const buttons = wrapper.findAll('button')
    expect(buttons).toHaveLength(methods.length)
    expect(buttons.every(button => button.classes().includes('min-w-0'))).toBe(true)
    expect(buttons.every((button, index) => button.attributes('title') === methods[index].display_name)).toBe(true)
    expect(wrapper.findAll('[data-testid="payment-method-label"]').every(label => label.classes().includes('truncate'))).toBe(true)
  })

  it('shows the configured display name for custom EasyPay methods', () => {
    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'ldc',
        methods: [{ type: 'ldc', display_name: 'LDC Pay', fee_rate: 0, available: true }],
      },
    })

    expect(wrapper.text()).toContain('LDC Pay')
    expect(wrapper.text()).not.toContain('ldc')
    expect(wrapper.text()).not.toContain('payment.methods.ldc')
  })

  it('uses the generic selected style for custom methods that contain built-in names', () => {
    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'card_alipay',
        methods: [{ type: 'card_alipay', display_name: 'Card Pay', fee_rate: 0, available: true }],
      },
    })

    const button = wrapper.get('button')
    expect(button.classes()).toContain('border-primary-500')
    expect(button.classes()).not.toContain('border-[#02A9F1]')
  })

  it('groups payment methods first and reveals channels in the second step', async () => {
    const wrapper = mount(PaymentMethodSelector, {
      props: {
        selected: 'alipay',
        selectedStripeMethod: '',
        methods: [
          { type: 'alipay', fee_rate: 0, available: true },
          { type: 'wxpay', fee_rate: 0, available: true },
          { type: 'stripe', sub_methods: ['card', 'alipay', 'wxpay'], fee_rate: 0, available: true },
          { type: 'usdt_trc20', fee_rate: 0, available: true },
          { type: 'usdt_bep20', fee_rate: 0, available: true },
          { type: 'usdt_polygon', fee_rate: 0, available: true },
          { type: 'binancepay', fee_rate: 0, available: true },
        ],
      },
    })

    // Step 1 shows Alipay, WeChat Pay, Crypto, Bank Card
    expect(wrapper.find('[data-testid="payment-method-group-alipay"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-method-group-wxpay"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-method-group-crypto"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-method-group-card"]').exists()).toBe(true)

    // Alipay group has direct Alipay + Stripe channels
    expect(wrapper.find('[data-testid="payment-channel-alipay"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-channel-stripe:alipay"]').exists()).toBe(true)

    // Clicking Stripe channel under Alipay emits stripe + alipay sub-method
    await wrapper.get('[data-testid="payment-channel-stripe:alipay"]').trigger('click')
    expect(wrapper.emitted('select')?.[0]).toEqual(['stripe'])
    expect(wrapper.emitted('selectChannel')?.[0]).toEqual([{ type: 'stripe', stripeMethod: 'alipay' }])

    // Clicking Crypto group reveals Binance Pay + USDT TRC20/BEP20/Polygon channels
    await wrapper.get('[data-testid="payment-method-group-crypto"]').trigger('click')
    expect(wrapper.find('[data-testid="payment-channel-binancepay"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-channel-usdt_trc20"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-channel-usdt_bep20"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payment-channel-usdt_polygon"]').exists()).toBe(true)
  })
})
