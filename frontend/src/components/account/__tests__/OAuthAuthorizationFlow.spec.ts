import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { remoteBrowserAPI } from '@/api/admin/remoteBrowser'
import { BrowserSocket, codexSession, mockRemoteBrowser, remoteSession, resetRemoteBrowser, signInSession } from '@/__tests__/remoteBrowser'
import type { Account } from '@/types'
import ReAuthAccountModal from '@/components/admin/account/ReAuthAccountModal.vue'
import OAuthAuthorizationFlow from '../OAuthAuthorizationFlow.vue'

const api = vi.hoisted(() => ({
  start: vi.fn(), create: vi.fn(), status: vi.fn(), reauthorize: vi.fn(),
  startCodex: vi.fn(), completeCodex: vi.fn()
}))
vi.mock('@/api/admin/siwc', () => ({ siwcAPI: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({ t: (key: string) => key })
}))

const global = { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' }, Icon: true } }
const account = { id: 27, name: 'Example', proxy_id: 11 } as Account
const linked = { ...account, credentials: { codex_state: 'ready' } }

describe('OAuth remote browser entry and fallback', () => {
  let wrapper: VueWrapper
  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    mockRemoteBrowser()
    api.start.mockResolvedValue(signInSession)
    api.status.mockResolvedValue('pending')
    api.create.mockResolvedValue(account)
    api.reauthorize.mockResolvedValue(account)
    api.startCodex.mockResolvedValue(codexSession)
    api.completeCodex.mockResolvedValue(linked)
  })
  afterEach(() => {
    wrapper?.unmount()
    resetRemoteBrowser()
  })

  async function render() {
    wrapper = mount(OAuthAuthorizationFlow, { props: { metadata: { name: 'New', proxy_id: 11 } }, global })
    await flushPromises()
  }

  async function click(text: string) {
    const root = document.body.querySelector('.modal-overlay') ? new DOMWrapper(document.body) : wrapper
    const button = root.findAll('button').find(button => button.text() === text)
    expect(button, text).toBeDefined()
    await button!.trigger('click')
    await flushPromises()
  }

  async function open() {
    await click('remoteBrowser.loginProxy')
    const ws = BrowserSocket.current
    ws.open()
    await flushPromises()
    return ws
  }

  it.each(['disabled', 'offline', 'unreachable'])('preserves the original manual flow when %s', async mode => {
    if (mode === 'unreachable') vi.mocked(remoteBrowserAPI.getStatus).mockRejectedValue(new Error('unavailable'))
    else vi.mocked(remoteBrowserAPI.getStatus).mockResolvedValue({
      enabled: mode === 'offline', available: false, max_sessions: 3, active_sessions: 0, chain_grace_seconds: 60
    })
    await render()
    expect(wrapper.text()).not.toContain('remoteBrowser.login')
    expect(wrapper.text().includes('remoteBrowser.offline')).toBe(mode === 'offline')
    expect(wrapper.get('a').attributes('href')).toBe(signInSession.auth_url)
    expect(wrapper.get('a').classes()).toContain('btn-primary')
    await wrapper.get('#siwc-callback').setValue(signInSession.redirect_uri + '?state=opaque&code=local&client_id=new')
    await wrapper.get('#siwc-callback-form').trigger('submit')
    await flushPromises()
    expect(api.create).toHaveBeenCalledOnce()
    expect(wrapper.emitted('saved')).toEqual([[account]])
    expect(remoteBrowserAPI.createSession).not.toHaveBeenCalled()
  })

  it('offers remote sign-in first and keeps the address read-only without query or fragment', async () => {
    await render()
    expect(wrapper.get('button').classes()).toContain('btn-primary')
    expect(wrapper.get('a').classes()).toContain('btn-secondary')
    const ws = await open()
    expect(remoteBrowserAPI.createSession).toHaveBeenCalledWith('primary')
    ws.message({ type: 'meta', url: 'https://example.test/authorize?code=private#secret', https: true, popups: 1 })
    await flushPromises()
    expect(wrapper.text()).toContain('https://example.test/authorize')
    expect(wrapper.text()).toContain('remoteBrowser.popup')
    expect(wrapper.html()).not.toMatch(/private|secret/)
    const input = wrapper.get('form[autocomplete=off] input')
    expect(input.attributes('type')).toBe('password')
    await input.setValue('中文 123456')
    await wrapper.get('form[autocomplete=off]').trigger('submit')
    expect(ws.sent()).toEqual([{ type: 'insert_text', text: '中文 123456' }])
    expect((input.element as HTMLInputElement).value).toBe('')
    await wrapper.get('[aria-label="remoteBrowser.reload"]').trigger('click')
    expect(ws.sent()[1]).toEqual({ type: 'nav', action: 'reload' })
  })

  it('warns about a direct connection and restores callback polling on manual fallback', async () => {
    vi.mocked(remoteBrowserAPI.createSession).mockResolvedValue({ ...remoteSession(), proxy_mode: 'direct', proxy_label: '' })
    await render()
    const ws = await open()
    expect(wrapper.get('[role=alert]').text()).toBe('remoteBrowser.direct')
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.status).not.toHaveBeenCalled()
    ws.onclose?.()
    await flushPromises()
    expect(wrapper.text()).toContain('remoteBrowser.reconnect')
    await click('remoteBrowser.manual')
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledWith('remote')
    expect(wrapper.get('a').attributes('href')).toBe(signInSession.auth_url)
    api.status.mockResolvedValue('authorized')
    await vi.advanceTimersByTimeAsync(1500)
    expect(api.create).toHaveBeenCalledWith({ name: 'New', proxy_id: 11 }, 'primary', undefined)
    expect(wrapper.emitted('saved')).toEqual([[account]])
  })

  it('discards a stale local poll, claims a replay only once, and defers closing until dismissed', async () => {
    let resolve!: (status: string) => void
    api.status.mockImplementation(() => new Promise(done => { resolve = done }))
    await render()
    await vi.advanceTimersByTimeAsync(1500)
    const ws = await open()
    expect(api.status.mock.calls[0][1].aborted).toBe(true)
    resolve('authorized')
    await flushPromises()
    expect(api.create).not.toHaveBeenCalled()
    ws.authorize()
    ws.authorize()
    await flushPromises()
    expect(api.create).toHaveBeenCalledOnce()
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect(wrapper.emitted('chainReady')).toEqual([[account]])
    await click('remoteBrowser.finish')
    expect(wrapper.emitted('saved')).toEqual([[account]])
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledOnce()
  })

  it('creates a fresh manual link after a rejected remote authorization', async () => {
    await render()
    const ws = await open()
    ws.message({ type: 'oauth_failed' })
    await flushPromises()
    expect(wrapper.text()).toContain('remoteBrowser.failed')
    await click('remoteBrowser.manual')
    expect(api.start).toHaveBeenCalledTimes(2)
    expect(api.create).not.toHaveBeenCalled()
  })

  it('offers a new link when the worker rejects an expired sign-in session', async () => {
    vi.mocked(remoteBrowserAPI.createSession).mockRejectedValue({ reason: 'SIWC_INVALID_SESSION' })
    await render()
    await click('remoteBrowser.loginProxy')
    expect(wrapper.text()).toContain('remoteBrowser.failed')
    await click('remoteBrowser.manual')
    expect(api.start).toHaveBeenCalledTimes(2)
  })

  it('shows a nonblocking hint when a configured browser status request fails', async () => {
    vi.mocked(remoteBrowserAPI.getStatus).mockRejectedValue(new Error('offline'))
    api.start.mockResolvedValue({ ...signInSession, remote_browser_enabled: true })
    await render()
    expect(wrapper.text()).toContain('remoteBrowser.offline')
    expect(wrapper.get('a').attributes('href')).toBe(signInSession.auth_url)
  })

  it('keeps the existing link usable when worker capacity runs out', async () => {
    vi.mocked(remoteBrowserAPI.createSession).mockRejectedValue({ status: 429 })
    await render()
    await click('remoteBrowser.loginProxy')
    expect(wrapper.text()).toContain('remoteBrowser.busy')
    await click('remoteBrowser.manual')
    expect(wrapper.get('a').attributes('href')).toBe(signInSession.auth_url)
    expect(api.start).toHaveBeenCalledOnce()
  })

  it('reuses the saved account for Codex after SIWC reauthorization and reports one final update', async () => {
    wrapper = mount(ReAuthAccountModal, { props: { show: true, account }, global: { stubs: { Icon: true } } })
    await flushPromises()
    const ws = await open()
    ws.authorize()
    await flushPromises()
    expect(api.reauthorize).toHaveBeenCalledWith(27, 'primary', undefined)
    expect(document.body.textContent).toContain('remoteBrowser.renewed')
    expect(wrapper.emitted('close')).toBeUndefined()
    await click('remoteBrowser.continue')
    expect(api.startCodex).toHaveBeenCalledWith(27, expect.any(AbortSignal))
    expect(remoteBrowserAPI.attachOAuth).toHaveBeenCalledWith('remote', 'codex')
    ws.authorize()
    ws.authorize(true)
    await flushPromises()
    expect(api.completeCodex).toHaveBeenCalledOnce()
    expect(api.completeCodex).toHaveBeenCalledWith(27, 'codex', undefined)
    expect(wrapper.emitted('reauthorized')).toEqual([[linked]])
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledOnce()
  })

  it('binds or rebinds Codex directly without an SIWC claim or reuse prompt', async () => {
    wrapper = mount(ReAuthAccountModal, { props: { show: true, account, codex: true }, global })
    await flushPromises()
    const ws = await open()
    expect(remoteBrowserAPI.createSession).toHaveBeenCalledWith('codex')
    ws.authorize(true)
    await flushPromises()
    expect(api.completeCodex).toHaveBeenCalledWith(27, 'codex', undefined)
    expect(api.reauthorize).not.toHaveBeenCalled()
    expect(wrapper.emitted('reauthorized')).toEqual([[linked]])
    expect(wrapper.text()).not.toContain('remoteBrowser.continue')
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledOnce()
  })
})
