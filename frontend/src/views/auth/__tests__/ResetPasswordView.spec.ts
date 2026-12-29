import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import ResetPasswordView from '../ResetPasswordView.vue'

const { route, resetPassword, showError } = vi.hoisted(() => ({
  route: { query: {} as Record<string, unknown> },
  resetPassword: vi.fn(),
  showError: vi.fn()
}))

vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/auth', () => ({ resetPassword }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('@/components/layout', () => ({
  AuthLayout: { template: '<main><slot /><slot name="footer" /></main>' }
}))

enableAutoUnmount(afterEach)

function mountReset() {
  return mount(ResetPasswordView, {
    global: { stubs: { Icon: true, RouterLink: RouterLinkStub } }
  })
}

describe('Password reset', () => {
  beforeEach(() => {
    resetPassword.mockReset()
    showError.mockReset()
    route.query = { email: 'someone@example.com', token: 'sample-token' }
  })

  it.each([undefined, '', ['ambiguous', 'value']])('offers a new reset link when the token is missing or invalid (%s)', (token) => {
    route.query.token = token
    const view = mountReset()
    expect(view.find('form').exists()).toBe(false)
    expect(view.get('h1').text()).toBe('auth.invalidResetLink')
    expect(view.getComponent(RouterLinkStub).props('to')).toBe('/forgot-password')
    expect(showError).not.toHaveBeenCalled()
  })

  it('does not submit an expired token again', async () => {
    resetPassword.mockRejectedValueOnce({ code: 400, reason: 'INVALID_RESET_TOKEN' })
    const view = mountReset()
    await view.get('#password').setValue('sample-password')
    await view.get('#confirmPassword').setValue('sample-password')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(resetPassword).toHaveBeenCalledOnce()
    expect(view.find('form').exists()).toBe(false)
    expect(view.get('h1').text()).toBe('auth.invalidResetLink')
    expect(showError).not.toHaveBeenCalled()
  })

  it('keeps the linked account read-only and provides a single sign-in action on success', async () => {
    resetPassword.mockResolvedValueOnce({})
    const view = mountReset()
    expect(view.get<HTMLInputElement>('#email').element.readOnly).toBe(true)
    await view.get('#password').setValue('sample-password')
    await view.get('#confirmPassword').setValue('sample-password')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(resetPassword).toHaveBeenCalledWith({ ...route.query, new_password: 'sample-password' })
    expect(view.get('h1').text()).toBe('auth.passwordResetSuccess')
    expect(view.findAllComponents(RouterLinkStub)).toHaveLength(1)
    expect(view.getComponent(RouterLinkStub).props('to')).toBe('/login')
  })
})
