// Shared personal and project attention view. All user and agent text stays text.
(function(){
 'use strict';
 const labels={todo:'待处理',unknown:'待核实',decision:'待我处理',blocked:'等待中',active:'进行中',done:'已交付'};
 const kinds={working:'进行中',offer:'新建',claim:'认领',user:'提问',assistant:'回复',done:'回合结束',idle:'空闲',error:'出错',handoff:'交接',progress:'进度',finish:'交付',waiting_approval:'等待审批',title:'会话',history:'历史片段'};
 const agentLabel=a=>({'minimax-code':'MiniMax Code',codex:'Codex',zcode:'ZCode',claude:'Claude Code'}[a]||a);
 const stamp=t=>t?new Date(t).toLocaleString('zh-CN',{month:'numeric',day:'numeric',hour:'2-digit',minute:'2-digit',hour12:false}):'';
 const eventLabel=e=>{
   if(e.kind!=='history')return kinds[e.kind]||e.kind;
   if(!e.clock)return '会话更新 · 消息时间未知';
   if(e.clock.Start)return '本轮开始 · '+stamp(e.clock.At)+' 回复完成';
   return e.clock.Role==='user'?'原始请求':'原始回复';
 };
 const node=(name,cls='',text='')=>{const e=document.createElement(name);e.className=cls;e.textContent=text;return e};
 function button(text,click,on=false){
   const b=node('button','btn sm'+(on?' primary':''),text);b.type='button';b.onclick=click;return b;
 }
 function select(label,values,current,change){
   const x=node('select');x.setAttribute('aria-label',label);
   for(const [id,title] of values)x.add(new Option(title,id,false,id===current));
   x.onchange=()=>change(x.value);return x;
 }
 const readPref=()=>{try{return localStorage.getItem('orbit.attention.order')||'auto'}catch{return 'auto'}};
 let onChange;
 function notify(rows){onChange?.(rows)}
 function segmentJobs(projects){
   const all=new Map();
   for(const p of projects)for(const h of p.History||[]){
     for(const [index,part] of (h.Parts||[]).entries()){
       if(!part.Points?.length)continue;
       const id='segments:'+(part.ID||h.Work+(h.Parts.length>1?':'+h.Key+':'+index:''));
       let j=all.get(id);
       if(!j){
         j={id,checks:[],title:part.Title,projectId:p.ID,project:p.Name,events:[],sessions:[],deliverables:[],
           importance:1,due:0,hours:null,estimate:0,reason:'按原会话片段复核，未推算工时',depends:[],waiting:'',status:'unknown',progress:'',last:0};
         all.set(id,j);
       }
       if(h.Pending)j.pending=true;
       if(!j.sessions.includes(h.Key))j.sessions.push(h.Key);
       for(const c of part.Checks||[])j.checks.push(c);
       for(const [i,pt] of part.Points.entries()){
         const role=pt.Role==='user'?'请求':pt.Role==='assistant'?'回复':'摘要';
         const at=pt.At||h.At;
         j.events.push({kind:'history',clock:pt.At&&pt.At!==h.At?{Role:pt.Role,At:pt.At}:null,session:h.Key,agent:h.Agent,at,text:role+' · '+pt.Text});
         if(i===part.Points.length-1&&at>=j.last&&(!j.last||part.Status!=='unknown')){
           j.last=at;j.status=part.Status;j.progress='片段复核 · '+part.Progress;
           j.waiting=j.status==='blocked'?part.Progress:'';
         }
       }
     }
   }
   for(const j of all.values())j.events.sort((a,b)=>a.at-b.at);
   return [...all.values()];
 }
 function mount(host,opts){
   let segments=false,universe=[],client='',closed={};
   const projectTags=w=>board.data()?.ProjectTags?.['work:'+w.id]||[];
   const visible=w=>!scope||scope===w.projectId||projectTags(w).includes(scope);
   const root=node('div','attention');host.replaceChildren(root);
   let jobs=[],projects=[],sessions=[],scope=opts.projects?.[0]?.ID||'',selection='',mode='work',session='',order=readPref(),revision=0;
   let byId,bySession,after;
   const admin=()=>{opts.close?.();opts.manage?.()};
   const lookup=k=>closed[k]?agentLabel(k.split(':')[0])+' · 已归档 · '+k.slice(-6):jobs.some(w=>w.patrol?.Source===k)?'MiniMax · 工作邮箱巡检':bySession.get(k)?.appTitle||bySession.get(k)?.title||(agentLabel(bySession.get(k)?.agent||k.split(':')[0])+' · '+(jobs.flatMap(j=>j.events).find(e=>e.session===k&&e.kind==='user')?.text.slice(0,25)||'会话')+' · '+k.slice(-6));
   const change=(w,next='work')=>{if(next!=='work')expanded=true;if(home&&!matches(w,filter))filter='all';selection=w.id;mode=next;session=w.sessions.includes(session)?session:w.sessions[0]||'';draw()};
   function downstream(id){
     const found=new Set([id]),stack=[id];
     while(stack.length)for(const j of after.get(stack.pop())||[])if(!found.has(j.id)){found.add(j.id);stack.push(j.id)}
     found.delete(id);return [...found].map(k=>byId.get(k));
   }
   const pendingFollow=w=>w.follow&&w.follow.status!=='done'&&!w.locks?.includes('Status');
   const finished=w=>w.status==='done'&&!pendingFollow(w);
   function rank(w){
     const dependents=downstream(w.id), urgent=[w,...dependents].filter(j=>j.due).sort((a,b)=>a.due-b.due)[0];
     const due=urgent?.due||Infinity, weight=Math.max(w.importance,...dependents.map(j=>j.importance));
     const margin=(due-Date.now())/3600000-Math.max(0,(w.estimate||0)-(w.hours||0));
     const priority=weight*10+(w.ready?12:0)+(pendingFollow(w)&&w.status==='done'?18:0)+(margin<0?65:margin<=24?40:margin<=72?15:0)+Math.min(20,dependents.length*6)+(w.status==='decision'?32:w.status==='blocked'?-18:0);
     return {w,due,weight,priority,dependents,urgent};
   }
   let base=[];
   const judge=window.OrbitJudge?.attach({api:opts.api,button,node,select,stamp,root,getProjects:()=>projects,getBoard:()=>board.data(),activate:id=>{scope=id;selection='';mode='work';client='';if(home)layout='list';draw()}});
   const home=host.id==='home-content',describe=window.OrbitActions.describe;
   let filter=home?'now':'all',expanded=false;
   let layout=opts.layout||'list',archived=false,raw=[];
   const board=window.OrbitBoard.attach({api:opts.api,root,refresh,draw,get:()=>({jobs,projects,raw}),
    pick:(id,detail)=>{selection=id;mode='work';if(detail){if(home&&!matches(byId.get(id)||{},filter))filter='all';expanded=false;layout='list';opts.onLayout?.(layout);draw()}}
   });
   root.resetScope=()=>{segments=false;filter=home?'now':'all';judge?.clear();selection='';session='';mode='work'};
   root.judgeProject=id=>judge?.open(id);
   root.pickWork=(id,key)=>{segments=false;client='';filter='all';archived=false;expanded=!!key;
     judge?.clear();scope=opts.projects?.[0]?.ID||'';selection=id;session=key||'';mode=key?'session':'work';layout='list';draw();
     root.querySelector('[aria-pressed=true].att-row')?.scrollIntoView({block:'nearest'});
   };
   function retained(items){
     const db=board.data(),needed=new Set(items.flatMap(w=>[...w.depends,w.parent]));
     return items.filter(w=>w.archived||w.status==='done'||w.status==='blocked'||w.status==='decision'||
       w.patrol||w.follow||w.ready||w.waiting||w.deliverables.length||w.depends.length||needed.has(w.id)||
       w.sessions.length>1||w.checks?.length||db.Order?.includes(w.id)||db.Cards?.[w.id]||db.ProjectTags?.['work:'+w.id]?.length||
       !w.sessions.length||w.sessions.some(k=>!closed[k]||db.Links?.[k]||db.Choices?.[k]==='include'||db.ProjectTags?.['session:'+k]?.length)||
       !(w.native||w.id.startsWith('auto:')||w.id.startsWith(w.projectId+':title:')));
   }
   const activeKey=(w,a)=>[...a.evidence.map(e=>e.key),...w.sessions.slice().reverse()].find(k=>k&&!closed[k]);
   function showLog(w){
     expanded=true;layout='list';change(w);root.querySelector('.work-log')?.scrollIntoView({block:'nearest'});
   }
   async function original(k){
     try{
       const r=await opts.api('/api/sessions/open',{method:'POST',body:{key:k}});
       if(!r.ok||r.reason)alert(r.reason||'没有打开原对话，请查看工作记录。');
     }catch(e){alert(e.message)}
   }
   function help(w,a,task){
     window.OrbitShell.dispatch({...w,title:task+' · '+w.title,progress:[a.q,a.how,a.progress,'只准备材料供我审核，不发送、不发布。'].join('\n')},'single');
   }
   function actions(w,a){
     const k=activeKey(w,a),items=[];
     const record=(name,status)=>[name,()=>board.record(w,name,status)];
     if(k)items.push(['打开原对话',()=>original(k)]);
     else items.push(['查看工作记录',()=>showLog(w)]);
     if(a.kind==='mail'){
       items.push(['复制邮件搜索词',async()=>{try{await navigator.clipboard.writeText(a.keyword);opts.toast?.('已复制 '+a.keyword+'，可粘贴到 Outlook 搜索')}catch{prompt('复制后在 Outlook 搜索',a.keyword)}}]);
     }
     if(!finished(w)&&!w.archived){
       if(w.status==='decision'||a.kind==='mail')items.push(record(a.done,'done'));
       if(a.kind==='publish')items.push(record('尚未发布','active'));
       if(a.done==='标记已发送'||a.kind==='reply'){
         items.push(['请助手修改草稿',()=>help(w,a,'修改草稿')],record(a.kind==='reply'?'已回复，等待反馈':'已发送，等待回复','blocked'));
       }else if(a.kind==='listen')items.push(['整理复听清单',()=>help(w,a,'列出待复听课次和时间点')]);
       if(w.status!=='decision'&&a.kind!=='mail')items.push(record('标记已完成','done'));
       if(w.status==='decision')items.push(record('转到待整理','unknown'));
     }
     return items;
   }
   function bindMenu(el,w){
     el.oncontextmenu=e=>{e.preventDefault();openMenu(w,e)};
     el.addEventListener('keydown',e=>{if(e.key==='ContextMenu'||e.shiftKey&&e.key==='F10'){e.preventDefault();openMenu(w,e)}});
   }
   function openMenu(w,e){
     const rect=e.currentTarget.getBoundingClientRect(),rev=board.data().Revision;
     const d=node('dialog','work-menu'),a=describe(w);
     d.setAttribute('aria-label','工作操作');
     d.append(node('strong','',w.title));
     const list=actions(w,a);
     if(activeKey(w,a))list.push(['查看工作记录',()=>showLog(w)]);
     if(!w.archived)list.push(['交给AI接着做',()=>window.OrbitShell.continueWork(w)]);
     if(!w.archived&&!finished(w)){
       if(w.status!=='decision')list.push(['标为待我处理',()=>board.record(w,'转为待我处理','decision')]);
       if(w.status!=='blocked')list.push(['标为等待中',()=>board.record(w,'转为等待中','blocked')]);
     }
     list.push(['编辑',()=>board.edit(w)],['项目标签',()=>window.OrbitOrganize.tagPicker(['work:'+w.id],universe,board.data())]);
     if(!w.archived)list.push(['拆分',()=>board.edit(w,'split')],['合并',()=>board.edit(w,'merge')]);
     for(const [name,fn] of list)d.append(button(name,()=>{
       d.close();
       if(!root.isConnected||rev!==board.data().Revision){alert('工作已更新，请重新选择。');return}
       fn();
     }));
     d.onclose=()=>d.remove();
     d.onclick=ev=>{if(ev.target===d)d.close()};
     document.body.append(d);d.showModal();
     d.style.left=Math.max(6,Math.min(e.clientX||rect.left,innerWidth-d.offsetWidth-8))+'px';
     d.style.top=Math.max(6,Math.min(e.clientY||rect.bottom,innerHeight-d.offsetHeight-8))+'px';
   }
   function stepActions(w,a){
    const list=actions(w,a);
    if(finished(w)||w.archived||w.status==='decision')return list;
    const help=['交给AI接着做',()=>window.OrbitShell.continueWork(w)];
    if(w.status==='active')return [help,...list];
    return list.length?[list[0],help,...list.slice(1)]:[help,...list];
  }
  function nextStep(w,main){
     const a=describe(w),box=node('div','work-next');
     const label=w.status==='decision'?'需要你处理':w.status==='blocked'?'当前卡点':'下一步建议';
     if(a.q==='推进「'+w.title+'」'){
       box.append(node('strong','','接下来怎么做？'),node('p','','交给AI前，可以先查看和修改对话摘录。'));
     }else box.append(node('small','work-next-label',label),node('strong','',a.q),node('p','',a.how));
     const buttons=node('div','att-tools');
     const items=stepActions(w,a);
     for(const [i,[name,fn]] of items.entries())if(i<3&&name!=='转到待整理')buttons.append(button(name,fn,i===0));
     box.append(buttons);
     const note=node('small','att-muted','仅在这里记录处理结果，发送或发布请在原应用完成。');
     if(['mail','reply','publish'].includes(a.kind))box.append(note);
     const last=w.events.filter(e=>e.clock).at(-1);
     if(last)box.append(node('div','att-muted',[stamp(last.at),agentLabel(last.agent),eventLabel(last)].join(' · ')));
     if(w.updated)box.append(node('div','att-muted','更新于 '+stamp(w.updated)));
     main.append(box);
     const seen=new Set();
     for(const x of a.evidence){
        if(!x.Progress||seen.has(x.Progress))continue;
        seen.add(x.Progress);
        main.append(node('p','work-evidence',x.Title+' · '+x.Progress));
     }
     if(w.sessions.length&&w.sessions.every(k=>closed[k]))main.append(node('small','att-muted','原对话已归档，以下保留历史记录。'));
   }

   function matches(w,f){
     if(f==='all')return true;
     if(f==='now')return !finished(w)&&(!['blocked','unknown'].includes(pendingFollow(w)?w.follow.status:w.status)||w.ready);
     if(f==='done')return finished(w);
     return (pendingFollow(w)?w.follow.status:w.status)===f;
   }
   function draw(){
     const hasParts=projects.some(p=>p.History?.some(h=>h.Parts?.length));
     if(!hasParts)segments=false;
     raw=segments?segmentJobs(projects):judge?.overlay(scope,base)||base;
     const preview=segments||raw.some(w=>w.id.startsWith('judge:'));
     jobs=preview?raw:retained(board.apply(raw));
     if(archived&&!jobs.some(w=>w.archived))archived=false;
     byId=new Map(jobs.map(j=>[j.id,j]));after=new Map();
     for(const w of jobs)for(const id of w.depends){if(!after.has(id))after.set(id,[]);after.get(id).push(w)}
     const clients=[...new Set(jobs.filter(visible).map(w=>w.patrol?.Client).filter(Boolean))].sort();
     if(!clients.length||client&&client!=='*'&&!clients.includes(client))client='';
     const pool=jobs.filter(w=>visible(w)&&!!w.archived===archived&&(!client||w.patrol&&(client==='*'||w.patrol.Client===client))).map(rank);
     const simple=home&&!preview&&!archived;
     const rows=simple&&layout==='list'?pool.filter(({w})=>matches(w,filter)):pool;
     rows.sort((a,b)=>Number(finished(a.w))-Number(finished(b.w))||
       (order==='due'?a.due-b.due:order==='weight'?b.weight-a.weight:order==='decision'?Number(b.w.status==='decision')-Number(a.w.status==='decision'):0)||
       b.priority-a.priority||a.due-b.due||(b.w.events.at(-1)?.at||0)-(a.w.events.at(-1)?.at||0));
     const picked=rows.find(r=>r.w.id===selection)||rows[0];
     opts.report?.(projects.filter(p=>!opts.projects||p.ID===scope),retained(board.apply(judge?.overlay('',base)||base)).filter(w=>!w.archived&&(!opts.projects||visible(w))),board.data());
     const bar=node('div','att-tools work-bar'),more=node('details','work-more'),top=node('div','att-tools');
     more.append(node('summary','btn sm','更多'),top);
     const toolbar=home?bar:top;
     more.addEventListener('focusout',e=>{if(e.relatedTarget&&!more.contains(e.relatedTarget))more.open=false});
     more.onkeydown=e=>{if(e.key==='Escape'){more.open=false;more.firstChild.focus()}};
     if(simple&&layout==='list'){
       for(const [key,name] of [['now','当前'],['decision','待我处理'],['blocked','等待中'],['all','全部']]){
         const n=pool.filter(({w})=>matches(w,key)).length;
         const tab=button(name+' '+n,()=>{filter=key;selection='';mode='work';draw()},filter===key);
         tab.setAttribute('aria-pressed',String(filter===key));bar.append(tab);
       }
       for(const [key,name] of [['unknown','待整理'],['done','已交付'],['active','进行中']]){
         const tab=button(name+' '+pool.filter(({w})=>matches(w,key)).length,()=>{filter=key;selection='';mode='work';draw()},key===filter);
         (filter===key?bar:top).append(tab);
       }
     }
     const importChats=()=>window.OrbitOrganize.open('',{
       create:()=>opts.create(''),
       analyze:(id,keys)=>judge.open(id,true,keys),
       eligible:(id,keys)=>judge.eligible(id,keys)
     });
     const analyze=()=>judge.open(scope,true);
     if(simple&&!jobs.length&&!scope&&!client&&opts.create){
       const intro=node('section','work-start'),tools=node('div','att-tools');
       intro.append(node('h2','','从已有对话开始'),node('p','','选择一段对话交给AI接着做，或把多段对话整理成工作清单。'));
       tools.append(button('选择对话',importChats,true));
       if(!projects.length)tools.append(button('新建项目',()=>opts.create('')));
       else tools.append(button('AI梳理工作',analyze),button('手动新建工作',()=>opts.create(scope)));
       intro.append(tools,node('small','att-muted',projects.length?'勾选对话后，点项目名称即可归入项目。':'整理工作清单前，请先建项目并关联文件夹。单次交接无需建项目。'));
       root.replaceChildren(intro);return;
     }
     if(home)bar.append(node('span','work-spacer'));
     if(hasParts){
       const toggle=button(segments?'返回工作台':'检查自动分类',()=>{segments=!segments;archived=false;selection='';mode='work';session='';if(segments&&layout==='board')layout='list';draw()},segments);
       toggle.setAttribute('aria-pressed',String(segments));(segments?toolbar:top).append(toggle);
     }
     if(!opts.projects)for(const [k,label] of [['list','列表'],['board','看板'],['time','时间线']]){
       if(segments&&k==='board')continue;
       const b=button(label,()=>{layout=k;draw()},layout===k);b.setAttribute('aria-pressed',String(layout===k));(k==='time'&&layout!==k?top:toolbar).append(b);
     }
     if(simple){
       toolbar.append(button('导入对话',importChats));
       if(projects.length)toolbar.append(button('AI梳理工作',analyze,true));
     }else if(!opts.projects)top.append(button('整理会话',()=>window.OrbitOrganize.open(scope)));
     else top.append(button('项目会话',()=>window.OrbitOrganize.open(scope)));
     if(opts.create&&!segments)(simple?top:toolbar).append(button('＋ 新建工作',()=>opts.create(scope)));
     if(!opts.projects)toolbar.append(select('筛选项目',[['','全部项目'],...projects.map(p=>[p.ID,p.Name])],scope,v=>{scope=v;judge?.clear();selection='';mode='work';draw()}));
     if(clients.length)top.append(select('筛选巡检客户',[['','全部来源'],['*','邮箱巡检'],...clients.map(c=>[c,'#'+c])],client,v=>{client=v;selection='';mode='work';draw()}));
     if(layout!=='board')top.append(select('排序方式',[['auto','综合优先级'],['decision','等我决定优先'],['due','截止时间优先'],['weight','重要性优先']],order,v=>{order=v;try{localStorage.setItem('orbit.attention.order',v)}catch{}selection='';mode='work';draw()}));
     if(opts.manage&&!projects.length)top.append(button('管理项目',admin));
     if(opts.close)top.append(button('刷新',()=>window.syncOrbitSessions()));
     if(!segments)judge?.tools(top,scope);
     if(archived||jobs.some(w=>w.archived))top.append(button(archived?'返回工作':'已归档',()=>{archived=!archived;draw()}));
     if(!preview)board.tools(top);
     if(home){
       if(preview&&!segments){
         const info=top.querySelector('.judge-info');
         if(info)bar.replaceChildren(info);
         else bar.append(top);
       }else if(preview||archived)bar.append(top);
       else{
         for(const child of [...top.children])if(child.textContent==='撤销'||child.classList.contains('judge-info')||child.classList.contains('judge-status')&&/失败|上限|已用完/.test(child.textContent))bar.append(child);
         if(client)bar.append(button('清除客户筛选',()=>{client='';draw()}));
         bar.append(more);
       }
     }
     root.replaceChildren(toolbar);
     if(segments)root.append(node('div','att-muted','检查自动分类 · '+rows.length+' 项提取结果，仅供核对。返回工作台查看正式工作。'));
     if(layout==='board'&&!preview&&!archived){root.append(board.board(rows,bindMenu,describe));return}
     if(!picked){
       if(simple&&filter!=='all'&&pool.length){root.append(node('p','att-muted','这里暂时没有工作。'),button('查看全部工作',()=>{filter='all';draw()}));return}
       root.append(node('p','att-muted',projects.length?'暂无可识别的工作。关联目录中的对话和项目任务会汇总在这里。':'先在「管理项目」里选择客户、新建项目并关联文件夹。'));
       return;
     }
     if(layout==='time'){
       const events=rows.flatMap(({w})=>w.events.map(e=>({w,e}))).filter(x=>x.e.at).sort((a,b)=>b.e.at-a.e.at);
       let date='';
       if(!events.length)root.append(node('p','att-muted','暂无带时间的记录。'));
       for(const {w,e} of events.slice(0,300)){
         const t=new Date(e.at),day=t.toLocaleDateString('zh-CN');
         if(day!==date){root.append(node('h3','line-day',day));date=day}
         const row=button('',()=>{layout='list';change(w);root.scrollIntoView({block:'start'})});
         row.className='global-event';
         row.append(node('time','',t.toTimeString().slice(0,5)),node('span','att-muted',w.project),node('strong','',w.title),node('span','att-muted',[agentLabel(e.agent),eventLabel(e)].filter(Boolean).join(' · ')),node('span','',e.text||''));
         root.append(row);
       }
       if(events.length>300)root.append(node('p','att-muted','显示最近 300 条，可按项目筛选。'));
       return;
     }
     const {w,dependents,urgent,weight}=picked;selection=w.id;
     const grid=node('div','att-grid'),list=node('div','att-list'),main=node('div','att-main');
     root.append(grid);grid.append(list,main);
     for(const {w:j,dependents:d} of rows){
       const item=button('',()=>{expanded=false;change(j)});item.className='att-row';item.setAttribute('aria-pressed',String(j===w));
       const tags=projectTags(j).map(id=>universe.find(p=>p.ID===id)?.Name).filter(Boolean);
       const meta=node('span','att-muted',j.project+(j.ready?' · 可接手':pendingFollow(j)?' · 后续跟进':j.change==='rework'?' · 返工':'')+(j.patrol?' #'+j.patrol.Client:'')+tags.map(t=>' #'+t).join('')+' · '+(j.due?stamp(j.due)+' 截止':'无明确截止')+(d.length?' · 影响 '+d.length+' 项':''));
       item.append(node('strong','',j.title),node('span','att-tag '+j.status,labels[j.status]),meta);
       if(!preview)bindMenu(item,j);
       if(simple){
         const tip=describe(j);
         if(j.status==='decision')meta.before(node('span','work-question',tip.q));
         meta.textContent=[j.project,...tags.map(t=>'#'+t),j.ready?'可继续':'',pendingFollow(j)?'后续跟进':'',j.due?stamp(j.due)+' 截止':'',d.length?'影响 '+d.length+' 项':''].filter(Boolean).join(' · ');
         if(tip.progress&&j.status!=='done'){const brief=node('span','att-brief',tip.progress);brief.title=tip.progress;item.append(brief)}
       }
       list.append(item);
     }
     const heading=node('div','att-title');
     heading.append(node('h3','',w.title));
     const hand=select('交给 Agent',[['','交给 Agent…'],['single','逐步交接'],['audit','独立复核'],['split','并行处理']],'',v=>{hand.value='';if(v)window.OrbitShell.dispatch(w,v)});
     if(simple){
       const menu=button('更多操作',e=>openMenu(w,e));menu.setAttribute('aria-label','更多工作操作');menu.title='更多操作，也可右键工作';
       heading.append(button('编辑',()=>board.edit(w)),menu);
     }else if(home&&preview&&!segments)heading.append(button('交给AI接着做',()=>window.OrbitShell.continueWork(w),true));
     else if(!segments)heading.append(hand);
     if(!simple&&(segments||!preview))heading.append(button('项目标签',()=>window.OrbitOrganize.tagPicker(['work:'+w.id],universe,board.data())));
     main.append(heading);
     if(simple&&w.status!=='done')nextStep(w,main);
     if(simple&&w.locks?.length)main.append(node('small','att-muted','已手动调整 · 可在编辑中恢复自动'));
     const tagNames=projectTags(w).map(id=>universe.find(p=>p.ID===id)?.Name).filter(Boolean);
     if(tagNames.length)main.append(node('small','board-tags',tagNames.map(t=>'#'+t).join('  ')));
     if(!preview)board.details(main,w,jobs,simple);
     const why=[simple?'':labels[w.status],['',simple?'':'一般','重要','高优先级'][weight],urgent?(urgent===w?'':'下游「'+urgent.title+'」')+stamp(urgent.due)+' 截止':'',dependents.length?'影响 '+dependents.length+' 项':''].filter(Boolean);
     if(why.length)main.append(node('p','att-why',why.join(' · ')));
     if(w.ready&&(!simple||w.status!=='decision'))main.append(node('strong','board-tags','可接手 · '+w.ready));
     if(w.follow)main.append(node('p','att-event','后续跟进 · '+labels[w.follow.status]+' · '+w.follow.progress+(w.follow.wait?' · '+w.follow.wait:'')));
     if(w.change==='rework')main.append(node('small','att-muted',w.status==='done'?'返工已交付':'返工 · 修改原交付物'));
     if(w.patrol){
       const f=w.patrol;
       main.append(node('small','att-muted','MiniMax 邮箱巡检 · '+stamp(f.Last)+(f.Target?' · 关联已有工作':'')+(f.Missing?' · 后续未列出，待核实':'')));
       for(const c of f.Legs||[])main.append(node('div','att-event',c));
     }
     if(w.pending)main.append(node("small","att-muted","有新对话待同步，当前显示上次复核结果"));
     if(w.progress&&(!simple||!w.locks?.includes('Status')&&(w.status!=='decision'||!describe(w).evidence.length&&describe(w).q!==describe(w).progress)))main.append(node('p','',simple?w.progress.replace(/^(历史归并|Agent 判断) · /,''):w.progress));
     if(w.waiting&&(!simple||(w.status==='decision'?describe(w).q!==w.waiting:w.status==='done'))&&(!w.patrol||!w.progress.includes(w.waiting)))main.append(node('p','',w.waiting));
     if(w.checks?.length){
       const checks=node('details','att-checks');checks.open=!simple;
       checks.append(node('summary','','检查点 · '+w.checks.length));
       for(const c of [...w.checks].sort((a,b)=>b.At-a.At)){
         const line=node('div','att-event');
         line.append(node('small','att-muted',stamp(c.At)+' · '+(labels[c.Status]||'待核实')),node('div','',c.Title+' · '+c.Progress));checks.append(line)
       }
       main.append(checks)
     }
     function links(label,set){
       if(!set.length)return;
       const p=node('div','att-links',label);
       for(const j of set)p.append(button(j.title,()=>change(j)));
       main.append(p);
     }
     links('前置工作',w.depends.map(id=>byId.get(id)).filter(Boolean));
     links('后续影响',dependents);
     const details=node('details','att-cost');
     details.append(node('summary','', '对话投入约 '+w.hours+' 小时'+(w.estimate>w.hours?' · 预计共 '+w.estimate+' 小时':'')+' · 估算依据'),
       node('p','att-muted',w.reason+'。同一工作跨会话 30 分钟内的互动合计 0.5 小时，等待和 Agent 运行不追加时间。不同工作可能重叠，不宜直接相加。'));
     if(w.hours!=null)main.append(details);
     for(const path of w.deliverables)main.append(node('div','att-file','交付物 · '+path));
     let log=main;
     if(simple){
       log=node('details','work-log');log.open=expanded;
       log.append(node('summary','','查看完整记录 · '+w.sessions.length+' 个对话'));
       log.ontoggle=()=>{if(log.isConnected)expanded=log.open};
       main.append(log);
     }
     const tabs=node('div','att-tools');
     if(simple)tabs.append(hand);
     for(const [k,v] of [['work','工作时间线'],['session','会话时间线'],['project','项目时间线']]){
       const b=button(v,()=>change(w,k),mode===k);b.disabled=k==='session'&&!w.sessions.length;tabs.append(b);
     }
     log.append(tabs);
     if(mode==='project'){
       const group=jobs.filter(j=>!j.archived&&(scope?visible(j):j.projectId===w.projectId));
       const times=group.flatMap(j=>j.events.map(e=>e.at)).filter(Boolean);
       const start=times.reduce((a,b)=>Math.min(a,b),Infinity),end=times.reduce((a,b)=>Math.max(a,b),0);
       log.append(node('p','att-muted',(universe.find(p=>p.ID===scope)?.Name||w.project)+' · 首末记录范围 '+stamp(start===Infinity?0:start)+' — '+stamp(end)));
       for(const j of group){
         const lane=button('',()=>change(j));lane.className='att-lane';
         const bar=node('span','att-track'),line=node('span','att-span '+j.status);
         const points=j.events.map(e=>e.at).filter(Boolean),range=Math.max(1,end-start);
         if(points.length){
           line.style.left=96*(points[0]-start)/range+'%';
           line.style.width=(4+96*(points.at(-1)-points[0])/range)+'%';bar.append(line);
         }
         lane.append(node('span','',j.title),bar,node('small','',labels[j.status]));
         if(j.depends.length)lane.append(node('small','att-muted','等待 '+j.depends.map(id=>byId.get(id)?.title).filter(Boolean).join('、')));
         log.append(lane);
       }
       return;
     }
     if(!w.sessions.includes(session)||mode!=='session'&&closed[session])session=w.sessions.find(k=>!closed[k])||w.sessions[0]||'';
     if(session){
       const tools=node('div','att-tools');
       tools.append(select('关联会话',w.sessions.map(k=>[k,lookup(k)]),session,k=>{session=k;mode='session';draw()}));
       if(closed[session])tools.append(node('small','att-muted','会话已在 Agent 归档，工作记录保留'));
       else {
       if(w.events.some(e=>e.kind==='history'&&e.session===session)){
         tools.append(button('在 Agent 打开',async()=>{try{
           const r=await opts.api('/api/sessions/open',{method:'POST',body:{key:session}});
           if(!r.ok||r.reason)alert(r.reason||'未能打开原会话');
         }catch(e){alert(e.message)}}));
       }else tools.append(button('查看会话',()=>opts.openSession(session)));
       tools.append(button('打开原会话',async()=>{
         try{
           const res=await opts.api('/api/sessions/open',{method:'POST',body:{key:session}});
           feedback.textContent=res.reason||(res.action==='sidebar'?'已核对目标会话':res.action==='foreground'?'已前置窗口，请核对会话':res.ok?'已请求打开会话':'未能打开会话');
         }catch(e){feedback.textContent=e.message}
       }));
       if(!segments&&(bySession.has(session)||w.patrol?.Source===session))tools.append(button('仅提示',()=>{
        if(confirm('不再将这段会话纳入工作和后续分析？会话、提示和已手动建立的工作会保留。可在会话页重新纳入。'))window.OrbitShell.policy({Action:'session',Key:session,Choice:'exclude'});
       }));
       }
       const feedback=node('span','att-muted');feedback.setAttribute('role','status');log.append(tools,feedback);
     }
     const history=(mode==='session'?jobs.filter(j=>visible(j)&&j.sessions.includes(session)):[w])
       .flatMap(j=>j.events.filter(e=>mode!=='session'||e.session===session).map(e=>({j,e}))).sort((a,b)=>b.e.at-a.e.at);
     for(const {j,e} of history){
       if(!e.text && ['working','idle','done'].includes(e.kind) && history.some(v=>v.e.session===e.session&&v.e.at===e.at&&v.e.text))continue;
       const p=node('div','att-event');
       p.append(node('small','att-muted',[stamp(e.at),agentLabel(e.agent),eventLabel(e)].filter(Boolean).join(' · ')));
       if(mode==='session')p.append(button(j.title,()=>change(j)));
       else if(e.session){const jump=button('↗',()=>{session=e.session;change(w,'session')});jump.className='att-jump';jump.title='查看会话 · '+lookup(e.session);jump.setAttribute('aria-label',jump.title);p.append(jump)}
       if(e.text)p.append(node('div','',e.text));log.append(p);
     }
   }
   let poll;
   async function refresh(){
     const id=++revision;
     if(!root.childNodes.length)root.textContent='正在读取项目活动…';
     try{
       const result=await opts.api('/api/work-signals');
       if(id!==revision)return;
       if(board.dragging()){setTimeout(refresh,1200);return}
       if((result.board?.Revision||0)<(board.data().Revision||0))return;
       board.update(result.board);
       universe=result.projects||[];
       const shared=Object.entries(result.board?.ProjectTags||{}).some(([k,ids])=>k.startsWith('work:')&&ids.includes(scope));
       projects=universe.filter(p=>!opts.projects||shared||p.ID===scope);
       if(!opts.projects&&scope&&!projects.some(p=>p.ID===scope))scope='';
       clearTimeout(poll);
       if(projects.some(p=>p.analysis?.enabled||p.HistoryEnabled))poll=setTimeout(()=>{if(root.isConnected)refresh()},15000);
       closed=result.archived||{};
       sessions=result.sessions||[];
       base=window.OrbitGraph.build(projects,sessions);
       bySession=new Map(sessions.map(s=>[s.key,s]));
       const boardScroll=root.querySelector('.board-grid')?.scrollLeft||0;
       const oldList=root.querySelector('.att-list')?.scrollTop||0;
       const oldMain=root.querySelector('.att-main')?.scrollTop||0;
       const wasOpen=root.querySelector('.att-cost')?.open;
       const menuOpen=root.querySelector('.work-more')?.open;
       order=readPref();draw();
       if(menuOpen&&root.querySelector('.work-more'))root.querySelector('.work-more').open=true;
       if(boardScroll&&root.querySelector('.board-grid'))root.querySelector('.board-grid').scrollLeft=boardScroll;
       const list=root.querySelector('.att-list'),main=root.querySelector('.att-main');
       if(list&&main){
         if(wasOpen&&main.querySelector('.att-cost'))main.querySelector('.att-cost').open=true;
         list.scrollTop=oldList;main.scrollTop=oldMain;
       }
     }catch(e){if(id===revision)root.replaceChildren(node('p','',e.message),button('重试',refresh))}
   }
   root.refreshAttention=refresh;
   refresh();
   return refresh;
 }
 function open(opts){
   const d=node('dialog','att-dialog'),head=node('div','att-head'),body=node('div','att-body');
   d.setAttribute('aria-label','我的工作');head.append(node('h2','','我的工作'),button('关闭',()=>d.close()));
   d.append(head,body);document.body.append(d);d.onclose=()=>d.remove();d.showModal();
   const reload=mount(body,{...opts,close:()=>d.close()});
   let timer,signature='';
   onChange=rows=>{
     const sig=JSON.stringify(rows.map(r=>[r.key,r.status,r.lastEventAt]));
     if(sig===signature)return;
     signature=sig;
     if(!timer)timer=setTimeout(()=>{timer=null;if(d.open)reload()},1100);
   };
   d.addEventListener('close',()=>{clearTimeout(timer);onChange=null});
 }
 window.OrbitAttention={mount,open,notify};
})();
