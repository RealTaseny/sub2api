import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import BulkEditAccountModal from '../BulkEditAccountModal.vue'

const bulkUpdate = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/accounts', () => ({ default: { bulkUpdate }, accountsAPI: { bulkUpdate } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))

const global = {
  stubs: {
    BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' },
    ProxySelector: true,
    GroupSelector: true,
    Icon: true
  }
}

const selected = { mode: 'selected' as const, accountIds: [8, 9] }

describe('bulk metadata updates', () => {
  beforeEach(() => {
    bulkUpdate.mockReset().mockResolvedValue({ success: 2, failed: 0 })
  })

  it('submits only selected fields on the selected accounts', async () => {
    const wrapper = mount(BulkEditAccountModal, {
      props: { show: true, target: selected, proxies: [], groups: [] },
      global
    })
    expect(wrapper.get('[type=submit]').attributes('disabled')).toBeDefined()
    await wrapper.get('[value=priority]').setValue(true)
    await wrapper.get('[aria-label="admin.accounts.priority"]').setValue('6')
    await wrapper.get('[value=rate_multiplier]').setValue(true)
    await wrapper.get('[aria-label="admin.accounts.billingRateMultiplier"]').setValue('0')
    await wrapper.get('#siwc-bulk').trigger('submit')
    await flushPromises()
    expect(bulkUpdate).toHaveBeenCalledWith([8, 9], { priority: 6, rate_multiplier: 0 })
    expect(wrapper.emitted('updated')).toHaveLength(1)
  })

  it('sends filters and an explicit null-field clear without touching credentials', async () => {
    const target = { mode: 'filtered' as const, previewCount: 5, filters: { status: 'active' } }
    const wrapper = mount(BulkEditAccountModal, {
      props: { show: true, target, proxies: [], groups: [] },
      global
    })
    await wrapper.get('[value=proxy_id]').setValue(true)
    await wrapper.get('[value=group_ids]').setValue(true)
    await wrapper.get('#siwc-bulk').trigger('submit')
    await flushPromises()
    expect(bulkUpdate).toHaveBeenCalledWith({ filters: target.filters, proxy_id: 0, group_ids: [] })
  })

  it('resets pending changes on reopen and does not submit empty updates', async () => {
    const wrapper = mount(BulkEditAccountModal, {
      props: { show: true, target: selected, proxies: [], groups: [] },
      global
    })
    await wrapper.get('[value=load_factor]').setValue(true)
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await wrapper.get('#siwc-bulk').trigger('submit')
    expect(bulkUpdate).not.toHaveBeenCalled()
  })
})
