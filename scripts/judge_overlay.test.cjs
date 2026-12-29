const test=require('node:test'),assert=require('node:assert/strict')
global.window={}
const node=()=>({append(){},setAttribute(){}})
global.document={createElement:node}
require('../internal/web/assets/workjudge.js')
test('judged projects hide guessed headings but keep pinned and explicit work',()=>{
 const p={ID:'p',Signals:[{session:'s',at:1}],Linked:{q:{Work:'p:title:pin'}},analysis:{enabled:true,covered:[1],works:[]}}
 const judge=window.OrbitJudge.attach({getProjects:()=>[p],node,button:node})
 const rows=['p:title:heading','p:title:pin','p:confirmed'].map(id=>({id,title:id,projectId:'p',events:[]}))
 assert.deepEqual(judge.overlay('',rows),rows.slice(1))
 p.analysis.enabled=false
 assert.deepEqual(judge.overlay('',rows),rows)
})
test('patrol keeps the parent ID when a payment also has an auto draft step',()=>{
 const p={ID:'p',Name:'fund',Signals:[{session:'s',at:1}],analysis:{works:[{title:'付款指令草稿',status:'done',progress:'ok',evidence:[1],depends:[]}]},
 History:[{Key:'s',Title:'付款指令核对',Goal:'核对付款',Work:'p:history:one',At:2}],
 Patrol:[{Source:'cron',Client:'X',Target:'p:history:one',Checks:['a','b'],Last:3,Events:[{Status:'blocked',Progress:'等放款',At:3}]}]}
 window.OrbitGraph={effort:()=>0}
 const db={},judge=window.OrbitJudge.attach({getProjects:()=>[p],getBoard:()=>db,node,button:node})
 const items=judge.overlay('',[])
 assert.equal(items.length,1);assert.equal(items[0].id,'p:history:one')
 assert.equal(items[0].status,'blocked');assert.equal(items[0].checks.length,1)
 assert.deepEqual(items[0].sessions,['s','cron'])
 db.Cards={'auto:p:付款指令草稿':{Status:'active'}}
 assert.equal(judge.overlay('',[]).length,2)
})
