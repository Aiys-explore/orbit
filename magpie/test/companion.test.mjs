import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdtemp, readFile, writeFile, mkdir, cp, copyFile, rm, rename } from 'node:fs/promises'
import { createHash } from 'node:crypto'
import { runInNewContext } from 'node:vm'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { pathToFileURL } from 'node:url'
import { createServer } from 'node:net'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { setTimeout as delay } from 'node:timers/promises'
import { windows } from '../lib/quotas.mjs'

test('quota windows contain no account keys or invented balances', () => {
  assert.deepEqual(windows(null), [])
  const rows = windows({ private: { quota: { provider: 'Sample', windows: [
    { name: '5h', amount: 17, limit: 20, resetsAt: 1800000000 }, { name: 'week', used: 42 },
    { text: true, used: 1 }, { balance: 12, used: 0 }, { used: -1 }
  ] } } })
  assert.deepEqual(rows.map(r => r.usedPercent), [85, 42])
  assert.equal(rows[0].resetAt, 1800000000000)
  assert(!JSON.stringify(rows).includes('private'))
})

const windowsOnly = {skip: process.platform !== 'win32' || !process.env.ORBIT_TEST_BUILD}

async function freePort() {
  const free = createServer().listen(0,'127.0.0.1')
  await once(free,'listening')
  const port = free.address().port
  await new Promise(resolve => free.close(resolve))
  return port
}

async function waitFor(check) {
  for (let i = 0; i < 120; i++) {
    if (await check()) return
    await delay(75)
  }
  assert.fail('condition timed out')
}

async function fixture(t, native = false) {
  const parent = resolve(process.env.ORBIT_TEST_BUILD || tmpdir())
  await mkdir(parent, {recursive:true})
  const dir = await mkdtemp(join(parent, 'smoke-'))
  const pkg = join(dir, 'plugin')
  const env = { ORBIT_DATA_DIR: dir, USERPROFILE: dir, HOME: dir, MAGPIE_CONFIG_DIR: dir, ORBIT_NO_TRAY: '1',
    LOCALAPPDATA: join(dir,'Local'), APPDATA: join(dir,'Roaming'), XDG_CONFIG_HOME: join(dir,'.config'),
    WEBVIEW2_USER_DATA_FOLDER: join(dir,'WebView2'), MAGPIE_NO_ACCOUNTS:'1', MAGPIE_PLUGIN_CATALOG:'off',
    MAGPIE_ADDR: '127.0.0.1:' + await freePort(), ORBIT_NO_HUD: native ? '0' : '1' }
  const before = Object.fromEntries(Object.keys(env).map(k => [k,process.env[k]]))
  Object.assign(process.env, env)
  const cleanup = []
  t.after(async () => {
    try {
      for (const stop of cleanup.reverse()) await stop()
      const daemon = await get('daemon').catch(()=>null)
      if (daemon) {
        const base = `http://127.0.0.1:${daemon.port}/api/`
        const health = await fetch(base+'health',{redirect:'error',signal:AbortSignal.timeout(1500)}).then(r=>r.json()).catch(()=>null)
        if (health?.pid === daemon.pid) {
          await fetch(base+'shutdown',{method:'POST',redirect:'error',headers:{'X-Orbit-Token':daemon.token}})
          await waitFor(() => get('daemon').then(()=>false,()=>true))
        }
      }
    } finally {
      for (const [key,val] of Object.entries(before)) {
        if (val === undefined) delete process.env[key]
        else process.env[key] = val
      }
    }
    await rm(dir,{recursive:true,force:true,maxRetries:10,retryDelay:100})
  })
  const get = async name => JSON.parse(await readFile(join(dir, name + '.json'), 'utf8'))
  await cp(new URL('../', import.meta.url), pkg, { recursive: true, filter: p => !p.includes('runtime.js') })
  const exe = join(pkg,'bin/orbit.exe')
  if (process.env.ORBIT_TEST_EXE) {
    await mkdir(join(pkg,'bin'),{recursive:true})
    await copyFile(process.env.ORBIT_TEST_EXE, exe)
    await writeFile(join(pkg,'bin/sha256.txt'),createHash('sha256').update(await readFile(exe)).digest('hex'))
  }
  await writeFile(join(dir, 'hud.json'), JSON.stringify({hidden:true}))
  const port = await freePort()
  const runtime = async () => JSON.parse((await readFile(join(pkg,'launch/runtime.js'),'utf8')).split('=')[1])
  const url=`http://127.0.0.1:${port}`
  const call = async (action,value,auth,origin='null') => fetch(url+'/control',{method:'POST',headers:{Origin:origin,'X-Orbit-Page':auth ?? (await runtime()).ticket},body:JSON.stringify({action,value})})
  return {get, pkg, dir, port, runtime, url, call, cleanup, exe}
}

test('isolated Windows daemon, concurrent launch, restricted page and settings', windowsOnly, async t => {
  const {get,pkg,port,runtime,url,call,cleanup} = await fixture(t,true)
  const {serveOrbit} = await import(pathToFileURL(join(pkg,'lib/service.mjs')))
  const server = await serveOrbit({port,autoStart:false})
  cleanup.push(() => new Promise(resolve => {server.close(resolve); server.closeAllConnections()}))
  const {ticket} = await runtime()
  for (const path of ['/runtime.js','/launch/runtime.js','/api/state','/bin/orbit.exe','/daemon.json']) assert.equal((await fetch(url+path)).status,404)
  assert.equal((await call('start',{},'bad')).status,403)
  assert.equal((await call('state',{},ticket,'https://example.org')).status,403)
  assert.equal((await call('state').then(r=>r.json())).online,false)
  const launch = () => spawn(join(pkg,'bin/orbit.exe'),['serve','--no-browser'],{windowsHide:true,stdio:'ignore'})
  const children = [launch(),launch(),launch()]
  const exits = children.map(child=>once(child,'exit'))
  assert.equal((await call('start')).status,200)
  const info = await get('daemon')
  for(let i=0;i<60 && children.filter(c=>c.exitCode===null).length>1;i++) await delay(50)
  assert(children.filter(c=>c.exitCode===null).every(c=>c.pid===info.pid))
  for (const [i,child] of children.entries()) if (child.pid!==info.pid) assert.equal((await exits[i])[0],0)
  assert.equal((await call('start')).status,200)
  assert.equal((await get('daemon')).pid,info.pid)
  assert.equal((await call('shutdown')).status,400)
  assert.equal((await call('apply',{cmd:'whoami'})).status,400)
  assert.equal((await call('apply',{icons:0})).status,400)
  for (const mode of ['glass','mini','edge','classic','float']) {
    const resp=await call('apply',{mode,through:true,opacity:0,outline:0,still:true})
    assert.equal(resp.status,200)
    assert.equal((await get('hud')).mode,mode)
  }
  assert.equal((await call('apply',{agentOrder:'codex,claude'})).status,400)
  assert.equal((await call('apply',{agentOrder:'codex,claude,zcode,minimax-code,deepseek',hiddenAgents:'zcode'})).status,200)
  assert.equal((await get('hud')).hiddenAgents,'zcode')
  assert.equal((await call('today',{calls:4,token:'no'})).status,400)
  assert.equal((await call('today',{calls:4},'bad')).status,403)
  await Promise.all([call('autostart',{enabled:false}),call('glance',{enabled:true})])
  assert.deepEqual(await get('magpie'),{autoStart:false,glance:true})
  assert.equal((await call('today',{calls:4,cost:1.25,input:10,output:20}).then(r=>r.json())).synced,true)
  assert.deepEqual(await get('magpie'),{autoStart:false,glance:true})
  assert.equal((await call('glance',{enabled:false}).then(r=>r.json())).synced,true)
  const sample=await call('state').then(r=>r.json())
  assert(sample.online && sample.desktop.screens.length>0)
  assert(!JSON.stringify(sample).includes(info.token))
  for (const edge of ['top','bottom','left','right']) {
    const {desktop} = await call('apply',{mode:'edge',edge,offset:0.24}).then(r=>r.json())
    assert.equal(desktop.dock.edge,edge)
    assert.equal(desktop.dock.offset,0.24)
    assert(desktop.dock.hidden && desktop.dock.through)
  }
  assert.equal((await call('apply',{through:false,hidden:false})).status,200)
  const restored = await get('hud')
  assert.equal(restored.through,false)
  assert.equal(restored.hidden,false)
  assert.equal(restored.mode,'edge')
  assert.equal(restored.edge,'right')
  assert.equal((await call('autostart',{enabled:false})).status,200)
  assert.equal((await get('magpie')).autoStart,false)
})

test('parallel enable, bind failure, port change, ticket rotation and stale launch page', async t => {
  const {pkg,port,runtime,url,call,cleanup} = await fixture(t)
  const {OrbitPlugin} = await import(pathToFileURL(join(pkg,'index.mjs')))
  const enable = (p=port) => OrbitPlugin({}, {port:p,autoStart:false})
  const blocker = createServer().listen(port,'127.0.0.1')
  await once(blocker,'listening')
  try { await assert.rejects(enable(),{code:'EADDRINUSE'}) }
  finally { await new Promise(resolve=>blocker.close(resolve)) }
  const hooks = await Promise.all(Array.from({length:12},()=>enable()))
  cleanup.push(hooks[0].dispose)
  assert(hooks.every(h=>h===hooks[0]))
  const old = await runtime()
  const other = await enable(await freePort())
  cleanup.push(other.dispose)
  await hooks[0].dispose()
  assert.equal((await fetch(`http://127.0.0.1:${(await runtime()).port}/ready`)).status,200)
  await other.dispose()
  const current = await enable()
  cleanup.push(current.dispose)
  assert.equal((await call('state',{},old.ticket)).status,403)
  assert.equal((await call('state')).status,200)
  const fresh = await runtime()
  const ready = await fetch(url+'/ready',{headers:{Origin:'null'}})
  assert.equal(ready.headers.get('access-control-allow-origin'),'null')
  assert.deepEqual(await ready.json(),{instance:fresh.instance})
  const window = {}
  let attempts=0, navigated
  await runInNewContext(await readFile(join(pkg,'launch/boot.js'),'utf8'), {
    window, magpie:{ready:Promise.resolve()}, URL, AbortSignal, fetch,
    setTimeout:(fn,ms)=>ms===300 ? setTimeout(fn,1) : setTimeout(fn,ms).unref(), clearTimeout,
    location:{href:url,replace:href=>{navigated=href}},
    document:{getElementById:()=>({}),createElement:()=>({remove(){}}),
      head:{append(script){window.orbitLauncher=attempts++ ? fresh : old; script.onload()}}}
  })
  assert.equal(attempts,2)
  assert(navigated===url+'/#'+fresh.ticket)
  await current.dispose()
  await assert.rejects(fetch(url+'/ready'))
})

test('page retries temporary outages and stops sending revoked tickets', async () => {
  const window = {}
  const states = []
  let poll, stopped = false, requests = 0
  runInNewContext(await readFile(new URL('../page/bridge.js',import.meta.url),'utf8'), {
    window, parent:window, location:{hash:'#'+'a'.repeat(64)}, AbortSignal,
    document:{addEventListener(){}}, setInterval:fn=>{poll=fn}, clearInterval:()=>{stopped=true},
    fetch:async () => {
      if (++requests===1) throw new Error('offline')
      return requests===2 ? Response.json({online:true}) : Response.json({}, {status:403})
    }
  })
  window.orbit.onState(data=>states.push(data))
  await waitFor(()=>states.length===1)
  assert.match(states[0].problem,/重试/)
  await poll()
  assert(states[1].online)
  await poll()
  assert(stopped)
  assert.match(states[2].problem,/过期/)
  await poll()
  await assert.rejects(window.orbit.send('start'),/过期/)
  assert.equal(requests,3)
})

test('Windows crash recovery, plugin restart and clean quit', windowsOnly, async t => {
  const {get,pkg,exe,port,call,cleanup,dir} = await fixture(t)
  const child = spawn(exe,['serve','--no-browser','--no-tray','--no-hud'],{windowsHide:true,stdio:'ignore'})
  const exited = once(child,'exit')
  const {OrbitPlugin} = await import(pathToFileURL(join(pkg,'index.mjs')))
  const enable = async () => {
    const hooks = await OrbitPlugin({}, {port,autoStart:true})
    cleanup.push(hooks.dispose)
    return hooks
  }
  await waitFor(()=>get('daemon').then(info=>info.pid===child.pid,()=>false))
  const plugin = await enable()
  const state = () => call('state').then(r=>r.json())
  assert((await state()).online)
  await plugin.dispose()
  assert.equal((await get('daemon')).pid,child.pid)
  await enable()
  assert((await state()).online)
  child.kill()
  await exited
  const crashed = Date.now()
  let release
  if (process.env.ORBIT_TEST_PYTHON) {
    // Windows CRT readers do not share DELETE. Hold our abandoned descriptor
    // across the first replacement, then release it without changing any data.
    const reader = spawn(process.env.ORBIT_TEST_PYTHON, ['-I','-c',
      'import sys,time; f=open(sys.argv[1],"rb"); print("locked",flush=True); time.sleep(float(sys.argv[2]))',
      join(dir,'daemon.json'),process.env.ORBIT_TEST_LONG_LOCK==='1'?'9.5':'6.4'], {windowsHide:true,stdio:['ignore','pipe','ignore']})
    release = once(reader,'exit')
    await Promise.race([once(reader.stdout,'data'),release.then(()=>assert.fail('reader not ready'))])
  }
  assert(!(await state()).online)
  await delay(4100)
  await state()
  const transitions=[]
  try {
    await waitFor(async ()=>{
      const result=await state()
      const phase=result.online?'online':result.problem||'offline'
      if (transitions.at(-1)?.phase!==phase) transitions.push({ms:Date.now()-crashed,phase})
      return result.online
    })
  } finally {
    if(release)await release
    t.diagnostic(JSON.stringify({transitions,retainedTemp:await readFile(join(dir,'daemon.json.tmp')).then(()=>true,()=>false)}))
  }
  if(release && process.env.ORBIT_TEST_LONG_LOCK==='1')assert(transitions.some(x=>x.phase.includes('无法更新本机连接记录')))
  const next = await get('daemon')
  assert.notEqual(next.pid,child.pid)
  const results = await Promise.all(Array.from({length:10},()=>call('start')))
  assert(results.every(r=>r.status===200))
  assert.equal((await get('daemon')).pid,next.pid)
  await fetch(`http://127.0.0.1:${next.port}/api/shutdown`,{method:'POST',redirect:'error',headers:{'X-Orbit-Token':next.token}})
  await waitFor(()=>get('daemon').then(()=>false,()=>true))
  assert(!(await state()).online)
  await delay(4100)
  assert(!(await state()).online)
  await delay(500)
  assert(!(await state()).online)
  await assert.rejects(fetch(`http://127.0.0.1:${next.port}/api/health`))
})

test('recovery stops after three failed attempts and still permits manual start',windowsOnly,async t=>{
  const {get,pkg,dir,exe,port,call,cleanup}=await fixture(t)
  const child=spawn(exe,['serve','--no-browser','--no-tray','--no-hud'],{windowsHide:true,stdio:'ignore'})
  const exit=once(child,'exit')
  await waitFor(()=>get('daemon').then(info=>info.pid===child.pid,()=>false))
  const {serveOrbit}=await import(pathToFileURL(join(pkg,'lib/service.mjs')))
  const server=await serveOrbit({port,autoStart:true})
  cleanup.push(()=>new Promise(resolve=>{server.close(resolve);server.closeAllConnections()}))
  const state=()=>call('state').then(r=>r.json())
  assert((await state()).online)
  // Prevent installation in this synthetic profile only.
  const obstacle=join(dir,'companion')
  await writeFile(obstacle,'fixture',{flag:'wx'})
  child.kill()
  await exit
  assert(!(await state()).online)
  await delay(4100)
  for(const delayMs of [1150,2150,3150]){
    assert.match((await state()).problem,/正在启动/)
    await waitFor(async()=>/启动失败/.test((await state()).problem))
    await delay(delayMs)
  }
  await rename(obstacle,join(dir,'unblocked-fixture'))
  assert.match((await state()).problem,/启动失败/)
  await delay(500)
  assert(!(await state()).online)
  assert.equal((await call('start')).status,200)
  assert((await state()).online)
})
