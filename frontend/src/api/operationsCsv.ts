/** 微元 → 元，保留 4 位（估算值，不需要更多精度）。 */
export function microsToYuan(micros: number): string {
  return (micros / 1_000_000).toFixed(4)
}

/**
 * 生成 CSV 文本（带 UTF-8 BOM，Excel 打开不乱码）。
 *
 * 只导出计量字段；调用方负责传表头与行数据。
 */
export function buildCsv(headers: string[], rows: Array<Array<string | number>>): string {
  const escape = (v: string | number): string => {
    let s = String(v ?? '')
    // CSV 公式注入中和：Excel / WPS / Sheets 对 = + - @ \t \r (含前导空白) 自动按公式求值，
    // 前置单引号强制按纯文本渲染，再按 RFC 4180 转义。
    if (/^[\t\r]|^\s*[=+\-@\t\r—]/.test(s)) {
      s = `'${s}`
    }
    return /[",\n\r\t]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(escape).join(','), ...rows.map((row) => row.map(escape).join(','))]
  return '\uFEFF' + lines.join('\r\n')
}
