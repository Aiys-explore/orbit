import { homedir } from 'node:os'
import { join } from 'node:path'
import { readFile } from 'node:fs/promises'

function millis(value) {
  if (typeof value !== 'number' && (typeof value !== 'string' || !/^\d{4}-\d\d-\d\dT/.test(value))) return null
  const stamp = typeof value === 'number' ? (value < 1e11 ? value * 1000 : value) : Date.parse(value)
  return stamp > 0 && stamp <= 8640000000000000 ? stamp : null
}
function label(text) {
  return typeof text === 'string' && /^[\p{L}\p{N} _./%()-]{1,48}$/u.test(text) ? text : ''
}
// Never forward account keys, arbitrary text, request history or credentials.
export function windows(cache) {
  const rows = []
  for (const entry of Object.values(cache ?? {})) {
    const q = entry?.quota
    if (!Array.isArray(q?.windows)) continue
    const readAt = millis(q.readAt) ?? millis(q.asOf) ?? millis(entry.at)
    for (const w of q.windows) {
      if (!w || w.text || w.unlimited) continue
      // Magpie resets used to a placeholder zero until the next reading.
      const pending = w.notReadSince != null
      let ratio = w.used
      if (Number.isFinite(w.limit) && w.limit > 0 && Number.isFinite(w.amount)) ratio = 100 * w.amount / w.limit
      // A capped wallet can have a real share even with zero amount omitted.
      else if ((w.balance != null || w.balanceText) && !(Number.isFinite(w.limit) && w.limit > 0)) continue
      if (!pending && (!Number.isFinite(ratio) || ratio < 0)) continue
      rows.push({ provider: label(q.provider), label: label(w.name), usedPercent: pending ? null : ratio,
        resetAt: millis(w.resetsAt), readAt,
        ...(pending && { pending: true }),
        ...((q.error || q.readError || q.readDeferred) && { stale: true }) })
      if (rows.length >= 60) return rows
    }
  }
  return rows
}
export async function quotas() {
  const dir = process.env.MAGPIE_CONFIG_DIR || join(homedir(), '.config', 'magpie')
  try {
    const cache = JSON.parse(await readFile(join(dir, 'quotas.json'), 'utf8'))
    if (!cache || typeof cache !== 'object' || Array.isArray(cache)) return null
    const rows = windows(cache)
    if (!rows.length && Object.values(cache).some(e => e?.quota?.error || e?.quota?.readError)) return null
    return rows
  } catch (error) {
    return error.code === 'ENOENT' ? [] : null
  }
}
