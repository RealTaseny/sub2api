import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import type { Account } from '@/types'
import ReAuthAccountModal from '../ReAuthAccountModal.vue'

const api = vi.hoisted(() => ({ start: vi.fn(), reauthorize: vi.fn() }))
vi.mock('@/api/admin/remoteBrowser', () => ({ remoteBrowserAPI: { getStatus: async () => ({ enabled: false }) } }))
vi.mock('@/api/admin/siwc', () => ({ siwcAPI: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))

const account = {
  id: 42,
  name: 'Primary',
  credentials: { siwc_state: 'consent_required', email: 'account@example.org' }
} as Account
const redirect = 'http://127.0.0.1:1455/auth/callback'
const render = () =>
  mount(ReAuthAccountModal, {
    props: { show: true, account },
    global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' }, Icon: true } }
  })

describe('SIWC consent and returning sign-in', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    api.start.mockImplementation(async ({ consent }) => ({
      session_id: consent ? 'explicit' : 'implicit',
      auth_url:
        'https://auth.openai.com/api/accounts/authorize?client_id=issued&state=' +
        (consent ? 'initial' : 'new'),
      redirect_uri: redirect,
      local_callback_enabled: false
    }))
  })

  it('requests consent for an account missing direct scope', async () => {
    const wrapper = render()
    await flushPromises()
    expect(api.start).toHaveBeenCalledWith({ account_id: 42, consent: true }, expect.any(AbortSignal))
    expect(wrapper.get<HTMLInputElement>('input[type=checkbox]').element.checked).toBe(true)
    api.reauthorize.mockResolvedValue({ ...account, credentials: { siwc_state: 'ready' } })
    await wrapper.get('#siwc-callback').setValue(redirect + '?code=code&state=initial')
    await wrapper.get('#siwc-callback-form').trigger('submit')
    await flushPromises()
    expect(api.reauthorize).toHaveBeenCalledWith(42, 'explicit', { code: 'code', state: 'initial' })
    expect(wrapper.emitted('reauthorized')?.[0][0]).toMatchObject({
      id: 42,
      credentials: { siwc_state: 'ready' }
    })
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('starts a fresh session on consent changes and rejects a callback from the previous flow', async () => {
    const wrapper = render()
    await flushPromises()
    const original = redirect + '?code=code&state=initial'
    await wrapper.get('#siwc-callback').setValue(original)
    await wrapper.get('input[type=checkbox]').setValue(false)
    await flushPromises()
    expect(api.start).toHaveBeenLastCalledWith({ account_id: 42, consent: false }, expect.any(AbortSignal))
    expect(wrapper.get<HTMLTextAreaElement>('#siwc-callback').element.value).toBe('')
    await wrapper.get('#siwc-callback').setValue(original)
    await wrapper.get('#siwc-callback-form').trigger('submit')
    expect(api.reauthorize).not.toHaveBeenCalled()
    expect(wrapper.get('[role=alert]').text()).toBe('siwc.invalidCallback')
    wrapper.unmount()
  })
})
