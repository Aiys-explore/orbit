/** Exercise the installed Orbit page inside a fresh local Magpie Web session. */
const {chromium}=require('playwright-core')
const fs=require('node:fs')
const path=require('node:path')
const assert=require('node:assert/strict')
const {base,key}=JSON.parse(fs.readFileSync(0,'utf8'))
const dest=path.resolve(process.argv[2])
assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(base))
fs.mkdirSync(dest,{recursive:false})
let phase='start'
async function main(){
  const browser=await chromium.launch({channel:'msedge',headless:true,args:['--disable-background-networking','--no-proxy-server']})
  try{
    const context=await browser.newContext({viewport:{width:1220,height:1040},colorScheme:'light',locale:'zh-CN',serviceWorkers:'block'})
    await context.route('**/*',r=>r.request().url().startsWith(base+'/') ? r.continue() : r.abort())
    const page=await context.newPage()
    page.setDefaultTimeout(12500)
    const logged=new Set()
    function log(request,status) {
      const leaf=new URL(request.url()).pathname.split('/').at(-1)
      if(!['ready','runtime.js','boot.js','bridge.js','control','ui.js'].includes(leaf))return
      const text=leaf+' '+status
      if(!logged.has(text)){logged.add(text);console.log(text)}
    }
    page.on('requestfailed',r=>log(r,r.failure()?.errorText))
    page.on('response',r=>log(r.request(),r.status()+' '+r.headers()['access-control-allow-origin']))
    page.on('console',m=>{if(m.type()==='error'&&/Content Security Policy|CORS/.test(m.text()))console.log('blocked',m.text().includes('CORS')?'CORS':'CSP',m.text().includes('ready'))})
    phase='sign in'
    await context.request.post(base+'/_magpie/sign-in',{form:{key,back:'/'},maxRedirects:0})
    await page.goto(base)
    phase='sidebar'
    await page.getByText('Orbit',{exact:true}).first().click()
    phase='online'
    let frame
    for(let i=0;i<80;i++){
      for(const item of page.frames()){
        if(item!==page.mainFrame() && await item.locator('#connection.online').count()) frame=item
      }
      if(frame)break
      await page.waitForTimeout(200)
    }
    if(!frame){
      for (const item of page.frames()) if(item!==page.mainFrame()) console.log('launcher visible',await item.locator('#hint').count(),'error',await item.locator('#problem:visible').count())
      throw new Error()
    }
    const clipBox=async()=>{
      const box=await (await frame.frameElement()).boundingBox()
      return {x:Math.ceil(box.x),y:Math.ceil(box.y),width:Math.floor(box.width)-1,height:Math.floor(box.height)-1}
    }
    const take=async name=>{
      await page.waitForTimeout(520)
      const clip=await clipBox()
      assert(clip.x>=0 && clip.y>=0)
      assert(await frame.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1))
      const shot=await cdp.send('Page.captureScreenshot',{format:'png',fromSurface:true})
      fs.writeFileSync(path.join(dest,name+'.png'),Buffer.from(shot.data,'base64'))
    }
    const cdp=await context.newCDPSession(page)
    const times=[]
    let recording=true
    const frames=async()=>{
      while(recording && !page.isClosed()){
        const n=times.length
        const start=Date.now()
        const shot=await cdp.send('Page.captureScreenshot',{format:'png',fromSurface:true})
        fs.writeFileSync(path.join(dest,'frame-'+String(n).padStart(4,'0')+'.png'),Buffer.from(shot.data,'base64'))
        times.push(start)
        await page.waitForTimeout(Math.max(90,150-(Date.now()-start)))
      }
    }
    const recorded=frames().catch(()=>{recording=false})
    await take('overview')
    await page.waitForTimeout(650)
    phase='appearance'
    await frame.locator('[data-view=appearance]').click()
    for (const mode of ['classic','glass','float','mini','edge']){
      phase='click '+mode
      await frame.locator('button[data-mode='+mode+']').click()
      phase='wait '+mode
      await frame.locator('#preview[data-mode='+mode+']').waitFor()
      await take(mode)
      assert(!await frame.locator('#error').isVisible())
      await page.waitForTimeout(450)
    }
    phase='preferences'
    const role = frame.locator('[data-role=deepseek]')
    await role.locator('[data-action=up]').click()
    await role.locator('[data-action=toggle]').click()
    await page.waitForTimeout(700)
    assert.equal(await role.locator('[data-action=toggle]').getAttribute('aria-pressed'),'false')
    await take('roles')
    await frame.locator('#firstAgent').selectOption('codex')
    await frame.locator('[data-field=quietIdle]').check()
    await page.waitForTimeout(650)
    assert.equal(await frame.locator('#firstAgent').inputValue(),'codex')
    assert(await frame.locator('[data-field=quietIdle]').isChecked())
    phase='usage'
    await frame.locator('[data-view=usage]').click()
    await frame.locator('#glance').check()
    await frame.locator('#glanceHint').filter({hasText:'点击底栏'}).waitFor()
    assert(await frame.locator('#glance').isChecked())
    for (const period of ['today','7d','30d']){
      phase='period '+period
      await frame.locator('[data-period="'+period+'"]').click()
      await frame.locator('#usageMessage').filter({hasText:'暂无'}).waitFor()
      await take(period)
    }
    phase='usage history'
    const history = frame.locator('#historyEnabled')
    assert(!await history.isChecked())
    await history.check()
    await frame.locator('#historyPlot').waitFor()
    assert.equal(await frame.locator('#historyRows li').count(),7)
    await frame.locator('#historyMetric').selectOption('calls')
    await frame.locator('#historyRows li:first-child b').filter({hasText:/^0$/}).waitFor()
    await frame.locator('#historyCard').scrollIntoViewIfNeeded()
    await take('history')
    await frame.locator('#historyRange').selectOption('30')
    assert.equal(await frame.locator('#historyRows li').count(),30)
    assert.equal(await frame.locator('#historyRows .missing').count(),29)
    await history.uncheck()
    await frame.locator('#historyClear').click()
    await frame.locator('#historyCancel').click()
    assert.equal(await frame.locator('#historyRows li').count(),30)
    await frame.locator('#historyClear').click()
    await frame.locator('#historyErase').click()
    await frame.locator('#historyPlot').waitFor({state:'hidden'})
    assert(!await history.isChecked())
    assert(await frame.locator('#glance').isChecked())
    await frame.locator('#glance').uncheck()
    await frame.locator('#glanceHint').filter({hasText:'最高套餐'}).waitFor()
    assert(!await frame.locator('#error').isVisible())
    assert(recording)
    recording=false
    await recorded
    const list=times.map((t,i)=>"file 'frame-"+String(i).padStart(4,'0')+".png'\nduration "+(((times[i+1]||t+500)-t)/1000)).join('\n')
    fs.writeFileSync(path.join(dest,'frames.txt'),list+'\n')
    console.log('PASS Magpie sidebar, online, 5 modes, role hiding and order, desktop usage on/off, 3 real usage reads, local history toggles, 7/30 days, zero vs missing, cancel and clear')
  }finally{await browser.close()}
}
main().catch(e=>{console.error('UI failed at '+phase,e.name,e.message.split('\n')[0].replace(/http\S*/g,'[local]').replace(/[a-f0-9]{24,}/g,'[redacted]'));process.exitCode=1})
