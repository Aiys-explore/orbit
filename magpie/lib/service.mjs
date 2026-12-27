import { createServer } from 'node:http'
import { randomBytes } from 'node:crypto'
import { mkdir, readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { atomic, connect, dataDir, jsonFile, root, start, validPort } from './desktop.mjs'
import { quotas } from './quotas.mjs'

const assets = new Map(Object.entries({
  'index.html': 'text/html', 'style.css': 'text/css', 'ui.js': 'text/javascript',
  'bridge.js': 'text/javascript', 'crew.png': 'image/png', 'monitors.svg': 'image/svg+xml', 'icon.svg': 'image/svg+xml'
}))
const fields = new Set('mode opacity outline icons text still quietIdle firstAgent agentOrder hiddenAgents hideFullscreen through hidden monitor edge scale theme offset'.split(' '))
const launchError = '启动失败，请检查 Windows x64 安装包是否完整，或手动打开 Orbit。'

export function validToday(data) {
  return data != null && typeof data === 'object' && !Array.isArray(data) &&
    Object.entries(data).every(([k, n]) => typeof n === 'number' && n >= 0 && (k === 'cost'
      ? Number.isFinite(n) && n <= 1e12
      : ['calls','input','output'].includes(k) && Number.isSafeInteger(n)))
}

const historyFile = join(dataDir, 'usage-history.json')
function localDate(at, offset = 0) {
  const d = new Date(at)
  d.setDate(d.getDate() + offset)
  return [d.getFullYear(), String(d.getMonth()+1).padStart(2,'0'), String(d.getDate()).padStart(2,'0')].join('-')
}

// Rebuild from the numeric allowlist even when loading an existing file.
export function recentDays(rows, now) {
  const first = localDate(now, -29), last = localDate(now)
  const days = new Map()
  for (const row of rows) {
    if (!Number.isSafeInteger(row?.at) || row.at > now || row.at < 0) continue
    const {date, at, ...totals} = row
    if (date !== localDate(at) || date < first || date > last ||
        !validToday(totals) || !Object.keys(totals).length || days.get(date)?.at >= at) continue
    days.set(date, { date, at, ...totals })
  }
  return [...days.values()].sort((a,b) => a.at - b.at)
}

// Host port changes may briefly overlap two servers in this module.
let historyQueue = Promise.resolve()
let history = {enabled:false, days:[], epoch:0, revision:0}
let checkedDay
function historyTask(fn) {
  const result = historyQueue.then(fn)
  historyQueue = result.catch(() => {})
  return result
}
async function saveHistory(enabled, days, reset = false) {
  await mkdir(dataDir, { recursive:true })
  await atomic(historyFile, JSON.stringify({enabled, days}))
  history = {enabled, days, epoch:history.epoch + Number(reset), revision:history.revision + 1}
  return history
}
async function loadHistory() {
  try {
    const disk = await readFile(historyFile, 'utf8').catch(err => {
      if (err.code !== 'ENOENT') throw err
      return '{"enabled":false,"days":[]}'
    })
    const parsed = JSON.parse(disk)
    if (typeof parsed?.enabled !== 'boolean' || !Array.isArray(parsed.days)) throw new Error()
    const now = Date.now()
    const days = recentDays(parsed.days, now)
    if (JSON.stringify(parsed) !== JSON.stringify({enabled:parsed.enabled, days})) {
      await saveHistory(parsed.enabled, days, true)
    } else {
      history = {enabled:parsed.enabled, days, epoch:history.epoch+1, revision:history.revision+1}
    }
    checkedDay = localDate(now)
  } catch {
    // Never overwrite unreadable history on an ordinary poll or observation.
    history = {enabled:false, days:[], failed:true, epoch:history.epoch+1, revision:history.revision+1}
  }
}
async function pruneHistory() {
  const now = Date.now()
  if (checkedDay === localDate(now) || history.failed) return
  const days = recentDays(history.days, now)
  if (days.length !== history.days.length) {
    try { await saveHistory(history.enabled, days) }
    catch {
      history = {...history, days, failed:true, enabled:false, revision:history.revision+1}
      return
    }
  }
  checkedDay = localDate(now)
}

async function changeHistory(action, value) {
  await pruneHistory()
  if (value?.epoch !== history.epoch) return null
  if (action === 'historyClear' && value.confirm === true) return saveHistory(false, [], true)
  if (history.failed) return null
  if (action === 'historyToggle' && typeof value.enabled === 'boolean') {
    return saveHistory(value.enabled, history.days, true)
  }
  if (action !== 'historySample' || !history.enabled) return null
  const {period, at, totals} = value
  const now = Date.now()
  if (period !== 'today' || !Number.isSafeInteger(at) || at > now || now-at >= 90000 ||
      localDate(at) !== localDate(now) || !validToday(totals) || !Object.keys(totals).length ||
      !Object.keys(value).every(key => ['epoch','period','at','totals'].includes(key))) return null
  if (history.days.at(-1)?.at >= at) return history
  const days = recentDays([...history.days, {date:localDate(at), at, ...totals}], now)
  return saveHistory(true, days)
}

export function desktopTotals(today, rows, now = Date.now()) {
  const out = today.todayAt <= now && now - today.todayAt < 90000 &&
    new Date(today.todayAt).toDateString() === new Date(now).toDateString() ? { ...today } : {}
  for (const q of rows || []) {
    if (q.pending || q.stale || !Number.isSafeInteger(q.readAt) || q.readAt > now ||
        now - q.readAt >= 86400000 || (q.resetAt != null && (!Number.isSafeInteger(q.resetAt) || q.resetAt <= now)) ||
        !Number.isFinite(q.usedPercent) || q.usedPercent < 0 || q.usedPercent > 1e6 || q.usedPercent <= (out.used ?? -1)) continue
    Object.assign(out, { used: q.usedPercent, readAt: q.readAt, resetAt: q.resetAt ?? 0 })
  }
  return out
}

export async function serveOrbit(options = {}) {
  const port = options?.port ?? 38471
  if (!validPort(port)) throw new Error('Orbit 端口无效')
  const ticket = randomBytes(32).toString('hex')
  const instance = randomBytes(16).toString('hex')
  const file = join(dataDir, 'magpie.json')
  const prefs = await jsonFile(file)
  const saved = prefs?.autoStart
  let glance = prefs?.glance === true, today = {}, synced = false
  // Serialize preference writes and publication. A late reading must never undo a switch-off.
  let pipeline = Promise.resolve()
  function enqueue(fn) {
    const work = pipeline.then(fn)
    pipeline = work.catch(() => {})
    return work
  }
  async function publish() {
    synced = false
    const client = await connect()
    if (!client) return
    const snapshot = glance ? desktopTotals(today, await quotas()) : {}
    await client.usage(snapshot)
    synced = true
  }
  let autoStart = typeof saved === 'boolean' ? saved : options?.autoStart !== false
  let problem = '', starting, lastPid, offlineSince, lastRecovery = 0
  let attempts = 0, retryAt = 0
  function ensureStarted() {
    if (starting) return starting
    problem = ''
    starting = start().catch(error => {
      // Only known stage labels cross the host boundary. Avoid leaking
      // exception details, machine-specific paths or launcher credentials.
      const stage = {descriptor:'无法更新本机连接记录，请检查文件占用和写入权限。',
        spawn:'Windows 未能启动程序。',exit:'后台提前退出。',health:'等待本机后台上线超时。'}[error?.phase]
      problem = stage ? '启动失败，' + stage : launchError
    }).finally(() => { starting = undefined })
    return starting
  }
  async function observe(client) {
    if (client) {
      lastPid = client.pid
      offlineSince = undefined
      attempts = retryAt = 0
      problem = ''
      return
    }
    if (!lastPid || !autoStart || starting) return
    // An explicit quit removes daemon.json. Give shutdown time to finish,
    // then allow at most three starts for the same abandoned descriptor.
    offlineSince ??= Date.now()
    if (Date.now() - offlineSince < 4000) return
    const descriptor = await jsonFile(join(dataDir, 'daemon.json'))
    if (descriptor?.pid !== lastPid || !lastPid || starting || !autoStart || !server.listening) return
    // Recheck all gates after the asynchronous read. A transient failure
    // must not erase our only evidence of the previously online daemon.
    if (offlineSince == null || attempts >= 3 || Date.now() < retryAt) return
    if (!attempts && Date.now() - lastRecovery < 60000) return
    const generation = offlineSince
    attempts++
    lastRecovery = Date.now()
    void ensureStarted().then(() => {
      if (offlineSince !== generation) return
      if (!problem) {
        lastPid = undefined
        return
      }
      retryAt = Date.now() + attempts * 1000
    })
  }
  async function state(client) {
    await observe(client)
    if (checkedDay !== localDate(Date.now()) && !history.failed) await historyTask(pruneHistory)
    const base = { online: !!client, version: client?.version || '', autoStart, glance, synced, sampledAt: Date.now(),
      history, desktop: null, agents: [], tasks: [], working: 0, pending: 0, quotas: await quotas(), problem: '' }
    if (!client) return { ...base, problem: starting ? '正在启动 Orbit…' : problem }
    let missing = false
    const [summary, desktop] = await Promise.all([client.summary().catch(err => { missing = err.status === 404 }), client.desktop().catch(() => null)])
    if (!Array.isArray(summary?.agents)) return { ...base, problem: missing
      ? '当前 Orbit 缺少插件接口。请从托盘退出旧版，再点击启动 Orbit。'
      : '暂时无法读取 Orbit 状态，正在重试。' }
    return { ...base, desktop, hostStarted: summary.hostStarted === true,
      agents: summary.agents, tasks: summary.tasks, working: summary.working, pending: summary.pending,
      problem: desktop ? '' : '悬浮窗未启用或正在操作中，工作台仍可使用。' }
  }
  async function dispatch(req, res) {
    const json = (status, value) => {
      res.writeHead(status, { 'Content-Type': 'application/json; charset=utf-8' })
      res.end(JSON.stringify(value))
    }
    const fail = (status, error = '请求无效') => json(status, { error })
    res.setHeader('Cache-Control', 'no-store')
    res.setHeader('X-Content-Type-Options', 'nosniff')
    res.setHeader('Referrer-Policy', 'no-referrer')
    if (req.headers.host !== `127.0.0.1:${port}` || (req.headers.origin !== undefined && req.headers.origin !== 'null')) return fail(403)
    if (req.method === 'GET') {
      // Public readiness marker lets the launcher reject a stale runtime.js
      // without disclosing the page ticket to a reused port.
      if (req.url === '/ready') {
        if (req.headers.origin === 'null') res.setHeader('Access-Control-Allow-Origin', 'null')
        return json(200, { instance })
      }
      const name = req.url === '/' ? 'index.html' : req.url.slice(1)
      if (!assets.has(name)) return fail(404)
      const bytes = await readFile(join(root, 'page', name))
      res.setHeader('Content-Security-Policy', "default-src 'none'; script-src 'self'; connect-src 'self'; img-src 'self'; style-src 'self' 'unsafe-inline'; base-uri 'none'; form-action 'none'")
      res.writeHead(200, { 'Content-Type': assets.get(name) + (name.endsWith('.png') ? '' : '; charset=utf-8') })
      return res.end(bytes)
    }
    if (req.url !== '/control') return fail(404)
    // A sandbox has an opaque origin. Never authorize based on Origin alone.
    if (req.headers.origin === 'null') res.setHeader('Access-Control-Allow-Origin', 'null')
    if (req.method === 'OPTIONS') {
      res.writeHead(204, { 'Access-Control-Allow-Methods': 'POST', 'Access-Control-Allow-Headers': 'Content-Type, X-Orbit-Page' })
      return res.end()
    }
    if (req.method !== 'POST' || req.headers['x-orbit-page'] !== ticket) return fail(403, '连接已过期，请重新打开插件页。')
    let raw = ''
    req.setEncoding('utf8')
    for await (const chunk of req) {
      raw += chunk
      if (raw.length > 4096) return fail(413)
    }
    let msg
    try { msg = JSON.parse(raw) } catch { return fail(400) }
    const { action, value } = msg ?? {}
    if (['historyToggle','historyClear','historySample'].includes(action)) {
      const result = await historyTask(() => changeHistory(action, value)).catch(() => false)
      if (result === false) return fail(503, '本机用量历史保存失败')
      if (!result) return fail(400, '记录已失效或设置已更改，请刷新后重试。')
      return json(200, {history:result})
    }
    if ((action === 'autostart' || action === 'glance') && typeof value?.enabled === 'boolean') {
      await enqueue(async () => {
        const next = { autoStart, glance, [action === 'glance' ? 'glance' : 'autoStart']: value.enabled }
        await mkdir(dataDir, { recursive: true })
        await atomic(file, JSON.stringify(next))
        autoStart = next.autoStart
        glance = next.glance
        if (action === 'glance') {
          today = {}
          await publish().catch(() => {})
        }
      })
      return json(200, { ok: true, synced })
    }
    if (action === 'today') {
      if (!validToday(value)) return fail(400)
      await enqueue(async () => {
        if (!glance) return
        today = Object.keys(value).length ? { ...value, todayAt: Date.now() } : {}
        await publish().catch(() => {})
      })
      return json(200, { ok: true, synced })
    }
    if (action === 'start') {
      await ensureStarted()
      return problem ? fail(503, problem) : json(200, { ok: true })
    }
    const client = await connect()
    if (action === 'state') return json(200, await state(client))
    if (!client) return fail(503, 'Orbit 尚未运行')
    if (action === 'open') {
      await client.open()
      return json(200, { ok: true })
    }
    if (action !== 'apply' || !value || typeof value !== 'object' || Array.isArray(value) || !Object.keys(value).every(key => fields.has(key))) return fail(400)
    const desktop = await client.desktop(value).catch(() => null)
    return desktop?.dock ? json(200, { desktop }) : fail(400, '请检查设置范围或稍后重试')
  }
  const server = createServer((req, res) => dispatch(req, res).catch(() => {
    if (!res.headersSent) res.writeHead(503, { 'Content-Type': 'application/json' })
    res.end(JSON.stringify({ error: '暂时无法连接本机 Orbit' }))
  }))
  await new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(port, '127.0.0.1', resolve)
  })
  try {
    await historyTask(loadHistory)
    await atomic(join(root, 'launch', 'runtime.js'), `window.orbitLauncher=${JSON.stringify({ port, ticket, instance })}\n`)
  } catch (err) { server.close(); throw err }
  // The background service can refresh quotas even when the sandbox page is hidden.
  // Never re-date the page's daily totals from this timer.
  const timer = setInterval(() => {
    if (checkedDay !== localDate(Date.now()) && !history.failed) void historyTask(pruneHistory)
    if (glance) void enqueue(() => server.listening && glance && publish())
  }, 30000)
  timer.unref?.()
  server.once('close', () => clearInterval(timer))
  if (glance) void enqueue(publish)
  if (autoStart) void ensureStarted()
  return server
}
