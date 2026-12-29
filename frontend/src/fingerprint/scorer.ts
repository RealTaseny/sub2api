import { decodeDetector } from './dubias/detector-codec'
import { kernel } from './dubias/rerank'
import { analyzeSharedOutputs, supportsSharedDetector, type SharedDetector } from './dubias/shared-detector'
import type { Analysis, Bank, Output } from './dubias/types'
import type { FingerprintCheck } from '@/types'

export interface Ranking {
  model: string
  score: number
}

export interface Detection {
  rerankReady: boolean
  ranking: Ranking[]
  decision: 'ranked' | 'insufficient' | 'invalid'
  counts: number[]
}

export function minimumCount(expected: number) {
  return Math.max(80, Math.ceil(expected * 0.55))
}

// Round to tenths using the largest remainders so the displayed closed set
// is still 100.0%, including when many candidates have small probabilities.
export function percentages(probabilities: number[]): number[] {
  const exact = probabilities.map((p) => p * 1000)
  const parts = exact.map(Math.floor)
  const remainder = 1000 - parts.reduce((a, b) => a + b, 0)
  const order = parts.map((n, i) => ({ i, fraction: exact[i] - n })).sort((a, b) => b.fraction - a.fraction)
  if (remainder < 0 || remainder > parts.length || exact.some((x) => !Number.isFinite(x) || x < 0)) {
    throw new Error('Invalid closed-set calibration')
  }
  for (let i = 0; i < remainder; i++) parts[order[i].i]++
  return parts.map((x) => x / 10)
}

export function prepareDetector(bank: Bank, bytes: Uint8Array): SharedDetector {
  const artifact = decodeDetector(bytes)
  if (!supportsSharedDetector(bank, artifact) || !artifact.rerank || artifact.rerank_version !== 2) {
    throw new Error('Incompatible Dubias references')
  }
  try {
    kernel()
  } catch (error) {
    // A restrictive script-src policy raises a WebAssembly.CompileError.
    // Keep the JS ranking and its own calibration, never fabricate a score.
    if (typeof WebAssembly !== 'undefined' && !(error instanceof WebAssembly.CompileError)) throw error
    return { ...artifact, rerank: undefined }
  }
  return artifact
}

export function scoreOutputs(outputs: Output[], bank: Bank, detector: SharedDetector): Detection {
  const analysis: Analysis = analyzeSharedOutputs(outputs, bank, detector)
  const counts = analysis.diagnostics.map((d) => d.parsed_numbers)
  const rerankReady = detector.rerank_version === 2 && !!detector.rerank
  if (!analysis.results.length) {
    return {
      counts,
      rerankReady,
      ranking: [],
      decision: analysis.decision === 'not_model' ? 'invalid' : 'insufficient'
    }
  }
  const values = analysis.results.map((row) => {
    if (row.probability === null) throw new Error('Missing reference calibration')
    return row.probability
  })
  const scores = percentages(values)
  return {
    counts,
    rerankReady,
    decision: 'ranked',
    ranking: analysis.results.map((row, i) => ({ model: row.model, score: scores[i] }))
  }
}

export function targetRank(ranking: Ranking[], model: string) {
  const name = model.trim().toLowerCase()
  const index = ranking.findIndex((row) => row.model.toLowerCase() === name)
  if (index >= 0) return index + 1
  // Both public names identify the same base in the Dubias reference bank.
  if (name === 'gpt-6.1-sol' || name === 'gpt-6-astra') {
    return ranking.findIndex((row) => row.model === 'gpt-6-astra' || row.model === 'gpt-6.1-sol') + 1
  }
  return 0
}

export function summarize(
  detection: Detection,
  model: string,
  mapped: string
): Omit<FingerprintCheck, 'checked_at'> | null {
  if (detection.decision === 'invalid') return { model, top_model: '', result: 'invalid', score: 0 }
  const rank = targetRank(detection.ranking, mapped)
  if (!rank) return null
  return {
    model,
    top_model: detection.ranking[0].model,
    score: detection.ranking[rank - 1].score,
    result: rank === 1 ? 'match' : rank <= 3 ? 'close' : 'drift'
  }
}
