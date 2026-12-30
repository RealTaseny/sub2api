import { vi } from 'vitest'
import { remoteBrowserAPI, type RemoteBrowserSession } from '@/api/admin/remoteBrowser'

export function remoteSession(): RemoteBrowserSession {
  return {
    rb_session_id: 'remote',
    proxy_mode: 'proxy',
    proxy_label: 'Test (socks5h · US)',
    expires_at: Math.floor(Date.now() / 1000) + 600,
    ws_path: '/api/v1/admin/openai/remote-browser/sessions/remote/ws',
    viewport: { width: 1280, height: 800 }
  }
}

export const signInSession = {
  session_id: 'primary',
  local_callback_enabled: true,
  auth_url: 'https://auth.openai.com/authorize?state=opaque',
  redirect_uri: 'http://127.0.0.1:1455/auth/callback'
}

export const codexSession = {
  ...signInSession,
  session_id: 'codex',
  redirect_uri: 'http://localhost:1455/auth/callback'
}

export class BrowserSocket {
  static OPEN = 1
  static current: BrowserSocket
  readyState = 0
  binaryType = ''
  send = vi.fn()
  close = vi.fn()
  onopen?: () => void
  onclose?: () => void
  onmessage?: (event: { data: string | ArrayBuffer }) => void
  constructor(public url: URL, public protocols: string[]) {
    BrowserSocket.current = this
  }

  open() {
    this.readyState = BrowserSocket.OPEN
    this.onopen?.()
  }
  message(data: object) {
    this.onmessage?.({ data: data instanceof ArrayBuffer ? data : JSON.stringify(data) })
  }
  authorize(codex = false) {
    this.message({
      type: 'oauth_authorized',
      codex,
      chain_expires_at: codex ? undefined : Math.floor(Date.now() / 1000) + 60
    })
  }
  sent() {
    return this.send.mock.calls.map(([raw]) => JSON.parse(raw))
  }
}

export function mockRemoteBrowser() {
  localStorage.setItem('auth_token', 'test-admin')
  vi.stubGlobal('WebSocket', BrowserSocket)
  vi.spyOn(remoteBrowserAPI, 'getStatus').mockResolvedValue({
    enabled: true, available: true, max_sessions: 3, active_sessions: 0, chain_grace_seconds: 60
  })
  vi.spyOn(remoteBrowserAPI, 'createSession').mockImplementation(async () => remoteSession())
  vi.spyOn(remoteBrowserAPI, 'attachOAuth').mockImplementation(async () => remoteSession())
  vi.spyOn(remoteBrowserAPI, 'closeSession').mockResolvedValue(undefined)
}

export function resetRemoteBrowser() {
  localStorage.removeItem('auth_token')
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  vi.useRealTimers()
}
