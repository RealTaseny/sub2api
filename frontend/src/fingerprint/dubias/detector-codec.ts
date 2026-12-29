import type { SharedDetector } from './shared-detector'

export function decodeDetector(data: Uint8Array): SharedDetector {
  const view = new DataView(data.buffer, data.byteOffset, data.byteLength)
  const headerLength = view.getUint32(0, true),
    start = Math.ceil((4 + headerLength) / 4) * 4
  const count = (data.length - start) / 4
  if (!Number.isInteger(count) || count <= 0 || headerLength === 0) throw new Error('Invalid detector length')
  const raw = new Uint8Array(count * 4)
  for (let i = 0; i < count; i++) for (let b = 0; b < 4; b++) raw[i * 4 + b] = data[start + b * count + i]
  const little = new DataView(raw.buffer),
    floats = new Float32Array(count)
  for (let i = 0; i < count; i++) floats[i] = little.getFloat32(i * 4, true)
  return JSON.parse(new TextDecoder().decode(data.subarray(4, 4 + headerLength)), (_, value) =>
    value && typeof value === 'object' && '$f32' in value
      ? Array.from(floats.subarray(value.$f32, value.$f32 + value.n))
      : value
  )
}
