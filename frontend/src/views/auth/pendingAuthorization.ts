import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'

const messageKeys = new Map([
  ['PENDING_AUTH_SESSION_NOT_FOUND', 'entry.sessionMissing'],
  ['PENDING_AUTH_SESSION_EXPIRED', 'entry.sessionExpired'],
  ['PENDING_AUTH_SESSION_CONSUMED', 'entry.sessionUsed'],
  ['PENDING_AUTH_SESSION_INVALID', 'entry.sessionInvalid'],
  ['PENDING_AUTH_CODE_INVALID', 'entry.codeInvalid'],
  ['PENDING_AUTH_CODE_EXPIRED', 'entry.codeExpired'],
  ['PENDING_AUTH_CODE_CONSUMED', 'entry.codeUsed'],
  ['PENDING_AUTH_BROWSER_MISMATCH', 'entry.browserMismatch'],
  ['PENDING_AUTH_NOT_READY', 'entry.providerNotReady']
])

export function authorizationErrorKey(error: unknown) {
  return messageKeys.get(extractApiErrorCode(error) ?? '')
}

export function authorizationError(error: unknown, t: (key: string) => string) {
  const key = authorizationErrorKey(error)
  return key ? t(key) : extractApiErrorMessage(error, t('auth.loginFailed'))
}
