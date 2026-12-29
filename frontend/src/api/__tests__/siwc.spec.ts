import { beforeEach, describe, expect, it, vi } from 'vitest'
import { bulkUpdate, update } from '../admin/accounts'
import { siwcAPI } from '../admin/siwc'

const { post, put } = vi.hoisted(() => ({ post: vi.fn(), put: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { post, put } }))

describe('SIWC account endpoints', () => {
  beforeEach(() => {
    post.mockReset().mockResolvedValue({ data: { id: 9 } })
  })

  it('posts the session ID and cancellation signal without putting the session ID in the URL', async () => {
    const signal = new AbortController().signal
    await siwcAPI.start({ proxy_id: 3 }, signal)
    expect(post).toHaveBeenCalledWith('/admin/openai/generate-auth-url', { proxy_id: 3 }, { signal })
    post.mockResolvedValueOnce({ data: { status: 'authorized' } })
    expect(await siwcAPI.status('secret-id', signal)).toBe('authorized')
    expect(post).toHaveBeenLastCalledWith(
      '/admin/openai/session-status',
      { session_id: 'secret-id' },
      { signal }
    )
  })

  it('posts the callback only to server-side enrollment endpoints', async () => {
    const callback = { code: 'code', state: 'state', client_id: 'client' }
    await siwcAPI.create({ name: 'Primary', group_ids: [2] }, 'id', callback)
    expect(post).toHaveBeenLastCalledWith('/admin/openai/create-from-oauth', {
      name: 'Primary',
      group_ids: [2],
      session_id: 'id',
      ...callback
    })
    await siwcAPI.reauthorize(9, 'other')
    expect(post).toHaveBeenLastCalledWith('/admin/openai/accounts/9/complete-reauth', { session_id: 'other' })
  })

  it('imports a refresh token for server verification', async () => {
    const onUploadProgress = vi.fn()
    await siwcAPI.importAccount({ name: 'Import' }, 'client', 'secret', onUploadProgress)
    expect(post).toHaveBeenCalledWith('/admin/openai/import-siwc', {
      name: 'Import',
      client_id: 'client',
      refresh_token: 'secret'
    }, { onUploadProgress })
  })

  it.each([false, true])('explicitly specifies forget=%s for revocation', async (forget) => {
    expect(await siwcAPI.revoke(9, forget)).toEqual({ id: 9 })
    expect(post).toHaveBeenCalledWith('/admin/openai/accounts/9/revoke', { forget })
  })

  it('sends account changes through metadata endpoints with unambiguous targets', async () => {
    put.mockResolvedValue({ data: { id: 9 } })
    const metadata = { name: 'Updated', credentials: { model_mapping: { logical: 'gpt-5.5' } } }
    await update(9, metadata)
    expect(put).toHaveBeenCalledWith('/admin/accounts/9', metadata)
    await bulkUpdate([3, 9], { priority: 4 })
    expect(post).toHaveBeenCalledWith('/admin/accounts/bulk-update', { account_ids: [3, 9], priority: 4 })
    await bulkUpdate({ filters: { group: 'ungrouped', status: 'active', search: '' }, proxy_id: 0 })
    expect(post).toHaveBeenLastCalledWith('/admin/accounts/bulk-update', {
      filters: { group: 'ungrouped', status: 'active', search: '' },
      proxy_id: 0
    })
  })

  it('refreshes only the bound account', async () => {
    await siwcAPI.refresh(9)
    expect(post).toHaveBeenCalledWith('/admin/openai/accounts/9/refresh')
  })
})
