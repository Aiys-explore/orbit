const test=require('node:test'),assert=require('node:assert/strict')
global.window={OrbitGraph:{effort:()=>.5}}
require('../internal/web/assets/board.js')
const {apply}=window.OrbitBoard
const projects=[{ID:'p',Name:'项目'}]
const row={id:'auto:p:月报',projectId:'p',title:'月报',status:'done',importance:1,due:77,progress:'已更新',waiting:'自动',sessions:['chat'],events:[],deliverables:['a'],depends:[]}
test('manual fields survive new model results, including cleared values',()=>{
 const db={Cards:{[row.id]:{Project:'p',Title:'月报复核',Due:0,Status:'blocked',Waiting:'',Notes:'确认后交付',Estimate:.5,Importance:3}}}
 for(const status of ['active','done','decision']){
  const [w]=apply([{...row,status,progress:'更新 '+status}],db,projects)
  assert.equal(w.title,'月报复核')
  assert.equal(w.due,0)
  assert.equal(w.status,'blocked')
  assert.equal(w.waiting,'')
  assert.equal(w.importance,3)
  assert.equal(w.progress,'更新 '+status)
  assert.equal(w.notes,'确认后交付')
 }
 delete db.Cards[row.id].Status
 assert.equal(apply([row],db,projects)[0].status,'done')
})
test('excluded inferred work stays out while explicit child persists',()=>{
 const db={Manual:true,Cards:{a:{Project:'p',Source:['chat'],Original:'临时'},b:{Project:'p',Parent:'a',Custom:true,Original:'保留'}}}
 assert.deepEqual(apply([],db,projects).map(w=>w.title),['保留'])
})
test('merge and unmerge redirect dependencies without changing source',()=>{
 const b={...row,id:'b',title:'另一项',sessions:['second'],deliverables:['b']}
 const c={...row,id:'c',title:'下游',depends:['b']}
 const db={Cards:{b:{Project:'p',Merged:row.id},[row.id]:{Project:'p'}}}
 const out=apply([row,b,c],db,projects)
 assert.equal(out.length,2)
 assert.deepEqual(out[0].deliverables,['a','b'])
 assert.deepEqual(out[1].depends,[row.id])
 assert.deepEqual(c.depends,['b'])
 db.Cards.b.Merged=''
 assert.equal(apply([row,b,c],db,projects).length,3)
})
