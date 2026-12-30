import type { Account } from '@/types'

/**
 * Returns the effective future rate-limit reset ISO timestamp for an account,
 * taking the later of `rate_limit_reset_at` and any exhausted (>= 100%) 5h/7d
 * quota window whose reset time is still in the future.
 */
export function getEffectiveRateLimitResetAt(
  account: Pick<Account, 'rate_limit_reset_at' | 'extra'>,
  nowMs = Date.now()
): string | null {
  let latestMs = nowMs
  let latestIso: string | null = null

  const consider = (iso?: string | null) => {
    if (!iso) return
    const ts = Date.parse(iso)
    if (Number.isFinite(ts) && ts > latestMs) {
      latestMs = ts
      latestIso = iso
    }
  }

  consider(account.rate_limit_reset_at)
  const extra = account.extra
  if (extra) {
    if (typeof extra.codex_5h_used_percent === 'number' && extra.codex_5h_used_percent >= 100) {
      consider(extra.codex_5h_reset_at)
    }
    if (typeof extra.codex_7d_used_percent === 'number' && extra.codex_7d_used_percent >= 100) {
      consider(extra.codex_7d_reset_at)
    }
  }

  return latestIso
}
