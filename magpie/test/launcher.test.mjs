import test from 'node:test'
import assert from 'node:assert/strict'
import {readFile} from 'node:fs/promises'
import {runInNewContext} from 'node:vm'

test('host sandbox does not fetch during launch and refuses a stale page before sending credentials',async()=>{
  const cfg={port:38471,ticket:'c'.repeat(64),instance:'b'.repeat(32)}
  let next, attempts=0
  await runInNewContext(await readFile(new URL('../launch/boot.js',import.meta.url),'utf8'),{
    window:{orbitLauncher:cfg}, magpie:{ready:Promise.resolve(),service:'/proxy/'},URL,AbortSignal,
    setTimeout:(f,n)=>setTimeout(f,n).unref(),clearTimeout,
    fetch:()=>{attempts++;throw Error('connect-src none')},
    location:{href:'http://127.0.0.1:8888/start',replace:s=>next=new URL(s)},
    document:{getElementById:()=>({}),createElement:()=>({remove(){}}),head:{append(script){script.onload()}}}
  })
  assert.equal(attempts,0)
  assert.equal(next.pathname,'/proxy/')
  assert.equal(next.hash,'#'+cfg.ticket+'.'+cfg.instance)
  for (const stale of [true,false]) {
    const window={},requests=[]
    runInNewContext(await readFile(new URL('../page/bridge.js',import.meta.url),'utf8'),{
      window,parent:window,location:next,AbortSignal,document:{addEventListener(){}},setInterval(){},clearInterval(){},
      fetch:async (url,opts)=>{
        requests.push(url)
        if(url==='./ready'){
          assert.equal(opts.headers,undefined)
          return Response.json({instance:stale?'a'.repeat(32):cfg.instance})
        }
        assert.equal(opts.headers['X-Orbit-Page'],cfg.ticket)
        return Response.json({online:true})
      }
    })
    const state=await new Promise(resolve=>window.orbit.onState(resolve))
    assert.equal(state.online,!stale)
    assert.deepEqual(requests,stale?['./ready']:['./ready','./control'])
  }
})
