/** Workbench checks in an empty profile. Never send a daemon token to a plugin. */
const {chromium}=require('playwright-core')
const fs=require('node:fs'), path=require('node:path'), assert=require('node:assert/strict')
const {spawn}=require('node:child_process')
const {once}=require('node:events')
const {setTimeout:pause}=require('node:timers/promises')
const exe=path.resolve(process.argv[2])
const out=path.resolve(process.argv[3])
const parent=path.resolve(__dirname,'../.orbit-build-c')
const dir=fs.mkdtempSync(path.join(parent,'workbench-'))
const env={...Object.fromEntries(Object.entries(process.env).filter(([k])=>/^(path|systemroot|windir|systemdrive|comspec|pathext|processor_architecture)$/i.test(k)))}
for (const key of ['HOME','USERPROFILE','APPDATA','LOCALAPPDATA','XDG_CONFIG_HOME','WEBVIEW2_USER_DATA_FOLDER','ORBIT_DATA_DIR','TEMP','TMP']) env[key]=dir
for(const key of Object.keys(env)) if(key.toLowerCase()==='path') env[key]=dir
const read=name=>JSON.parse(fs.readFileSync(path.join(dir,name+'.json')))
let phase='daemon'
async function main(){
  assert(!fs.existsSync(out))
  for(const folder of ['.claude','.codex','.zcode/cli','.minimax','.dsh'])fs.mkdirSync(path.join(dir,folder),{recursive:true})
  fs.writeFileSync(path.join(dir,'hud.json'),'{"hidden":true}')
  const child=spawn(exe,['serve','--no-tray','--no-browser'],{env,cwd:dir,windowsHide:true,stdio:'ignore'})
  const exited=once(child,'exit')
  let browser,info,base
  try{
    for(let tries=0;tries<100&&!fs.existsSync(path.join(dir,'daemon.json'));tries++) await pause(100)
    info=read('daemon')
    assert.equal(info.pid,child.pid)
    base='http://127.0.0.1:'+info.port
    browser=await chromium.launch({channel:'msedge',args:['--no-proxy-server','--disable-background-networking']})
    const page=await browser.newPage({viewport:{width:1350,height:1000}})
    page.setDefaultTimeout(9000)
    await page.route('**/*',r=>r.request().url().startsWith(base+'/')?r.continue():r.abort())
    page.on('pageerror',err=>console.error('UI',err.name,err.message.slice(0,100)))

    const loc=id=>page.locator('#'+id)
    const api=async (route,body)=>{
      const resp=await page.request.post(base+'/api/'+route,{headers:{'X-Orbit-Token':info.token},data:body})
      assert(resp.ok(),route+' '+resp.status());return resp
    }
    phase='new project'
    const first=path.join(dir,'甲基金'),second=path.join(dir,'月度报表')
    fs.mkdirSync(path.join(first,'handoff'),{recursive:true})
    fs.mkdirSync(second)
    const files=[[path.join(first,'AGENTS.md'),'请逐项标记数据出处。'],[path.join(first,'handoff','june.md'),'- [ ] 核对外币余额与月末汇率'],[path.join(second,'handoff.md'),'请按月归档。']]
    for(const [file,content] of files) fs.writeFileSync(file,content)
    await page.goto(base+'/?token='+info.token)
    if(process.argv.includes('--attention')){
      await loc('home-content').getByText('从已有对话开始').waitFor()
      await page.screenshot({path:out+'.welcome.png'})
      await loc('home-content').getByText('选择对话',{exact:true}).click()
      const library=page.locator('.lib-dialog')
      await library.getByText(/暂无对话/).waitFor()
      assert(await library.getByText('交给AI接着做',{exact:true}).isDisabled())
      await library.getByText('关闭',{exact:true}).click()
      await library.waitFor({state:'detached'})
    }
    await loc('chat-timeline').click()
    await loc('desk-begin').click()
    await loc('project-title').fill('远岚资本')
    await loc('project-save').click()
    await loc('desk-new').click()
    await loc('desk-name').fill('甲基金 · 月度报告')
    await loc('desk-paths').fill(first+'\n'+second)
    if(process.argv.includes('--attention')){
      await loc('desk-icon').selectOption('📊')
      await page.locator('.foundation-summary').getByText(/交付物候选/).waitFor()
    }
    await loc('desk-allow').check()
    await loc('desk-save').click()
    await loc('desk-files').click()
    await page.getByText('甲基金 / AGENTS.md',{exact:true}).waitFor()
    await page.locator('#desk summary').filter({hasText:'june.md'}).click()
    await page.getByText('转为待办',{exact:true}).click()
    await loc('desk-task-submit').click()
    await page.getByText('待认领',{exact:true}).waitFor()
    const client=await loc('client-list').inputValue(),ID=await loc('desk-picker').inputValue()
    const get=async()=> (await api('workspaces',{Action:'read',Client:client,ID})).json()
    const item=(await get()).tasks[0]
    if(process.argv.includes('--attention')){
      phase='personal and project attention'
      await require('./check_attention.cjs')({page,loc,api,client,ID,first,second,dir,out,info,base})
      return
    }
    phase='timeline auto'
    const hook=async (agent,session_id,cwd,prompt,last_assistant_message)=>{
      for(const hook_event_name of ['UserPromptSubmit','Stop']){
        await api('hooks/'+agent,{session_id,cwd,hook_event_name,prompt,last_assistant_message:hook_event_name==='Stop'?last_assistant_message:''})
        await pause(160)
      }
    }
    await hook('codex','desk01',path.join(first,'handoff'),'复核本月现金余额','已核实现金 1200 美元')
    await hook('minimax-code','desk02',second,'核对外币汇率','汇率取自月末估值表')
    await hook('codex','desk03',dir,'无关会话','不可见的材料')
    const call=async (client,metaSessionId,args)=> (await api('agent-tools/project_work',{caller:{client,metaClient:client,metaSessionId},arguments:args})).json()
    const claim=await call('codex','desk01',{action:'claim',task:item.Task,revision:item.ID})
    const handoff=await call('codex','desk01',{action:'handoff',task:item.Task,revision:claim.ID,target:'minimax-code',body:'现金已核对，请检查汇率。'})
    await call('minimax-code','desk02',{action:'claim',task:item.Task,revision:handoff.ID})
    await loc('desk-attention').click()
    await loc('desk-activity').click()
    await page.locator('.desk-line[data-session]').nth(1).waitFor()
    assert.equal(await page.locator('.desk-line[data-session]').count(),2)
    assert.doesNotMatch(await loc('desk').innerText(),/无关会话/)
    assert.equal((await get()).changes.length,4)
    await page.locator('#desk').screenshot({path:out})
    phase='memory'
    for(const key of ['codex:desk01','minimax-code:desk02']){
      const line=page.locator('.desk-line[data-session="'+key+'"]')
      await line.getByText('查看对话').click()
      await line.locator('input[type=checkbox]').last().check()
    }
    await loc('desk-files').click()
    await loc('desk-memory').click()
    assert.equal(await page.locator('.desk-pane details:has(p)').count(),2)
    await loc('desk-distill').click()
    assert.match(await loc('desk-draft').inputValue(),/已核实现金/)
    assert.match(await loc('desk-draft').inputValue(),/月末估值表/)
    await loc('desk-heading').fill('月末汇率')
    await loc('desk-draft').fill('后续月报沿用月末估值表汇率。')
    await loc('desk-preview').click()
    const notes=async()=> (await page.request.get(base+'/api/projects?client='+client,{headers:{'X-Orbit-Token':info.token}})).json()
    assert.equal((await notes()).Notes.length,1)
    page.once('dialog',d=>d.dismiss())
    await loc('desk-commit').click()
    assert.equal((await notes()).Notes.length,1)
    await loc('desk').screenshot({path:out+'.memory.png'})
    page.once('dialog',d=>d.accept())
    await loc('desk-commit').click()
    await page.locator('.line-node.note').waitFor()
    const memo=(await notes()).Notes.at(-1)
    assert.match(memo.Body,/后续月报/)
    assert.equal(memo.Sources.length,2)
    await page.getByText('原对话 1',{exact:true}).click()
    await page.locator('.desk-proof p').waitFor()
    assert.match(await page.locator('.desk-proof p').innerText(),/1200/)
    assert.doesNotMatch(memo.Body,/1200|不可见的材料/)
    for(const [file,text] of files)assert.equal(fs.readFileSync(file,'utf8'),text)
    await page.goto(base+'/?token='+info.token)
    await page.locator('button[data-view=workbench]').click()
    await loc('chat-timeline').click()
    await loc('desk-sessions').click()
    await page.locator('.desk-line[data-session]').nth(1).waitFor()
    phase='project branches'
    await loc('desk-edit').click()
    await loc('desk-carry').check()
    await loc('desk-save').click()
    await loc('desk-attention').click()
    await loc('desk-jobs').click()
    const offer=async(Title,Body)=>(await (await api('workspaces',{Action:'offer',Client:client,ID,Title,Body})).json()).tasks.at(-1)
    const secondJob=await offer('月报交付格式','核对来源标注规则')
    const third=await offer('六月临时说明','隔离的临时任务')
    const last=(await get()).tasks[0]
    await call('minimax-code','desk02',{action:'progress',task:last.Task,revision:last.ID,body:'已核对外币余额，等待汇率表。'})
    for(const job of [third,secondJob]){
      await api('workspaces',{Action:'finish',Task:job.Task,Revision:job.ID,Client:client,ID,Body:'仅限原任务的结束说明'})
    }
    await loc('desk-activity').click()
    const road=loc('desk-road')
    await road.locator('.finish').nth(1).waitFor()
    await road.locator('.road-lanes button').nth(2).click()
    await road.getByText('提炼并回主线',{exact:true}).click()
    await loc('desk-merge-body').fill('交付时附来源清单，标明文件名和页码。')
    page.once('dialog',d=>d.dismiss())
    await loc('desk-merge-save').click()
    assert.equal((await notes()).Notes.length,2)
    page.once('dialog',d=>d.accept())
    await loc('desk-merge-save').click()
    await road.locator('.merge').waitFor()
    assert.equal((await notes()).Notes.at(-1).Task,secondJob.Task)
    assert.equal(await road.locator('.merge').count(),1)
    await road.locator('.handoff').click()
    assert.match(await road.locator('.road-detail').innerText(),/现金已核对/)
    await road.locator('.merge').click()
    assert.match(await road.locator('.road-detail').innerText(),/来源清单/)
    await road.screenshot({path:out+'.branches.png'})
    await loc('desk-brief').click()
    await loc('desk-brief-close').waitFor()
    const brief=await loc('desk-editor').innerText()
    assert.match(brief,/等待汇率表/)
    assert.match(brief,/来源清单/)
    assert.doesNotMatch(brief,/隔离的临时任务|仅限原任务|来源\n·|1200/)
    await loc('desk-brief-close').click()
    await page.goto(base+'/?token='+info.token)
    await page.locator('button[data-view=workbench]').click()
    await loc('chat-timeline').click()
    await loc('desk-activity').click()
    await road.locator('.merge').waitFor()
    console.log('PASS 3 lanes, handoff, standalone finish, explicit merge, source isolation, carry preview and reload')
    phase='work calendar'
    await loc('desk-plans').click()
    const calendar=page.locator('#desk .desk-pane')
    const addRule=async(title,mode,date)=>{
      await loc('clock-new').click()
      await loc('clock-title').fill(title)
      await loc('clock-mode').selectOption(mode)
      if(date)await loc('clock-at').fill(date)
      await loc('clock-save').click()
      await calendar.getByText(title,{exact:true}).waitFor()
    }
    await addRule('月末做账','1','2026-12-31T09:00')
    await addRule('季度运营复核','3','2027-01-08T10:00')
    await addRule('年度审阅','12','2027-03-01T10:00')
    await addRule('账单支付','0')
    for(const n of ['001','002']){
     await calendar.getByText('登记事件',{exact:true}).click()
     await loc('clock-title').fill('发票 '+n)
     await loc('clock-save').click()
     await road.locator('.road-lanes').getByText('账单支付 · 发票 '+n,{exact:false}).waitFor()
     await loc('desk-plans').click()
    }
    await calendar.getByText('开始本期',{exact:true}).first().click()
    await loc('clock-note').fill('核对银行余额和外币汇率')
    await loc('clock-save').click()
    await road.locator('.road-lanes').getByText(/月末做账/).waitFor()
    await loc('desk-plans').click()
    await calendar.getByText('设置提醒',{exact:true}).last().click()
    await loc('clock-at').fill('2090-01-01T10:30')
    await loc('clock-save').click()
    await calendar.getByText('取消提醒',{exact:true}).waitFor()
    for(const width of [390,820,1240]){
      await page.setViewportSize({width,height:1400})
      assert(await loc('desk').evaluate(n=>n.scrollWidth<=n.clientWidth+2),'calendar overflow '+width)
    }
    await calendar.screenshot({path:out+'.calendar.png'})
    await calendar.getByText('历次分支',{exact:true}).last().click()
    assert.equal(await road.locator('.road-lanes button').count(),3)
    await loc('road-filter').selectOption('all')
    await road.screenshot({path:out+'.lanes.png'})
    console.log('PASS event x2, month/quarter/year, timed alert and lane filter')
    for(const width of [390,820,1240]){
      await page.setViewportSize({width,height:980})
      assert(await loc('desk').evaluate(n=>n.scrollWidth<=n.clientWidth+2),'overflow '+width)
    }
    console.log('PASS 2 roots, read-only docs, offer, 2 claims, handoff, 4 auto updates, excluded non-member, 2 selected replies, cancellation, approved memo, reload, 3 widths')
  }finally{
    if(browser) await browser.close()
    if(base) await fetch(base+'/api/shutdown',{method:'POST',headers:{'X-Orbit-Token':info.token},redirect:'error'}).catch(()=>{})
    if(child.exitCode===null) await Promise.race([exited,pause(3000)])
    if(child.exitCode===null) { child.kill();await exited }
    if(base) await assert.rejects(fetch(base+'/api/health',{signal:AbortSignal.timeout(1500)}))
    fs.rmSync(dir,{recursive:true,force:true,maxRetries:6})
  }
}
main().catch(e=>{console.error('Workbench failed at '+phase,e.name,e.message.split('\n').slice(0,3).join(' ').replace(/token=\S+/g,'[redacted]'));process.exitCode=1})
