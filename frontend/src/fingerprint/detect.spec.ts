import { afterEach, expect, it, vi } from 'vitest'
import { detect } from './detect'
import { generateChallenges } from './prompts'

vi.mock('@/api/client', () => ({
  apiClient: { post: async () => ({ data: { mapped_model: 'model', text: 'output' } }) }
}))

afterEach(() => vi.unstubAllGlobals())

it('keeps both verified buffers available to successive account workers', async () => {
  const assets = { bank: new ArrayBuffer(2), detector: new ArrayBuffer(3) }
  const sizes: number[][] = []
  vi.stubGlobal('Worker', class {
    onmessage!: (event: { data: object }) => void
    postMessage(message: typeof assets, transfer: ArrayBuffer[]) {
      const copy = structuredClone(message, { transfer })
      sizes.push([copy.bank.byteLength, copy.detector.byteLength])
      this.onmessage({ data: { detection: { decision: 'insufficient' } } })
    }
    terminate = vi.fn()
  })

  for (const id of [1, 2]) {
    await detect(id, 'model', generateChallenges(), new AbortController().signal, vi.fn(), assets)
  }
  expect(sizes).toEqual([[2, 3], [2, 3]])
})
