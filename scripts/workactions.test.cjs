const test=require('node:test'),assert=require('node:assert/strict')
global.window={}
require('../internal/web/assets/workactions.js')
const describe=window.OrbitActions.describe
test('draft evidence and separate client reply in a mixed conversation',()=>{
 const parts=[{Title:'余额核实',Progress:'微信回复已拟好'},{Title:'月结单',Progress:'邮件草稿已交付'}]
 const a=describe({title:'余额与客户回复',progress:'已拟回复，未推断发出',parts})
 assert.equal(a.kind,'reply')
 assert.equal(a.evidence.length,1)
 assert.equal(a.evidence[0].Title,'余额核实')
 assert.match(describe({title:'分配复核',progress:'询问邮件草稿已备，未确认发送'}).how,/已发送邮件/)
})
test('avoid mail actions for generic drafts, approval and newly released work',()=>{
 for(const title of ['视频草稿','邮件审批','等待客户回复'])assert.notEqual(describe({title}).kind,'mail')
 assert.equal(describe({title:'邮件草稿',ready:'客户已确认'}).q,'客户已确认')
})
test('pending evidence is ignored and a clear question stays visible',()=>{
 const a=describe({title:'发布状态',progress:'请核对平台回执',parts:[{pending:true,Title:'小红书发布'}]})
 assert.equal(a.q,'核对平台回执')
 assert(!a.how.includes('小红书'))
 assert.equal(a.evidence.length,0)
})
test('guidance for audio, release and terms',()=>{
 assert.equal(describe({title:'音频听点复核'}).kind,'listen')
 assert.equal(describe({title:'发布状态'}).done,'标记已发布')
 assert.equal(describe({title:'合同',progress:'利率、汇款路径待确认'}).q,'确认利率、汇款路径')
})
