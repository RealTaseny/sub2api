import { onScopeDispose, reactive, ref, type Ref } from 'vue'
import { adminAPI } from '@/api/admin'
import { siwcAPI } from '@/api/admin/siwc'
import type { AccountListItem } from '@/types'

const pageSize = 1000
const workers = 3

function isNewer(current: AccountListItem, next: AccountListItem) {
  const currentUsage = current.extra?.codex_usage_updated_at
  const nextUsage = next.extra?.codex_usage_updated_at
  if (currentUsage && nextUsage && currentUsage !== nextUsage) {
    return Date.parse(currentUsage) > Date.parse(nextUsage)
  }
  // The first quota check can race a list fetched before any usage existed.
  // A newer account revision, however, may intentionally clear the grant.
  if (currentUsage && !nextUsage && current.updated_at === next.updated_at) return true
  return Date.parse(current.updated_at) > Date.parse(next.updated_at)
}

// A quota request can finish after an account edit or a page change. Never
// replace unrelated fields (e.g. name, credentials, concurrency) from it.
function withQuota(row: AccountListItem, snapshot: AccountListItem): AccountListItem {
  const quota = snapshot.extra
  return {
    ...row,
    extra: {
      ...row.extra,
      codex_usage_updated_at: quota?.codex_usage_updated_at,
      codex_5h_used_percent: quota?.codex_5h_used_percent,
      codex_5h_reset_at: quota?.codex_5h_reset_at,
      codex_7d_used_percent: quota?.codex_7d_used_percent,
      codex_7d_reset_at: quota?.codex_7d_reset_at
    }
  }
}

export function useCodexQuotaRefresh(rows: Ref<AccountListItem[]>) {
  const loading = reactive(new Set<number>())
  const running = ref(false)
  const controller = new AbortController()
  const { signal } = controller
  let visited: Set<number> | undefined
  onScopeDispose(() => controller.abort())

  // A list request that started before a row refresh may still contain the
  // older snapshot. Preserve only fresher quota fields for still-linked rows.
  function preserveNewerQuotas(incoming: AccountListItem[]) {
    const visible = new Map(rows.value.map(row => [row.id, row]))
    return incoming.map(row => {
      const current = visible.get(row.id)
      return current?.credentials?.codex_state === 'ready' && row.credentials?.codex_state === 'ready' &&
        isNewer(current, row) ? withQuota(row, current) : row
    })
  }

  async function refreshOne(id: number) {
    if (loading.has(id) || signal.aborted) return
    loading.add(id)
    visited?.add(id)
    try {
      const updated = await siwcAPI.codexQuota(id)
      if (signal.aborted || updated.id !== id) return
      const index = rows.value.findIndex(row => row.id === id)
      const current = rows.value[index]
      if (current?.credentials?.codex_state !== 'ready' || isNewer(current, updated)) return
      rows.value[index] = withQuota(current, updated)
    } finally {
      loading.delete(id)
    }
  }

  // Begin tracking before fetching the list. Even a row request that starts
  // and finishes while an ETag check is pending belongs to this refresh.
  function beginRefresh() {
    visited = new Set(loading)
  }

  async function refreshAll(allVisible: boolean) {
    if (signal.aborted || running.value) return
    running.value = true
    const alreadyStarted = visited ?? new Set(loading)
    visited = alreadyStarted
    let incomplete = false
    const ids = new Set<number>()
    const collect = (items: AccountListItem[]) => {
      for (const row of items) {
        if (row.credentials?.codex_state === 'ready') ids.add(row.id)
        else ids.delete(row.id)
      }
    }
    try {
      collect(rows.value)
      if (!allVisible) {
        // Use a stable order independent of the active filters and sort.
        let pages = 1
        for (let page = 1; page <= pages && !signal.aborted; page++) {
          try {
            const result = await adminAPI.accounts.list(
              page, pageSize, { lite: '1', sort_by: 'id', sort_order: 'asc' }, { signal }
            )
            if (page === 1) {
              pages = result.pages || Math.ceil(result.total / (result.page_size || pageSize))
            }
            collect(result.items)
          } catch {
            incomplete = true
          }
        }
      }
      const queue = ids.values()
      const worker = async () => {
        for (const id of queue) {
          if (signal.aborted) return
          if (alreadyStarted.has(id)) continue
          const visible = rows.value.find(row => row.id === id)
          if (visible && visible.credentials?.codex_state !== 'ready') continue
          try {
            await refreshOne(id)
          } catch {
            incomplete = true
          }
        }
      }
      await Promise.all(Array.from({ length: workers }, worker))
      return incomplete && !signal.aborted
    } finally {
      visited = undefined
      running.value = false
    }
  }

  return { loading, running, beginRefresh, refreshOne, refreshAll, preserveNewerQuotas }
}
