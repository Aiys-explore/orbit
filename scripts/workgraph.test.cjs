'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const window = {};
vm.runInNewContext(fs.readFileSync(path.join(__dirname,'../internal/web/assets/workgraph.js'),'utf8'),{window});
const at = m => Date.UTC(2026,0,1) + m*60000;
const signal = (m,text,kind='user',session='a') => ({at:at(m),text,kind,session,agent:'codex'});
const event = (m,Task,Title,Kind='offer',Body='',Session='') => ({At:at(m),Task,Title,Kind,Body,Session});
const change = (m,Kind,Session='a') => ({At:at(m),Kind,Session,Actor:'codex'});
const session = (key,title,extra={}) => ({key,title,cwd:'D:\\Repo\\sub',agent:'codex',...extra});
const project = extra => ({ID:'p',Name:'示例',Folders:['d:/repo/'],...extra});
const run = (p,s=[]) => JSON.parse(JSON.stringify(window.OrbitGraph.build([project(p)],s)));

test('空快照与路径边界，不修改输入',()=>{
  const p = {Events:null,Changes:null,Signals:null};
  const s = [session('a','甲工作',{cwd:'D:/repo2'}), session('b','乙工作',{internal:true}),session('c','丙工作')];
  const before = JSON.stringify([p,s]);
  assert.deepEqual(run(p,s).map(w=>w.title),['丙工作']);
  assert.equal(JSON.stringify([p,s]),before);
  assert.deepEqual(run(p),[]);
});
test('任务跨会话，单会话切换工作，权威结束和路径去重',()=>{
  const rows = run({Events:[
    event(50,'x','核对报表','finish','已确认','b'),
    event(0,'x','核对报表'),event(1,'x','核对报表','claim','','a'),
    event(20,'x','核对报表','progress','交付 D:\\out\\报表.xlsx','b'),
    event(30,'y','检查凭证','claim','','a')
  ],Signals:[signal(40,'检查凭证待确认','assistant'),signal(10,'核对报表 D:/out/报表.xlsx','assistant')],
  Changes:[change(60,'done')]});
  const [x,y] = rows;
  assert.equal(rows.length,2);
  assert.deepEqual(x.sessions,['a','b']);
  assert.equal(x.status,'done');
  assert.equal(x.deliverables.length,1);
  assert.equal(y.status,'decision');
  assert.ok(y.waiting && y.importance >= 2);
  assert.ok(x.events.every((e,i)=>!i || x.events[i-1].at<=e.at));
  assert.deepEqual(Object.keys(x.events[0]),['at','kind','text','session','agent']);
});
test('依赖只指向本项目真实任务，前置完成或显式解除后恢复',()=>{
  const Events = [event(0,'x','准备底稿'),event(1,'y','提交报告','offer','依赖准备底稿')];
  const [x,y] = run({Events});
  assert.equal(y.status,'blocked');
  assert.deepEqual(y.depends,[x.id]);
  for (const next of [event(3,'x','准备底稿','finish'), event(4,'y','提交报告','progress','解除依赖')]) {
    const w = run({Events:[...Events,next]})[1];
    assert.deepEqual([w.depends,w.status,w.waiting],[[],'active','']);
  }
  const unknown = run({Events:[event(0,'y','提交报告','offer','等待客户资料')]});
  assert.equal(unknown.length,1);
  assert.deepEqual(unknown[0].depends,[]);
  assert.equal(unknown[0].status,'blocked');
});
test('仅 Agent 状态变化，运行和审批不计个人时间',()=>{
  const rows = run({Changes:[
    change(0,'working'),change(15,'working','b'),change(40,'waiting_approval'),
    change(50,'done','b'),change(240,'working'),change(251,'idle')
  ]},[session('a','检查底稿'),session('b','检查底稿')]);
  assert.equal(rows.length,1);
  assert.equal(rows[0].hours,0);
  assert.equal(rows[0].status,'active');
});
test('仅有倒序对话与状态，重复状态去重，等待后继续',()=>{
  const Signals = [signal(0,'请整理资料'),signal(20,'等待你确认','assistant'),signal(20,'waiting_approval','status')];
  const [w] = run({Signals:[...Signals].reverse(),Changes:[change(20,'waiting_approval')]});
  assert.equal(w.status,'decision');
  assert.equal(w.hours,.5);
  assert.equal(w.events.length,3);
  const [v] = run({Signals:[...Signals,signal(200,'已确认'),signal(220,'已完成','assistant')]});
  assert.equal(v.status,'done');
  assert.equal(v.hours,1);
});
test('一段对话拆分两项，另一会话关联同一项',()=>{
  const rows = run({Signals:[signal(0,'任务：核对银行；任务：编制报表'),signal(5,'核对银行已完成','assistant','b')]});
  assert.deepEqual(rows.map(w=>w.title),['核对银行','编制报表']);
  assert.deepEqual(rows[0].sessions,['a','b']);
  assert.equal(rows[0].status,'done');
});
test('同类已完成记录估算，准确保留独立任务和提醒时间',()=>{
  const Events = [event(0,'1','Q1审阅','claim','','a'),event(60,'1','Q1审阅','finish'),
    event(65,'2','Q2审阅','claim','','b'),event(190,'2','Q2审阅','finish'),
    event(200,'3','Q3审阅','offer','加急，截止 2026-04-10'),event(201,'4','Q3审阅')];
  const Signals = [signal(1,'Q1审阅'),signal(31,'Q1审阅'),
    ...[70,100,130,160].map(m=>signal(m,'Q2审阅','user','b'))];
  const rows = run({Events,Signals,Changes:[change(0,'working'),change(70,'working','b')],Notices:[{ID:'3',At:'2026-04-12T09:30'}]});
  assert.equal(new Set(rows.map(w=>w.id)).size,4);
  assert.equal(rows[2].estimate,1.5);
  assert.match(rows[2].reason,/2 项/);
  assert.equal(rows[2].importance,3);
  assert.equal(rows[2].due,new Date(2026,3,12,9,30).getTime());
  assert.equal(rows[3].due,0);
});
test('没有工作证据时不编造耗时，截止日相对原消息计算',()=>{
  const [w] = run({Events:[event(0,'x','提交材料','offer','截止明天 15:30')]});
  const d = new Date(at(0));
  d.setDate(d.getDate()+1);
  assert.equal(w.due,d.setHours(15,30,0,0));
  assert.deepEqual([w.hours,w.estimate],[0,0]);
});

test('隔夜回复、重复快照和 Agent 持续运行不能扩大单次互动',()=>{
  const Signals = [signal(0,'整理资料'),signal(0,'working','status'),
    signal(130,'仍在处理','assistant'),signal(900,'已完成','assistant')];
  const [w] = run({Signals,Changes:[change(0,'working'),change(900,'done')]},
    [session('a','整理资料',{status:'done',lastEventAt:at(900),lastEvent:'Stop',lastMessage:'已完成'})]);
  assert.equal(w.hours,.5);
  const [agent] = run({Signals:Signals.slice(1)},[session('a','整理资料')]);
  assert.equal(agent.hours,0);
});
test('跨会话滚动半小时，从首次互动起算，整点不重置',()=>{
  const Signals = [signal(29,'整理资料'),signal(30,'整理资料','user','b'),signal(58,'整理资料'),
    signal(59,'整理资料','user','b'),signal(59,'整理资料','user','b')];
  const [w] = run({Signals},[session('a','整理资料',{lastEvent:'UserPromptSubmit',lastMessage:'整理资料',lastEventAt:at(29)})]);
  assert.equal(w.hours,1);
});
test('等待提醒不累计，恢复后的新请求只计一次',()=>{
  const Signals = [signal(0,'整理资料'),signal(50,'等待客户反馈'),signal(90,'等待客户反馈'),
    signal(500,'waiting_approval','status'),signal(800,'请继续处理整理资料')];
  assert.equal(run({Signals:Signals.slice(0,-1)})[0].hours,.5);
  assert.equal(run({Signals})[0].hours,1);
});
test('只估算用户对话，手动进度与 Agent 进度不计',()=>{
  const Events = [{...event(0,'x','准备底稿','offer'),Actor:'我'},
    {...event(20,'x','准备底稿','progress','补充信息'),Actor:'我'},
    {...event(90,'x','准备底稿','progress','继续执行','a'),Actor:'codex'}];
  assert.equal(run({Events})[0].hours,0);
  assert.equal(run({Events,Signals:[signal(5,'准备底稿')]})[0].hours,.5);
});

test('同一请求在快照再次出现，保留原始对话时间且仅计一次',()=>{
  const [w] = run({Signals:[signal(0,'检查报表')]},[session('a','检查报表',
    {lastEvent:'UserPromptSubmit',lastMessage:'检查报表',lastEventAt:at(0)})]);
  assert.equal(w.events.filter(e=>e.kind==='user').length,1);
  assert.ok(w.events.every(e=>e.at===at(0)));
  assert.equal(w.hours,.5);
});
test('等待指令不另建任务，等待解除后恢复计时',()=>{
  const Signals = [signal(0,'检查报表'),signal(70,'请先别动'),signal(120,'待反馈')];
  const rows = run({Signals});
  assert.equal(rows.length,1);
  assert.deepEqual([rows[0].hours,rows[0].status],[.5,'blocked']);
  const [w] = run({Signals:[...Signals,signal(200,'已收到，继续处理')]});
  assert.deepEqual([w.hours,w.status],[1,'active']);
});
test('链接不当作本地交付路径，明确截止日期有效',()=>{
  const [w] = run({Events:[event(0,'x','检查报表','offer','截止 2026-02-05 14:00，交付：D:/out/report.xlsx；链接 https://example.org/out/file.pdf')]});
  assert.deepEqual(w.deliverables,['D:/out/report.xlsx']);
  assert.equal(w.due,new Date(2026,1,5,14).getTime());
});

test('截止语序和回合结束不代表交付',()=>{
 const [w]=run({Signals:[signal(0,'任务：核对金额，明天 15:00 截止')],Changes:[change(5,'done')]})
 const due=new Date(at(0));due.setDate(due.getDate()+1);due.setHours(15,0,0,0)
 assert.equal(w.due,+due)
 assert.equal(w.status,'active')
})
