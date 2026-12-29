import type { AxiosRequestConfig } from 'axios'
import { apiClient } from '../client'
import type { Account } from '@/types'

export interface SIWCMetadata {
  name?: string
  notes?: string
  proxy_id?: number
  concurrency?: number
  priority?: number
  load_factor?: number
  rate_multiplier?: number
  group_ids?: number[]
  expires_at?: number
  auto_pause_on_expired?: boolean
  model_mapping?: Record<string, string>
}

export interface SIWCSession {
  auth_url: string
  session_id: string
  redirect_uri: string
  local_callback_enabled: boolean
}

export interface SIWCCallback {
  code: string
  state: string
  client_id?: string
  iss?: string
}

export type SIWCSessionStatus = 'pending' | 'authorized' | 'failed' | 'expired'

const base = '/admin/openai'

export const siwcAPI = {
  async start(params: { proxy_id?: number; account_id?: number; consent?: boolean }, signal: AbortSignal) {
    const { data } = await apiClient.post<SIWCSession>(base + '/generate-auth-url', params, { signal })
    return data
  },
  async status(sessionID: string, signal: AbortSignal) {
    const { data } = await apiClient.post<{ status: SIWCSessionStatus }>(
      base + '/session-status',
      { session_id: sessionID },
      { signal }
    )
    return data.status
  },
  async create(metadata: SIWCMetadata, sessionID: string, callback?: SIWCCallback) {
    const { data } = await apiClient.post<Account>(base + '/create-from-oauth', {
      ...metadata,
      session_id: sessionID,
      ...callback
    })
    return data
  },
  async reauthorize(id: number, sessionID: string, callback?: SIWCCallback) {
    const { data } = await apiClient.post<Account>(base + '/accounts/' + id + '/complete-reauth', {
      session_id: sessionID,
      ...callback
    })
    return data
  },
  async importAccount(
    metadata: SIWCMetadata,
    clientID: string,
    refreshToken: string,
    onUploadProgress?: AxiosRequestConfig['onUploadProgress']
  ) {
    const { data } = await apiClient.post<Account>(base + '/import-siwc', {
      ...metadata,
      client_id: clientID,
      refresh_token: refreshToken
    }, { onUploadProgress })
    return data
  },
  async revoke(id: number, forget: boolean) {
    const { data } = await apiClient.post<Account>(base + '/accounts/' + id + '/revoke', { forget })
    return data
  },
  async refresh(id: number) {
    const { data } = await apiClient.post<Account>(base + '/accounts/' + id + '/refresh')
    return data
  }
}
