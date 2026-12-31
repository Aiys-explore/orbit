// Single navigation surface. Work, calendar and session links use the same graph.
(function(){
 'use strict';
 const $=id=>document.getElementById(id);
 const make=(tag,text='',cls='')=>{const e=document.createElement(tag);e.textContent=text;e.className=cls;return e};
 const button=(text,fn,cls='btn sm')=>{const b=make('button',text,cls);b.type='button';b.onclick=fn;return b};
 const labels={home:'我的工作',calendar:'日历',workbench:'会话',tasks:'项目',usage:'用量',setup:'设置',appearance:'外观',extension:'扩展',preferences:'工作偏好'};
 let ctx,page,active='',projects=[],works=[],home,stamp='',timer,loadVersion=false,month=new Date(),returnTo='home';
 const title=make('strong','','shell-title');
 const navIcons={home:'M3 10L12 3L21 10V21H15V14H9V21H3Z',workbench:'M4 4H20Q22 4 22 7V15Q22 18 19 18H10L4 22V18Q2 18 2 15V7Q2 4 4 4ZM7 10H8M12 10H13M17 10H17.5',calendar:'M3 6H21V21H3ZM7 3V8M17 3V8M3 11H21M8 16H9M14 16H15',usage:'M4 20V12H8V20ZM10 20V4H14V20ZM16 20V9H20V20Z',setup:'M3 7H9M15 7H21M3 17H13M19 17H21M9 4H15V10H9ZM13 14H19V20H13Z'};
 function icon(path){
  const ns='http://www.w3.org/2000/svg',svg=document.createElementNS(ns,'svg'),p=document.createElementNS(ns,'path');
  svg.setAttribute('viewBox','0 0 24 24');svg.setAttribute('aria-hidden','true');p.setAttribute('d',path);svg.append(p);return svg;
 }
 function rail(){
  $('rail-projects').replaceChildren(...projects.map(p=>{
   const b=button('',()=>project(p),'rail-item');
   b.title=p.Name;b.dataset.id=p.ID;window.OrbitOrganize.drop(b,p);b.append(make('span',p.Icon||'📁'),make('span',p.Name));
   b.classList.toggle('is-active',page==='tasks'&&active===p.ID&&!$('project-space').hidden);return b;
  }));
  if(!projects.length)$('rail-projects').append(button('关联文件夹',create,'rail-item'));
 }
 async function project(p,tab){
  ctx.setView('tasks',true);
  const ok=await $('project-space').openProject(p,tab);
  if(!ok){ctx.toast('请先完成或取消当前项目编辑。');return}
  active=p.ID;rail();
 }
 async function create(){
  ctx.setView('tasks',true);
  if(!await $('project-space').createProject())ctx.toast('请先完成或取消当前编辑。');
 }
 function newWork(scope){
  const p=projects.find(v=>v.ID===scope);
  if(p||projects.length===1)return project(p||projects[0],'new');
  if(!projects.length)return create();
  const d=make('dialog','','shell-picker');d.append(make('strong','选择工作所属项目'));
  for(const item of projects)d.append(button((item.Icon||'📁')+' '+item.Name,()=>{d.close();project(item,'new')}));
  d.append(button('取消',()=>d.close()));d.onclose=()=>d.remove();document.body.append(d);d.showModal();
 }
 function dispatch(w,mode){
  const goal=$('flow-goal'),material=$('flow-material');
  if((goal.value.trim()||material.value.trim())&&!confirm('用当前工作替换未发送的分工草稿？'))return;
  returnTo=page;ctx.setView('tasks',true);$('dispatch-show').click();
  $('flow-kind').selectedIndex=3;
  goal.value=w.title.slice(0,240);
  material.value=[w.project,w.progress,w.waiting,...w.deliverables].filter(Boolean).join('\n');
  for(const e of [goal,material])e.dispatchEvent(new Event('input',{bubbles:true}));
  $('office-mode').value=mode;$('office-mode').dispatchEvent(new Event('change'));
  goal.focus();
 }
 function focus(id,key=''){
  ctx.setView('home',true);home?.pickWork(id,key);
 }
 function timeline(key){
  if(!key)return ctx.toast('请先选择一段会话。');
  const w=works.find(w=>w.sessions.includes(key));
  if(w)focus(w.id,key);
  else ctx.toast('该会话暂无关联工作，请检查项目文件夹。');
 }
 function calendar(){
  const host=$('view-calendar'),year=month.getFullYear(),m=month.getMonth();
  const shift=n=>{month=n?new Date(year,m+n,1):new Date();calendar()};
  const head=make('div','','shell-tools'),grid=make('div','','month-grid');
  head.append(button('‹',()=>shift(-1)),make('strong',year+' 年 '+(m+1)+' 月'),button('›',()=>shift(1)),button('今天',()=>shift(0)),button('＋ 新建工作',()=>newWork(''),'btn sm primary'));
  for(const name of '一二三四五六日')grid.append(make('b',name));
  const start=(new Date(year,m,1).getDay()+6)%7,last=new Date(year,m+1,0).getDate();
  const entries=works.filter(w=>w.due).map(w=>({at:new Date(w.due),label:w.title,project:w.project,action:()=>focus(w.id),done:w.status==='done'}));
  for(const p of projects)for(const r of p.Rules||[])if(r.Months&&!r.Paused)entries.push({at:new Date(r.Later||r.Next),label:'◷ '+r.Title,project:p.Name,action:()=>project(p,'plans')});
  entries.sort((a,b)=>a.at-b.at);
  for(let i=0;i<Math.ceil((start+last)/7)*7;i++){
   const d=new Date(year,m,i-start+1),box=make('div','','month-day');
   if(d.getMonth()!==m)box.classList.add('outside');
   const day=make('span',String(d.getDate()));box.append(day);
   if(d.toDateString()===new Date().toDateString())day.className='today';
   for(const e of entries.filter(e=>e.at.toDateString()===d.toDateString())){
    const b=button(e.label,e.action,'month-event'+(e.done?' finished':''));b.title=e.project+' · '+e.label+' · '+e.at.toLocaleString();box.append(b);
   }
   grid.append(box);
  }
  host.replaceChildren(head,grid);
  const undated=works.filter(w=>!w.due&&w.status!=='done');
  if(undated.length){const other=make('details');other.append(make('summary','未定截止时间 · '+undated.length));for(const w of undated)other.append(button(w.title,()=>focus(w.id)));host.append(other)}
 }
 let boardDB,selected='',saving=false;
 function rowScope(row){
  const k=row.dataset.key;
  row.classList.toggle('alerts-only',!!boardDB&&!window.OrbitBoard.allowed(boardDB,k));
 }
 function sessionPolicy(key){
  selected=key||'';
  const el=$('session-policy');if(!el)return;
  el.disabled=!selected||!boardDB||saving;
  const choice=boardDB?.Choices?.[selected]||'auto';
  const label=boardDB?.Manual?'默认 · 仅提示':'默认 · 按项目文件夹';
  const sig=JSON.stringify([selected,label,choice]);
  if(el.dataset.sig!==sig){
   el.dataset.sig=sig;
   el.replaceChildren(new Option(selected?label:'先选会话','auto'),new Option('纳入工作 · 按文件夹','include'),new Option('仅提示 · 不纳入工作','exclude'));
  }
  el.value=choice;
  $('session-work').disabled=!selected||!boardDB||!window.OrbitBoard.allowed(boardDB,selected);
 }
 async function policy(change){
  if(!boardDB||saving)return;
  saving=true;sessionPolicy(selected);
  try{
   boardDB=await ctx.api('/api/work-board',{method:'POST',body:{...change,Revision:change.Revision??boardDB.Revision}});
   ctx.toast(change.Action==='tags'?'项目标签已保存，主归属不变。':'会话范围已更新，状态和提醒不变。');
   for(const el of document.querySelectorAll('.attention')){if(change.Action!=='tags')el.resetScope?.();el.refreshAttention?.()}
   $('desk')?.policyRefresh?.();
   return true;
  }catch(e){ctx.toast(e.message,true);refresh()}
  finally{saving=false;sessionPolicy(selected);if(page==='preferences')preferences()}
 }
 function preferences(){
  const host=$('view-preferences');
  host.replaceChildren(make('h3','工作优先级'));
  const order=document.querySelector('#home-content select[aria-label="排序方式"]');
  if(order){const select=order.cloneNode(true);select.value=order.value;select.onchange=()=>{order.value=select.value;order.onchange()};host.append(select)}
  host.append(make('h3','会话工作管理'));
  const rule=make('select');rule.id='session-default';rule.setAttribute('aria-label','默认纳入范围');
  rule.add(new Option('按项目文件夹自动纳入','auto'));rule.add(new Option('只纳入我选中的会话','manual'));
  rule.value=boardDB?.Manual?'manual':'auto';
  rule.onchange=()=>policy({Action:'default',Manual:rule.value==='manual'});
  host.append(rule,make('p','在会话页可单独选择「纳入工作」或「仅提示」。仅提示仍显示运行状态和通知，不进入工作识别。已明确选择的会话优先于默认规则。纳入需要先关联项目文件夹。','att-muted'));
  host.append(make('h3','项目自动分析'));
  for(const p of projects)host.append(button(p.Name+' · '+(p.analysis?.enabled?'已开启':'未开启'),()=>home?.judgeProject(p.ID)));
  if(projects.length)host.append(button('全局自动判断与思考强度',()=>home?.judgeProject('@default')));
  if(!projects.length)host.append(button('新建项目',create));
 }
 function refresh(){
  if(!ctx?.ready())return;
  if(!loadVersion){loadVersion=true;ctx.api('/api/health').then(h=>{$('rail-version').textContent=h.version}).catch(()=>{loadVersion=false})}
  if(!home){
   window.OrbitAttention.mount($('home-content'),{...ctx,manage:()=>$('chat-timeline').click(),create:newWork,report:(ps,ws,db)=>{
    boardDB=db;sessionPolicy(selected);
    document.querySelectorAll('.srow[data-key]').forEach(rowScope);
    projects=ps;works=ws;rail();
    if(page==='calendar')calendar();if(page==='preferences'&&!$('view-preferences').contains(document.activeElement))preferences();
   }});
   home=$('home-content').firstChild;
  }else home.refreshAttention();
 }
 function schedule(){clearTimeout(timer);timer=setTimeout(refresh,750)}
 function sync(rows){
  if(!ctx)return;
  const sig=JSON.stringify(rows.map(s=>[s.key,s.lastEventAt,s.status]));
  if(stamp!==sig){stamp=sig;schedule()}
 }
 function projectChanged(p){
  active=p.ID;rail();
  if(!projects.some(q=>q.ID===p.ID&&q.Revision===p.Revision))schedule();
 }
 function view(name){
  page=name;title.textContent=name==='tasks'&&$('project-space').hidden?'交给 Agent':labels[name];
  document.body.classList.remove('rail-open');
  $('settings-nav').hidden=!['appearance','setup','extension','preferences'].includes(name);
  if(!$('settings-nav').hidden)document.querySelector('#view-nav [data-view=setup]').classList.add('is-active');
  rail();
  if(['home','calendar','preferences','workbench'].includes(name))refresh();
  if(name==='calendar')calendar();
  if(name==='preferences')preferences();
 }
 function init(c){
  ctx=c;
  const nav=$('view-nav'),header=document.querySelector('.topbar');
  document.body.prepend(nav);nav.prepend(document.querySelector('.brand'));
  document.querySelector('main').prepend($('settings-nav'));
  for(const b of nav.querySelectorAll('[data-view]'))b.prepend(icon(navIcons[b.dataset.view]));
  const burger=button('☰',()=>document.body.classList.toggle('rail-open'),'rail-toggle');burger.setAttribute('aria-label','切换导航');
  header.prepend(burger,title);
  $('settings-nav').onclick=e=>{const b=e.target.closest('[data-view]');if(b)ctx.setView(b.dataset.view,true)};
  $('rail-new').onclick=create;
  $('chat-timeline').onclick=()=>{ctx.setView('tasks',true);$('project-show').click()};
  window.OrbitOrganize.init({api:ctx.api,policy,info:()=>({projects,works,db:boardDB}),refresh});
  $('organize-open').onclick=()=>window.OrbitOrganize.open();
  $('session-policy').onchange=e=>policy({Action:'session',Key:selected,Choice:e.target.value});
  $('session-work').onclick=()=>timeline(ctx.session());
  $('tasks').prepend(button('‹ 返回',()=>{if(returnTo==='tasks')$('project-show').click();else ctx.setView(returnTo,true)}));
  const update=()=>{if(page==='tasks')title.textContent=$('project-space').hidden?'交给 Agent':'项目';rail()};
  new MutationObserver(update).observe($('project-space'),{attributes:true,attributeFilter:['hidden']});
 }
 window.OrbitShell={projectNames:()=>new Map(projects.map(p=>[p.ID,p.Name])),continueWork:w=>$('dispatch').continueWork(w),view,init,rowScope,policy,sessionPolicy,sync,projectChanged,dispatch,focus};
})();
