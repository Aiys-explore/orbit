import test from 'node:test'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { cp, mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { createServer } from 'node:net'
import { once } from 'node:events'
import { recentDays } from '../lib/service.mjs'

const date = at => new Date(at).toLocaleDateString('sv-SE')
const noon = offset => new Date(2026, 2, 25 + offset, 12).getTime()
const row = (at, totals) => ({date:date(at), at, ...totals})

test('30 local dates only, no filling gaps, no model fields or duplicate dates', () => {
  const now = noon(0)
  const days = Array.from({length:35}, (_,i)=>row(noon(1-i),{input:i}))
  days.push(row(now-100, {input:900}), row(now, {model:'private'}), row(now-1,{calls:-1}))
  const result = recentDays(days, now)
  assert.equal(result.length,30)
  assert.equal(result[0].date,date(noon(-29)))
  assert.deepEqual(result.at(-1),row(now,{input:1}))
  assert.deepEqual(recentDays([row(noon(-5),{calls:0}),row(now,{output:0})],now),
    [row(noon(-5),{calls:0}),row(now,{output:0})])
})

async function fixture(t) {
  const base = fileURLToPath(new URL('../../.orbit-build-c/round4/',import.meta.url))
  await mkdir(base,{recursive:true})
  const dir = await mkdtemp(join(base,'history-test-'))
  const file = join(dir,'usage-history.json')
  const previous = {ORBIT_DATA_DIR:process.env.ORBIT_DATA_DIR,MAGPIE_CONFIG_DIR:process.env.MAGPIE_CONFIG_DIR}
  let server, port, ticket
  const close = async () => {
    if (!server?.listening) return
    await new Promise(resolve=>{server.close(resolve);server.closeAllConnections()})
    const probe = createServer().listen(port,'127.0.0.1')
    await once(probe,'listening')
    await new Promise(resolve=>probe.close(resolve))
  }
  t.after(async () => {
    await close()
    for (const [key,value] of Object.entries(previous)) {
      if (value === undefined) delete process.env[key]
      else process.env[key] = value
    }
    await rm(dir,{recursive:true,force:true,maxRetries:3})
  })
  Object.assign(process.env,{ORBIT_DATA_DIR:dir,MAGPIE_CONFIG_DIR:dir})
  await cp(new URL('../lib/',import.meta.url),join(dir,'lib'),{recursive:true})
  await mkdir(join(dir,'launch'))
  const {serveOrbit} = await import(pathToFileURL(join(dir,'lib/service.mjs')))
  const start = async () => {
    await close()
    const probe = createServer().listen(0,'127.0.0.1')
    await once(probe,'listening')
    port = probe.address().port
    await new Promise(resolve=>probe.close(resolve))
    server = await serveOrbit({port,autoStart:false})
    ticket = JSON.parse((await readFile(join(dir,'launch/runtime.js'),'utf8')).split('=')[1]).ticket
  }
  async function call(action,value,status=200,auth=ticket) {
    const res = await fetch('http://127.0.0.1:'+port+'/control',{method:'POST',redirect:'error',
      headers:{Origin:'null','X-Orbit-Page':auth},body:JSON.stringify({action,value})})
    assert.equal(res.status,status)
    return res.json()
  }
  return {start,call,file,dir,disk:async()=>JSON.parse(await readFile(file,'utf8'))}
}

test('authenticated opt-in, serialization, rollover, retention, prefs, pause and erase', async t => {
  const {start,call,disk,dir} = await fixture(t)
  let now = noon(0)
  t.mock.method(Date,'now',()=>now)
  await start()
  const initial = (await call('state')).history
  assert.equal(initial.enabled,false)
  await call('historyToggle',{enabled:true,epoch:initial.epoch},403,'wrong')
  await call('historySample',{period:'today',epoch:initial.epoch,at:now,totals:{calls:1}},400)
  await assert.rejects(disk(),{code:'ENOENT'})
  const {epoch} = (await call('historyToggle',{enabled:true,epoch:initial.epoch})).history
  const sample = {period:'today',epoch,at:now,totals:{calls:0,input:0,output:2,cost:0}}
  for (const patch of [{period:'7d'},{period:'30d'},{at:now-90000},{at:now+1},{totals:{}},
    {totals:{model:'private',calls:2}},{totals:{input:-1}},{path:'private'}]) {
    await call('historySample',{...sample,...patch},400)
  }
  await Promise.all([call('historySample',sample),call('historySample',{...sample,at:now-1,totals:{calls:99}}),
    call('autostart',{enabled:false}),call('glance',{enabled:true})])
  assert.deepEqual(await disk(),{enabled:true,days:[row(now,sample.totals)]})
  assert.deepEqual(JSON.parse(await readFile(join(dir,'magpie.json'),'utf8')),{autoStart:false,glance:true})
  const next = new Date(now)
  next.setHours(24,0,1,0)
  now = next.getTime()
  await call('historySample',{...sample,at:now-2000},400)
  await call('historySample',{...sample,at:now,totals:{input:1}})
  assert.equal((await disk()).days.length,2)
  const paused = (await call('historyToggle',{epoch,enabled:false})).history
  await call('historySample',{...sample,at:now},400)
  assert.equal(paused.days.length,2)
  now = next.setDate(next.getDate()+29)
  assert.equal((await call('state')).history.days.length,1)
  assert.equal((await disk()).days.length,1)
  await start()
  const h = (await call('state')).history
  assert(!h.enabled && h.days.length===1)
  const active = (await call('historyToggle',{enabled:true,epoch:h.epoch})).history
  await call('historyClear',{epoch:active.epoch},400)
  await call('historyClear',{epoch:active.epoch,confirm:true})
  await call('historySample',{...sample,at:now,epoch:active.epoch},400)
  assert.deepEqual(await disk(),{enabled:false,days:[]})
})

test('unreadable history stays untouched until explicit clear, failed writes do not enable', async t => {
  const {start,call,file,disk} = await fixture(t)
  await writeFile(file,'{')
  await start()
  const h = (await call('state')).history
  assert(h.failed && !h.enabled)
  assert.equal(await readFile(file,'utf8'),'{')
  await call('historyClear',{confirm:true,epoch:h.epoch})
  assert.deepEqual(await disk(),{enabled:false,days:[]})
  const {epoch} = (await call('state')).history
  await rm(file)
  await mkdir(file)
  await call('historyToggle',{epoch,enabled:true},503)
  assert.equal((await call('state')).history.enabled,false)
})

const require = createRequire(new URL('../../.orbit-build-c/dom/test.cjs',import.meta.url))
let jsdom
try { jsdom = require.resolve('jsdom') } catch {}
const flush = () => new Promise(resolve=>setImmediate(resolve))
const dom = (name, run) => test(name, {skip:!jsdom && 'requires jsdom'}, async t => {
  const read = file => readFile(new URL('../page/'+file,import.meta.url),'utf8')
  const w = new (require(jsdom).JSDOM)(await read('index.html'), {runScripts:'outside-only',pretendToBeVisual:true}).window
  t.after(()=>w.close())
  const calls = [], sent = []
  let state, tick, now = noon(0)
  const clock = at => { now = at }
  w.Date.now = () => now
  w.setInterval = fn => { tick = fn }
  let history = {enabled:false,days:[],revision:1,epoch:1}
  const update = (patch, glance=false) => {
    history = {...history,...patch,revision:history.revision+1}
    state({online:glance,glance,history,quotas:[]})
  }
  w.orbit = {
    onState(fn) { state=fn },
    usage(period) {return new Promise((resolve,reject)=>calls.push({period,resolve,reject}))},
    async send(action,data) {
      const value = JSON.parse(JSON.stringify(data))
      sent.push({action,value})
      if (action==='historySample') history = {...history,days:recentDays([...history.days,row(value.at,value.totals)],now)}
      if (action==='historyToggle') history = {...history,enabled:value.enabled,epoch:history.epoch+1}
      if (action==='historyClear') history = {enabled:false,days:[],epoch:history.epoch+1,revision:history.revision}
      history = {...history,revision:history.revision+1}
      return {history,synced:true}
    }
  }
  w.eval(await read('ui.js'))
  await run({w,$:id=>w.document.getElementById(id),calls,sent,update,tick,clock})
})

dom('one today request feeds glance and history, no series from other periods, zero vs gaps', async ({w,$,calls,sent,update}) => {
  update({enabled:true,days:[row(noon(-1),{calls:2}),row(noon(-3),{input:80})]},true)
  w.document.querySelector('[data-view=usage]').click()
  assert.equal(calls.length,1)
  w.document.querySelector('[data-period="30d"]').click()
  calls[1].resolve({period:'30d',input:999})
  calls[0].resolve({period:'today',input:0,cost:0,calls:0,models:[{model:'private'}],user:'private'})
  await flush()
  assert.deepEqual(sent.map(x=>x.action).sort(),['historySample','today'])
  assert(!JSON.stringify(sent).includes('private'))
  assert.equal($('input').textContent,'999')
  const rows=$('historyRows').children
  assert.equal(rows.length,7)
  assert.equal(rows[0].lastChild.textContent,'0')
  assert.equal(rows[1].lastChild.textContent,'—')
  assert.equal(rows[2].lastChild.textContent,'未记录')
  $('historyRange').value='30'
  $('historyRange').onchange()
  assert.equal(rows.length,30)
  $('historyMetric').value='cost'
  $('historyMetric').onchange()
  assert.equal(rows[0].lastChild.textContent,'$0.00')
})

dom('offline daemon, independent opt-in, cancel, confirm and discard late response', async ({$,calls,sent,update,clock,tick}) => {
  update({})
  assert.equal(calls.length,0)
  $('historyEnabled').click()
  assert($('historyEnabled').checked && $('historyEnabled').disabled)
  await flush()
  calls[0].resolve({period:'today',calls:1})
  await flush()
  $('historyClear').click()
  $('historyCancel').click()
  assert.equal(sent.length,2)
  clock(noon(0)+61000)
  tick()
  $('historyClear').click()
  $('historyErase').click()
  await flush()
  calls[1].resolve({period:'today',calls:42})
  await flush()
  assert.deepEqual(sent.map(x=>x.action),['historyToggle','historySample','historyClear'])
  assert(!$('historyEnabled').checked && $('historyPlot').hidden)
})

dom('wrong period, failure, stale and cross-midnight responses are never saved', async ({$,calls,sent,update,tick,clock}) => {
  update({enabled:true})
  calls[0].resolve({period:'7d',calls:23})
  await flush()
  assert.match($('historyStatus').textContent,/重试/)
  clock(noon(0)+60000)
  tick()
  calls[1].reject(new Error('private'))
  await flush()
  assert(!$('historyStatus').textContent.includes('private'))
  clock(noon(0)+120000)
  tick()
  clock(noon(0)+210000)
  calls[2].resolve({period:'today',calls:3})
  await flush()
  clock(noon(0)+12*3600000-1000)
  tick()
  clock(noon(0)+12*3600000+1000)
  tick()
  calls[4].resolve({period:'today',calls:7})
  calls[3].resolve({period:'today',calls:900})
  await flush()
  assert.deepEqual(sent.map(x=>x.value.totals.calls),[7])
})
