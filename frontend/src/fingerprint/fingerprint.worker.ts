import { prepareDetector, scoreOutputs } from './scorer'
import type { Bank, Output } from './dubias/types'

interface Request {
  bank: ArrayBuffer
  detector: ArrayBuffer
  outputs: Output[]
}

self.onmessage = async ({ data }: MessageEvent<Request>) => {
  try {
    const bank: Bank = JSON.parse(new TextDecoder().decode(data.bank))
    const stream = new Blob([data.detector]).stream().pipeThrough(new DecompressionStream('gzip'))
    const artifact = prepareDetector(bank, new Uint8Array(await new Response(stream).arrayBuffer()))
    self.postMessage({ detection: scoreOutputs(data.outputs, bank, artifact) })
  } catch (error) {
    self.postMessage({ error: error instanceof Error ? error.message : 'Invalid fingerprint data' })
  }
}
