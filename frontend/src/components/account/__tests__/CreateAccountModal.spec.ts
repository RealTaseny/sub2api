import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import CreateAccountModal from '../CreateAccountModal.vue'

const api = vi.hoisted(() => ({ importAccount: vi.fn(), start: vi.fn(), create: vi.fn() }))
vi.mock('@/api/admin/siwc', () => ({ siwcAPI: api }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({ isCurrentStep: () => false }) }))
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

const mountDialog = () =>
  mount(CreateAccountModal, { props: { show: true, groups: [], proxies: [] }, global })

async function chooseFile(data: string) {
  const wrapper = mountDialog()
  await wrapper.findAll('[aria-pressed]')[1].trigger('click')
  const input = wrapper.get('input[type=file]')
  Object.defineProperty(input.element, 'files', {
    value: [{ name: 'credentials.json', text: async () => data }]
  })
  await input.trigger('change')
  await wrapper.get('[data-tour=account-form-name]').setValue('Import')
  await wrapper.get('#account-metadata-form').trigger('submit')
  await flushPromises()
  return wrapper
}

describe('SIWC account creation', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    api.importAccount.mockResolvedValue({ id: 10 })
  })

  it('can open directly on credentials and offers a separate backup import', async () => {
    const wrapper = mount(CreateAccountModal, {
      props: { show: true, groups: [], proxies: [], initialMethod: 'importFile' },
      global
    })
    expect(wrapper.find('#siwc-import').exists()).toBe(true)
    await wrapper.findAll('button').find(button => button.text() === 'siwc.importBackup')!.trigger('click')
    expect(wrapper.emitted('backup')).toHaveLength(1)
    expect(api.importAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([
    { client_id: 'client', refresh_token: 'secret' },
    {
      version: 2,
      ext_agent_host_id: 'remote',
      account: {
        client_id: 'client',
        refresh_token: 'secret',
        access_token: 'forged',
        subject: 'forged',
        email: 'forged'
      }
    }
  ])('imports only client ID, refresh token, and form metadata', async (data) => {
    const wrapper = await chooseFile(JSON.stringify(data))
    expect(api.importAccount).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Import' }),
      'client',
      'secret',
      expect.any(Function)
    )
    expect(JSON.stringify(api.importAccount.mock.calls)).not.toMatch(
      /forged|remote|access_token|ext_agent_host_id/
    )
    expect(wrapper.emitted('created')).toEqual([[{ id: 10 }]])
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it.each(['bad json', '{}', '{"client_id":"client"}', '{"client_id":"  ","refresh_token":"secret"}'])(
    'rejects invalid input locally: %s',
    async (input) => {
      const wrapper = await chooseFile(input)
      expect(api.importAccount).not.toHaveBeenCalled()
      expect(wrapper.get('[role=alert]').text()).toBe('siwc.invalidFile')
      expect(wrapper.emitted('created')).toBeUndefined()
      wrapper.unmount()
    }
  )

  it('does not keep the chosen file on reopening the dialog', async () => {
    const wrapper = await chooseFile('{}')
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await wrapper.findAll('[aria-pressed]')[1].trigger('click')
    expect(wrapper.text()).not.toContain('credentials.json')
    expect(wrapper.get('[data-tour=account-form-submit]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('completes a remote login using the callback URL and the original metadata', async () => {
    const url = 'https://auth.openai.com/api/accounts/authorize?state=state'
    const redirect = 'http://127.0.0.1:1455/auth/callback'
    api.start.mockResolvedValue({
      auth_url: url,
      redirect_uri: redirect,
      session_id: 'session',
      local_callback_enabled: false
    })
    api.create.mockResolvedValue({ id: 12 })
    const wrapper = mountDialog()
    await wrapper.get('[data-tour=account-form-name]').setValue('Primary')
    await wrapper.get('#account-metadata-form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('a').attributes('href')).toBe(url)
    await wrapper.get('#siwc-callback').setValue(redirect + '?code=code&state=state&client_id=issued')
    await wrapper.get('#siwc-callback-form').trigger('submit')
    await flushPromises()
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining({ name: 'Primary' }), 'session', {
      code: 'code',
      client_id: 'issued',
      state: 'state'
    })
    expect(wrapper.emitted('created')).toEqual([[{ id: 12 }]])
    wrapper.unmount()
  })
})
