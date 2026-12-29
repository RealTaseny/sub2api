import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import LoginView from '@/views/auth/LoginView.vue'

const { getPublicSettingsMock, pushMock, query, auth } = vi.hoisted(() => ({
  query: {} as { redirect?: string },
  auth: {
    isAdmin: false,
    login: vi.fn(),
    loginWithPasskey: vi.fn(),
    login2FA: vi.fn()
  },
  getPublicSettingsMock: vi.fn(),
  pushMock: vi.fn()
}))

const publicSettings = {
  registration_enabled: true,
  turnstile_enabled: false,
  turnstile_site_key: '',
  tencent_captcha_enabled: false,
  tencent_captcha_app_id: '',
  aliyun_captcha_enabled: false,
  aliyun_captcha_scene_id: '',
  aliyun_captcha_prefix: '',
  linuxdo_oauth_enabled: false,
  dingtalk_oauth_enabled: false,
  wechat_oauth_enabled: false,
  backend_mode_enabled: false,
  oidc_oauth_enabled: false,
  oidc_oauth_provider_name: 'OIDC',
  github_oauth_enabled: false,
  google_oauth_enabled: false,
  password_reset_enabled: false,
  passkey_enabled: false,
  login_agreement_enabled: false,
  login_agreement_documents: []
}

vi.mock('vue-router', () => ({
  useRouter: () => ({
    push: pushMock,
    currentRoute: { value: { query } }
  })
}))

vi.mock('vue-i18n', () => ({
  createI18n: () => ({
    global: {
      t: (key: string) => key
    }
  }),
  useI18n: () => ({
    t: (key: string) => key
  })
}))

vi.mock('@/stores', () => ({
  useAuthStore: () => auth,
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showWarning: vi.fn()
  })
}))

vi.mock('@/api/auth', () => ({
  buildOAuthLoginStartURL: vi.fn(),
  getPublicSettings: (...args: unknown[]) => getPublicSettingsMock(...args),
  isTotp2FARequired: (data?: { requires_2fa?: boolean }) => !!data?.requires_2fa,
  isWeChatWebOAuthEnabled: vi.fn(() => false),
  startOAuthLogin: vi.fn()
}))

function mountLogin() {
  return mount(LoginView, {
    global: {
      stubs: {
        AuthLayout: { template: '<div><slot /><slot name="footer" /></div>' },
        DingTalkOAuthSection: true,
        EmailOAuthButtons: true,
        Icon: true,
        LinuxDoOAuthSection: true,
        LoginAgreementPrompt: true,
        OidcOAuthSection: true,
        RouterLink: { template: '<a><slot /></a>' },
        TotpLoginModal: {
          template: `<button data-testid="challenge" @click="$emit('verify', '123456')">Verify</button>`,
          methods: { setVerifying: vi.fn(), setError: vi.fn() }
        },
        TurnstileWidget: true,
        WechatOAuthSection: true,
        transition: false
      }
    }
  })
}

describe('LoginView registration entry', () => {
  beforeEach(() => {
    getPublicSettingsMock.mockReset()
    pushMock.mockReset()
    getPublicSettingsMock.mockResolvedValue(publicSettings)
  })

  it('shows the registration entry when registration is enabled', async () => {
    const wrapper = mountLogin()
    await flushPromises()

    expect(wrapper.text()).toContain('auth.signUp')
  })

  it('hides the registration entry when registration is disabled', async () => {
    getPublicSettingsMock.mockResolvedValueOnce({
      ...publicSettings,
      registration_enabled: false
    })

    const wrapper = mountLogin()
    await flushPromises()

    expect(wrapper.text()).not.toContain('auth.signUp')
  })
})

describe('LoginView destination', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    delete query.redirect
    auth.isAdmin = false
    getPublicSettingsMock.mockResolvedValue(publicSettings)
  })

  afterEach(() => vi.unstubAllGlobals())

  it.each([
    { admin: true, redirect: '', expected: '/admin/dashboard' },
    { admin: false, redirect: '', expected: '/dashboard' },
    { admin: true, redirect: '/admin/accounts?group=3', expected: '/admin/accounts?group=3' }
  ])('honors the return path or chooses the role dashboard ($expected)', async ({ admin, redirect, expected }) => {
    query.redirect = redirect
    auth.login.mockImplementationOnce(async () => { auth.isAdmin = admin })
    const wrapper = mountLogin()
    await flushPromises()
    await wrapper.get('#email').setValue('user@example.com')
    await wrapper.get('#password').setValue('test-password')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(pushMock).toHaveBeenCalledWith(expected)
    wrapper.unmount()
  })

  it('waits for 2FA before choosing the administrator dashboard', async () => {
    auth.login.mockResolvedValueOnce({ requires_2fa: true, temp_token: 'challenge' })
    auth.login2FA.mockImplementationOnce(async () => { auth.isAdmin = true })
    const wrapper = mountLogin()
    await flushPromises()
    await wrapper.get('#email').setValue('user@example.com')
    await wrapper.get('#password').setValue('test-password')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(pushMock).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="challenge"]').trigger('click')
    await flushPromises()
    expect(pushMock).toHaveBeenCalledWith('/admin/dashboard')
    wrapper.unmount()
  })

  it('uses the administrator dashboard after a passkey sign-in', async () => {
    vi.stubGlobal('PublicKeyCredential', class {})
    getPublicSettingsMock.mockResolvedValueOnce({ ...publicSettings, passkey_enabled: true })
    auth.loginWithPasskey.mockImplementationOnce(async () => { auth.isAdmin = true })
    const wrapper = mountLogin()
    await flushPromises()
    const passkey = wrapper.findAll('button').find(button => button.text().includes('auth.passkeySignIn'))
    expect(passkey).toBeDefined()
    await passkey?.trigger('click')
    await flushPromises()
    expect(pushMock).toHaveBeenCalledWith('/admin/dashboard')
    wrapper.unmount()
  })
})
