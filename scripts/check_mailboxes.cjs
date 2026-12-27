// Local Windows integration: synthetic install markers, real MCP stdio,
// workbench and loopback daemon. No third-party client or account.
const assert=require('node:assert/strict')
const fs=require('node:fs'),path=require('node:path')
const {spawn,spawnSync}=require('node:child_process')
const {once}=require('node:events')
const {createInterface}=require('node:readline')
const {setTimeout:pause}=require('node:timers/promises')
const {chromium}=require('playwright-core')
const agents=['gemini','cursor','opencode','copilot','qwen']
const exe=fs.realpathSync(process.argv[2])
assert.equal(path.basename(exe).toLowerCase(),'orbit.exe','Use the packaged filename so legacy hooks recognize it')
const evidence=process.argv[3]
const root=fs.mkdtempSync(path.resolve(__dirname,'../.orbit-build-c/inbox-'))
const env=Object.fromEntries(Object.entries(process.env).filter(([k])=>/^(systemroot|windir|systemdrive|comspec|pathext|processor_architecture)$/i.test(k)))
for(const k of ['PATH','HOME','USERPROFILE','APPDATA','LOCALAPPDATA','XDG_CONFIG_HOME','WEBVIEW2_USER_DATA_FOLDER','ORBIT_DATA_DIR','TEMP','TMP'])env[k]=root
env.CODEX_HOME=path.join(root,'codex-home')
fs.mkdirSync(env.CODEX_HOME)
const opts={env,cwd:root,windowsHide:true}
const secrets=[],workers=[]
const sid=id=>'demo-'+id
const address=id=>id+':'+sid(id)
let stage='start'
async function timed(promise){
 let timeout
 try{return await Promise.race([promise,new Promise((_,fail)=>{timeout=setTimeout(()=>fail(Error('timeout')),9000)})])}
 finally{clearTimeout(timeout)}
}
function pipe(args){
 const child=spawn(exe,args,{...opts,stdio:['pipe','pipe','ignore']})
 const exited=once(child,'exit')
 const reader=createInterface({input:child.stdout})[Symbol.asyncIterator]()
 let n=0
 const rpc=async(method,params)=>{
  child.stdin.write(JSON.stringify({jsonrpc:'2.0',id:++n,method,params})+'\n')
  const result=JSON.parse((await timed(reader.next())).value)
  assert.equal(result.id,n)
  return result
 }
 const call=async(name,args={},deny=false,meta={})=>{
  const res=await rpc('tools/call',{name,arguments:args,_meta:meta})
  if(deny){assert(res.error||res.result?.isError);return}
  assert(!res.error&&!res.result.isError)
  return JSON.parse(res.result.content[0].text)
 }
 const close=async()=>{if(child.exitCode===null)child.stdin.end();assert.equal((await timed(exited))[0],0)}
 const handle={call,rpc,close,child}
 workers.push(handle)
 return handle
}
async function run(){
 for(const id of agents)fs.writeFileSync(path.join(root,id+'.cmd'),'@exit /b 1\r\n')
 const daemon=spawn(exe,['serve','--no-hud','--no-browser','--no-tray'],{...opts,stdio:'ignore'})
 const exited=once(daemon,'exit')
 let info,base,browser
 const api=async(route,body,expected=200)=>{
  const result=await fetch(base+'/api/'+route,{method:body?'POST':'GET',body:body&&JSON.stringify(body),headers:{'X-Orbit-Token':info.token,'Content-Type':'application/json'},redirect:'error',signal:AbortSignal.timeout(6000)})
  assert.equal(result.status,expected)
  return result.json()
 }
 try {
  const file=path.join(root,'daemon.json')
  for(let i=0;i<100&&!fs.existsSync(file);i++)await pause(80)
  info=JSON.parse(fs.readFileSync(file));assert.equal(info.pid,daemon.pid)
  base='http://127.0.0.1:'+info.port
  for(const id of agents){
   const payload={hook_event_name:'SessionStart',[id==='cursor'?'conversation_id':'session_id']:sid(id),prompt:'PRIVATE_FIXTURE'}
   const r=spawnSync(exe,['hook','--agent',id],{...opts,input:JSON.stringify(payload),encoding:'utf8',timeout:6000})
   assert.equal(r.status,0);assert.equal(r.stdout.trim(),'{}')
  }
  browser=await chromium.launch({channel:'msedge',args:['--disable-background-networking','--no-proxy-server']})
  const page=await browser.newPage({viewport:{width:1240,height:960}})
  page.setDefaultTimeout(7500)
  const errors=[]
  page.on('pageerror',e=>errors.push(e.name))
  await page.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort())
  await page.goto(base+'/?token='+info.token)
  await page.locator('button[data-view=setup]').click()
  const sessions={}
  for(const id of agents){
   stage='snippet '+id
   const cfg=JSON.parse((await api('mailbox/config/'+id)).snippet)
   const server=cfg.mcpServers?.orbit||cfg.mcp.servers.orbit
   const [bin,...args]=Array.isArray(server.command)?server.command:[server.command,...server.args]
   assert.equal(bin.toLowerCase(),exe.toLowerCase())
   assert.deepEqual(args,['mcp','--client',id])
   const client=pipe(args)
   const init=await client.rpc('initialize',{protocolVersion:'2025-11-25'})
   assert.equal(init.result.serverInfo.name,'orbit')
   assert.deepEqual((await client.rpc('tools/list')).result.tools.map(t=>t.name).sort(),['get_replies','list_sessions','read_inbox','request_pairing','send_message'])
   const meta=id==='opencode'?{'ai.opencode/sessionID':sid(id)}:{threadId:'spoof'}
   const {code,inbox}=await client.call('request_pairing',{},false,meta)
   assert(code?.length===8&&inbox)
   secrets.push(code,inbox)
   const act=(name,args={},deny=false)=>client.call(name,{inbox,...args},deny,meta)
   sessions[id]={client,act,inbox}
   await act('list_sessions',{},true)
   stage='workbench '+id
   const head=page.locator('.client-head[aria-controls="client-body-'+id+'"]')
   const body=page.locator('#client-body-'+id)
   await head.click()
   await body.locator('.mailbox-session').selectOption(address(id))
   await body.locator('.mailbox-code').fill(code)
   await body.locator('.mailbox-pair').click()
   await body.locator('.mailbox-revoke').waitFor()
   assert(await body.locator('.mailbox-code').inputValue()==='')
   if(id==='gemini'&&evidence)await body.locator('.mailbox').screenshot({path:path.join(evidence,'paired.png')})
   await head.click()
   const rows=(await act('list_sessions')).sessions
   assert.deepEqual(rows.filter(x=>x.self).map(x=>x.address),[address(id)])
   if(id==='opencode')await client.call('read_inbox',{inbox},true,{'ai.opencode/sessionID':'different'})
   await act('run_task',{},true)
   await api('mailbox/pair',{sessionKey:address(id),code},409)
  }
  console.log('PASS 5 generated configs, 5 real stdio handshakes, UI pairing, scope and replay protection')
  stage='workbench to paired inbox'
  const companion=await api('companion')
  for(const id of agents)assert.equal(companion.agents.find(a=>a.agent===id)?.paired,1)
  const summary=JSON.stringify(companion)
  assert(![...secrets,...agents.map(sid)].some(s=>summary.includes(s)))
  await page.locator('.client-head[aria-controls="client-body-gemini"]').click()
  const gemini=page.locator('#client-body-gemini')
  await gemini.locator('.mailbox-session').selectOption(address('gemini'))
  await gemini.locator('.mailbox-view').click()
  await page.locator('.th-reply-input:visible').fill('synthetic-ui')
  const [sent]=await Promise.all([page.waitForResponse(base+'/api/messages'),page.locator('.th-send:visible').click()])
  assert(sent.ok())
  const badge=page.locator('.mailbox-delivery:visible')
  await badge.filter({hasText:'1 条待取'}).waitFor()
  if(evidence)await badge.locator('..').screenshot({path:path.join(evidence,'waiting.png')})
  const incoming=await sessions.gemini.act('read_inbox')
  assert.equal(incoming.count,1)
  assert.equal(incoming.messages[0].text,'synthetic-ui')
  assert.equal((await sessions.gemini.act('read_inbox')).count,0)
  await badge.filter({hasText:'收件箱已配对'}).waitFor()
  console.log('PASS paired counts without identifiers, workbench text to Gemini, pending badge and single pickup')
  stage='idle mailbox'
  await sessions.gemini.act('read_inbox',{wait:21},true)
  const start=Date.now()
  const waiting=sessions.gemini.act('read_inbox',{wait:7})
  await pause(350)
  const [woken,posted]=await Promise.all([waiting,api('messages',{sessionKey:address('gemini'),text:'synthetic-wakeup'})])
  assert.equal(woken.count,1)
  assert.equal(woken.messages[0].id,posted.id)
  assert.equal(woken.messages[0].text,'synthetic-wakeup')
  assert(Date.now()-start<5000)
  console.log('PASS idle MCP wait returned in '+(Date.now()-start)+'ms including a 350ms pre-send delay')
  const empty=Date.now()
  assert.equal((await sessions.gemini.act('read_inbox',{wait:1})).count,0)
  assert(Date.now()-empty>=900)
  let count=0
  for(const a of agents)for(const b of agents){
   if(a===b)continue
   stage='round trip '+a+' -> '+b
   const send=sessions[a].act,recv=sessions[b].act
   const msg=await send('send_message',{to:address(b),text:'synthetic '+count})
   assert(msg.state==='queued'&&msg.expectReply)
   assert.equal((await send('get_replies',{id:msg.id})).messages[0].state,'waiting')
   const inbox=await recv('read_inbox')
   assert.equal(inbox.count,1)
   const item=inbox.messages[0]
   assert(item.id===msg.id&&item.from===address(a)&&item.text==='synthetic '+count)
   assert.equal((await recv('read_inbox')).count,0)
   const reply=await recv('send_message',{reply_to:item.id,text:'answer '+count})
   assert.equal(reply.state,'queued')
   if(count%2){
    assert.equal((await send('read_inbox')).messages[0].text,'answer '+count)
    assert.equal((await send('get_replies',{id:msg.id})).messages[0].state,'read')
   }else{
    assert.equal((await send('get_replies',{id:msg.id})).messages[0].replies[0].text,'answer '+count)
    assert.equal((await send('read_inbox')).count,0)
   }
   count++
  }
  console.log('PASS '+count+' directed pairs with replies and deduplication')
  stage='Codex Stop bridge'
  // Use a temporary hooks file and synthetic event. No codex executable
  // exists on the test daemon's PATH, so a queue fallback cannot run.
  await api('clients/codex/install',{})
  await api('hooks/codex',{hook_event_name:'UserPromptSubmit',session_id:'legacy',prompt:'synthetic'})
  const codex=pipe(['mcp','--client','codex'])
  await codex.rpc('initialize',{protocolVersion:'2025-11-25'})
  const legacy=(name,args)=>codex.call(name,args,false,{'openai/threadId':'legacy'})
  for(const id of agents){
   const to=address(id),other=sessions[id].act
   const out=await legacy('send_message',{to,text:'outgoing'})
   assert.equal(out.state,'queued')
   assert.equal((await other('read_inbox')).messages[0].id,out.id)
   const response=await other('send_message',{reply_to:out.id,text:'incoming-'+id})
   assert.equal(response.state,'queued')
   const hook=await api('hooks/codex',{hook_event_name:'Stop',session_id:'legacy'})
   assert(JSON.stringify(hook).includes('incoming-'+id))
   assert.equal((await legacy('get_replies',{id:out.id})).messages[0].state,'read')
   const rootMsg=await other('send_message',{to:'codex:legacy',text:'to-codex'})
   assert.equal(rootMsg.state,'queued')
   assert(JSON.stringify(await api('hooks/codex',{hook_event_name:'Stop',session_id:'legacy'})).includes(rootMsg.id))
   const back=await legacy('send_message',{reply_to:rootMsg.id,text:'back'})
   assert.equal(back.state,'queued')
   assert.equal((await other('read_inbox')).messages[0].id,back.id)
  }
  console.log('PASS 10 mixed directions between original Codex tool and new mailboxes with synthetic Stop hooks')
  stage='disconnect'
  const snap=await api('state')
  assert.equal(snap.sessions.filter(s=>s.mailbox).length,5)
  assert.equal(snap.agentMessages.length,30)
  const raw=JSON.stringify(snap)+fs.readFileSync(path.join(root,'state.json'),'utf8')
  assert(!secrets.some(x=>raw.includes(x))&&!raw.includes('PRIVATE_FIXTURE'))
  const blocked=sessions.qwen.act('read_inbox',{wait:7},true)
  await pause(240)
  await api('mailbox/revoke',{sessionKey:address('qwen')})
  await blocked
  await sessions.qwen.act('read_inbox',{},true)
  await api('hooks/cursor',{hook_event_name:'SessionEnd',conversation_id:sid('cursor')})
  await sessions.cursor.act('read_inbox',{},true)
  for(const worker of workers)await worker.close()
  assert(!(await api('state')).sessions.some(s=>s.mailbox))
  assert.deepEqual(errors,[])
  console.log('PASS UI state and persisted data redaction, revoke, SessionEnd and EOF')
 }finally{
  for(const {child} of workers)if(child.exitCode===null)child.kill()
  if(browser)await browser.close()
  if(base)await api('shutdown',{}).catch(()=>{})
  if(daemon.exitCode===null)await Promise.race([exited,pause(4000)])
  if(daemon.exitCode===null){daemon.kill();await exited}
  fs.rmSync(root,{recursive:true,force:true,maxRetries:10,retryDelay:150})
 }
}
run().catch(err=>{console.error('FAIL',stage,err.name,err.stack?.match(/check_mailboxes\.cjs:\d+:\d+/)?.[0]);process.exitCode=1})
