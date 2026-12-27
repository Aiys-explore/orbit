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
    phase='setup'
    await page.goto(base+'/?token='+info.token)
    await page.locator('button[data-view=setup]').click()
    await page.locator('#hooks-guide-open').click()
    const chart=page.frameLocator('#hooks-guide iframe')
    for(const view of [page,chart]) assert.doesNotMatch(await view.locator('body').innerHTML(),/鹊楼|magpie-hud|对标|agent-scope/i)
    await chart.getByText('等待审批',{exact:true}).click()
    assert.equal(await chart.locator('#outcome').textContent(),'角色提醒你审批')
    await page.locator('#hooks-guide button').click()
    await page.locator('#hooks-guide iframe').waitFor({state:'detached'})
    await page.locator('#hud-toggle').click()
    phase='settings'
    await page.locator('[data-role=codex] [data-action=up]').click()
    await page.locator('[data-role=zcode] [data-action=toggle]').click()
    await pause(800)
    const roles=read('hud')
    assert(roles.agentOrder.startsWith('codex,claude,') && roles.hiddenAgents==='zcode')
    await page.locator('#hud-firstAgent').selectOption('deepseek')
    await page.locator('#hud-quietIdle').check()
    await page.locator('#hud-theme').selectOption('warm')
    await page.locator('#hud-controls input[value=float]').check()
    await pause(900)
    const dock=read('hud')
    assert(dock.hidden && dock.firstAgent==='deepseek' && dock.mode==='float' && dock.theme==='warm' && dock.quietIdle)
    assert(dock.agentOrder===roles.agentOrder && dock.hiddenAgents===roles.hiddenAgents)
    await page.locator('#hud-card').screenshot({path:out})
    await page.locator('#resetRoles').click()
    await pause(800)
    const reset=read('hud')
    assert(!reset.firstAgent && !reset.agentOrder && !reset.hiddenAgents && reset.theme==='warm' && reset.mode==='float')
    console.log('PASS standalone settings, warm theme, float, role order, hide, pin, reset and quiet idle')
  }finally{
    if(browser) await browser.close()
    if(base) await fetch(base+'/api/shutdown',{method:'POST',headers:{'X-Orbit-Token':info.token},redirect:'error'}).catch(()=>{})
    if(child.exitCode===null) await Promise.race([exited,pause(3000)])
    if(child.exitCode===null) { child.kill();await exited }
    if(base) await assert.rejects(fetch(base+'/api/health',{signal:AbortSignal.timeout(1500)}))
    fs.rmSync(dir,{recursive:true,force:true,maxRetries:6})
  }
}
main().catch(e=>{console.error('Workbench failed at '+phase,e.name);process.exitCode=1})
