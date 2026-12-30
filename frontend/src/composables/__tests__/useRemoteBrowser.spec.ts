import { effectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import { parseRemoteBrowserFrame, remoteBrowserAPI } from '@/api/admin/remoteBrowser'
import { BrowserSocket, mockRemoteBrowser, remoteSession, resetRemoteBrowser } from '@/__tests__/remoteBrowser'
import { useRemoteBrowser } from '../useRemoteBrowser'

function jpeg(sequence: number) {
  const bytes = new Uint8Array([1, 0, 0, 0, 0, 0xff, 0xd8, 0xff, 0xd9])
  new DataView(bytes.buffer).setUint32(1, sequence)
  return bytes.buffer
}

describe('remote browser transport', () => {
  afterEach(resetRemoteBrowser)
  it('sends only session identifiers and optional dimensions to the remote control API', async () => {
    const post = vi.spyOn(apiClient, 'post').mockResolvedValue({ data: remoteSession() })
    await remoteBrowserAPI.createSession('source', { width: 900, height: 700 })
    await remoteBrowserAPI.attachOAuth('remote', 'secondary')
    expect(post.mock.calls).toEqual([
      ['/admin/openai/remote-browser/sessions', { session_id: 'source', viewport: { width: 900, height: 700 } }],
      ['/admin/openai/remote-browser/sessions/remote/attach-oauth', { codex_session_id: 'secondary' }]
    ])
  })

  it('reads big-endian frame IDs and rejects truncated or unknown frames', () => {
    expect(parseRemoteBrowserFrame(jpeg(0x89abcdef))).toEqual({
      sequence: 0x89abcdef, jpeg: new Uint8Array([255, 216, 255, 217]).buffer
    })
    expect(parseRemoteBrowserFrame(jpeg(1).slice(0, 5))).toBeNull()
    expect(parseRemoteBrowserFrame(new ArrayBuffer(10))).toBeNull()
  })
})

describe('remote browser session', () => {
  let scope: ReturnType<typeof effectScope>
  let browser: ReturnType<typeof useRemoteBrowser>
  const authorized = vi.fn()
  const expired = vi.fn()

  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(1800000000000)
    vi.clearAllMocks()
    mockRemoteBrowser()
    scope = effectScope()
    browser = scope.run(() => useRemoteBrowser(authorized, expired))!
    const canvas = document.createElement('canvas')
    canvas.width = 1280
    canvas.height = 800
    canvas.getBoundingClientRect = () => new DOMRect(50, 20, 640, 400)
    browser.canvas.value = canvas
  })
  afterEach(() => {
    scope.stop()
    resetRemoteBrowser()
  })

  const connect = async () => {
    await browser.start('source', false)
    const ws = BrowserSocket.current
    ws.open()
    return ws
  }

  it('authenticates through subprotocols and reconnects without creating another browser', async () => {
    vi.stubEnv('VITE_WS_BASE_URL', 'local.test:8080')
    const ws = await connect()
    expect(ws.url.toString()).toBe('ws://local.test:8080' + remoteSession().ws_path)
    expect(ws.binaryType).toBe('arraybuffer')
    expect(ws.protocols).toEqual(['sub2api-admin', 'jwt.test-admin'])
    ws.onclose?.()
    expect(browser.problem.value).toBe('disconnected')
    browser.reconnect()
    expect(BrowserSocket.current).not.toBe(ws)
    expect(BrowserSocket.current.url).toEqual(ws.url)
    expect(remoteBrowserAPI.createSession).toHaveBeenCalledTimes(1)
    ws.authorize()
    expect(authorized).not.toHaveBeenCalled()
  })

  it('refuses an unexpected path instead of forwarding the administrator JWT', async () => {
    vi.mocked(remoteBrowserAPI.createSession).mockResolvedValue({ ...remoteSession(), ws_path: '//other.test/ws' })
    await browser.start('source', false)
    expect(browser.problem.value).toBe('disconnected')
  })

  it('maps scaled, captured and full-screen pointer coordinates and keyboard modifiers', async () => {
    const ws = await connect()
    const event = { clientX: 370, clientY: 220, button: 0, buttons: 1, altKey: true, shiftKey: true }
    browser.pointer(new MouseEvent('pointerdown', event) as PointerEvent, 'down')
    browser.pointer(new MouseEvent('pointerup', { ...event, clientX: 900, clientY: -20, buttons: 0 }) as PointerEvent, 'up')
    browser.canvas.value!.getBoundingClientRect = () => new DOMRect(0, 0, 1920, 1200)
    browser.pointer(new WheelEvent('wheel', { clientX: 960, clientY: 600, deltaY: 45 }), 'wheel')
    browser.key(new KeyboardEvent('keydown', { key: 'H', code: 'KeyH', shiftKey: true }))
    browser.key(new KeyboardEvent('keyup', { key: 'H', code: 'KeyH', shiftKey: true }))
    expect(ws.sent()).toMatchObject([
      { action: 'down', x: 640, y: 400, button: 'left', buttons: 1, modifiers: 9 },
      { action: 'up', x: 1279, y: 0, buttons: 0 },
      { action: 'wheel', x: 640, y: 400, delta_y: 45 },
      { action: 'down', text: 'H', modifiers: 8 },
      { action: 'up', code: 'KeyH' }
    ])
    expect(ws.sent()[4]).not.toHaveProperty('text')
  })

  it('lets the browser send paste once and limits inserted text by UTF-8 bytes', async () => {
    const ws = await connect()
    for (const modifier of ['ctrlKey', 'metaKey']) {
      const shortcut = new KeyboardEvent('keydown', { key: 'v', [modifier]: true, cancelable: true })
      browser.key(shortcut)
      expect(shortcut.defaultPrevented).toBe(false)
    }
    const data = { getData: vi.fn().mockReturnValue('粘贴 123456') }
    browser.paste({ preventDefault: vi.fn(), clipboardData: data } as unknown as ClipboardEvent)
    expect(data.getData).toHaveBeenCalledWith('text/plain')
    expect(browser.insert('字'.repeat(3000))).toBe(false)
    expect(browser.textTooLong.value).toBe(true)
    expect(ws.sent()).toEqual([{ type: 'insert_text', text: '粘贴 123456' }])
  })

  it('keeps only the newest queued JPEG and acknowledges each rendered or dropped sequence once', async () => {
    const ws = await connect()
    const drawImage = vi.fn()
    vi.spyOn(browser.canvas.value!, 'getContext').mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D)
    const first = { close: vi.fn() }
    const last = { close: vi.fn() }
    let resolve!: (image: typeof first) => void
    const decode = vi.fn().mockImplementationOnce(() => new Promise(done => { resolve = done })).mockResolvedValue(last)
    vi.stubGlobal('createImageBitmap', decode)
    ws.message(jpeg(1))
    ws.message(jpeg(2))
    ws.message(jpeg(3))
    expect(decode).toHaveBeenCalledTimes(1)
    expect(ws.sent()).toEqual([{ type: 'frame_ack', frame_seq: 2 }])
    resolve(first)
    await flushPromises()
    expect(drawImage.mock.calls).toEqual([[first, 0, 0, 1280, 800], [last, 0, 0, 1280, 800]])
    expect(first.close).toHaveBeenCalledOnce()
    expect(last.close).toHaveBeenCalledOnce()
    expect(ws.sent().map(message => message.frame_seq)).toEqual([2, 1, 3])
  })

  it('counts down against the server deadline and finishes once at the end of the reuse window', async () => {
    const ws = await connect()
    ws.authorize()
    ws.authorize()
    expect(authorized).toHaveBeenCalledOnce()
    expect(browser.state.value).toBe('authorizing')
    await vi.advanceTimersByTimeAsync(5000)
    expect(browser.awaitChain()).toBe(true)
    expect(browser.chainRemaining.value).toBe(55)
    expect(browser.remaining.value).toBe(595)
    await vi.advanceTimersByTimeAsync(54000)
    expect(expired).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(3000)
    expect(expired).toHaveBeenCalledOnce()
    expect(browser.state.value).toBe('closed')
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledOnce()
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledWith('remote')
  })

  it('disposes a late startup response and never connects after unmount', async () => {
    const start = browser.start('source', false)
    scope.stop()
    await start
    expect(remoteBrowserAPI.closeSession).toHaveBeenCalledWith('remote')
    expect(browser.state.value).toBe('closed')
  })
})
