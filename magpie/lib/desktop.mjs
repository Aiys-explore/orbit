import { createHash, randomUUID } from 'node:crypto'
import { spawn } from 'node:child_process'
import { mkdir, readFile, rename, unlink, writeFile } from 'node:fs/promises'
import { homedir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { setTimeout as delay } from 'node:timers/promises'

export const root = fileURLToPath(new URL('../', import.meta.url))
export const dataDir = resolve(process.env.ORBIT_DATA_DIR || (process.env.LOCALAPPDATA ? join(process.env.LOCALAPPDATA, 'Orbit') : join(homedir(), '.orbit')))
export const validPort = n => Number.isInteger(n) && n > 0 && n <= 65535
export async function jsonFile(file) {
  try { return JSON.parse(await readFile(file, 'utf8')) } catch { return null }
}
export async function atomic(file, data) {
  const tmp = `${file}.${randomUUID()}`
  try {
    await writeFile(tmp, data, { flag: 'wx', mode: 0o600 })
    await rename(tmp, file)
  } catch (err) {
    if (err.code !== 'EEXIST') await unlink(tmp).catch(() => {})
    throw err
  }
}

// Only the daemon descriptor supplies the port. Never follow its URL or a redirect.
export async function connect(dir = dataDir) {
  const info = await jsonFile(join(dir, 'daemon.json'))
  if (!validPort(info?.port) || !Number.isSafeInteger(info.pid) || info.pid < 1 || !/^[a-f0-9]{48}$/.test(info.token)) return null
  const base = `http://127.0.0.1:${info.port}/api/`
  const request = async (path, body) => {
    const res = await fetch(base + path, {
      method: body ? 'POST' : 'GET', redirect: 'error', signal: AbortSignal.timeout(path === 'health' ? 1200 : 2600),
      headers: path === 'health' ? {} : { 'X-Orbit-Token': info.token, 'Content-Type': 'application/json' },
      body: body ? JSON.stringify(body) : undefined
    })
    if (!res.ok) throw Object.assign(new Error('Orbit request failed'), { status: res.status })
    return res.json()
  }
  const health = await request('health').catch(() => null)
  if (!health?.ok || info.pid !== health.pid) return null
  return {
    version: health.version, pid: info.pid,
    usage: sample => request('companion/usage', sample),
    summary: () => request('companion'), desktop: patch => request('hud', patch), open: () => request('panel/open', {})
  }
}

const digest = bytes => createHash('sha256').update(bytes).digest('hex')
async function install() {
  if (process.platform !== 'win32' || process.arch !== 'x64') throw new Error('Windows x64 required')
  const hash = (await readFile(join(root, 'bin', 'sha256.txt'), 'utf8')).trim()
  if (!/^[a-f0-9]{64}$/.test(hash)) throw new Error('Invalid digest')
  const dir = join(dataDir, 'companion', hash.slice(0, 16))
  const exe = join(dir, 'orbit.exe')
  if (await readFile(exe).then(bytes => digest(bytes) === hash, () => false)) return exe
  const bytes = await readFile(join(root, 'bin', 'orbit.exe'))
  if (digest(bytes) !== hash) throw new Error('Package mismatch')
  await mkdir(dir, { recursive: true })
  try { await atomic(exe, bytes) } catch (err) {
    // A different host may already have installed and launched this file.
    if (!await readFile(exe).then(data => digest(data) === hash, () => false)) throw err
  }
  return exe
}

let launching
async function launch() {
  if (await connect()) return
  const exe = await install()
  if (await connect()) return
  // Persist outside the package so an update does not replace a running binary.
  const env = { ...process.env, ORBIT_DATA_DIR: dataDir, ORBIT_LAUNCHER: 'magpie' }
  for (const key of Object.keys(env)) if (/^MAGPIE_/i.test(key)) delete env[key]
  const child = spawn(exe, ['serve', '--no-browser'], { cwd: dataDir, env, stdio: 'ignore', detached: true, windowsHide: true })
  let failed = ''
  child.on('error', () => { failed = 'spawn' })
  child.on('exit', code => { if (code !== 0) failed = code === 73 ? 'descriptor' : 'exit' })
  child.unref()
  const deadline = Date.now() + 9500
  while (!failed && Date.now() < deadline) {
    await delay(150)
    if (await connect()) return
  }
  throw Object.assign(new Error('Startup failed'), { phase: failed || 'health' })
}
export function start() {
  return launching ??= launch().finally(() => { launching = null })
}
