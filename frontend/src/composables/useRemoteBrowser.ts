import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { extractApiErrorCode } from '@/utils/apiError'
import {
  connectRemoteBrowserWS,
  remoteBrowserAPI,
  type RemoteBrowserEvent,
  type RemoteBrowserFrame,
  type RemoteBrowserInput,
  type RemoteBrowserMeta,
  type RemoteBrowserSession,
  type RemoteBrowserViewport
} from '@/api/admin/remoteBrowser'

type State = 'idle' | 'starting' | 'connected' | 'authorizing' | 'awaiting_chain' | 'closed' | 'error'
type Problem = 'unavailable' | 'busy' | 'disconnected' | 'expired' | 'failed' | 'attachFailed' | 'displayFailed'

export function mapCanvasPoint(
  point: Pick<MouseEvent, 'clientX' | 'clientY'>,
  rect: DOMRect,
  viewport: RemoteBrowserViewport
) {
  const project = (pos: number, size: number, extent: number) =>
    Math.max(0, Math.min(extent - 1, Math.floor((pos * extent) / size)))
  return {
    x: project(point.clientX - rect.left, rect.width, viewport.width),
    y: project(point.clientY - rect.top, rect.height, viewport.height)
  }
}

function modifiers(event: MouseEvent | KeyboardEvent) {
  return Number(event.altKey) + 2 * Number(event.ctrlKey) + 4 * Number(event.metaKey) + 8 * Number(event.shiftKey)
}

// Keep an in-flight decode and at most one pending JPEG. A dropped frame
// still needs its acknowledgement to release the corresponding CDP slot.
function frameRenderer(canvas: { value: HTMLCanvasElement | null }, onError: () => void) {
  let pending: RemoteBrowserFrame | undefined
  let decoding = false
  let stopped = false
  async function draw(frame: RemoteBrowserFrame) {
    decoding = true
    let image: ImageBitmap | undefined
    try {
      image = await createImageBitmap(new Blob([frame.jpeg], { type: 'image/jpeg' }))
      const target = canvas.value
      if (!stopped && target) {
        const context = target.getContext('2d')
        if (!context) throw new Error('Canvas unavailable')
        context.drawImage(image, 0, 0, target.width, target.height)
      }
    } catch {
      if (!stopped) onError()
    } finally {
      image?.close()
      frame.acknowledge()
      decoding = false
      if (pending && !stopped) {
        const next = pending
        pending = undefined
        void draw(next)
      }
    }
  }
  return {
    enqueue(frame: RemoteBrowserFrame) {
      if (!decoding) return void draw(frame)
      pending?.acknowledge()
      pending = frame
    },
    stop() {
      stopped = true
      pending?.acknowledge()
      pending = undefined
    }
  }
}

export function useRemoteBrowser(onAuthorized: () => void, onChainExpired: () => void) {
  const state = ref<State>('idle')
  const problem = ref<Problem>()
  const session = shallowRef<RemoteBrowserSession>()
  const meta = shallowRef<RemoteBrowserMeta>()
  const canvas = shallowRef<HTMLCanvasElement | null>(null)
  const textTooLong = ref(false)
  const now = ref(Date.now())
  const chainExpiresAt = ref(0)
  const remaining = computed(() => Math.max(0, Math.ceil((session.value?.expires_at ?? 0) - now.value / 1000)))
  const chainRemaining = computed(() => Math.max(0, Math.ceil(chainExpiresAt.value - now.value / 1000)))
  const visible = computed(() => state.value !== 'idle' && state.value !== 'closed')
  let timer: ReturnType<typeof setInterval> | undefined
  let connection: ReturnType<typeof connectRemoteBrowserWS> | undefined
  let renderer: ReturnType<typeof frameRenderer> | undefined
  let generation = 0
  let codex = false
  let claimed = false

  function disconnect() {
    renderer?.stop()
    renderer = undefined
    connection?.close()
    connection = undefined
  }

  function close() {
    generation++
    clearInterval(timer)
    disconnect()
    const id = session.value?.rb_session_id
    session.value = undefined
    meta.value = undefined
    chainExpiresAt.value = 0
    state.value = 'closed'
    if (id) void remoteBrowserAPI.closeSession(id).catch(() => {})
  }
  onScopeDispose(close)

  function fail(reason: Problem) {
    disconnect()
    problem.value = reason
    state.value = 'error'
  }

  function tick() {
    now.value = Date.now()
    if (state.value === 'awaiting_chain') {
      if (!chainRemaining.value || !remaining.value) {
        close()
        onChainExpired()
      }
    } else if (session.value && !remaining.value && !claimed) {
      close()
      fail('expired')
    }
  }

  function onEvent(event: RemoteBrowserEvent) {
    if (claimed) return
    if (event.type === 'meta') {
      meta.value = event
    } else if (event.type === 'status') {
      if (event.status === 'ready') state.value = 'connected'
      if (event.status === 'authorizing') state.value = 'authorizing'
      if (event.status === 'error') fail('disconnected')
      if (event.status === 'closed') fail('expired')
    } else if (event.type === 'oauth_failed') {
      fail('failed')
    } else if (event.type === 'oauth_authorized' && event.codex === codex) {
      claimed = true
      state.value = 'authorizing'
      chainExpiresAt.value = event.chain_expires_at ?? 0
      onAuthorized()
    }
  }

  function connect() {
    const active = session.value
    if (!active || claimed) return
    disconnect()
    state.value = 'starting'
    problem.value = undefined
    meta.value = undefined
    renderer = frameRenderer(canvas, () => fail('displayFailed'))
    try {
      connection = connectRemoteBrowserWS(active.rb_session_id, {
        onOpen: () => { state.value = 'connected' },
        onClose: () => {
          disconnect()
          if (!claimed) fail('disconnected')
        },
        onFrame: renderer.enqueue,
        onEvent
      }, active.ws_path)
    } catch {
      fail('disconnected')
    }
  }

  async function start(sessionID: string, isCodex: boolean) {
    if (visible.value) return
    const request = ++generation
    codex = isCodex
    claimed = false
    state.value = 'starting'
    problem.value = undefined
    textTooLong.value = false
    try {
      const active = window.innerWidth < 640
        ? await remoteBrowserAPI.createSession(sessionID, { width: 800, height: 900 })
        : await remoteBrowserAPI.createSession(sessionID)
      if (request !== generation) {
        // Closing during Chromium startup must not leave an orphan profile.
        void remoteBrowserAPI.closeSession(active.rb_session_id).catch(() => {})
        return
      }
      session.value = active
      timer = setInterval(tick, 1000)
      tick()
      connect()
    } catch (error) {
      if (request !== generation) return
      const reason = extractApiErrorCode(error)
      if (reason === 'SIWC_INVALID_SESSION' || reason === 'SIWC_ACCOUNT_CHANGED') fail('failed')
      else fail((error as { status?: number })?.status === 429 ? 'busy' : 'unavailable')
    }
  }

  // Only offer reuse after the account has actually been saved.
  function awaitChain() {
    now.value = Date.now()
    if (!claimed || codex || !chainRemaining.value || !remaining.value) return false
    state.value = 'awaiting_chain'
    return true
  }

  async function attach(sessionID: string) {
    const active = session.value
    if (!active || state.value !== 'awaiting_chain') return
    codex = true
    claimed = false
    state.value = 'starting'
    meta.value = undefined
    chainExpiresAt.value = 0
    textTooLong.value = false
    try {
      const updated = await remoteBrowserAPI.attachOAuth(active.rb_session_id, sessionID)
      if (session.value !== active || claimed) return
      session.value = updated
      if (!connection) connect()
      else if (state.value === 'starting') state.value = 'connected'
    } catch {
      if (session.value === active && !claimed) fail('attachFailed')
    }
  }

  function send(input: RemoteBrowserInput) {
    if (state.value === 'connected') connection?.send(input)
  }

  let lastClick: { time: number; x: number; y: number; button: number } | undefined
  let clickCount = 1

  function pointer(event: PointerEvent | WheelEvent, action: 'move' | 'up' | 'down' | 'wheel') {
    const target = canvas.value
    if (!target || !session.value || state.value !== 'connected') return
    const rect = target.getBoundingClientRect()
    if (!rect.width || !rect.height) return
    const viewport = session.value.viewport
    const point = mapCanvasPoint(event, rect, viewport)
    if (action === 'down') {
      target.focus({ preventScroll: true })
      if ('pointerId' in event) target.setPointerCapture?.(event.pointerId)
      clickCount = lastClick && lastClick.button === event.button && event.timeStamp - lastClick.time < 450 &&
        Math.hypot(lastClick.x - point.x, lastClick.y - point.y) < 6 ? 2 : 1
      lastClick = clickCount === 2 ? undefined : { ...point, time: event.timeStamp, button: event.button }
    }
    const buttons = ['left', 'middle', 'right'] as const
    const mouse: RemoteBrowserInput = {
      type: 'mouse', action, ...point, buttons: event.buttons, modifiers: modifiers(event),
      button: action === 'down' || action === 'up' ? buttons[event.button] ?? 'none' : 'none',
      click_count: action === 'down' || action === 'up' ? clickCount : 0
    }
    if ('deltaY' in event) {
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.height : 1
      mouse.delta_x = event.deltaX * unit
      mouse.delta_y = event.deltaY * unit
    }
    send(mouse)
  }

  function key(event: KeyboardEvent) {
    // Let the browser dispatch paste so only the user's explicit clipboard
    // action exposes text. Never read the system clipboard programmatically.
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'v') return
    if (event.isComposing) return
    event.preventDefault()
    const action = event.type === 'keydown' ? 'down' : 'up'
    const printable = [...event.key].length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey
    send({
      type: 'key', action, key: event.key, code: event.code, key_code: event.keyCode,
      modifiers: modifiers(event), text: action === 'down' && printable ? event.key : undefined
    })
  }

  function insert(text: string) {
    if (!text || state.value !== 'connected') return false
    textTooLong.value = new TextEncoder().encode(text).byteLength > 8192
    if (textTooLong.value) return false
    send({ type: 'insert_text', text })
    return true
  }
  function paste(event: ClipboardEvent) {
    event.preventDefault()
    insert(event.clipboardData?.getData('text/plain') ?? '')
  }

  return {
    state, problem, session, meta, canvas, visible, remaining, chainRemaining, textTooLong,
    start, close, reconnect: connect, awaitChain, attach, send, pointer, key, insert, paste
  }
}
