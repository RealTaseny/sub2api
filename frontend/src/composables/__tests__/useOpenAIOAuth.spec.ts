import { effectScope } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { parseSIWCCallback, useOpenAIOAuth } from '../useOpenAIOAuth'

const api = vi.hoisted(() => ({
  start: vi.fn(),
  startCodex: vi.fn(),
  completeCodex: vi.fn(),
  create: vi.fn(),
  reauthorize: vi.fn(),
  status: vi.fn()
}))
vi.mock('@/api/admin/siwc', () => ({ siwcAPI: api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const redirect = 'http://127.0.0.1:1455/auth/callback'
const session = {
  auth_url: 'https://auth.openai.com/api/accounts/authorize?state=opaque',
  session_id: 'session',
  redirect_uri: redirect,
  local_callback_enabled: false
}
const callback = redirect + '?code=some%2Bcode&state=opaque'
const registration = callback + '&client_id=issued'
const account = { id: 42 }

describe('manual SIWC callback', () => {
  it('parses only exchange parameters and preserves an explicit issuer', () => {
    expect(
      parseSIWCCallback(registration + '&iss=https%3A%2F%2Fauth.openai.com&access_token=ignore', session)
    ).toEqual({ code: 'some+code', state: 'opaque', client_id: 'issued', iss: 'https://auth.openai.com' })
  })
  it.each([
    'some+code',
    redirect + '?state=opaque',
    redirect + '?code=abc',
    redirect + '?state=old&code=abc',
    registration.replace('127.0.0.1', 'example.org'),
    registration.replace('1455', '8080'),
    registration.replace('/auth/', '/alt/'),
    registration + '&error=access_denied',
    registration + '&code=another',
    registration + '&state=opaque',
    registration + '&client_id=another',
    registration + '&iss=https%3A%2F%2Fexample.org'
  ])('rejects an ambiguous or unrelated callback %s', (input) => {
    expect(parseSIWCCallback(input, session)).toBeNull()
  })
})

describe('SIWC authorization session', () => {
  let scope: ReturnType<typeof effectScope>
  let oauth: ReturnType<typeof useOpenAIOAuth>
  const saved = vi.fn()
  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    api.start.mockResolvedValue(session)
    api.create.mockResolvedValue(account)
    api.reauthorize.mockResolvedValue(account)
    scope = effectScope()
    oauth = scope.run(() => useOpenAIOAuth(saved))!
  })
  afterEach(() => {
    scope.stop()
    vi.useRealTimers()
  })

  it('binds the proxy to a new registration and never exchanges a bare authorization code', async () => {
    const details = { name: 'New', proxy_id: 7 }
    await oauth.start(details)
    expect(api.start).toHaveBeenCalledWith({ proxy_id: 7, consent: false }, expect.any(AbortSignal))
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.status).not.toHaveBeenCalled()
    await oauth.paste(callback)
    expect(oauth.error.value).toBe('siwc.invalidCallback')
    expect(api.create).not.toHaveBeenCalled()
    await Promise.all([oauth.paste(registration), oauth.paste(registration)])
    expect(api.create).toHaveBeenCalledTimes(1)
    expect(api.create).toHaveBeenCalledWith(details, 'session', {
      code: 'some+code',
      state: 'opaque',
      client_id: 'issued'
    })
    expect(saved).toHaveBeenCalledWith(account)
    expect(oauth.session.value).toBeNull()
  })

  it('uses the Codex loopback and never completes it as a primary reauthorization', async () => {
    const secondary = scope.run(() => useOpenAIOAuth(saved, true))!
    api.startCodex.mockResolvedValue({ ...session, redirect_uri: redirect.replace('127.0.0.1', 'localhost') })
    api.completeCodex.mockResolvedValue(account)
    await secondary.start({}, 42)
    expect(api.startCodex).toHaveBeenCalledWith(42, expect.any(AbortSignal))
    await secondary.paste(callback)
    expect(secondary.error.value).toBe('siwc.invalidCallback')
    await secondary.paste(callback.replace('127.0.0.1', 'localhost'))
    expect(api.completeCodex).toHaveBeenCalledWith(42, 'session', { code: 'some+code', state: 'opaque' })
    expect(api.reauthorize).not.toHaveBeenCalled()
    expect(saved).toHaveBeenCalledWith(account)
  })

  it('requests consent for the bound account and allows its existing client ID to be implicit', async () => {
    await oauth.start({}, 42, true)
    expect(api.start).toHaveBeenCalledWith({ account_id: 42, consent: true }, expect.any(AbortSignal))
    await oauth.paste(callback)
    expect(api.reauthorize).toHaveBeenCalledWith(42, 'session', { code: 'some+code', state: 'opaque' })
    expect(api.create).not.toHaveBeenCalled()
    expect(saved).toHaveBeenCalledWith(account)
  })

  it('requires an issued client ID on the first login of a migrated account', async () => {
    api.start.mockResolvedValue({
      ...session,
      auth_url: session.auth_url + '&client_id=dynamic_agent_client'
    })
    await oauth.start({}, 42)
    await oauth.paste(callback)
    await oauth.paste(callback + '&client_id=dynamic_agent_client')
    expect(oauth.error.value).toBe('siwc.invalidCallback')
    expect(api.reauthorize).not.toHaveBeenCalled()
    await oauth.paste(registration)
    expect(api.reauthorize).toHaveBeenCalledWith(42, 'session', {
      code: 'some+code',
      state: 'opaque',
      client_id: 'issued'
    })
  })

  it('does not consume a returning session if the pasted client ID belongs to another account', async () => {
    api.start.mockResolvedValue({ ...session, auth_url: session.auth_url + '&client_id=existing' })
    await oauth.start({}, 42)
    await oauth.paste(registration)
    expect(api.reauthorize).not.toHaveBeenCalled()
    await oauth.paste(callback)
    expect(api.reauthorize).toHaveBeenCalledTimes(1)
  })

  it.each([
    'https://example.org/auth/callback',
    'http://127.0.0.1:1455/auth/other',
    'http://user@127.0.0.1:1455/auth/callback'
  ])('does not accept an unrelated callback route %s', async (redirect_uri) => {
    api.start.mockResolvedValue({ ...session, redirect_uri })
    await oauth.start({})
    expect(oauth.session.value).toBeNull()
  })

  it('claims only the server session once an automatic callback is authorized', async () => {
    api.start.mockResolvedValue({ ...session, local_callback_enabled: true })
    api.status.mockResolvedValueOnce('pending').mockResolvedValueOnce('authorized')
    await oauth.start({ name: 'Local' })
    await vi.advanceTimersByTimeAsync(6000)
    expect(api.status).toHaveBeenCalledTimes(2)
    expect(api.create).toHaveBeenCalledWith({ name: 'Local' }, 'session', undefined)
    expect(saved).toHaveBeenCalledTimes(1)
  })

  it('lets an administrator resume an interrupted callback check without losing the grant', async () => {
    api.start.mockResolvedValue({ ...session, local_callback_enabled: true })
    api.status.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce('authorized')
    await oauth.start({})
    await vi.advanceTimersByTimeAsync(4500)
    expect(oauth.pollingInterrupted.value).toBe(true)
    expect(api.status).toHaveBeenCalledTimes(1)
    oauth.resumePolling()
    oauth.resumePolling()
    await vi.advanceTimersByTimeAsync(4500)
    expect(api.start).toHaveBeenCalledTimes(1)
    expect(api.status).toHaveBeenCalledTimes(2)
    expect(api.create).toHaveBeenCalledWith({}, 'session', undefined)
    expect(saved).toHaveBeenCalledTimes(1)
    expect(oauth.pollingInterrupted.value).toBe(false)
  })

  it.each(['failed', 'expired'])('stops polling after %s without submitting credentials', async (status) => {
    api.start.mockResolvedValue({ ...session, local_callback_enabled: true })
    api.status.mockResolvedValue(status)
    await oauth.start({})
    await vi.advanceTimersByTimeAsync(6000)
    expect(api.status).toHaveBeenCalledTimes(1)
    expect(oauth.error.value).toBe('siwc.' + status)
    expect(oauth.session.value).toBeNull()
    expect(api.create).not.toHaveBeenCalled()
  })

  it('ignores late callbacks after the modal is closed', async () => {
    let resolve!: (status: string) => void
    api.status.mockReturnValue(
      new Promise((done) => {
        resolve = done
      })
    )
    api.start.mockResolvedValue({ ...session, local_callback_enabled: true })
    await oauth.start({})
    await vi.advanceTimersByTimeAsync(1500)
    scope.stop()
    expect(api.status.mock.calls[0][1].aborted).toBe(true)
    resolve('authorized')
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.create).not.toHaveBeenCalled()
    expect(saved).not.toHaveBeenCalled()
  })

  it('ignores polling responses that race with a pasted callback', async () => {
    let resolve!: (status: string) => void
    api.status.mockReturnValue(
      new Promise((done) => {
        resolve = done
      })
    )
    api.start.mockResolvedValue({ ...session, local_callback_enabled: true })
    await oauth.start({})
    await vi.advanceTimersByTimeAsync(1500)
    await oauth.paste(registration)
    resolve('authorized')
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.create).toHaveBeenCalledTimes(1)
    expect(saved).toHaveBeenCalledTimes(1)
  })

  it('does not expose a link on an untrusted origin', async () => {
    api.start.mockResolvedValue({ ...session, auth_url: 'https://auth.openai.com.example.com/?state=opaque' })
    await oauth.start({})
    expect(oauth.session.value).toBeNull()
    expect(oauth.error.value).toBe('siwc.failed')
  })
})
