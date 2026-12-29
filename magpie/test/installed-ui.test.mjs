import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import test from 'node:test'
import { setTimeout as wait } from 'node:timers/promises'

const require = createRequire(new URL('../../.orbit-build-c/dom/test.cjs', import.meta.url))
let JSDOM
try { ({JSDOM} = require('jsdom')) } catch {}
const ids = ['claude','codex','zcode','minimax-code','deepseek','gemini','cursor','opencode','copilot','qwen']
const labels = ['Claude Code','Codex','ZCode','MiniMax Code','DeepSeek Harness','Gemini CLI','Cursor','OpenCode','GitHub Copilot CLI','Qwen Code']
const client = (agent, extra={}) => ({agent,installed:true,supportsHook:true,connected:false,count:0,status:'idle',...extra})
const fixture = (plugin, title, run, initialDock={}) => test((plugin?'Magpie':'Workbench')+' · '+title, {
  skip: !JSDOM && 'requires jsdom in .orbit-build-c/dom'
}, async t => {
  const read = name => readFileSync(new URL((plugin?'../page/':'../../internal/web/assets/')+name,import.meta.url),'utf8')
  const w = new JSDOM(read('index.html'),{
    runScripts:'outside-only',pretendToBeVisual:true,url:'http://localhost/?token=fixture#setup'
  }).window
  t.after(()=>w.close())
  const $ = selector=>w.document.querySelector(selector)
  const all = selector=>[...w.document.querySelectorAll(selector)]
  const dock = {firstAgent:'',agentOrder:'',hiddenAgents:'claude,qwen',mode:'classic',
    scale:1,offset:.5,theme:'light',edge:'top',opacity:24,outline:42,text:100,icons:100,...initialDock}
  const writes = [], posts = []
  function save(patch) {
    writes.push(JSON.parse(JSON.stringify(patch)))
    Object.assign(dock,patch)
  }
  let receive, snapshot = {}, mockApi
  if (plugin) {
    w.orbit = {onState(fn){receive=fn},async send(action,value){assert.equal(action,'apply');save(value)}}
    w.eval(read('ui.js'))
    $('[data-view=appearance]').click()
  } else {
    w.matchMedia = ()=>({matches:false,addEventListener(){}})
    w.EventSource = class {addEventListener(type,fn){if(type==='state') receive=data=>fn({data:JSON.stringify(data)})}}
    w.HTMLElement.prototype.scrollIntoView = ()=>{}
    w.scrollTo = ()=>{}
    w.fetch = async (url,opts={})=>{
      if (url==='/api/hud' && opts.body) save(JSON.parse(opts.body))
      else if (opts.method==='POST') posts.push(url)
      const response = mockApi?.(url,opts)
      if (response) return response
      return {ok:true,json:async()=>url==='/api/state'?snapshot:url==='/api/hud'?{dock:{...dock},screens:[]}:{}}
    }
    for (const el of w.document.querySelectorAll('script[src]')) {
        const file = el.getAttribute('src').split('/').pop()
        if (file !== 'app.js') w.eval(read(file))
      }
    w.eval(read('app.js'))
    $('#hud-toggle').click()
    await wait(15)
  }
  const emit = (rows, extra={}) => {
    snapshot = {online:true,desktop:{dock:{...dock}},...extra}
    if (rows!==undefined) snapshot[plugin?'agents':'clients']=rows
    receive(snapshot)
  }
  const pin = $(plugin?'#firstAgent':'#hud-firstAgent')
  const roles = ()=>all('#roleList .role-row').map(r=>r.dataset.role)
  const action = (id,name)=>$('[data-role="'+id+'"] [data-action="'+name+'"]').click()
  await run({$,all,w,emit,roles,pin,action,writes,dock,posts,setSnapshot:data=>{snapshot=data},mock:fn=>{mockApi=fn}})
})

for (const plugin of [true,false]) {
  fixture(plugin,'five installed clients support existing smoke script order, pin and reset',async ({emit,roles,action,pin,dock,w,$})=>{
    emit(ids.slice(0,5).map(id=>client(id)))
    assert.deepEqual(roles(),ids.slice(0,5))
    assert.equal($('#roleSettings').hidden,false)
    assert.match($('.role-presence').textContent,/未接入/)
    if (plugin) {
      action('deepseek','up')
      action('deepseek','toggle')
    } else {
      action('codex','up')
      action('zcode','toggle')
    }
    await wait(210)
    const order=dock.agentOrder
    assert(order.startsWith(plugin?'claude,codex,zcode,deepseek,minimax-code':'codex,claude,zcode,minimax-code,deepseek'))
    assert.equal(order.split(',').length,10)
    assert.equal(dock.hiddenAgents,plugin?'deepseek':'zcode')
    const first=plugin?'codex':'deepseek'
    pin.value=first
    pin.dispatchEvent(new w.Event(plugin?'input':'change'))
    await wait(210)
    assert.equal(dock.firstAgent,first)
    assert.equal(dock.agentOrder,order)
    $('#resetRoles').click()
    await wait(210)
    assert.equal(dock.agentOrder+dock.hiddenAgents+dock.firstAgent,'')
  },{hiddenAgents:''})

  fixture(plugin,'omitted, empty, all ten and removal',async ({$,all,emit,roles,pin,writes})=>{
    emit(undefined)
    assert.deepEqual(roles(),ids.slice(0,5))
    assert.equal($('details.agent-scope'),null)
    assert.doesNotMatch($('body').textContent,/鹊楼|magpie-hud|对标/i)
    if (!plugin) assert($('#hooks-guide-open'))
    emit([])
    assert.deepEqual(roles(),[])
    assert.equal(pin.options.length,1)
    assert(pin.disabled && $('#resetRoles').hidden)
    assert.match($('#roleHint').textContent,/未检测/)
    emit([...ids].reverse().map(id=>client(id)).concat(client('magpie-hud'),client('cursor')))
    assert.deepEqual(roles(),ids)
    assert.deepEqual([...pin.options].slice(1).map(o=>o.textContent),labels)
    assert.equal(all(plugin?'#agents li':'#agents-list .client-card').length,10)
    assert.equal(all(plugin?'#roleList .role-icon':'#roleList .bot').length,10)
    emit([client('gemini')])
    assert.deepEqual(roles(),['gemini'])
    assert.equal(pin.options.length,2)
    assert.equal(writes.length,0)
    assert(!$(plugin?'#agents':'#agents-list').textContent.includes('Codex'))
    emit([])
    assert.equal(roles().length,0)
    assert.equal(writes.length,0)
  })

  fixture(plugin,'full order with absent slots and retained hidden preferences',async ({emit,roles,action,pin,writes,w,dock,$})=>{
    const list = [client('copilot'),client('codex'),client('cursor')]
    emit(list)
    assert.equal(pin.value,'')
    assert.deepEqual(roles(),['codex','cursor','copilot'])
    action('cursor','up')
    action('codex','toggle')
    await wait(210)
    assert.equal(dock.agentOrder,'claude,cursor,zcode,minimax-code,deepseek,gemini,codex,opencode,copilot,qwen')
    assert.equal(dock.hiddenAgents,'claude,codex,qwen')
    pin.value='codex'
    pin.dispatchEvent(new w.Event(plugin?'input':'change'))
    await wait(210)
    assert.equal(dock.hiddenAgents,'claude,qwen')
    assert.equal(roles()[0],'codex')
    const before = writes.length
    emit([client('cursor')])
    assert.equal(pin.value,'')
    emit(list)
    assert.equal(pin.value,'codex')
    assert.equal(writes.length,before)
    $('#resetRoles').click()
    await wait(210)
    assert.deepEqual(writes.at(-1),{firstAgent:'',agentOrder:'',hiddenAgents:'claude,qwen'})
  },{firstAgent:'claude'})
}

fixture(true,'zero sessions never become busy, installed set drives crew and tasks',async ({$,emit,all})=>{
  emit([client('cursor',{status:'working'}),client('codex',{connected:true})],
    {working:3,pending:1,tasks:[{agent:'claude',state:'running'}]})
  assert.match($('#agents').textContent,/未接入/)
  assert.match($('#agents').textContent,/待机/)
  assert(!$('#agents').textContent.includes('工作中'))
  assert.equal($('#sessions').textContent,'0')
  assert.equal($('#working').textContent,'0')
  assert.equal($('#roleStatus').textContent,'待机')
  assert.equal(all('#installedCrew [data-agent]').length,2)
  assert(!$('#tasks').textContent.includes('Claude'))
  emit([client('qwen',{status:'error',count:1,connected:true})])
  assert.equal($('#rolePreview').firstChild.dataset.agent,'qwen')
})

fixture(false,'未配对的状态会话不进入工作台，原有客户端权限跟随检测结果',async ({$,all,emit,posts,setSnapshot})=>{
  const rows = [client('claude',{installed:false,hooksInstalled:true}),client('codex',{supportsMcp:true}),
    ...ids.slice(5).map(id=>client(id,{supportsMcp:true,supportsBlock:true}))]
  const sessions = ids.slice(5).map(agent=>({agent,key:agent,status:'working'}))
  emit(rows,{sessions:[...sessions,{agent:'claude',key:'old'}],
    approvals:sessions.map(s=>({id:s.key,agent:s.agent,sessionKey:s.key,resolvable:true}))})
  assert(!$('#agents-list').textContent.includes('Claude'))
  assert.equal(all('#agents-list .client-card').length,6)
  assert.equal(all('#task-agent option').length,1)
  assert($('#acp').hidden)
  assert($('#detail-body').hidden)
  assert.equal(all('.apbar').length,0)
  for (const id of ids.slice(5)) {
    const card=$('#client-body-'+id)
    assert.match(card.textContent,/仅同步状态/)
    const manual = ['opencode','copilot'].includes(id)
    assert.equal(card.querySelector(':scope > .actions').hidden,manual)
    if (manual) assert.match(card.textContent,/手动配置/)
    else assert.match(card.querySelector(':scope > .actions .btn').textContent,/^连接 (Gemini CLI|Cursor|Qwen Code)$/)
  }
  emit([client('codex',{supportsMcp:true,hooksInstalled:true,mcpInstalled:false})])
  assert.match($('#agents-list .pill').textContent,/部分配置/)
  assert.match($('#client-body-codex .client-capabilities').textContent,/尚未设置助手协作/)
  assert.match($('#client-body-codex .btn.danger').textContent,/移除连接/)
  emit([client('codex',{supportsMcp:true,hooksInstalled:true,mcpInstalled:true})])
  assert.equal($('#agents-list .pill').textContent,'已配置')
  const details={sessions:[{agent:'codex',key:'a',status:'idle'}],approvals:[{agent:'codex',id:'r',sessionKey:'a',resolvable:true}]}
  emit([client('codex',{hooksInstalled:true,supportsBlock:true})],details)
  assert(!$('.th-send').disabled)
  assert($('.th-pin .apbar-actions .primary'))
  emit([client('codex',{hooksInstalled:false,supportsBlock:false})],details)
  assert.match($('.th-reply-input').placeholder,/排队发给 Codex/)
  assert(!$('.th-pin .apbar-actions .primary'))
  const other = {sessions:[{agent:'zcode',key:'z',status:'idle'}]}
  emit([client('zcode',{hooksInstalled:false})],other)
  assert($('.th-send').disabled)
  emit([client('codex',{hooksInstalled:false})],details)
  const stale = $('#client-body-codex .btn')
  setSnapshot({clients:[]})
  $('#detect-agents').click()
  await wait(10)
  stale.click()
  assert.equal(all('#agents-list .client-card').length,0)
  assert.equal(all('#task-agent option').length,0)
  assert($('#task-new-toggle').disabled)
  assert.deepEqual(posts,[])
})

const response = (data,status=200)=>({ok:status===200,status,json:async()=>data})
const statusSession = (agent,sessionId,extra={})=>({agent,sessionId,key:agent+':'+sessionId,status:'idle',...extra})
const choose = (w,select,key)=>{
  select.value=key
  select.dispatchEvent(new w.Event('change'))
}
// 合成输入仅在内存中使用，断言只核对布尔结果。
const sampleCode = ()=>Array.from({length:8},()=>String.fromCharCode(65+Math.floor(Math.random()*26))).join('')

fixture(false,'五个客户端只列本机对应会话，展开时按需读取纯文本配置',async ({$,all,w,emit,mock,posts,writes})=>{
  const agents=ids.slice(5)
  const clients=agents.map(id=>client(id,{supportsMcp:true,mcpInstalled:true,supportsBlock:true}))
  const sessions=agents.map(id=>statusSession(id,'<img src=x>'))
  emit([...clients,client('codex')],{sessions})
  const reads=[]
  const example={location:'<b>配置位置</b>',snippet:'{\n  "command": "<img src=x>"\n}'}
  mock((url,opts)=>{
    if (url.startsWith('/api/mailbox/config/')) {
      reads.push([opts.method,url])
      return response(example)
    }
  })
  assert.equal(all('.mailbox').length,5)
  assert(!$('#client-body-codex .mailbox'))
  for (const s of sessions) {
    const card=$('#client-body-'+s.agent)
    $('[aria-controls="'+card.id+'"]').click()
    assert(!card.hidden)
    const box=card.querySelector('.mailbox')
    const select=box.querySelector('select')
    assert.deepEqual([...select.options].map(o=>o.value),['',s.key])
    assert.equal(select.options[1].textContent,s.sessionId)
    assert(box.querySelector('.mailbox-pair').disabled)
    assert.match(box.textContent,/request_pairing/)
    assert.match(box.textContent,/read_inbox/)
    assert(!card.querySelector(':scope > .actions').textContent.includes('MCP'))
    box.querySelector('summary').click()
  }
  assert.deepEqual(reads,[])
  await wait(20)
  assert.deepEqual(reads,agents.map(id=>['GET','/api/mailbox/config/'+id]))
  for (const box of all('.mailbox')) {
    assert.equal(box.querySelector('pre').textContent,example.snippet)
    assert(box.textContent.includes(example.location))
    assert(!box.querySelector('img,b'))
  }
  emit(clients,{sessions:[]})
  assert(all('.mailbox-session').every(s=>s.disabled))
  assert.deepEqual(posts,[])
  assert.deepEqual(writes,[])
})

fixture(false,'配对、工作台发文字、解除均使用所选会话，状态由刷新结果决定',async ({$,all,w,emit,mock,posts,setSnapshot})=>{
  const clients=[client('cursor',{supportsBlock:true,supportsMcp:true,hooksInstalled:true})]
  const first=statusSession('cursor','first'), second=statusSession('cursor','second')
  const paired={...second,mailbox:true,mailboxUntil:Date.now()+3600000,acpManaged:true}
  const approvals=[{id:'blocked',agent:'cursor',sessionKey:second.key,resolvable:true}]
  const code=sampleCode()
  let validPair=false, message, revoke, refreshes=0
  mock((url,opts)=>{
    if (url==='/api/state') refreshes++
    if (url==='/api/mailbox/pair') {
      const data=JSON.parse(opts.body)
      validPair=data.sessionKey===second.key && data.code===code && Object.keys(data).length===2
      setSnapshot({clients,sessions:[first,paired],approvals})
      return response({ok:true})
    }
    if (url==='/api/messages') message=JSON.parse(opts.body)
    if (url==='/api/mailbox/revoke') {
      revoke=JSON.parse(opts.body)
      setSnapshot({clients,sessions:[first,second]})
      return response({ok:true})
    }
  })
  emit(clients,{sessions:[first,second]})
  $('[aria-controls=client-body-cursor]').click()
  const select=$('.mailbox-session'), input=$('.mailbox-code')
  choose(w,select,first.key)
  input.value=code
  choose(w,select,second.key)
  assert(!input.value)
  input.value=code.slice(1)
  $('.mailbox-pair').click()
  assert.deepEqual(posts,[])
  input.value=code
  emit(clients,{sessions:[second,first]})
  assert.equal(select.value,second.key)
  $('.mailbox-pair').click()
  $('.mailbox-pair').click()
  assert(!input.value)
  assert($('#detail-body').hidden)
  await wait(15)
  assert(validPair)
  assert.equal(refreshes,1)
  assert.equal(all('.srow').length,1)
  assert.match($('.mailbox-status').textContent,/已配对.*到期/)
  assert($('.mailbox-pair').hidden && !$('.mailbox-revoke').hidden)
  $('.mailbox-view').click()
  assert($('#view-workbench').classList.contains('is-active'))
  assert.match($('.th-sub').textContent,/收件箱已配对/)
  assert($('.th-open').hidden && $('[data-detail-tab=approvals]').hidden)
  $('.th-open').click()
  assert.equal(all('.apbar,#task-agent option').length,0)
  assert($('#task-new-toggle').disabled)
  const reply=$('.th-reply-input')
  assert.match(reply.placeholder,/read_inbox/)
  reply.value='  仅用于模拟  '
  reply.dispatchEvent(new w.Event('input'))
  $('.th-send').click()
  await wait(10)
  assert.deepEqual(message,{sessionKey:second.key,text:'仅用于模拟'})
  assert.match($('#toast').textContent,/read_inbox/)
  $('.nav-tab[data-view=setup]').click()
  await wait(10)
  const before=refreshes
  $('.mailbox-revoke').click()
  await wait(10)
  assert.equal(refreshes,before+1)
  assert.deepEqual(revoke,{sessionKey:second.key})
  assert($('#detail-body').hidden && $('.th-send').disabled)
  assert(!$('.mailbox-pair').hidden && $('.mailbox-revoke').hidden)
  assert.deepEqual(posts,['/api/mailbox/pair','/api/messages','/api/mailbox/revoke'])
  assert(![w.localStorage,w.sessionStorage].some(storage=>JSON.stringify(storage).includes(code)))
})

fixture(false,'配对失败不回显输入，会话消失或卡片移除后拒绝旧操作',async ({$,w,emit,mock,posts})=>{
  const clients=[client('qwen')]
  const s=statusSession('qwen','one')
  const code=sampleCode()
  emit(clients,{sessions:[s]})
  $('[aria-controls=client-body-qwen]').click()
  const select=$('.mailbox-session'), input=$('.mailbox-code'), pair=$('.mailbox-pair')
  choose(w,select,s.key)
  mock(url=>url==='/api/mailbox/pair' ? response({error:code},409) : undefined)
  input.value=code
  pair.click()
  await wait(10)
  assert(!input.value && !pair.disabled)
  assert.match($('#toast').textContent,/配对失败/)
  assert(!w.document.body.textContent.includes(code))
  assert($('#detail-body').hidden)
  mock(url=>url==='/api/mailbox/pair' ? response({ok:false}) : undefined)
  input.value=code
  pair.click()
  await wait(10)
  assert.match($('#toast').textContent,/配对失败/)
  input.value=code
  emit(clients,{sessions:[statusSession('qwen','two')]})
  assert(!select.value && !input.value && pair.disabled)
  emit(clients,{sessions:[{...s,lastEvent:'SessionEnd'},statusSession('qwen','unknown')]})
  assert.equal(select.options.length,2)
  choose(w,select,s.key)
  assert(pair.disabled && input.disabled)
  emit(clients,{sessions:[s]})
  choose(w,select,s.key)
  emit([],{sessions:[s]})
  emit(clients,{sessions:[s]})
  input.value=code
  pair.click()
  assert.deepEqual(posts,['/api/mailbox/pair','/api/mailbox/pair'])
})

fixture(false,'同一客户端可有多个配对会话，到期、退出或检测信息缺失时收回权限',async ({$,all,emit,posts})=>{
  const clients=[client('opencode')]
  const paired={mailbox:true,mailboxUntil:Date.now()+3600000}
  const a=statusSession('opencode','one',paired), b=statusSession('opencode','two',paired)
  const expired=statusSession('opencode','old',{mailbox:true,mailboxUntil:Date.now()-1000})
  emit(clients,{sessions:[a,b,expired,statusSession('opencode','fake',{mailbox:'true'})]})
  assert.equal(all('.srow').length,2)
  assert.equal(all('.mailbox-session option').filter(o=>o.textContent.includes('已配对')).length,2)
  emit(clients,{sessions:[{...a,mailboxUntil:Date.now()+100},{...b,mailbox:false}]})
  assert.equal(all('.srow').length,1)
  await wait(150)
  assert.equal(all('.srow').length,0)
  assert($('.th-send').disabled)
  emit(undefined,{sessions:[a],approvals:[{id:'bad',sessionKey:a.key,resolvable:true}]})
  assert($('#detail-body').hidden)
  emit([],{sessions:[a]})
  assert.equal(all('.srow,.mailbox').length,0)
  assert.deepEqual(posts,[])
})

fixture(false,'五个客户端配对后均不能审批、接任务或跳转，任务按客户端区分同名会话',async ({$,all,emit,mock,posts})=>{
  const agents=ids.slice(5)
  const clients=[...agents,'codex'].map(id=>client(id,{supportsMcp:true,supportsBlock:true,hooksInstalled:true}))
  const sessions=agents.map(agent=>statusSession(agent,'same',{mailbox:true,mailboxUntil:Date.now()+3600000}))
  const approvals=sessions.map(s=>({id:s.key,sessionKey:s.key,resolvable:true}))
  const tasks=clients.map(({agent})=>({id:agent,agent,sessionId:'same',state:'succeeded',prompt:'测试'}))
  mock(url=>url==='/api/agent-tasks' ? response({tasks}) : undefined)
  emit(clients,{sessions,approvals})
  assert.equal(all('.srow').length,5)
  assert.equal(all('.mailbox').length,5)
  assert.equal(all('.apbar').length,0)
  assert.deepEqual(all('#task-agent option').map(o=>o.value),['codex'])
  for (const row of all('.srow')) {
    row.click()
    assert($('.th-open').hidden && $('[data-detail-tab=approvals]').hidden)
    assert(!$('.th-send').disabled)
    $('.th-open').click()
  }
  $('#chat-timeline').click()
  $('#dispatch-show').click()
  await wait(10)
  assert.equal(all('.task-card').length,1)
  assert.match($('.task-open').textContent,/Codex/)
  assert.deepEqual(posts,[])
})
