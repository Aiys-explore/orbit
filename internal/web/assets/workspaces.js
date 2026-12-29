// The project is a set of local roots. Its timeline exists before any tasks.
(function(){
 'use strict';
 window.OrbitBrief=async(api,CWD='',Session='',First=false)=>{
   const result=await api('/api/workspaces/brief',{method:'POST',body:{CWD,Session,First}});
   return {revision:result.Revision||undefined, text:result.Text||'',suffix:result.Text?'\n\n'+result.Text:''};
 };
 function mount({$,el,api,openSession,agentName,recent,available,startSession,host,tree,customer,refreshMain,commit}){
  const view=el('section',{id:'desk'});
  const btn=(id,text,click,primary=false)=>el('button',{id,type:'button',text,class:'btn '+(primary?'primary':'sm'),on:{click}});
  const txt=(text,cls='desk-meta')=>el('div',{class:cls,text});
  const row=(...kids)=>el('div',{class:'desk-row'},...kids);
  const opt=(value,text)=>el('option',{value,text});
  const stamp=at=>new Date(at).toLocaleString('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false});
  const kinds={idle:'空闲',working:'工作中',done:'已完成',error:'出错',waiting_approval:'等待审批',offer:'待认领',claim:'已认领',progress:'进度',handoff:'待接手',finish:'已结束'};
  const who=id=>id==='我'?id:agentName(id);
  const select=el('select',{id:'desk-picker','aria-label':'项目'});
  const notice=el('p',{id:'desk-notice',role:'status'});
  const content=el('div',{class:'desk-content'});
  const form=el('div',{id:'desk-editor',hidden:true});
  const add=btn('desk-new','关联项目文件夹',()=>configure());
  const settings=btn('desk-edit','管理文件夹',()=>configure(data.project));
  const bar=row(select,settings,add);
  view.append(bar,notice,form,content);
  view.hidden=true;
  let client='',id='',data=null,serial=0,loading=false,tab='attention',rev='',draft='',heading='',preview=false;
  const chosen=new Map();
  const say=t=>notice.textContent=t;
  const post=(Action,fields={})=>api('/api/workspaces',{method:'POST',body:{Client:client,ID:id,Action,...fields}});
  const distill=window.OrbitDistill.mount({el,api,btn,row,txt,opt,stamp,available,who,openSession,project:()=>data?.project,customer,refreshMain,chosen});
  function clear(){lane='all';focusTask='';distill.reset();chosen.clear();draft='';heading='';preview=false;}
  function edit(node){
   if(node){serial++;loading=false;}
   form.replaceChildren(...(node?[node]:[]));form.hidden=!node;
   bar.inert=content.inert=!!node;
   if(node)form.scrollIntoView({block:'nearest'});
  }
  const foundation=window.OrbitFoundation?.mount({el,btn,txt,row,opt,post,edit,draw,stamp,say});
  const projectLabel=p=>[p.Icon,p.Name].filter(Boolean).join(' ');
  function configure(prev){
   const name=el('input',{id:'desk-name',type:'text',placeholder:'例如  基金甲月报',maxlength:80,value:prev?.Name||''});
   const paths=el('textarea',{id:'desk-paths',rows:3,placeholder:'粘贴文件夹完整路径，每行一个'});
   paths.value=(prev?.Folders||[]).join('\n');
   const setup=foundation?.setup(paths,name,prev);
   const folders=el('select',{id:'desk-recent','aria-label':'最近会话目录'},opt('','从最近会话添加文件夹…'),...recent().map(path=>opt(path,path)));
   folders.onchange=()=>{
    if(folders.value)paths.value=[...new Set([...paths.value.split(/\r?\n/).filter(Boolean),folders.value])].join('\n');
    folders.value='';setup?.scan();
   };
   folders.hidden=folders.options.length<2;
   const carry=el('input',{type:'checkbox',id:'desk-carry',checked:prev?.Carry});
   const allow=el('input',{type:'checkbox',id:'desk-allow',checked:prev?.Agents});
   const message=txt('');
   const submit=btn('desk-save',prev?'保存关联':'建立项目',async()=>{
    const folders=paths.value.split(/\r?\n/).map(v=>v.trim()).filter(Boolean);
    if(!prev&&!folders.length){message.textContent='请至少添加一个项目目录。';return;}
    if(prev&&!folders.length&&!confirm('解除全部目录关联？历史进度仍保留，新的会话不再自动收录。'))return;
    if((chosen.size||draft)&&!confirm('更改项目关联会清空尚未保存的提炼草稿。继续？'))return;
    const current=client;
    submit.disabled=true;
    try{
     const result=await post('save',{Icon:setup?.icon.value,Name:name.value,ID:prev?.ID||'',Folders:folders,Agents:allow.checked,Carry:carry.checked,Revision:prev?.Revision||''});
     if(current!==client)return;
     edit();await load(client,result.project.ID,true);
    }catch(e){message.textContent=e.message;}
    finally{submit.disabled=false;}
   },true);
   edit(el('section',{class:'desk-box'},el('h3',{text:prev?'管理项目文件夹':'从文件夹开始'}),
    el('label',{class:'field'},'项目名称',name),setup?.icon,el('label',{class:'field'},'项目文件夹 · 每行一个',paths),row(setup?.choose,folders),
    txt('自动关联这些目录及其子目录下的会话。删除路径可解除关联。'),setup?.summary,
    el('label',{class:'desk-row'},allow,'允许该项目的 Agent 通过 MCP 认领、更新与交接'),
    txt('仅匹配目录的会话可查看项目待办和交接，不主动唤醒其他 Agent。'),
    el('label',{class:'desk-row'},carry,'自动带入已确认记忆和当前进度'),
    txt('用于工作台新任务、首条会话消息、分工和交接。启用协作后，已识别的 Agent 查看或认领待办时也会收到背景。独立复核与记忆提炼不带入。'),
    txt('会话内容可能被 Magpie 等工具学习。Orbit 不读写它们的记忆库。'),message,row(submit,btn('desk-cancel','取消',()=>edit()))));
   name.focus();
  }
  async function load(key,preferred='',force=false){
   if(client===key&&!force)return;
   client=key;serial++;id='';data=null;clear();edit();tab='attention';rev='';loading=false;
   select.replaceChildren();content.replaceChildren();select.hidden=settings.hidden=true;
   tree.hidden=false;view.hidden=key==='demo';
   if(view.hidden)return;
   const tick=serial;
   say('正在读取项目…');
   try{
    const list=await post('list');
    if(tick!==serial)return;
    select.replaceChildren(...list.map(p=>opt(p.ID,projectLabel(p))));
    say('');
    if(!list.length){
     content.append(txt('先关联一个或多个文件夹。相关对话会自动出现，不需要预先规划任务。'));
     return;
    }
    select.hidden=false;
    select.value=list.some(p=>p.ID===preferred)?preferred:list[0].ID;
    await change(select.value);
   }catch(e){if(tick===serial)say(e.message);}
  }
  async function change(next){
   serial++;id=next;data=null;loading=false;rev='';tab='attention';clear();edit();
   content.replaceChildren(el('div',{class:'skeleton'},el('i'),el('i')));
   settings.hidden=true;tree.hidden=true;
   await refresh();
  }
  view.syncSessions=()=>{if(id&&form.hidden&&tab==='sessions')return refresh()};
  view.policyRefresh=()=>{rev='';if(id&&form.hidden){if(tab==='sessions')content.replaceChildren();refresh()}};
  select.onchange=()=>{
   if((chosen.size||draft)&&!confirm('切换项目会清空尚未并回的提炼草稿。继续？')){select.value=id;return;}
   change(select.value);
  };
  async function refresh(){
   if(!id||loading||!form.hidden)return;
   const tick=serial;
   loading=true;
   try{
    const result=await post('read');
    if(tick!==serial||!form.hidden)return;
    const signature=JSON.stringify([result.project.Revision,result.due,customer().Notes.at(-1)?.ID,result.changes?.at(-1)?.ID,result.events?.at(-1)?.ID,result.sessions]);
    if(signature===rev)return;
    data=result;rev=signature;window.OrbitShell?.projectChanged(data.project);settings.hidden=false;distill.sync();
    if(data.project.Revision!==select.selectedOptions[0]?.dataset.rev){
     const option=select.selectedOptions[0];
     if(option){option.textContent=projectLabel(data.project);option.dataset.rev=data.project.Revision;}
    }
    const attentionView=content.querySelector('.attention');
    if((tab==='attention'||tab==='board')&&attentionView?.refreshAttention){
     await attentionView.refreshAttention();
     return;
    }
    if(tab==='board'||tab==='activity'||tab==='sessions'||tab==='plans'||tab==='jobs'||tab==='attention'||!content.querySelector('.desk-tabs')){
     const expanded=Array.from(content.querySelectorAll('.desk-line[data-session]:has(.desk-turns)'),line=>line.dataset.session);
     draw();
     for(const line of content.querySelectorAll('.desk-line[data-session]')){
      if(expanded.includes(line.dataset.session)){
       const session=data.sessions.find(s=>s.Key===line.dataset.session);
       if(session)turns(session,line);
      }
     }
    }
    say('');
   }catch(e){if(tick===serial)say(e.message);}
   finally{if(tick===serial)loading=false;}
  }
  setInterval(()=>{if(!document.hidden&&view.getClientRects().length)refresh();},3200);
  function taskEditor(task,action,seed={}){
   const title=el('input',{id:'desk-task-title',type:'text',maxlength:80,value:task?.Title||seed.title||'',placeholder:'这次需要做什么？',disabled:!!task});
   const notes=el('textarea',{id:'desk-task-body',rows:4,placeholder:'范围、依据、交付物和下一步'});
   notes.value=seed.text||'';
   const target=el('select',{id:'desk-target','aria-label':'接手 Agent'},opt('','开放认领'));
   for(const agent of available())target.append(opt(agent,who(agent)));
   const message=txt('');
   const submit=btn('desk-task-submit',action==='finish'?'确认结束':action==='offer'?'加入待办':'确认交接',async()=>{
    const tick=serial;
    submit.disabled=true;
    try{
     await post(action,{Title:title.value,Body:notes.value,Task:task?.Task||'',Revision:task?.ID||'',Target:target.value});
     if(tick!==serial)return;
     edit();tab='jobs';rev='';await refresh();host.dispatchEvent(new Event('due-change'));
    }catch(e){message.textContent=e.message;}
    finally{submit.disabled=false;}
   },true);
   edit(el('section',{class:'desk-box'},el('h3',{text:data.project.Name+' / '+(action==='offer'?'新待办':action==='finish'?'结束任务':'交接任务')}),
    title,notes,action==='finish'?null:target,txt(action==='finish'?'只结束此任务，需要长期保留的内容请单独提炼。':'仅记录到项目待办，不启动客户端。已授权的 Agent 可主动查阅和认领。'),message,row(submit,btn('desk-task-cancel','取消',()=>edit()))));
  }
  function pick(key,label,text,ref){
   const input=el('input',{type:'checkbox',checked:chosen.has(key),'aria-label':'选入提炼 '+label});
   input.onchange=()=>{
    if(input.checked)chosen.set(key,{label,text,ref});else chosen.delete(key);
    preview=false;distill.selected();updateCount();
   };
   return el('label',{class:'desk-pick'},input,'选入提炼');
  }
  function updateCount(){
   distill.badge();
  }
  function begin(p){
   const dir=el('select',{'aria-label':'新会话的工作目录',id:'desk-start-path'},...p.Folders.map(f=>opt(f,f)));
   const ids=available().filter(a=>['minimax-code','codex','zcode'].includes(a));
   const agent=el('select',{'aria-label':'会话 Agent',id:'desk-start-agent'},...ids.map(a=>opt(a,who(a)+(a==='minimax-code'?' · 托管会话':a==='codex'?' · 只读任务':' · 规划任务'))));
   const msg=txt(''),info=el('pre'),back=btn('','取消',()=>edit());
   const go=btn('desk-start-go','',async()=>{
    const tick=serial;
    agent.disabled=dir.disabled=go.disabled=back.disabled=true;
    try{
     const list=await post('list');
     if(tick!==serial)return;
     if(!list.some(v=>v.ID===p.ID&&v.Revision===p.Revision))throw Error('项目目录已变化，请刷新后重试。');
     await startSession(agent.value,dir.value);
     if(tick===serial)edit();
    }catch(e){msg.textContent=e.message;}
    finally{agent.disabled=dir.disabled=go.disabled=back.disabled=false;}
   },true);
   function update(){
    go.textContent=agent.value==='minimax-code'?'打开新会话':'填写新任务';
    go.disabled=!agent.value||!dir.value;
    msg.textContent=!ids.length?'未检测到可用的客户端。':agent.value==='minimax-code'?'将启动本机 MiniMax Code，首条消息发送前可核对背景。':'进入任务编辑页后再发送，执行结果显示在任务记录中。';
   }
   agent.onchange=update;update();
   edit(el('section',{class:'desk-box'},el('h3',{text:p.Name+' · 新会话'}),row(agent,dir),info,msg,row(go,back)));
   if(p.Carry){
    const previewDir=async()=>{
     const cwd=dir.value;
     try{
      const r=await window.OrbitBrief(api,cwd);
      if(dir.value===cwd)info.textContent=r.text||'暂无可带入的背景。';
     }catch(e){if(dir.value===cwd)info.textContent=e.message;}
    };
    dir.onchange=previewDir;previewDir();
   }
   else info.textContent='本项目已关闭自动带入。';
  }
  function merged(t){
   return customer().Notes.find(n=>n.Task===t.Task&&n.Workspace===data.project.ID);
  }
  function mergeEditor(t){
   const title=el('input',{type:'text',maxlength:80,id:'desk-merge-title',value:t.Title});
   const summary=el('textarea',{rows:4,id:'desk-merge-body',placeholder:'只写今后适用于这个客户其他项目的结论'});
   const error=txt('');
   const save=btn('desk-merge-save','确认并回客户主线',async()=>{
    if(!title.value.trim()||!summary.value.trim()){error.textContent='请写明要共享的标题和结论。';return;}
    if(!confirm('将以下结论并回「'+customer().Notes[0].Title+'」？已开启自动带入的其他项目也会看到它。\n\n'+title.value+'\n'+summary.value))return;
    const tick=serial;
    save.disabled=true;
    try{
     await commit(title.value.trim(),summary.value.trim(),client,id,[],t.Task);
     if(tick!==serial)return;
     edit();tab='activity';focusTask=t.Task;draw();say('已并回。原始交接留在项目中。');
    }catch(e){error.textContent=e.message;}finally{save.disabled=false;}
   },true);
   edit(el('section',{class:'desk-box'},el('h3',{text:'并回客户主线'}),txt('任务结束记录 · 不自动共享'),el('p',{text:t.Body}),
    txt('仅共享以下标题和结论。客户所有项目可复用，请排除一次性信息。'),title,summary,error,row(save,btn('desk-merge-cancel','取消',()=>edit()))));
   summary.focus();
  }
  let focusTask='';
  const cadence={0:'事件触发',1:'每月',3:'每季',12:'每年'};
  const ruleOf=t=>(data.project.Rules||[]).find(r=>r.ID===t.Rule);
  let lane='all';
  function cadenceForm(action,rule,job){
   const now=new Date(Date.now()+86400000);now.setHours(9,0,0,0);
   const local=new Date(now-now.getTimezoneOffset()*60000).toISOString().slice(0,16);
   const name=el('input',{type:'text',id:'clock-title',maxlength:55,placeholder:action==='rule'?'例如 月末做账、账单支付':'本次事件，例如 账单 033'});
   const when=el('input',{type:'datetime-local',id:'clock-at',value:local});
   const mode=el('select',{id:'clock-mode'},...Object.entries(cadence).map(([k,v])=>opt(k,v)));
   const label=el('label',{class:'field'},action==='rule'?'首次提醒 · 本地时间':'提醒时间',when);
   const body=el('textarea',{id:'clock-note',rows:3,placeholder:'本次范围、收到的材料或第一步'});
   const heading={rule:'添加工作',occur:'开始本次工作',snooze:'稍后提醒',remind:'设置单次提醒',silence:'取消本次提醒',skip:'跳过本期',pause:rule?.Paused?'恢复工作':'暂停工作'}[action];
   const msg=txt('');
   const hint=txt('');
   function update(){
    label.hidden=action==='rule'?mode.value==='0':!['snooze','remind'].includes(action);
    hint.textContent=action==='rule'?(mode.value==='0'?'收到事项时再登记。没有事件的月份不提醒。':'到期只提醒一次。按首次日期循环，短月取月末，之后回到原日期。'):action==='occur'?'仅在本项目新建分支，不启动 Agent。':action==='pause'?'保留已有分支和原计划。已设置的单次提醒单独管理。':action==='skip'?'本期不建分支，推进到下一期。':'只影响本次，不改变后续周期。';
   }
   mode.onchange=update;update();
   const save=btn('clock-save',action==='rule'?'保存工作':heading,async()=>{
    const tick=serial;
    save.disabled=true;
    try{
     const v=await post(action,{Rule:rule?.ID,Task:job?.Task,Revision:data.project.Revision,Title:name.value,When:when.value,Months:Number(mode.value),Body:body.value});
     if(tick!==serial)return;
     edit();tab=action==='occur'?'activity':'plans';
     if(action==='occur'){lane='all';focusTask=v.tasks.at(-1).Task;}
     rev='';await refresh();host.dispatchEvent(new Event('due-change'));
    }catch(e){msg.textContent=e.message;}finally{save.disabled=false;}
   },true);
   edit(el('section',{class:'desk-box'},el('strong',{text:heading}),txt(rule?rule.Title+(rule.Next?' · '+rule.Next.replace('T',' '):''):job?.Title||''),
    action==='rule'||action==='occur'&&!rule.Months?name:null,action==='rule'?row(mode):null,label,
    action==='occur'?body:null,hint,msg,row(save,btn('','取消',()=>edit()))));
  }
  function plans(body){
   const p=data.project;
   const rules=p.Rules||[],tasks=data.tasks||[],live=tasks.filter(t=>t.Kind!=='finish');
   body.append(row(btn('clock-new','添加工作',()=>cadenceForm('rule'),true),txt('到期后由 Windows 托盘合并提醒，只显示数量。休眠或关机期间的提醒在恢复运行后补发。')));
   const grid=el('div',{class:'clock-grid'});
   for(const scheduled of [true,false]){
    const col=el('section',{class:'desk-box'},el('strong',{text:scheduled?'固定周期':'事件触发'}),txt(scheduled?'从首次提醒起按月、季或年重复。':'例如临时报告、账单支付。每来一件登记一次。'));
    const list=rules.filter(r=>!!r.Months===scheduled).sort((a,b)=>Number(a.Paused)-Number(b.Paused)||(a.Later||a.Next).localeCompare(b.Later||b.Next));
    for(const r of list){
     const jobs=tasks.filter(t=>t.Rule===r.ID),at=r.Later||r.Next;
     const due=!r.Paused&&scheduled&&Date.parse(at)<=Date.now();
     const choice=(action,text,primary=false)=>btn('',text,()=>cadenceForm(action,r),primary);
     const card=el('article',{class:'clock-row'+(due?' due':'')},row(el('strong',{text:r.Title}),txt(r.Paused?'已暂停':due?'已到期':cadence[r.Months],'desk-tag')),
      txt((scheduled?(r.Later?'稍后提醒 ':'本期 ')+at.replace('T',' ')+'　':'')+jobs.length+' 次 · '+jobs.filter(t=>t.Kind!=='finish').length+' 项进行中'),
      row(!r.Paused?choice('occur',scheduled?'开始本期':'登记事件',true):null,
       !r.Paused&&scheduled?[choice('snooze','稍后提醒'),choice('skip','跳过本期')]:null,
       choice('pause',r.Paused?'恢复':'暂停'),jobs.length?btn('','历次分支',()=>{lane=r.ID;tab='activity';draw();}):null));
     col.append(card);
    }
    grid.append(col);
   }
   body.append(grid,el('h3',{text:'进行中的单次提醒'}));
   if(!live.length)body.append(txt('有了任务分支后，可以单独设置截止提醒。'));
   for(const t of live.sort((a,b)=>(p.Notices?.find(v=>v.ID===a.Task)?.At||'z').localeCompare(p.Notices?.find(v=>v.ID===b.Task)?.At||'z'))){
    const v=p.Notices?.find(n=>n.ID===t.Task);
    body.append(row(el('strong',{text:t.Title}),txt(v?(Date.parse(v.At)<=Date.now()?'已到期 · ':'')+v.At.replace('T',' '):'未设置'),
     btn('',v?'改期':'设置提醒',()=>cadenceForm('remind',null,t)),v?btn('','取消提醒',()=>cadenceForm('silence',null,t)):null));
   }
  }
  function conflicts(body){
   const output=el('section');
   const check=btn('desk-check','检查记忆冲突',async()=>{
    check.disabled=true;output.replaceChildren(txt('正在本机核对…'));
    try{
     const r=await post('compare',{Revision:data.project.Revision});
     if(!output.isConnected)return;
     output.replaceChildren(txt('Orbit 已确认 '+r.Orbit+' 条 · Magpie 可见 '+r.Magpie+' 条 · 需复核 '+r.Pairs.length+' 组'+(r.Limited?' · 仅检查了部分条目':'')));
     if(!r.Pairs.length)output.append(txt(!r.Orbit?'当前还没有已确认的 Orbit 记忆。待审候选不参与比对。':'本次没有找到相近的表述。不同措辞仍可能漏检。'));
     for(const v of r.Pairs)output.append(el('article',{class:'desk-box'},row(el('strong',{text:v.Reason}),txt(v.Scope,'desk-tag')),
      el('div',{class:'clock-grid'},el('section',{},txt('Orbit · '+v.Title),el('p',{text:v.Local})),el('section',{},txt('Magpie · '+v.From),el('p',{text:v.Remote})))));
    }catch(e){output.textContent=e.message;}finally{check.disabled=false;}
   },true);
   body.append(row(check,txt('只读核对本项目与客户已确认记忆。')),txt('仅本次查询 Magpie 全局及关联目录的项目记忆，每个范围最多 50 条。在本机按相近用词、否定和数字差异筛查，不调用模型、不写回、不自动判定哪条有效。'),output);
  }
  function roadmap(body){
   const all=data.tasks||[];
   if(!all.length)return;
   const filter=el('select',{id:'road-filter','aria-label':'按工作筛选'},opt('all','全部分支'),opt('open','进行中'),opt('closed','独立结束'),opt('merged','已并回'),...(data.project.Rules||[]).map(r=>opt(r.ID,r.Title)));
   filter.value=lane;
   if(!filter.value)filter.value=lane='all';
   filter.onchange=()=>{lane=filter.value;draw();};
   const tasks=all.filter(t=>lane==='all'||(lane==='open'&&t.Kind!=='finish')||(lane==='closed'&&t.Kind==='finish'&&!merged(t))||(lane==='merged'&&merged(t))||lane===t.Rule);
   body.append(row(filter,txt(tasks.length+' / '+all.length+' 条分支'),btn('','工作与提醒',()=>{tab='plans';draw();})));
   if(!tasks.length)body.append(txt('这个范围内还没有任务。'));
   if(!tasks.length)return;
   const box=el('section',{class:'desk-box road',id:'desk-road'});
   const lanes=el('div',{class:'road-lanes'}),detail=el('div',{class:'road-detail'});
   const list=tasks.map(t=>{
    const events=data.events.filter(e=>e.Task===t.Task),note=merged(t);
    if(note)events.push({...note,Actor:'我',Kind:'merge'});
    return {t,events,note};
   });
   const ticks=[...new Set(list.flatMap(l=>l.events.map(e=>e.At)))].sort((a,b)=>a-b);
   const x=at=>24+ticks.indexOf(at)*42;
   const w=Math.max(380,x(ticks.at(-1))+80),h=64+list.length*52;
   const svg=(tag,attrs,parent)=>{
    const n=document.createElementNS('http://www.w3.org/2000/svg',tag);
    for(const [k,v] of Object.entries(attrs))n.setAttribute(k,v);
    parent?.append(n);return n;
   };
   const graph=el('div',{class:'road-graph'});
   graph.style.minWidth=w+'px';graph.style.height=h+'px';
   const plot=svg('svg',{width:'100%',height:h,viewBox:'0 0 '+w+' '+h,preserveAspectRatio:'none','aria-hidden':true},graph);
   const line=(d,color,dash='')=>svg('path',{d,fill:'none',stroke:color,'vector-effect':'non-scaling-stroke','stroke-width':2.5,'stroke-linecap':'round','stroke-dasharray':dash},plot);
   const gold='#b67b24';
   line('M8 27H'+(w-12)+'m-7 -5l7 5 -7 5',gold);
   const main=btn('','客户主线',()=>{tab='main';draw();});
   lanes.append(main);
   const points=[],labels=[];
   const action=e=>e.Kind==='merge'?'已并回':kinds[e.Kind];
   function show(l,e){
    focusTask=l.t.Task;
    for(const [b,t] of labels)b.setAttribute('aria-pressed',String(t===l.t));
    for(const [b,n] of points)b.setAttribute('aria-pressed',String(e===n));
    const trail=row();
    for(const item of l.events){
     const b=btn('',(item.Actor==='我'?'':who(item.Actor)+' · ')+action(item),()=>show(l,item));
     b.setAttribute('aria-pressed',String(e===item));trail.append(b);
    }
    detail.replaceChildren(row(el('strong',{text:l.t.Title}),txt(stamp(e.At)+' · '+who(e.Actor)+(e.Target?' → '+who(e.Target):'')),txt(action(e),'desk-tag')),
     el('p',{text:e.Body||'尚无说明'}),trail);
    if(l.note)detail.append(btn('','查看客户主线',()=>{tab='main';draw();}));
    else if(l.t.Kind==='finish')detail.append(btn('','提炼并回主线',()=>mergeEditor(l.t)));
    else detail.append(row(btn('','交接',()=>taskEditor(l.t,'handoff')),btn('','结束任务',()=>taskEditor(l.t,'finish'))));
   }
   list.forEach((l,i)=>{
    const {t,events,note}=l;
    const color=ruleOf(t)?(ruleOf(t).Months?'#557acd':'#b36231'):['#168781','#557acd','#9863bc','#cc7046'][i%4],y=79+i*52;
    const b=btn('',t.Title,()=>{show(l,events.at(-1));scroll.scrollLeft=Math.max(0,x(events.at(-1).At)-scroll.clientWidth+70);});
    b.title=t.Title+(ruleOf(t)?' · '+cadence[ruleOf(t).Months]:'');b.style.setProperty('--lane',color);
    b.append(el('small',{text:(ruleOf(t)?cadence[ruleOf(t).Months]+' · ':'')+(note?'已并回':t.Kind==='finish'?'独立结束':t.Kind==='handoff'?'待接手':t.Kind==='offer'?'待认领':'进行中')}));
    labels.push([b,t]);lanes.append(b);
    const start=x(events[0].At),last=x(events.at(-1).At);
    line('M'+(start-16)+' 27 C'+start+' 27 '+(start-16)+' '+y+' '+start+' '+y+' H'+(note?last-22:last),color);
    if(note)line('M'+(last-22)+' '+y+' C'+(last-2)+' '+y+' '+(last-20)+' 27 '+last+' 27',color);
    else if(t.Kind!=='finish')line('M'+last+' '+y+' H'+(w-14),color,'4 6');
    for(const e of events){
     const title=t.Title+' · '+stamp(e.At)+' · '+who(e.Actor)+' · '+action(e);
     const dot=btn('','',()=>show(l,e));
     dot.className='road-dot '+e.Kind;dot.title=title;dot.setAttribute('aria-label',title);
     dot.style.left=x(e.At)*100/w+'%';dot.style.top=(e.Kind==='merge'?27:y)+'px';
     dot.style.setProperty('--lane',e.Kind==='merge'?gold:color);
     graph.append(dot);points.push([dot,e]);
    }
   });
   const scroll=el('div',{class:'road-scroll'},graph);
   const active=list.find(l=>l.t.Task===focusTask)||list.reduce((a,b)=>a.events.at(-1).At>b.events.at(-1).At?a:b);
   box.append(row(el('strong',{text:'任务分支'}),txt('按发生顺序 →　虚线进行中　■ 独立结束　◆ 并回主线')),
    el('div',{class:'road-frame'},lanes,scroll),detail);
   body.append(box);
   show(active,active.events.at(-1));
   requestAnimationFrame(()=>{scroll.scrollLeft=Math.max(0,x(active.events.at(-1).At)-scroll.clientWidth+70);});
  }
  function activity(body){
   if(tab==='activity')roadmap(body);
   const sessions=data.sessions;
   const changes=data.changes||[];
   const events=data.events||[];
   const stream=el('div',{class:'desk-stream'});
   const byKey=new Map(sessions.map(s=>[s.Key,s]));
   const items=[...sessions.map(s=>({...s,Kind:'chat'})),...(data.tasks||[])].sort((a,b)=>b.At-a.At);
   if(tab==='sessions'?!sessions.length:!items.length)stream.append(txt('项目已建好。在关联目录中开始对话，或从资料里挑一项交接工作。'));
   for(const item of items){
    const chat=item.Kind==='chat';
    if(!chat&&tab==='sessions')continue;
    const line=el('article',{class:'desk-line','data-session':item.Key});
    const title=chat?item.Title||who(item.Agent)+' 对话':item.Title;
    line.append(row(el('time',{text:stamp(item.At)}),txt(chat?who(item.Agent):who(item.Actor)),txt(kinds[chat?item.Status:item.Kind]||item.Kind,'desk-tag')),el('strong',{text:title}));
    if(chat){
     const trail=changes.filter(e=>e.Session===item.Key).slice(-6);
     line.append(txt(trail.map(e=>stamp(e.At).slice(-5)+' '+(kinds[e.Kind]||e.Kind)).join('  →  ')));
     if(item.Status==='历史')line.append(btn('','在 Agent 打开',async()=>{
       try{const r=await api('/api/sessions/open',{method:'POST',body:{key:item.Key}});if(!r.ok||r.reason)alert(r.reason||'无法打开会话')}catch(e){alert(e.message)}
     }));else line.append(row(btn('','查看对话',()=>turns(item,line)),btn('','继续会话',()=>openSession(item.Key))));
    }else{
     const trail=events.filter(e=>e.Task===item.Task);
     line.append(txt(trail.map(e=>who(e.Actor)+({offer:' 新建',claim:' 认领',progress:' 更新',handoff:' 交接',finish:' 结束'}[e.Kind]||'')).join('  →  ')));
     line.append(el('p',{text:item.Body||'未填写说明'}));
     if(trail.length>1){
      const history=el('details',{class:'desk-history'},el('summary',{text:'交接记录 · '+trail.length}));
      for(const ev of trail.slice(0,-1).reverse()){
       const label=stamp(ev.At)+' · '+who(ev.Actor)+' · '+kinds[ev.Kind];
       history.append(el('div',{class:'desk-quote'},txt(label),el('p',{text:ev.Body||ev.Title}),pick(ev.ID,label,ev.Body||ev.Title)));
      }
      line.append(history);
     }
     line.append(row(pick(item.ID,title+' · '+stamp(item.At),item.Body||title),byKey.has(item.Session)?btn('','来源会话',()=>openSession(item.Session)):null));
    }
    stream.append(line);
   }
   body.append(stream);
   if(changes.length){
    const log=el('details',{class:'desk-box'},el('summary',{text:'全部状态变更 · '+changes.length}));
    log.ontoggle=()=>{
     if(log.open&&log.childElementCount===1)for(const e of changes.slice().reverse()){
      log.append(txt(stamp(e.At)+'　'+who(e.Actor)+'　'+(kinds[e.Kind]||e.Kind)+'　'+(byKey.get(e.Session)?.Title||e.Session.slice(-8))));
     }
    };
    body.append(log);
   }
  }
  async function turns(item,line){
   if(line.querySelector('.desk-turns')){line.querySelector('.desk-turns').remove();return;}
   const out=el('div',{class:'desk-turns'},txt('读取已有会话…'));
   line.append(out);
   try{
    const rows=await post('turns',{Session:item.Key});
    if(!out.isConnected)return;
    out.replaceChildren();
    if(!rows.length)out.append(txt('暂无可提炼的文本，状态仍会记录。'));
    for(const r of rows){
     const label=who(item.Agent)+' · '+stamp(r.at)+' · '+(r.role==='user'?'我':'回复')+' · '+r.id.slice(-6);
     out.append(el('div',{class:'desk-quote'},row(txt(label),pick(item.Key+'/'+r.id,label,r.text,{Session:item.Key,Turn:r.id})),el('p',{text:r.text})));
    }
   }catch(e){out.textContent=e.message;}
  }
  function jobs(body){
   body.append(row(btn('desk-offer','新建待办',()=>taskEditor(null,'offer'),true),txt(data.project.Agents?'已开放 MCP 认领 · project_work':'未开放 Agent 认领，可在管理文件夹中启用')));
   for(const t of data.tasks||[]){
    body.append(el('article',{class:'desk-box'},row(txt(kinds[t.Kind],'desk-tag'),el('strong',{text:t.Title}),txt(who(t.Actor)+(t.Target?' → '+who(t.Target):''))),
     el('p',{text:t.Body||'暂无说明'}),t.Kind==='finish'?(merged(t)?txt('已并回客户主线'):btn('','提炼并回主线',()=>mergeEditor(t))):row(btn('','交接',()=>taskEditor(t,'handoff')),btn('','结束任务',()=>taskEditor(t,'finish')))));
   }
  }
  async function files(body){
   const project=data.project;
   body.append(txt('正在本机扫描项目资料…'));
   try{
    const result=await post('files');
    if(!body.isConnected)return;
    body.replaceChildren();
    if(tab==='output'){
     const paths=new Set();
     const snap=await api('/api/work-signals');
     const works=window.OrbitGraph.build((snap.projects||[]).filter(p=>p.ID===project.ID),snap.sessions||[]);
     for(const w of works)for(const path of w.deliverables){
      if(paths.has(path))continue;paths.add(path);
      body.append(row(el('strong',{text:path}),btn('',w.title,()=>window.OrbitShell.focus(w.id))));
     }
     if(!paths.size)body.append(txt('还没有会话明确提到的交付物。'));
     body.append(el('strong',{text:'项目文件 · 待核对'}));
     for(const f of result.files)body.append(txt(f.Folder+' / '+f.Path));
     return;
    }
    if(foundation)foundation.render(body,project,result);
    else for(const text of result.warnings)body.append(txt(text));
    body.append(txt('文档预览 · 勾选后可提炼记忆。'));
    if(!result.files.length)body.append(txt('没有找到可预览的资料。'));
    for(const f of result.files){
     const label=f.Folder.split(/[\\/]/).at(-1)+' / '+f.Path;
     const doc=el('details',{class:'desk-box'},el('summary',{text:label+(f.Limited?' · 节选':'')}),txt(f.Folder),
      el('pre',{text:f.Text}),row(pick(f.Folder+'/'+f.Path,label,f.Text)));
     foundation?.manage(doc,project,result,f);
     if(f.Path.toLowerCase()!=='agents.md'){
      const todos=f.Text.split(/\r?\n/).map(line=>line.match(/^\s*[-*]\s+\[ \]\s+(.+)$/)?.[1]).filter(Boolean);
      for(const item of todos.slice(0,25))doc.append(row(txt(item),btn('','转为待办',()=>taskEditor(null,'offer',{title:item.slice(0,80),text:item+'\n来源 '+label}))));
      doc.append(btn('','根据文件新建待办',()=>taskEditor(null,'offer',{title:f.Path.slice(0,80),text:'来源 '+label})));
     }
     body.append(doc);
    }
   }catch(e){body.append(txt(e.message));}
  }
  function memory(body){
   const editor=el('article',{class:'desk-box'});
   const compare=el("details",{class:"desk-box"},el("summary",{text:"与 Magpie 核对记忆"}));conflicts(compare);body.append(compare);
   distill.render();
   body.append(distill.node,el('h3',{text:'手动摘录与客户备忘'}),txt('下面是独立的本地草稿。勾选片段、摘取原句不会调用模型。'));
   for(const [key,item] of chosen){
    body.append(el('details',{class:'desk-box'},el('summary',{text:item.label}),el('p',{text:item.text}),
     row(btn('','摘入草稿',()=>{draft=[draft,item.text].filter(Boolean).join('\n\n');preview=false;draw();}),
      btn('','移除来源',()=>{chosen.delete(key);preview=false;distill.selected();draw();}))));
   }
   const title=el('input',{id:'desk-heading',type:'text',maxlength:80,value:heading,placeholder:'记忆标题，如 月报中的估值口径'});
   const text=el('textarea',{id:'desk-draft',rows:5,maxlength:8500,placeholder:'写下经过确认、值得沿用的内容。'});
   text.value=draft;title.oninput=()=>heading=title.value;text.oninput=()=>draft=text.value;
   const note=txt('');
   const refs=[...chosen.values()].map(v=>v.label);
   const summary=()=>draft.trim()+'\n\n项目　'+data.project.Name+(refs.length?'\n来源\n'+refs.map(s=>'· '+s).join('\n'):'');
   if(!preview){
    if(chosen.size)editor.append(row(btn('desk-distill','从所选片段提取要点',()=>{
     const seen=new Set(),bullets=[];
     for(const {text} of chosen.values()){
      const lines=text.split(/\n+|(?<=[。？！])\s*/u).map(v=>v.trim()).filter(v=>v.length>1&&!/^(\`\`\`|[|#-]+$)/.test(v));
      const salient=lines.filter(v=>/结论|确认|需|沿用|口径|约定|待核|负责|截至|应当|例外|风险|差异|完成/.test(v));
      for(const line of (salient.length?salient:lines).slice(0,2)){
       if(!seen.has(line)&&bullets.length<16){seen.add(line);bullets.push('• '+line.slice(0,260)+(line.length>260?'…':''));}
      }
     }
     if(!bullets.length){note.textContent='未找到可提取的句子。';return;}
     if(draft&&!confirm('替换当前提炼草稿？'))return;
     draft=bullets.join('\n');draw();
    }),txt('本机按关键词摘取原句，请核对范围、例外和时效。')));
    editor.append(title,text,note,row(btn('desk-preview','预览并回内容',()=>{
     if(!heading.trim()||!draft.trim()||summary().length>9600){note.textContent='请填写标题和结论，含来源最多 9600 字。';return;}
     preview=true;draw();
    },true)));
   }else{
    const save=btn('desk-commit','确认并回客户主线',async()=>{
     if(!confirm('将这份摘要写入「'+customer().Notes[0].Title+'」的共享记忆？项目仍会继续。'))return;
     save.disabled=true;const tick=serial;
     try{
      await commit(heading.trim(),summary(),client,id,[...chosen.values()].map(v=>v.ref).filter(Boolean));
      if(tick!==serial)return;
      chosen.clear();draft='';heading='';preview=false;tab='main';draw();say('已并回客户主线，项目仍在继续。');
     }catch(e){note.textContent=e.message;}finally{save.disabled=false;}
    },true);
    editor.append(txt(customer().Notes[0].Title+' / '+data.project.Name),el('h3',{text:heading}),el('p',{text:summary()}),note,row(save,btn('desk-back','继续编辑',()=>{preview=false;draw();})));
   }
   body.append(editor);
  }
  function attention(pane){
   if(!window.OrbitAttention?.mount){pane.append(txt('工作与依赖组件未加载。'));return;}
   const project={...data.project,Folders:data.project.Folders||[],Events:data.events||[],Changes:data.changes||[]};
   window.OrbitAttention.mount(pane,{layout:tab==='board'?'board':'list',onLayout:k=>{tab=k==='list'?'attention':'board';for(const b of content.querySelectorAll('.desk-subnav button'))b.setAttribute('aria-pressed',String(b.id===(tab==='board'?'desk-board':'sub-attention')))},create:()=>taskEditor(null,'offer'),projects:[project],sessions:data.projectSessions||[],openSession,api});
  }
  function draw(){
   if(!data)return;
   const p=data.project;
   const tabs=el('div',{class:'desk-tabs'});
   const carry=btn('desk-brief',p.Carry?'自动带入 · 查看内容':'自动带入已关',async()=>{
    if(!p.Carry){configure(p);return;}
    try{
     const brief=await window.OrbitBrief(api,p.Folders[0]);
     if(p.ID!==data?.project?.ID||p.Revision!==data.project.Revision)return;
     edit(el('section',{class:'desk-box'},el('strong',{text:'下次将带入的背景'}),el('pre',{text:brief.text||'还没有可带入的记忆或进度。'}),
      txt('只在本项目带入。其他工具可能会学习会话中的内容。'),row(btn('','管理设置',()=>configure(p)),btn('desk-brief-close','关闭',()=>edit()))));
    }catch(e){say(e.message);}
   });
   const pane=el('div',{class:'desk-pane'});
   const sections={attention:'工作',sessions:'会话',output:'交付物',files:'项目知识'};
   const group=({board:'attention',activity:'attention',jobs:'attention',plans:'attention',main:'files',memory:'files'})[tab]||tab;
   for(const [name,title] of Object.entries(sections)){
    const b=btn('desk-'+name,title,()=>{tab=name;draw()});
    b.setAttribute('aria-pressed',String(group===name));tabs.append(b);
   }
   const sub=el('div',{class:'desk-subnav'});
   const links=group==='attention'?[['attention','列表'],['board','看板'],['activity','时间线'],['plans','提醒'+(data.due?' · '+data.due:'')],['jobs','交接']]:group==='files'?[['files','Memory · Handoff · Skills'],['memory','提炼记忆'],['main','客户主线']]:[];
   for(const [name,title] of links){
    const b=btn((sections[name]?'sub-':'desk-')+name,title,()=>{tab=name;draw();if(name==='memory')distill.sync(true);});
    b.setAttribute('aria-pressed',String(tab===name));
    sub.append(b);
   }
   content.replaceChildren(el('div',{class:'desk-header'},txt(customer().Notes[0].Title+'   /   '+p.Folders.length+' 个文件夹'),el('h2',{text:projectLabel(p)}),p.Folders.length?btn('desk-start','新会话',()=>begin(p),true):null,carry,txt(data.sessions.length+' 段对话　·　'+(data.tasks||[]).filter(t=>t.Kind!=='finish').length+' 项未结束')),tabs,sub,pane);
   tree.hidden=tab!=='main';
   updateCount();
   ({activity,sessions:activity,output:files,attention,board:attention,plans,jobs,files,memory,main:()=>{}})[tab](pane);
  }
  return {view,load,navigate:async(c,i,next)=>{await load(c,i,true);if(id===i&&data){if(next==='new')taskEditor(null,'offer');else if(next&&next!==tab){tab=next;draw();}}},openPlans:async(c,i)=>{await load(c,i,true);if(id===i&&data){tab='plans';draw();}},busy:()=>!!(chosen.size||draft||!form.hidden),showMain:()=>{tab='main';tree.hidden=false;draw();}};
 }
 window.OrbitDesk={mount};
})();
