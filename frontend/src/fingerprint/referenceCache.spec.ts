import { createHash, webcrypto } from 'node:crypto'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { generateChallenges } from './prompts'
import { loadReferences } from './referenceCache'
import { detect } from './detect'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post } }))

const bank = new Uint8Array([97, 98, 99])
const detector = new Uint8Array([0, 128, 255, 4])
const checksums = {
  'bank_index.json': createHash('sha256').update(bank).digest('hex'),
  'shared_detector.bin.gz': createHash('sha256').update(detector).digest('hex')
}

function serveReferences(bytes = detector, sha256: Record<string, string> = checksums) {
  get.mockImplementation(async (url: string) => {
    if (url.endsWith('manifest.json')) return { data: { sha256 } }
    return { data: url.endsWith('bank_index.json') ? bank.buffer : bytes.buffer }
  })
}

beforeEach(() => {
  vi.stubGlobal('crypto', { getRandomValues: webcrypto.getRandomValues.bind(webcrypto) })
  vi.stubGlobal('caches', undefined)
  serveReferences()
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('fingerprint browser capabilities', () => {
  it('generates fresh probe IDs and verifies binary references on plain HTTP', async () => {
    const first = generateChallenges()
    const next = generateChallenges()
    expect(new Set([...first, ...next].map((challenge) => challenge.id)).size).toBe(6)
    await expect(loadReferences(new AbortController().signal)).resolves.toEqual({
      bank: bank.buffer, detector: detector.buffer
    })
  })

  it('uses native UUID and SHA-256 when available', async () => {
    const digest = vi.fn((algorithm: string, bytes: ArrayBuffer) =>
      webcrypto.subtle.digest(algorithm, new Uint8Array(bytes))
    )
    const randomUUID = vi.fn(() => 'test-uuid')
    vi.stubGlobal('crypto', { getRandomValues: crypto.getRandomValues, randomUUID, subtle: { digest } })
    expect(generateChallenges()[0].id).toBe('probe-1-test-uuid')
    await loadReferences(new AbortController().signal)
    expect(digest).toHaveBeenCalledWith('SHA-256', bank.buffer)
    expect(digest).toHaveBeenCalledWith('SHA-256', detector.buffer)
  })

  it.each(['missing', 'corrupt'])('sends no probe for %s reference data over HTTP', async (reason) => {
    if (reason === 'missing') serveReferences(detector, {})
    else serveReferences(new Uint8Array([0, 128, 255, 5]))
    const signal = new AbortController().signal
    await expect(detect(1, 'test-model', generateChallenges(), signal, vi.fn()))
      .rejects.toThrow('INVALID_REFERENCE_CHECKSUM')
    expect(post).not.toHaveBeenCalled()
  })
})
