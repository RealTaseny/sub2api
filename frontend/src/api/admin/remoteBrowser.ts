import { apiClient, buildGatewayUrl } from '../client'

const base = '/admin/openai/remote-browser'

export interface RemoteBrowserStatus {
  enabled: boolean
  available: boolean
  active_sessions: number
  max_sessions: number
  chain_grace_seconds: number
}

export interface RemoteBrowserViewport {
  width: number
  height: number
}

export interface RemoteBrowserSession {
  rb_session_id: string
  proxy_mode: 'proxy' | 'direct'
  proxy_label: string
  expires_at: number
  ws_path: string
  viewport: RemoteBrowserViewport
}

export interface RemoteBrowserMeta extends Pick<RemoteBrowserSession, 'proxy_mode' | 'proxy_label'> {
  type: 'meta'
  url: string
  title: string
  https: boolean
  popups: number
}

export type RemoteBrowserEvent =
  | RemoteBrowserMeta
  | { type: 'status'; status: 'starting' | 'ready' | 'authorizing' | 'awaiting_chain' | 'closed' | 'error' }
  | { type: 'oauth_authorized'; codex: boolean; chain_expires_at?: number }
  | { type: 'oauth_failed' }
  | { type: 'pong' }

type MouseButton = 'none' | 'left' | 'middle' | 'right'

export type RemoteBrowserInput =
  | {
    type: 'mouse'
    action: 'move' | 'down' | 'up' | 'wheel'
    x: number
    y: number
    button?: MouseButton
    buttons: number
    modifiers: number
    click_count?: number
    delta_x?: number
    delta_y?: number
  }
  | {
    type: 'key'
    action: 'down' | 'up' | 'char'
    key: string
    code: string
    key_code: number
    modifiers: number
    text?: string
  }
  | { type: 'insert_text'; text: string }
  | { type: 'nav'; action: 'back' | 'forward' | 'reload' }
  | { type: 'resize'; width: number; height: number }
  | { type: 'frame_ack'; frame_seq: number }
  | { type: 'ping' }

export interface RemoteBrowserFrame {
  jpeg: ArrayBuffer
  acknowledge(): void
}

interface RemoteBrowserCallbacks {
  onOpen(): void
  onClose(): void
  onEvent(event: RemoteBrowserEvent): void
  onFrame(frame: RemoteBrowserFrame): void
}

export const remoteBrowserAPI = {
  async getStatus(signal?: AbortSignal) {
    const { data } = await apiClient.get<RemoteBrowserStatus>(base + '/status', { signal })
    return data
  },
  async createSession(sessionID: string, viewport?: RemoteBrowserViewport) {
    const { data } = await apiClient.post<RemoteBrowserSession>(base + '/sessions', {
      session_id: sessionID,
      viewport
    })
    return data
  },
  async attachOAuth(rbSessionID: string, sessionID: string) {
    const { data } = await apiClient.post<RemoteBrowserSession>(
      base + '/sessions/' + encodeURIComponent(rbSessionID) + '/attach-oauth',
      { codex_session_id: sessionID }
    )
    return data
  },
  async closeSession(rbSessionID: string) {
    await apiClient.delete(base + '/sessions/' + encodeURIComponent(rbSessionID))
  }
}

export function parseRemoteBrowserFrame(data: ArrayBuffer) {
  if (data.byteLength <= 5) return null
  const header = new DataView(data)
  if (header.getUint8(0) !== 0x01) return null
  return { sequence: header.getUint32(1), jpeg: data.slice(5) }
}

export function connectRemoteBrowserWS(
  rbSessionID: string,
  callbacks: RemoteBrowserCallbacks,
  path?: string
) {
  const expectedPath = '/api/v1' + base + '/sessions/' + encodeURIComponent(rbSessionID) + '/ws'
  if (path && path !== expectedPath) throw new Error('Invalid remote browser WebSocket path')

  const wsBaseURL = import.meta.env.VITE_WS_BASE_URL
  const url = wsBaseURL
    ? new URL(expectedPath, window.location.protocol + '//' + wsBaseURL)
    : new URL(buildGatewayUrl(expectedPath), window.location.origin)
  url.protocol = url.protocol === 'https:' || window.location.protocol === 'https:' ? 'wss:' : 'ws:'

  const token = localStorage.getItem('auth_token')?.trim()
  if (!token) throw new Error('Missing administrator token')

  const socket = new WebSocket(url, ['sub2api-admin', `jwt.${token}`])
  socket.binaryType = 'arraybuffer'
  let disconnected = false

  function send(input: RemoteBrowserInput) {
    if (!disconnected && socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(input))
  }

  function disconnect() {
    if (disconnected) return
    disconnected = true
    socket.close()
    callbacks.onClose()
  }

  socket.onopen = () => {
    if (!disconnected) callbacks.onOpen()
  }
  socket.onclose = disconnect
  socket.onerror = disconnect
  socket.onmessage = ({ data }) => {
    if (disconnected) return
    if (data instanceof ArrayBuffer) {
      const frame = parseRemoteBrowserFrame(data)
      if (!frame) return
      let acknowledged = false
      callbacks.onFrame({
        jpeg: frame.jpeg,
        acknowledge() {
          if (acknowledged) return
          acknowledged = true
          send({ type: 'frame_ack', frame_seq: frame.sequence })
        }
      })
    } else if (typeof data === 'string') {
      let message: RemoteBrowserEvent | null
      try {
        message = JSON.parse(data)
      } catch {
        return
      }
      if (message?.type) callbacks.onEvent(message)
    }
  }

  return {
    send,
    close() {
      if (disconnected) return
      disconnected = true
      socket.close()
    }
  }
}
