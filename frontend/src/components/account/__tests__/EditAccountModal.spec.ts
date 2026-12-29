import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import EditAccountModal from '../EditAccountModal.vue'
import type { Account } from '@/types'

const update = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/accounts', () => ({ default: { update }, accountsAPI: { update } }))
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

const account = {
  id: 42,
  name: 'Primary',
  group_ids: [2],
  priority: 3,
  concurrency: 7,
  credentials: {
    model_mapping: { alias: 'gpt-5.5' },
    client_id: 'client',
    subject: 'subject',
    refresh_token: 'private'
  }
} as Account

describe('SIWC metadata editor', () => {
  beforeEach(() => {
    update.mockReset().mockResolvedValue(account)
  })
  it('allows renaming accounts that have zero priority and unlimited concurrency', async () => {
    const unlimited = { ...account, concurrency: 0, priority: 0 }
    const wrapper = mount(EditAccountModal, { props: { show: true, account: unlimited, groups: [], proxies: [] }, global })
    await wrapper.get('[data-tour=account-form-name]').setValue('Updated')
    const form = wrapper.get<HTMLFormElement>('#account-metadata-form')
    expect(form.element.checkValidity()).toBe(true)
    expect(wrapper.text()).toContain('siwc.unlimitedHint')
    await form.trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(42, expect.objectContaining({ name: 'Updated', concurrency: 0, priority: 0 }))
    wrapper.unmount()
  })

  it('does not render or write back any credential except the model mapping', async () => {
    const wrapper = mount(EditAccountModal, {
      props: { show: true, account, groups: [], proxies: [] },
      global
    })
    expect(wrapper.html()).not.toContain('private')
    await wrapper.get('[data-tour=account-form-name]').setValue('Renamed')
    await wrapper.get('#account-metadata-form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(
      42,
      expect.objectContaining({
        name: 'Renamed',
        priority: 3,
        concurrency: 7,
        load_factor: 0,
        expires_at: 0,
        proxy_id: 0
      })
    )
    const payload = update.mock.calls[0][1]
    expect(payload.credentials).toEqual({ model_mapping: { alias: 'gpt-5.5' } })
    expect(payload.extra).toBeUndefined()
    expect(payload.group_ids).toBeUndefined()
    expect(wrapper.emitted('updated')).toEqual([[account]])
    wrapper.unmount()
  })
})
