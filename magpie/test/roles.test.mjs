import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import test from 'node:test'
import { setTimeout as wait } from 'node:timers/promises'

const require = createRequire(new URL('../../.orbit-build-c/dom/test.cjs', import.meta.url))
let JSDOM
try { ({ JSDOM } = require('jsdom')) } catch {}

for (const plugin of [true, false]) {
  test((plugin ? 'Magpie' : 'Workbench') + ' role controls, pin, empty set and reset', {
    skip: !JSDOM && 'requires jsdom in .orbit-build-c/dom'
  }, async t => {
    const base = plugin ? '../page/' : '../../internal/web/assets/'
    const read = name => readFileSync(new URL(base + name, import.meta.url), 'utf8')
    const w = new JSDOM(read('index.html'), {
      url: 'http://localhost/?token=fixture#setup', runScripts: 'outside-only', pretendToBeVisual: true
    }).window
    t.after(() => w.close())
    const $ = s => w.document.querySelector(s)
    const dock = { firstAgent:'deepseek', agentOrder:'', hiddenAgents:'', mode:'classic',
      edge:'top', theme:'light', icons:100, opacity:24, outline:42, text:100, scale:1, offset:.5 }
    const writes = []
    const apply = patch => { writes.push(JSON.parse(JSON.stringify(patch))); Object.assign(dock,patch) }
    if (plugin) {
      w.orbit = {
        onState(fn) { fn({ online:true, agents:['claude','codex','zcode','minimax-code','deepseek'].map(agent =>
          ({agent, status:agent==='codex'?'error':'idle', count:agent==='codex'?2:0, connected:true})), desktop:{dock} }) },
        async send(key, patch) { assert.equal(key,'apply'); apply(patch) }
      }
      w.eval(read('ui.js'))
      $('[data-view=appearance]').click()
    } else {
      w.scrollTo = ()=>{}
      w.matchMedia = () => ({matches:false, addEventListener(){}})
      w.EventSource = class { addEventListener(type,fn){ if (type==='state') fn({data:'{}'}) } }
      w.HTMLElement.prototype.scrollIntoView = () => {}
      w.fetch = async (url, opts) => {
        if (url === '/api/hud' && opts.body) apply(JSON.parse(opts.body))
        return {ok:true, json:async () => ({dock:{...dock},screens:[]})}
      }
      for (const el of w.document.querySelectorAll('script[src]')) {
        const file = el.getAttribute('src').split('/').pop()
        if (file !== 'app.js') w.eval(read(file))
      }
      w.eval(read('app.js'))
      $('#hud-toggle').click()
      await wait(10)
    }
    const act = (id, action) => $('[data-role="'+id+'"] [data-action="'+action+'"]').click()
    assert.equal($('.role-row').dataset.role, 'deepseek')
    assert.ok($('.role-row [data-action=up]').disabled)
    act('deepseek','down')
    act('zcode','up')
    for (const id of ['claude','codex','zcode','minimax-code','deepseek']) act(id,'toggle')
    await wait(230)
    assert.equal(dock.firstAgent,'')
    assert.equal(dock.agentOrder,'claude,deepseek,zcode,codex,minimax-code' + (plugin ? ',gemini,cursor,opencode,copilot,qwen' : ''))
    assert.equal(dock.hiddenAgents,'claude,codex,zcode,minimax-code,deepseek')
    assert.match($('#roleHint').textContent,/全部隐藏/)
    if (plugin) {
      assert.equal($('#rolePreview').children.length,1)
      assert.equal($('#sessions').textContent,'2')
    }
    const pin = $(plugin ? '#firstAgent' : '#hud-firstAgent')
    pin.value = 'zcode'
    pin.dispatchEvent(new w.Event(plugin ? 'input' : 'change'))
    assert.equal($('.role-row').dataset.role, 'zcode')
    assert.equal($('.role-row [data-action=toggle]').getAttribute('aria-pressed'),'true')
    $('#resetRoles').click()
    await wait(230)
    assert.deepEqual(writes.at(-1), {firstAgent:'',agentOrder:'',hiddenAgents:''})
    assert.equal($('.role-row').dataset.role,'claude')
    assert.ok($('#resetRoles').disabled)
  })
}
