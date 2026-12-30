// Human decisions are a separate, revisioned overlay. Agent output stays read-only.
(function(){
 'use strict';
 const states={todo:'待处理',active:'进行中',blocked:'等待中',decision:'待我处理',done:'已完成',unknown:'待核实'};
 const fields={Title:'title',Status:'status',Notes:'notes',Due:'due',Estimate:'estimate',Importance:'importance',Waiting:'waiting',Tags:'tags',Depends:'depends'};
 const node=(tag,text='',cls='')=>{const x=document.createElement(tag);x.className=cls;x.textContent=text;return x};
 const btn=(label,fn,primary=false)=>{const b=node('button',label,'btn sm'+(primary?' primary':''));b.type='button';b.onclick=fn;return b};
 const options=(obj,value)=>{const x=node('select');for(const [id,name] of Object.entries(obj))x.add(new Option(name,id));x.value=value;return x};
 const input=(value='',type='text')=>{const x=node('input');x.type=type;x.value=value;return x};
 const allowed=(db,key)=>db.Choices?.[key]==='include'||(!db.Manual&&db.Choices?.[key]!=='exclude');
 const blank=(id,p,c)=>({id,projectId:p.ID,project:p.Name,title:c.Original,status:'todo',importance:1,due:0,estimate:0,hours:null,waiting:'',depends:[],events:[],sessions:c.Source||[],deliverables:[]});
 const unique=a=>[...new Set(a)];
 function apply(source,db,projects){
  const cards=db.Cards||{},all=new Map(source.map(w=>[w.id,{...w}]));
  const aliases=new Map();
  for(const [id,c] of Object.entries(cards)){
   const p=projects.find(v=>v.ID===c.Project);
   if(!p)continue;
   let w=all.get(id);
   if(!w&&!c.Custom){
    const matches=source.filter(x=>x.projectId===c.Project&&x.title===c.Original&&!cards[x.id]);
    if(matches.length===1&&!aliases.has(matches[0].id)){
     w={...matches[0],id};all.delete(matches[0].id);aliases.set(matches[0].id,id);
    }
   }
   if(!w&&c.Source?.length&&!c.Source.some(k=>allowed(db,k)&&(!db.Links?.[k]||db.Links[k].Project===c.Project)))continue;
   w=w||blank(id,p,c);
   w.sessions=w.sessions.filter(k=>allowed(db,k)&&(!db.Links?.[k]||db.Links[k].Project===c.Project));
   w.locks=[];
   for(const [name,key] of Object.entries(fields))if(c[name]!=null){w[key]=c[name];w.locks.push(name)}
   if(w.locks.some(k=>['Status','Waiting','Depends'].includes(k)))w.ready='';
   w.parent=c.Parent;w.archived=c.Hidden;
   all.set(id,w);
  }
  for(const [id,c] of Object.entries(cards))if(c.Merged&&all.has(id)&&all.has(c.Merged))aliases.set(id,c.Merged);
  const resolve=id=>{for(let i=0;i<aliases.size&&aliases.has(id);i++)id=aliases.get(id);return id};
  for(const [id,w] of all){
   const target=all.get(resolve(id));
   if(!target||target===w)continue;
   target.merged=[...(target.merged||[]),w];
   for(const k of ['sessions','deliverables','depends'])target[k]=unique([...target[k],...w[k]]);
   target.events=[...target.events,...w.events].sort((a,b)=>a.at-b.at);
   target.hours=window.OrbitGraph.effort(target.events);
   all.delete(id);
  }
  for(const w of all.values()){
   if(w.parent)w.parent=resolve(w.parent);
   w.depends=unique(w.depends.map(resolve)).filter(k=>k!==w.id&&all.has(k));
   if(!w.locks?.includes('Status')&&w.status==='blocked'&&w.depends.length&&w.depends.every(k=>all.get(k).status==='done')){
    w.status='decision';if(!w.locks?.includes('Waiting'))w.waiting='前置已完成，请核对下一步';
   }
  }
  return [...all.values()];
 }
 function cycle(works){
  const map=new Map(works.map(w=>[w.id,w.depends])),stack=new Set(),done=new Set();
  function visit(k){
   if(done.has(k))return false;
   if(stack.has(k))return true;
   stack.add(k);if(map.get(k)?.some(visit))return true;
   stack.delete(k);done.add(k);return false;
  }
  return works.some(w=>visit(w.id));
 }
 function dialog(title){
  const d=node('dialog','','board-dialog'),head=node('div','','board-head'),body=node('div','','board-fields'),foot=node('div','','board-foot'),error=node('span','','board-error');
  error.setAttribute('role','alert');head.append(node('strong',title),btn('关闭',()=>d.close()));foot.append(error);
  d.append(head,body,foot);d.onclose=()=>d.remove();document.body.append(d);d.showModal();
  return {d,body,foot,error};
 }
 const localDate=t=>t?new Date(t-new Date(t).getTimezoneOffset()*60000).toISOString().slice(0,16):'';
 function attach({api,root,refresh,draw,pick,get}){
  let db={},busy=false,drag='',undo=null;
  const update=value=>{db=value||{}};
  function draft(w,cards){
   return cards[w.id]??={Project:w.projectId,Original:w.title,Source:w.sessions};
  }
  async function save(payload,rev,after){
   if(busy)throw Error('正在保存，请稍后再试');
   busy=true;
   try{
    const old=db;
    const next=await api('/api/work-board',{method:'POST',body:{...payload,Revision:rev,Action:'cards'}});
    undo={rev:next.Revision,Cards:old.Cards||{},Order:old.Order||[]};
    const left=root.querySelector('.board-grid')?.scrollLeft||0;
    db=next;after?.();draw();
    if(left&&root.querySelector('.board-grid'))root.querySelector('.board-grid').scrollLeft=left;
    for(const el of document.querySelectorAll('.attention'))if(el!==root)el.refreshAttention?.();
   }finally{busy=false}
  }
  function edit(w,action='edit'){
   const {jobs,projects,raw}=get(),rev=db.Revision,cards=structuredClone(db.Cards||{}),order=db.Order||[];
   const c=draft(w,cards),peers=jobs.filter(x=>x.projectId===w.projectId&&x.id!==w.id&&!x.archived);
   const {d,body,foot,error}=dialog(({edit:'编辑工作',split:'拆分工作',merge:'合并工作'})[action]);
   const field=(name,el,wide=false)=>{
    const label=node('label','',wide?'wide':'');el.setAttribute('aria-label',name);label.append(node('span',name),el);body.append(label);return el;
   };
   const note=text=>body.append(node('div',text,'wide att-muted'));
   const submit=(label,fn,primary=true)=>{
    const b=btn(label,async()=>{
     b.disabled=true;
     try{
      const target=fn();
      if(cycle(apply(raw,{...db,Cards:cards},projects)))throw Error('合并或关联后会形成循环依赖，请调整前置工作。');
      await save({Cards:cards,Order:order},rev,()=>{d.close();if(target)pick(target)});
     }catch(e){error.textContent=e.message;b.disabled=false}
    },primary);foot.append(b);
   };
   note(w.project+'  /  '+w.title);
   if(action==='split'){
    const parts=field('子工作 · 每行一项',node('textarea'),true);
    parts.rows=6;parts.placeholder='核对本期底稿\n整理客户回复';
    note('保留原工作及全部记录。子工作可独立调整状态，不复制会话和耗时。');
    submit('确认拆分',()=>{
     const names=unique(parts.value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean));
     if(names.length<2||names.length>30||names.some(x=>x.length>120))throw Error('请填写 2 至 30 个不同的子工作，每项最多 120 字。');
     for(const name of names)cards['manual:'+crypto.randomUUID()]={Project:w.projectId,Original:name,Title:name,Parent:w.id,Custom:true,Status:'todo',Importance:w.importance};
     return w.id;
    });parts.focus();return;
   }
   if(action==='merge'){
    note('保留当前卡片，合入同项目工作的记录、会话、交付物和依赖。合入项可在详情中单独恢复。');
    const checks=[];
    for(const x of peers){
     if(x.parent===w.id||w.parent===x.id)continue;
     const box=input('','checkbox');field(x.title,box,true).parentNode.classList.add('board-check');checks.push([x,box]);
    }
    if(!checks.length){note('没有可合并的同项目工作。');return}
    submit('确认合并',()=>{
     if(!checks.some(([,el])=>el.checked))throw Error('请选择要合入的工作。');
     for(const [x,el] of checks)draft(x,cards).Merged=el.checked?w.id:'';
     return w.id;
    });return;
   }
   if(!w.archived){
    const actions=node('div','','board-actions wide');
    for(const [v,text] of [['split','拆分'],['merge','合并']]){
     const b=btn(text,()=>{d.close();edit(w,v)});actions.append(b);
    }
    body.append(actions);
    body.addEventListener('input',()=>actions.querySelectorAll('button').forEach(b=>b.disabled=true));
   }
   const els={},reset=new Set();
   function bind(k,name,el,wide=false){
    els[k]=field(name,el,wide);
    if(c[k]!=null&&!c.Custom){
     const b=btn('已锁定 · 恢复自动',()=>{body.querySelectorAll('.board-actions button').forEach(x=>x.disabled=true);if(reset.has(k)){reset.delete(k);el.disabled=false;b.textContent='已锁定 · 恢复自动'}else{reset.add(k);el.disabled=true;b.textContent='保存后恢复自动 · 取消'}});
     el.parentNode.append(b);
    }
   }
   bind('Title','工作名称',input(w.title),true);
   bind('Status','状态',options(states,w.status));
   bind('Importance','重要性',options({1:'一般',2:'重要',3:'高优先级'},w.importance));
   bind('Due','截止时间',input(localDate(w.due),'datetime-local'));
   bind('Estimate','预计小时',input(w.estimate||0,'number'));els.Estimate.step='.5';els.Estimate.min=0;
   bind('Waiting','等待条件',input(w.waiting||''),true);
   bind('Tags','标签',input(w.tags||''),true);
   const notes=node('textarea');notes.value=w.notes||'';notes.rows=3;bind('Notes','工作笔记',notes,true);
   if(peers.length){
    const deps=options(Object.fromEntries(peers.map(x=>[x.id,x.title])),'');deps.multiple=true;deps.size=Math.min(peers.length+1,5);
    for(const o of deps.options)o.selected=w.depends.includes(o.value);
    bind('Depends','前置工作 · Ctrl 多选或取消',deps,true);
   }
   function read(k,el){
    if(k==='Due')return el.value?new Date(el.value).getTime():0;
    if(k==='Depends')return [...el.selectedOptions].map(o=>o.value);
    if(k==='Estimate'||k==='Importance')return Number(el.value);
    return el.value.trim();
   }
   const original=Object.fromEntries(Object.entries(els).map(([k,e])=>[k,JSON.stringify(read(k,e))]));
   note('仅保护你改过的字段，其他字段继续随 Agent 更新。修改作用于 Orbit 工作记录，不向 Agent 发指令。');
   submit(w.archived?'恢复工作':'归档',()=>{c.Hidden=!w.archived},false);
   submit('保存修改',()=>{
    if(!reset.has('Title')&&!els.Title.value.trim())throw Error('请填写工作名称。');
    if(!els.Estimate.validity.valid)throw Error('预计耗时请填写 0.5 的倍数。');
    for(const [k,e] of Object.entries(els)){
     const value=read(k,e);
     if(reset.has(k)||JSON.stringify(value)===original[k]&&db.Cards?.[w.id]?.[k]==null)delete c[k];
     else if(JSON.stringify(value)!==original[k])c[k]=value;
    }
    return w.id;
   });
   els.Title.focus();
  }
  function record(w,label,status){
   const rev=db.Revision,cards=structuredClone(db.Cards||{}),order=db.Order||[];
   const {d,body,foot,error}=dialog(label);
   const c=draft(w,cards),notes=node('textarea');
   notes.placeholder='补充说明（可选）';notes.rows=2;notes.className='wide';notes.setAttribute('aria-label','补充说明');
   body.append(node('strong',w.title,'wide'),node('div','仅更新 Orbit 为「'+states[status]+'」，不会发消息、发送邮件、审批或发布。手动状态会保留，可在编辑中恢复自动。','wide att-muted'),notes);
   const ok=btn('确认记录',async()=>{
    ok.disabled=true;
    c.Status=status;
    if(status!=='blocked'&&w.waiting)c.Waiting='';
    if(status==='blocked')c.Waiting=notes.value.trim()||'等待回复';
    c.Notes=[w.notes,new Date().toLocaleDateString('zh-CN')+' · '+label.replace(/^标记/,'')+(notes.value.trim()?' · '+notes.value.trim():'')].filter(Boolean).join('\n');
    try{await save({Cards:cards,Order:order},rev,()=>d.close())}catch(e){ok.disabled=false;error.textContent=e.message}
   },true);
   foot.append(btn('取消',()=>d.close()),ok);
  }
  function details(main,w,jobs,compact=false){
   const row=node('div','','board-options');
   for(const [key,name] of [['edit','编辑'],['split','拆分'],['merge','合并']])row.append(btn(name,()=>edit(w,key)));
   if(w.locks?.length)row.append(node('small',w.locks.length+' 项手动保护','att-muted'));
   if(!compact)main.append(row);
   if(w.tags)main.append(node('small',w.tags,'board-tags'));
   if(w.notes)main.append(node('p',w.notes,'board-notes'));
   const parent=jobs.find(x=>x.id===w.parent);
   if(parent)main.append(btn('上级 · '+parent.title,()=>pick(parent.id,true)));
   for(const x of jobs.filter(x=>x.parent===w.id))main.append(btn('↳ '+x.title+' · '+states[x.status],()=>pick(x.id,true)));
   for(const x of w.merged||[]){
    const line=node('div','','board-options');
    line.append(node('span','已合入 · '+x.title),btn('恢复独立工作',()=>{
     const cards=structuredClone(db.Cards);cards[x.id].Merged='';
     save({Cards:cards,Order:db.Order},db.Revision).catch(e=>alert(e.message));
    }));main.append(line);
    if(x.notes)main.append(node('p',x.notes,'board-notes'));
   }
  }
  function board(rows,bind,describe){
   const grid=node('div','','board-grid'),byId=new Map(rows.map(({w})=>[w.id,w]));
   const order=unique([...(db.Order||[]),...byId.keys()]);
   const rank=new Map(order.map((id,i)=>[id,i]));
   const list=[...byId.values()].sort((a,b)=>rank.get(a.id)-rank.get(b.id));
   for(const status of ['todo','active','blocked','decision','done']){
    const lane=node('section','','board-lane');lane.dataset.status=status;
    const items=list.filter(w=>w.status===status||status==='todo'&&w.status==='unknown');
    const head=node('div','','board-lane-head');head.append(node('strong',states[status]),node('small',String(items.length)));lane.append(head);
    for(const w of items){
     const item=node('article','','board-card');item.draggable=true;item.dataset.id=w.id;item.tabIndex=0;
     const title=node('strong',(w.parent?'↳ ':'')+w.title);
     item.append(node('small',w.project,'att-muted'),title);
     if(bind)bind(item,w);
     if(describe&&(w.status==='decision'||w.status==='active'||w.status==='blocked'))item.append(node('span',describe(w).q,'board-brief'));
     if(w.ready)item.append(node('span','可接手 · '+w.ready,'board-brief'));
     if(w.follow)item.append(node('span','跟进 · '+states[w.follow.status]+' · '+w.follow.progress,'board-brief'));
     if(w.change==='rework')item.append(node('span',w.status==='done'?'返工已交付':'返工中','board-brief'));
     if(w.status==='blocked'&&w.waiting)item.append(node('span',w.waiting,'board-brief'));
     if(w.tags)item.append(node('span',w.tags,'board-tags'));
     const meta=node('div','','board-meta');
     meta.append(node('small',[w.status==='unknown'?'待核实':'',w.importance===3?'高优先级':'',w.due?new Date(w.due).toLocaleDateString('zh-CN',{month:'numeric',day:'numeric'})+' 截止':''].filter(Boolean).join(' · ')),btn('编辑',e=>{e.stopPropagation();edit(w)}));
     item.append(meta);item.onclick=()=>pick(w.id,true);
     item.onkeydown=e=>{if(e.target===item&&e.key==='Enter')item.click()};
     item.ondragstart=e=>{drag=w.id;e.dataTransfer.effectAllowed='move';e.dataTransfer.setData('text/plain',w.id);item.classList.add('moving')};
     item.ondragend=()=>{drag='';item.classList.remove('moving');grid.querySelectorAll('.over,.before').forEach(x=>x.classList.remove('over','before'))};
     lane.append(item);
    }
    function before(y){return [...lane.querySelectorAll('.board-card:not(.moving)')].find(x=>{const r=x.getBoundingClientRect();return y<r.top+r.height/2})}
    lane.ondragover=e=>{
     if(!drag)return;e.preventDefault();e.dataTransfer.dropEffect='move';
     grid.querySelectorAll('.over,.before').forEach(x=>x.classList.remove('over','before'));
     lane.classList.add('over');before(e.clientY)?.classList.add('before');
    };
    lane.ondrop=e=>{
     e.preventDefault();const w=byId.get(drag);if(!w)return;
     const cards=structuredClone(db.Cards||{}),next=order.filter(id=>id!==w.id),pivot=before(e.clientY);
     if(status!==w.status&&!(w.status==='unknown'&&status==='todo'))draft(w,cards).Status=status;
     next.splice(pivot?next.indexOf(pivot.dataset.id):next.length,0,w.id);
     drag='';save({Cards:cards,Order:next},db.Revision).catch(err=>{alert(err.message);refresh()});
    };
    grid.append(lane);
   }
   return grid;
  }
  function tools(top){
   if(undo?.rev===db.Revision)top.append(btn('撤销',()=>{const prev=undo;save(prev,prev.rev,()=>{undo=null}).catch(e=>alert(e.message))}));
  }
  return {record,data:()=>db,apply:source=>apply(source,db,get().projects),update,board,edit,details,tools,dragging:()=>!!drag};
 }
 window.OrbitBoard={attach,allowed,apply};
})();
