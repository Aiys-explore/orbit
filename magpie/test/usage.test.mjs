import test from 'node:test'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import { windows } from '../lib/quotas.mjs'

test('quota cache distinguishes zero, reset pending, balance, unlimited and failed read', () => {
  const rows = windows({ privateKey: { at: 1800000000, quota: {
    provider: 'Demo', user: 'privateUser', readError: 'privateError', windows: [
      { used: 0 }, { used: 0, notReadSince: '2026-01-01T00:00:00Z' },
      { used: 0, balance: 7 }, { used: 0, balanceText: 'credit' },
      { used: 0, unlimited: true }, { used: null }, { used: '0' },
      { amount: 79999, limit: 100000 }, { used: 99.999 }, { text: true, used: 100 }
    ]
  } } })
  assert.deepEqual(rows.map(r => r.usedPercent), [0, null, 79.999, 99.999])
  assert.equal(rows[1].pending, true)
  assert(rows.every(r => r.stale && r.readAt === 1800000000000))
  assert(!JSON.stringify(rows).includes('private'))
})

// Reuse the optional DOM harness without adding a runtime dependency.
const require = createRequire(new URL('../../.orbit-build-c/dom/test.cjs', import.meta.url))
let jsdom
try { jsdom = require.resolve('jsdom') } catch {}
const dom = (name, run) => test(name, { skip: !jsdom && 'requires jsdom in .orbit-build-c/dom' }, async t => {
  const read = file => readFileSync(new URL('../page/' + file, import.meta.url), 'utf8')
  const w = new (require(jsdom).JSDOM)(read('index.html'), {runScripts:'outside-only', pretendToBeVisual:true}).window
  t.after(() => w.close())
  const calls = []
  let state, tick
  w.setInterval = fn => { tick = fn }
  w.orbit = { onState(fn) { state = fn }, usage(period) {
    return new Promise((resolve, reject) => calls.push({period, resolve, reject}))
  } }
  w.eval(read('ui.js'))
  const $ = selector => w.document.querySelector(selector)
  $('[data-view=usage]').click()
  await run({ $, calls, state, tick, w })
})
const flush = () => new Promise(resolve => setImmediate(resolve))

dom('late period, partial data, missing vs zero and full-period shares', async ({ $, calls, w }) => {
  $('[data-period="7d"]').click()
  calls[1].resolve({period:'7d', calls:10, cost:2, errors:0, input:-1, models:[
    {model:'A', calls:3, cost:0}, {model:'B', calls:1, cost:1}, null
  ]})
  await flush()
  calls[0].resolve({period:'today', calls:999})
  await flush()
  assert.equal($('#calls').textContent, '10')
  assert.equal($('#errors').textContent, '0')
  for (const id of ['#input','#output','#cacheRead']) assert.equal($(id).textContent, '—')
  assert.equal($('.share b').textContent, '30%')
  $('#modelSort').value = 'cost'
  $('#modelSort').dispatchEvent(new w.Event('change'))
  assert.equal($('.model b').textContent, 'B')
  assert.equal($('.share b').textContent, '50%')
  assert.equal(calls.length, 2)
})

dom('malformed, empty, rejected, retry and stale refresh', async ({ $, calls, w, tick }) => {
  calls[0].resolve({period:'today'})
  await flush()
  assert.match($('#usageMessage').textContent, /无法/)
  $('#refresh').click()
  calls[1].resolve({period:'today',calls:0})
  await flush()
  assert.match($('#usageMessage').textContent, /暂无/)
  $('#refresh').click()
  calls[2].resolve({period:'today',errors:1})
  await flush()
  assert.equal($('#cost').textContent, '—')
  w.Date.now = () => Date.now() + 61000
  tick()
  calls[3].reject(new Error('privateError'))
  await flush()
  assert($('#summary').hidden && !$('#refresh').disabled)
  assert(!$('#usageMessage').textContent.includes('private'))
  $('[data-view=overview]').click()
  w.Date.now = () => Date.now() + 121000
  tick()
  assert.equal(calls.length, 4)
})

dom('daemon offline does not block host usage or turn expired cache into alerts', async ({ $, calls, state }) => {
  state({online:false, quotas:[{usedPercent:100,resetAt:Date.now()-1}, {usedPercent:null,pending:true}]})
  calls[0].resolve({period:'today',calls:1,cost:0})
  await flush()
  assert.equal($('#cost').textContent, '$0.00')
  assert.equal($('#quotas progress'), null)
  assert(!$('#quotas').textContent.includes('已用尽'))
  state({online:false, quotas:null})
  assert.match($('#quotas').textContent, /失败/)
  state({online:false, quotas:[]})
  assert.match($('#quotas').textContent, /暂无/)
})

dom('quota boundaries, old readings and the reset crossing', ({ $, state, tick, w }) => {
  const now = Date.now()
  w.Date.now = () => now
  const quotas = [79.999, 80, 99.999, 100].map(usedPercent =>
    ({usedPercent, readAt:now, resetAt:now+2000}))
  quotas.push({usedPercent:100, readAt:now-86400001})
  state({online:true, quotas})
  const rows = [...w.document.querySelectorAll('.quota')]
  assert.deepEqual(rows.map(r => r.className), ['quota','quota warning','quota warning','quota exhausted','quota'])
  assert.match(rows[0].textContent, /<80%/)
  assert.match(rows[2].textContent, /<100%/)
  assert.match(rows[4].textContent, /历史缓存/)
  state({online:true, quotas})
  assert.equal($('.quota'), rows[0])
  w.Date.now = () => now+2001
  tick()
  assert.equal($('.quota progress')?.parentElement.textContent.includes('历史缓存'), true)
  assert.equal($('.exhausted'), null)
})

dom('desktop totals stay on today, redact model details and discard late reads after switch-off', async ({ $, calls, state, w }) => {
  const sent = []
  w.orbit.send = async (action, value) => { sent.push([action,JSON.parse(JSON.stringify(value))]); return {synced:true} }
  state({online:true,glance:true,synced:true})
  assert.equal(calls.length,1)
  $('[data-period="7d"]').click()
  calls[1].resolve({period:'7d',cost:123})
  calls[0].resolve({period:'today',calls:2,cost:0.012,input:300,output:40,models:[{model:'private'}],user:'private'})
  await flush()
  assert.deepEqual(sent,[['today',{calls:2,cost:0.012,input:300,output:40}]])
  state({online:true,glance:false})
  $('#glance').click()
  await flush()
  assert.equal(calls[2].period,'today')
  $('#glance').click()
  await flush()
  calls[2].resolve({period:'today',calls:9})
  await flush()
  assert.deepEqual(sent.slice(1),[['glance',{enabled:true}],['glance',{enabled:false}]])
})
