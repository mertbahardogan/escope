const symbols = {
  tools: '<path d="M14 6l4 4 4-4a6 6 0 0 1-8 8l-7 7a3 3 0 1 1-4-4l7-7a6 6 0 0 1 8-8Z"/>',
  topology: '<circle cx="12" cy="5" r="3"/><circle cx="5" cy="18" r="3"/><circle cx="19" cy="18" r="3"/><path d="M10 7 6 15m8-8 4 8M8 18h8"/>',
  cluster: '<path d="m12 2 9 5v10l-9 5-9-5V7zm0 20V12L3 7m9 5 9-5"/>',
  hub: '<path d="m12 1 5 2.8v5.6l-5 2.8-5-2.8V3.8zM7 3.8l5 2.8 5-2.8m-5 2.8v5.6m-5-2.8-5 2.8v5.6l5 2.8 5-2.8v-5.6M2 12.2 7 15l5-2.8M7 15v5.6m5-2.8 5 2.8 5-2.8v-5.6l-5-2.8m-5 2.8 5 2.8 5-2.8M17 15v5.6"/>',
  metrics: '<path d="M2 12h5l3-9 4 18 3-9h5"/>',
  critical: '<circle cx="12" cy="12" r="9"/><path d="M12 7v6m0 4v-.2"/>',
  offline: '<path d="m3 3 18 18M8 8a7 7 0 0 0 8 8M5 5a11 11 0 0 0 14 14M10 4a10 10 0 0 1 10 10M9 21h6"/>',
  issues: '<path d="M10.3 4a2 2 0 0 1 3.4 0l8.1 14a2 2 0 0 1-1.7 3H3.9a2 2 0 0 1-1.7-3zM12 9v4m0 4h.01"/>',
  search: '<circle cx="10.5" cy="10.5" r="7"/><path d="m16 16 5 5"/>',
  filters: '<path d="M3 7h4m4 0h10M3 17h10m4 0h4"/><circle cx="9" cy="7" r="2"/><circle cx="15" cy="17" r="2"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  right: '<path d="m9 6 6 6-6 6"/>',
  back: '<path d="M20 12H4m7-7-7 7 7 7"/>',
  arrow: '<path d="M4 12h16m-7-7 7 7-7 7"/>',
  close: '<path d="M6 6l12 12M6 18 18 6"/>',
  plus: '<path d="M5 12h14M12 5v14"/>',
  minus: '<path d="M5 12h14"/>',
  expand: '<path d="M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5"/>',
  reduce: '<path d="M9 4v5H4m16 0h-5V4m0 16v-5h5M4 15h5v5"/>',
  fit: '<path d="M8 3H3v5m13-5h5v5m0 8v5h-5M3 16v5h5"/><rect x="8" y="8" width="8" height="8" rx="1"/>',
  refresh: '<path d="M20.3 9A8.6 8.6 0 0 0 6 6L3 9m0 0V3m0 6h6m-5.3 6A8.6 8.6 0 0 0 18 18l3-3m0 0v6m0-6h-6"/>',
  check: '<path d="m4 12 5 5 11-11"/>',
  data: '<ellipse cx="12" cy="5.5" rx="8" ry="3.5"/><path d="M4 5.5v13a8 3.5 0 0 0 16 0v-13M4 12a8 3.5 0 0 0 16 0"/>',
  master: '<path d="M5 16 2 6l6 4 4-7 4 7 6-4-3 10zM6 20h12"/>',
  ingest: '<path d="M12 2v12m-5-5 5 5 5-5M3 14v4a3 3 0 0 0 3 3h12a3 3 0 0 0 3-3v-4"/>',
  node: '<rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.1M7 17.5h.1"/>',
  index: '<path d="m12 2 10 5-10 5L2 7zm-10 10 10 5 10-5M2 17l10 5 10-5"/>',
  shard: '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>',
  doc: '<path d="M6 2h8l5 5v15H5V2zm7 0v6h6M9 12h6m-6 4h5"/>',
  disk: '<rect x="2" y="13" width="20" height="7" rx="2"/><path d="m2 14 4-10h12l4 10m-5 2.5h.1m-4 0h.1"/>',
  cpu: '<rect x="5" y="5" width="14" height="14" rx="2"/><path d="M9 2v3m6-3v3m-6 14v3m6-3v3M2 9h3m-3 6h3m14-6h3m-3 6h3M9 9h6v6H9z"/>',
  memory: '<path d="M2 6h20v12H2zM6 10v3m4-3v3m4-3v3m4-3v3M6 18v2m4-2v2m4-2v2m4-2v2"/>',
  flame: '<path d="M13 2c1 6-5 7-3 12-3-1-3-4-3-4-6 7-1 12 5 12 8 0 12-10 1-20Z"/><path d="M10 21c-2-3 2-4 3-7 3 4 3 6 1 7"/>',
  rising: '<path d="m3 17 6-6 4 4 8-9m-7 0h7v7"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  bars: '<path d="M4 19V9m5 10V5m5 14v-7m5 7V7"/>'
}

export const icon = (name, size = 18) => `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">${symbols[name]}</svg>`
export const $ = id => document.getElementById(id)
export const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
})[c])
export const number = (v, digits = 0) => v == null || v === '' || !Number.isFinite(+v) ? '—' :
  Number(v).toLocaleString('en-US', {maximumFractionDigits: digits})
export const percent = v => v == null ? '—' : number(v, 1) + '%'
export const unit = (v, suffix) => v == null ? '—' : number(v, 2) + suffix
export function bytes(n,digits=2) {
  if (n == null || n < 0) return '—'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = n ? Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1) : 0
  return number(n / 1024 ** i, digits) + ' ' + units[i]
}
export const size = v => v ? String(v).replace(/([kmgtp]?b)$/i, s => ' ' + s.toUpperCase()) : '—'
export const time = ms => new Date(ms).toLocaleTimeString('en-GB')
export const sampleCount = n => n+' sample'+(n===1?'':'s')
export const title = s => s.charAt(0).toUpperCase() + s.slice(1).toLowerCase()
export const badge = (s, label = s) => `<span class="badge ${esc(s)}"><i></i>${esc(title(label || 'unknown'))}</span>`
let includeSystemState = false
export const getIncludeSystem = () => includeSystemState
export function setIncludeSystem(value) {
  includeSystemState = Boolean(value)
  if (typeof window !== 'undefined' && typeof window.dispatchEvent === 'function' && typeof window.CustomEvent === 'function') {
    window.dispatchEvent(new window.CustomEvent('escope:system-toggle', {detail: includeSystemState}))
  }
}

export async function copyText(text) {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {}
  try {
    if (typeof document !== 'undefined' && document.body && typeof document.execCommand === 'function') {
      const area = document.createElement('textarea')
      area.value = text
      area.setAttribute('readonly', '')
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(area)
      return Boolean(ok)
    }
  } catch {}
  return false
}

export const select = (label, options, value, compact) => `${compact?
  `<span class="select-label">${esc(options[value])}</span><span class="select-compact">${esc(compact)}</span>`:
  esc(options[value])}${icon('down', 15)}
  <select aria-label="${label}">${Object.entries(options).map(([key, text]) =>
    `<option value="${esc(key)}" ${String(value) === key ? 'selected' : ''}>${esc(text)}</option>`).join('')}</select>`
