import { apiClient } from '@/api/client'

const assetPath = '/admin/fingerprint/assets/'
const cacheName = 'sub2api-dubias-v2'
interface Manifest {
  source_sha256: string
  sha256: Record<string, string>
}

async function sha256(bytes: ArrayBuffer) {
  // Non-loopback HTTP lacks SubtleCrypto. Verify the same digest before any probes.
  const hash: Uint8Array = crypto.subtle?.digest
    ? new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))
    : (await import('@noble/hashes/sha2.js')).sha256(new Uint8Array(bytes))
  return Array.from(hash, (n) => n.toString(16).padStart(2, '0')).join('')
}

async function loadAsset(name: string, digest: string, signal: AbortSignal): Promise<ArrayBuffer> {
  if (!/^[a-f0-9]{64}$/.test(digest)) throw new Error('INVALID_REFERENCE_CHECKSUM')
  const key = new URL(assetPath + name, window.location.origin).href
  // Cache only the public bank and detector. Credentials, prompts, responses
  // and scores are never placed in CacheStorage.
  const cache = globalThis.caches && (await caches.open(cacheName).catch(() => undefined))
  const cached = await cache?.match(key)
  if (cached) {
    const bytes = await cached.arrayBuffer()
    if ((await sha256(bytes)) === digest) return bytes
    await cache?.delete(key)
  }
  const { data } = await apiClient.get<ArrayBuffer>(assetPath + name, {
    signal,
    responseType: 'arraybuffer',
    timeout: 125000
  })
  if ((await sha256(data)) !== digest) throw new Error('INVALID_REFERENCE_CHECKSUM')
  if (cache) await cache.put(key, new Response(data)).catch(() => undefined)
  return data
}

export async function loadReferences(signal: AbortSignal) {
  const { data } = await apiClient.get<Manifest>(assetPath + 'manifest.json', { signal, timeout: 125000 })
  const [bank, detector] = await Promise.all([
    loadAsset('bank_index.json', data?.sha256?.['bank_index.json'], signal),
    loadAsset('shared_detector.bin.gz', data?.sha256?.['shared_detector.bin.gz'], signal)
  ])
  return { bank, detector }
}
