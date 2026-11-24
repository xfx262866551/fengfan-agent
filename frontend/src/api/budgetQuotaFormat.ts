export function microsToYuanText(micros: number): string {
  if (!Number.isFinite(micros) || micros <= 0) return '¥0.00'
  const yuan = micros / 1_000_000
  if (yuan < 0.01) return `¥${yuan.toFixed(4)}`
  return `¥${yuan.toFixed(2)}`
}

export function yuanToMicros(yuan: number): number {
  if (!Number.isFinite(yuan) || yuan <= 0) return 0
  return Math.round(yuan * 1_000_000)
}

export function tokensToDisplay(tokens: number): string {
  if (!Number.isFinite(tokens) || tokens <= 0) return '0'
  return Math.trunc(tokens).toLocaleString()
}

export function calcUsagePercent(used: number, limit: number): number {
  if (!Number.isFinite(limit) || limit <= 0) return 0
  if (!Number.isFinite(used) || used <= 0) return 0
  return Math.floor((used * 100) / limit)
}
