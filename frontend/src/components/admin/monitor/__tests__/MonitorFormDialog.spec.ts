import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import MonitorFormDialog from '../MonitorFormDialog.vue'
import type { ChannelMonitor } from '@/api/admin/channelMonitor'

const api = vi.hoisted(() => ({ create: vi.fn(), update: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    channelMonitor: api,
    channelMonitorTemplate: { list: vi.fn().mockResolvedValue({ items: [] }) }
  }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: api.showError }) }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))
enableAutoUnmount(afterEach)

function dialog(monitor: ChannelMonitor | null = null) {
  return shallowMount(MonitorFormDialog, {
    props: { show: true, monitor },
    global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
  })
}
const probe = {
  id: 9,
  name: 'Primary',
  endpoint: 'https://example.test/v1',
  api_key_masked: 'sk-***',
  primary_model: 'gpt-5.5',
  provider: 'openai',
  api_mode: 'responses',
  check_mode: 'probe',
  template_id: 23,
  extra_headers: { 'X-Test': 'true' },
  enabled: true
} as ChannelMonitor

describe('OpenAI probe monitor', () => {
  beforeEach(() => vi.clearAllMocks())

  it('requires an endpoint, a new key and the primary model', async () => {
    const wrapper = dialog()
    const form = wrapper.get('#channel-monitor-form')
    const endpoint = wrapper.get<HTMLInputElement>('[data-testid="monitor-endpoint"]')
    expect(endpoint.element.value).toBe('')
    await wrapper.get('input[type=text]').setValue('Primary')
    await form.trigger('submit')
    expect(api.showError).toHaveBeenLastCalledWith('siwc.monitorRequired')
    await endpoint.setValue(probe.endpoint)
    await form.trigger('submit')
    expect(api.create).not.toHaveBeenCalled()
    await wrapper.get('input[type=password]').setValue('test-key')
    await form.trigger('submit')
    expect(api.showError).toHaveBeenLastCalledWith('admin.channelMonitor.primaryModelRequired')
    await wrapper.get('[data-testid="monitor-primary-model"]').setValue(probe.primary_model)
    await wrapper.findAll('button[aria-pressed]')[1].trigger('click')
    await form.trigger('submit')
    await flushPromises()
    expect(api.create).toHaveBeenCalledWith(
      expect.objectContaining({
        provider: 'openai',
        api_mode: 'responses',
        check_mode: 'probe',
        endpoint: probe.endpoint,
        api_key: 'test-key',
        primary_model: probe.primary_model
      })
    )
    expect(api.create.mock.calls[0][0]).not.toHaveProperty('account_id')
  })

  it('retains a saved probe key and template without resubmitting masked credentials', async () => {
    const wrapper = dialog(probe)
    await wrapper.get('#channel-monitor-form').trigger('submit')
    await flushPromises()
    expect(api.update).toHaveBeenCalledWith(
      9,
      expect.objectContaining({
        api_mode: 'responses',
        check_mode: 'probe',
        template_id: 23,
        extra_headers: probe.extra_headers
      })
    )
    expect(api.update.mock.calls[0][1]).not.toHaveProperty('api_key')
  })

  it('requires replacing a key that cannot be decrypted', async () => {
    const wrapper = dialog({ ...probe, api_key_decrypt_failed: true })
    await wrapper.get('#channel-monitor-form').trigger('submit')
    expect(api.showError).toHaveBeenCalledWith('siwc.monitorRequired')
    expect(api.update).not.toHaveBeenCalled()
    await wrapper.get('input[type=password]').setValue('replacement')
    await wrapper.get('#channel-monitor-form').trigger('submit')
    expect(api.update).toHaveBeenCalledWith(9, expect.objectContaining({ api_key: 'replacement' }))
  })
})
