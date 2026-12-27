/** Windows integration test. No real client is installed, launched or configured. */
const assert=require('node:assert/strict')
const fs=require('node:fs'), path=require('node:path')
const {spawn,spawnSync}=require('node:child_process')
const {once}=require('node:events')
const {setTimeout:pause}=require('node:timers/promises')
const {chromium}=require('playwright-core')
const exe=fs.realpathSync(process.argv[2])
const templates=path.resolve(__dirname,'../examples/status-bridges')
const marker='C:/REPLACE_WITH_YOUR_ORBIT_FOLDER/orbit.exe'
const agents=['gemini','cursor','opencode','copilot','qwen']
const home=fs.mkdtempSync(path.resolve(__dirname,'../.orbit-build-c/clients-'))
const env=Object.fromEntries(Object.entries(process.env).filter(([k])=>/^(systemroot|windir|systemdrive|comspec|pathext|processor_architecture)$/i.test(k)))
for (const key of ['PATH','HOME','USERPROFILE','APPDATA','LOCALAPPDATA','XDG_CONFIG_HOME','WEBVIEW2_USER_DATA_FOLDER','ORBIT_DATA_DIR','TEMP','TMP']) env[key]=home
const opts={env,cwd:home,windowsHide:true}
const file=name=>path.join(home,name)
const read=name=>fs.readFileSync(path.join(templates,name),'utf8')
const shim=(id,event)=>{
 const payload={hook_event_name:event,prompt:'PRIVATE_FIXTURE',cwd:'PRIVATE_FIXTURE',tool_name:'PRIVATE_FIXTURE'}
 payload[id==='cursor'?'conversation_id':'session_id']='sample-'+id
 const args=id==='copilot'?JSON.parse(read('copilot.json.example')).hooks[event][0].args:['hook','--agent',id]
 const result=spawnSync(exe,args,{...opts,input:JSON.stringify(payload),encoding:'utf8',timeout:5000})
 assert.equal(result.status,0)
 assert.equal(result.stdout.trim(),'{}')
}
async function checkPlugin(summary,page) {
 // Use the packaged OpenCode example unchanged apart from SDK injection and the executable path.
 const fixture=read('opencode.js.example').replace('import { Plugin } from "@opencode/plugin"','const Plugin = {define: x=>x}')
  .replace('import { spawn } from "node:child_process"', 'import { spawn as run } from "node:child_process"; const spawn=(f,a,o)=>run(f,a,{...o,env:'+JSON.stringify(env)+',cwd:'+JSON.stringify(home)+'})')
  .replace(JSON.stringify(marker),JSON.stringify(exe))
 const plugin=(await import('data:text/javascript;base64,'+Buffer.from(fixture).toString('base64'))).default
 const {promise,resolve,reject}=Promise.withResolvers()
 let subscribed
 async function* subscribe({types,signal}){
   try{
     subscribed=signal
     let checked=false
     assert.deepEqual(types,['session.status'])
     for(const type of ['idle','busy','busy','retry','idle']){
       yield {type:'session.status',data:{sessionID:'sample-opencode',status:{type},extra:'PRIVATE_FIXTURE'}}
       const a=(await summary()).agents.find(a=>a.agent==='opencode')
       assert.equal(a.status,type==='idle'?(a.count?'done':'idle'):'working')
       if(type==='busy'&&!checked){
         const card=page.locator('.client-head[aria-controls="client-body-opencode"]')
         const dots=card.locator('[data-status="working"] .bot-orbit')
         await dots.waitFor({state:'visible',timeout:3500})
         assert.equal(await dots.evaluate(el=>getComputedStyle(el).opacity),'1')
         assert.equal(await dots.locator('circle').count(),3)
         assert.equal(await dots.locator('circle').first().evaluate(el=>getComputedStyle(el).fill),'rgb(135, 209, 255)')
         if(process.env.ORBIT_ART_EVIDENCE)await card.screenshot({path:path.join(process.env.ORBIT_ART_EVIDENCE,'opencode-working.png')})
         checked=true
       }
     }
     resolve()
   }catch(e){reject(e)}
 }
 const dispose=plugin.setup({event:{subscribe}})
 const timeout=AbortSignal.timeout(10000)
 try {await Promise.race([promise,once(timeout,'abort').then(()=>{throw Error('plugin timeout')})])}
 finally{dispose()}
 assert(subscribed.aborted)
}
async function checkConfigs(call) {
 const ps=path.join(process.env.SystemRoot,'System32','WindowsPowerShell','v1.0','powershell.exe')
 for(const [id,relative,begin,end] of [
   ['cursor','.cursor/hooks.json','postToolUse','stop'],
   ['gemini','.gemini/settings.json','BeforeAgent','AfterAgent'],
   ['qwen','.qwen/settings.json','UserPromptSubmit','Stop']
 ]){
   const cfg=file(relative)
   const initial=JSON.stringify({...(id==='cursor'?{version:1}:{}),unrelated:'保留我的设置'})
   fs.mkdirSync(path.dirname(cfg),{recursive:true})
   fs.writeFileSync(cfg,initial,{flag:'wx'})
   await call('clients/'+id+'/install',{})
   const backups=fs.readdirSync(path.dirname(cfg)).filter(s=>s.endsWith('.bak'))
   assert.equal(backups.length,1)
   assert.equal(fs.readFileSync(path.join(path.dirname(cfg),backups[0]),'utf8'),initial)
   const parsed=JSON.parse(fs.readFileSync(cfg))
   for(const [event,status] of [[begin,'working'],[end,'done']]){
     const entry=parsed.hooks[event][0]
     const handler=id==='cursor'?entry:entry.hooks[0]
     let command,args
     if(id==='qwen'){
       assert.equal(handler.command.toLowerCase(),exe.toLowerCase())
       command=exe;args=handler.args
     }else{
       const parts=handler.command.split(' ')
       assert.equal(parts.shift(),'powershell.exe')
       assert.deepEqual(parts.slice(0,4),['-NoLogo','-NoProfile','-NonInteractive','-EncodedCommand'])
       assert.equal(parts.length,5)
       command=ps;args=parts
     }
     const json={hook_event_name:event,[id==='cursor'?'conversation_id':'session_id']:'sample-'+id,prompt:'PRIVATE_FIXTURE'}
     const r=spawnSync(command,args,{...opts,input:JSON.stringify(json),encoding:'utf8',timeout:6500})
     assert.equal(r.status,0,id)
     assert.equal(r.stdout.trim(),'{}')
     const snapshot=await call('state')
     const client=snapshot.clients.find(c=>c.agent===id)
     assert(client.hooksInstalled&&!client.mcpInstalled&&!client.supportsBlock)
     assert.equal(snapshot.sessions.find(s=>s.agent===id).status,status)
     assert(!JSON.stringify(snapshot).includes('PRIVATE_FIXTURE'))
   }
   await call('clients/'+id+'/uninstall',{})
   assert.deepEqual(JSON.parse(fs.readFileSync(cfg)),JSON.parse(initial))
   console.log('PASS isolated '+id+' generated commands, backup, install, round trip and removal')
 }
}
async function checkArt(page,browser,loaded){
 const images=page.locator('#agents-list .client-card image[href^="/logo/"]')
 assert.deepEqual(await images.evaluateAll(all=>all.map(img=>img.getAttribute('href')).sort()),agents.map(id=>'/logo/'+id).sort())
 for(const img of await images.all()){
   assert(await img.isVisible())
   assert(await img.evaluate(async el=>{
     const image=new Image()
     image.src=el.getAttribute('href')
     await image.decode()
     return image.naturalWidth===256&&image.naturalHeight===256
   }))
 }
 for(const id of agents)assert(loaded.has('/logo/'+id),id)
 const output=process.env.ORBIT_ART_EVIDENCE
 if(output)await page.locator('#agents-list').screenshot({path:path.join(output,'workbench.png')})
 // Load the actual plugin service under a temporary root so the launcher and
 // quota reader never access a personal profile. Keep the same test daemon.
 const root=file('plugin')
 for(const dir of ['lib','page'])fs.cpSync(path.join(__dirname,'../magpie',dir),path.join(root,dir),{recursive:true})
 fs.mkdirSync(path.join(root,'launch'))
 Object.assign(process.env,{ORBIT_DATA_DIR:home,MAGPIE_CONFIG_DIR:home,MAGPIE_NO_ACCOUNTS:'1'})
 const {serveOrbit}=await import(require('node:url').pathToFileURL(path.join(root,'lib/service.mjs')))
 const probe=require('node:net').createServer().listen(0,'127.0.0.1')
 await once(probe,'listening')
 const port=probe.address().port
 await new Promise(done=>probe.close(done))
 const plugin=await browser.newPage()
 const service=await serveOrbit({port,autoStart:false})
 try{
   const base='http://127.0.0.1:'+port
   const {ticket}=JSON.parse(fs.readFileSync(path.join(root,'launch/runtime.js'),'utf8').split('=')[1])
   await plugin.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort())
   const response=plugin.waitForResponse(base+'/monitors.svg',{timeout:8000})
   // Magpie hosts a sandboxed frame with an opaque origin. Direct top-level
   // navigation would correctly be refused by the service's Origin check.
   await plugin.setContent('<iframe width="1024" height="820" sandbox="allow-scripts" src="'+base+'/#'+ticket+'"></iframe>')
   const frame=plugin.frameLocator('iframe')
   const svg=await response
   assert.equal(svg.status(),200)
   assert.match(svg.headers()['content-type'],/^image\/svg\+xml/)
   const crew=frame.locator('#installedCrew .status-icon')
   await crew.last().waitFor({state:'visible',timeout:5000})
   const styles=await crew.evaluateAll(items=>items.map(el=>{
     const css=getComputedStyle(el)
     return [el.dataset.agent,css.backgroundPositionX,css.backgroundSize.split(' ')[0],css.backgroundImage.includes('/monitors.svg')]
   }))
   assert.deepEqual(styles,agents.map((id,i)=>[id,i*25+'%','500%',true]))
   if(output)await frame.locator('#installedCrew').screenshot({path:path.join(output,'plugin.png')})
   console.log('PASS five visible 256px workbench images and Magpie service sprite positions')
 }finally{
   await plugin.close()
   await new Promise(resolve=>{service.close(resolve);service.closeAllConnections()})
 }
}
async function main(){
 fs.writeFileSync(file('hud.json'),'{"hidden":true}')
 const child=spawn(exe,['serve','--no-tray','--no-browser'],{...opts,stdio:'ignore'})
 const exited=once(child,'exit')
 let browser,info,base
 const call=async(route,body,expect=200)=>{
  const resp=await fetch(base+'/api/'+route,{method:body?'POST':'GET',body:body&&JSON.stringify(body),headers:{'X-Orbit-Token':info.token,'Content-Type':'application/json'},redirect:'error',signal:AbortSignal.timeout(5000)})
  assert.equal(resp.status,expect,route)
  return resp.json()
 }
 const summary=()=>call('companion')
 try{
   for(let i=0;i<100&&!fs.existsSync(file('daemon.json'));i++)await pause(100)
   info=JSON.parse(fs.readFileSync(file('daemon.json')))
   assert.equal(child.pid,info.pid)
   base='http://127.0.0.1:'+info.port
   browser=await chromium.launch({channel:'msedge',args:['--disable-background-networking','--no-proxy-server']})
   const page=await browser.newPage({viewport:{width:1100,height:850}})
   const errors=[],loaded=new Set()
   page.on('response',res=>{
     const p=new URL(res.url()).pathname
     if(p.startsWith('/logo/')&&res.status()===200&&res.headers()['content-type']==='image/png')loaded.add(p)
   })
   page.on('pageerror',e=>errors.push(e.name))
   await page.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort())
   await page.goto(base+'/?token='+info.token)
   await page.locator('button[data-view=setup]').click()
   async function waitForClients(ids){
    for(let i=0;i<80;i++){
     const rows=(await summary()).agents
     if(rows.map(a=>a.agent).join(',')===ids.join(',')&&await page.locator('#agents-list .client-card').count()===ids.length)return rows
     await pause(250)
    }
    throw Error('client discovery timeout: '+ids.length+' expected, '+(await summary()).agents.length+' HUD, '+await page.locator('#agents-list .client-card').count()+' cards')
   }
   await waitForClients([])
   for(const id of agents)fs.writeFileSync(file(id+'.cmd'),'@echo off\r\nexit /b 42\r\n')
   const initial=await waitForClients(agents)
   assert(initial.every(a=>!a.connected&&a.count===0))
   await checkArt(page,browser,loaded)
   console.log('PASS zero to five clients, no reload or invented sessions')
   for(const [id,begin,end] of [['gemini','BeforeAgent','AfterAgent'],['cursor','postToolUse','stop'],['copilot','UserPromptSubmit','Stop'],['qwen','UserPromptSubmit','Stop']]){
     shim(id,begin)
     const m=(await summary()).agents.find(a=>a.agent===id)
     assert.equal(m.status,'working',id)
     assert.equal(m.count,1)
     shim(id,end)
     assert.equal((await summary()).agents.find(a=>a.agent===id).status,'done')
     await call('messages',{sessionKey:id+':sample-'+id,text:'no'},400)
     await call('hooks/'+id,{session_id:'sample-'+id,hook_event_name:'PermissionRequest'},400)
   }
   await checkPlugin(summary,page)
   const state=await call('state')
   assert.equal(state.sessions.length,5)
   assert.equal(JSON.stringify(state).includes('PRIVATE_FIXTURE'),false)
   assert.equal((await summary()).pending,0)
   console.log('PASS status shims, OpenCode v2 mock stream, Copilot CLI command, metadata filtering and blocked actions')
   shim('gemini','BeforeAgent')
   assert.equal((await summary()).working,1)
   fs.renameSync(file('gemini.cmd'),file('gemini.disabled'))
   await waitForClients(agents.slice(1))
   assert.equal((await summary()).working,0)
   fs.renameSync(file('gemini.disabled'),file('gemini.cmd'))
   assert.equal((await waitForClients(agents))[0].count,1)
   assert.equal((await summary()).working,1)
   await checkConfigs(call)
   assert.deepEqual(errors,[])
   console.log('PASS removal hides working status, re-detection restores existing history, SSE and companion synchronized')
 }finally{
   if(browser) await browser.close()
   if(base)await call('shutdown',{}).catch(()=>{})
   if(child.exitCode===null)await Promise.race([exited,pause(4000)])
   if(child.exitCode===null){child.kill();await exited}
   if(base)await assert.rejects(fetch(base+'/api/health',{signal:AbortSignal.timeout(1500)}))
   fs.rmSync(home,{recursive:true,force:true,maxRetries:5})
 }
}
main().catch(e=>{console.error(e.name,e.message.slice(0,190));process.exitCode=1})
