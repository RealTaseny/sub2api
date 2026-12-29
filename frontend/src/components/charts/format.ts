export const formatTickDate = (date: string) => {
  const parts = date.match(/^\d{4}-(\d{2})-(\d{2})(?:[ T](\d{2}):(\d{2}))?/)
  if (!parts) return date
  return parts[3] ? parts[3] + ':' + parts[4] : parts[1] + '/' + parts[2]
}

export const numberValue = (value: unknown): number => {
  const n = Number(value)
  return Number.isFinite(n) ? n : 0
}

export const formatTokens = (tokens?: number, compact = false): string => {
  const n = numberValue(tokens)
  const [factor, unit] = n >= 1e9 ? [1e9, 'B'] : n >= 1e6 ? [1e6, 'M'] : n >= 1e3 ? [1e3, 'K'] : [1, '']
  if (!unit) return n.toLocaleString()
  const val = (n / factor).toFixed(2)
  return (compact ? String(Number(val)) : val) + unit
}

export const formatCost = (cost?: number | null): string => {
  const n = numberValue(cost)
  return n.toFixed(n >= 1 || !n ? 2 : n >= 0.01 ? 3 : 4)
}
