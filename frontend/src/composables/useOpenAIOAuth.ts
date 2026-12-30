import { onScopeDispose, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { siwcAPI, type SIWCCallback, type SIWCMetadata, type SIWCSession } from '@/api/admin/siwc'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { Account } from '@/types'

export function parseSIWCCallback(value: string, session: SIWCSession): SIWCCallback | null {
  try {
    const url = new URL(value.trim())
    const expected = new URL(session.redirect_uri)
    if (
      url.origin !== expected.origin ||
      url.pathname !== expected.pathname ||
      url.username ||
      url.password ||
      url.hash
    )
      return null
    const params = url.searchParams
    const authorization = new URL(session.auth_url).searchParams
    const code = params.get('code')?.trim()
    const state = params.get('state')?.trim()
    if (!code || !state || params.has('error') || state !== authorization.get('state')) return null
    if (['code', 'state', 'client_id', 'iss'].some((key) => params.getAll(key).length > 1)) return null
    const client_id = params.get('client_id')?.trim()
    const requestedID = authorization.get('client_id')
    // An existing row may need first-time enrollment (legacy or forgotten registration).
    if (requestedID === 'dynamic_agent_client' && !client_id) return null
    if (client_id && requestedID && requestedID !== 'dynamic_agent_client' && client_id !== requestedID)
      return null
    if (client_id && (client_id === 'dynamic_agent_client' || /\s/.test(client_id))) return null
    const iss = params.get('iss')
    if (iss != null && iss !== 'https://auth.openai.com') return null
    return { code, state, ...(client_id ? { client_id } : {}), ...(iss ? { iss } : {}) }
  } catch {
    return null
  }
}

export function useOpenAIOAuth(onSaved: (account: Account) => void, defaultCodex = false) {
  let codex = defaultCodex
  const { t } = useI18n()
  const session = shallowRef<SIWCSession | null>(null)
  const loading = ref(false)
  const error = ref('')
  const pollingInterrupted = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined
  let accountID: number | undefined
  let details: SIWCMetadata = {}

  function reset() {
    controller?.abort()
    controller = undefined
    clearTimeout(timer)
    session.value = null
    error.value = ''
    pollingInterrupted.value = false
    loading.value = false
    accountID = undefined
    details = {}
  }
  onScopeDispose(reset)

  async function complete(callback?: SIWCCallback) {
    const active = session.value
    if (!active || loading.value) return
    // A manual paste and a successful loopback request can arrive together.
    // Stop polling before consuming this single-use session.
    clearTimeout(timer)
    controller?.abort()
    pollingInterrupted.value = false
    loading.value = true
    error.value = ''
    try {
      const account =
        accountID == null
          ? await siwcAPI.create(details, active.session_id, callback)
          : codex
            ? await siwcAPI.completeCodex(accountID, active.session_id, callback)
            : await siwcAPI.reauthorize(accountID, active.session_id, callback)
      if (session.value === active) onSaved(account)
    } catch (err) {
      if (session.value === active)
        error.value = extractI18nErrorMessage(err, t, 'siwc.errors', t('siwc.failed'))
    } finally {
      if (session.value === active) {
        session.value = null
        loading.value = false
      }
    }
  }

  function poll(active: SIWCSession, signal: AbortSignal) {
    timer = setTimeout(async () => {
      try {
        const status = await siwcAPI.status(active.session_id, signal)
        if (signal.aborted) return
        if (status === 'authorized') {
          await complete()
        } else if (status === 'pending') {
          poll(active, signal)
        } else {
          session.value = null
          error.value = t(status === 'expired' ? 'siwc.expired' : codex ? 'siwc.codexFailed' : 'siwc.failed')
        }
      } catch {
        if (signal.aborted) return
        // The listener can finish while the admin browser is offline. Let the
        // administrator check the same session again before starting a new one.
        pollingInterrupted.value = true
      }
    }, 1500)
  }

  // The WebSocket owns completion while the remote browser is open. Aborting
  // the current request also invalidates any response already in flight.
  function pausePolling() {
    clearTimeout(timer)
    controller?.abort()
    pollingInterrupted.value = false
  }

  function resumePolling() {
    if (!session.value?.local_callback_enabled || loading.value) return
    if (controller && !controller.signal.aborted && !pollingInterrupted.value) return
    controller = new AbortController()
    pollingInterrupted.value = false
    poll(session.value, controller.signal)
  }

  async function start(metadata: SIWCMetadata, id?: number, consent = false, asCodex = defaultCodex) {
    if (loading.value) return
    reset()
    loading.value = true
    controller = new AbortController()
    const { signal } = controller
    codex = asCodex
    details = metadata
    accountID = id
    try {
      const active = codex && id != null ? await siwcAPI.startCodex(id, signal) : await siwcAPI.start(
        id == null ? { proxy_id: metadata.proxy_id, consent, ...(codex ? { codex: true } : {}) } : { account_id: id, consent },
        signal
      )
      if (signal.aborted) return
      const url = new URL(active.auth_url)
      const redirect = new URL(active.redirect_uri)
      const registeredRedirect = url.searchParams.get('redirect_uri')
      if (
        url.origin !== 'https://auth.openai.com' ||
        url.username ||
        url.password ||
        !url.searchParams.get('state') ||
        !active.session_id ||
        redirect.protocol !== 'http:' ||
        (codex ? active.redirect_uri !== 'http://localhost:1455/auth/callback' : redirect.hostname !== '127.0.0.1') ||
        redirect.pathname !== '/auth/callback' ||
        redirect.username ||
        redirect.password ||
        redirect.search ||
        redirect.hash ||
        (registeredRedirect && registeredRedirect !== active.redirect_uri)
      )
        throw new Error(t('siwc.failed'))
      session.value = active
      if (active.local_callback_enabled) poll(active, signal)
    } catch (err) {
      if (!signal.aborted) error.value = extractI18nErrorMessage(err, t, 'siwc.errors', t('siwc.failed'))
    } finally {
      if (!signal.aborted) loading.value = false
    }
  }

  async function paste(value: string) {
    if (!session.value || loading.value) return
    const callback = parseSIWCCallback(value, session.value)
    if (!callback || (accountID == null && !callback.client_id)) {
      error.value = t('siwc.invalidCallback')
      return
    }
    await complete(callback)
  }

  return { session, loading, error, pollingInterrupted, start, reset, paste, complete, pausePolling, resumePolling }
}
