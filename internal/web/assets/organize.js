// Drag payloads use only local Orbit keys, never file paths or conversation text.
(function(){
 'use strict';
 const make=(tag,text='',cls='')=>{const x=document.createElement(tag);x.textContent=text;x.className=cls;return x};
 const btn=(text,fn,primary=false)=>{const x=make('button',text,'btn sm'+(primary?' primary':''));x.type='button';x.onclick=fn;return x};
 const select=(label,list)=>{const x=make('select');x.setAttribute('aria-label',label);for(const [k,v] of list)x.add(new Option(v,k));return x};
 let ctx,dragged=[],receive;
 const init=opts=>ctx=opts;
 function drag(e,keys){
  dragged=keys.filter(Boolean);e.dataTransfer.effectAllowed='copyMove';e.dataTransfer.setData('application/x-orbit-session','local');
 }
 function end(){dragged=[];document.querySelectorAll('.drop-session').forEach(b=>b.classList.remove('drop-session'))}
 function drop(b,p,w){
  b.ondragover=e=>{if(!dragged.length)return;e.preventDefault();e.dataTransfer.dropEffect='move';b.classList.add('drop-session')};
  b.ondragleave=e=>{if(!b.contains(e.relatedTarget))b.classList.remove('drop-session')};
  b.ondrop=e=>{
   if(!dragged.length)return;
   e.preventDefault();const keys=dragged.slice();end();
   if(receive)receive(keys,p,w);else commit(keys,'include',p,w);
  };
 }
 async function commit(keys,choice,p,w,revision){
  if(!keys.length)return false;
  const dest=p?'关联至「'+p.Name+(w?' / '+w.title:'')+'」':({auto:'恢复默认并解除指定归属',include:'纳入工作管理',exclude:'改为仅提示'})[choice];
  const tip=p?'将更改这些会话的工作归属，包含本机仍保留的对话片段。文件不会移动。':choice==='exclude'?'继续保留会话和提醒，不再参与后续工作识别。':'无匹配文件夹的会话需要指定项目。';
  if(!confirm('将 '+keys.length+' 段会话'+dest+'？\n'+tip+(choice!=='exclude'?' 已开启自动分析的项目可能将片段发给所选 Agent。':'')))return false;
  const change={Action:'batch',Keys:keys,Choice:choice,Project:p?.ID||'',Work:w?.id||'',Label:w?.title||''};
  if(revision!=null)change.Revision=revision;
  return ctx.policy(change);
 }
 async function tagPicker(keys,projects,db,callback){
   if(!keys.length)return;
   const d=make('dialog','','board-dialog'),head=make('div','','board-head'),box=make('div','','board-fields'),foot=make('div','','board-foot');
   head.append(make('strong','项目标签'),btn('关闭',()=>d.close()));
   const inputs=[],tags=db.ProjectTags||{};
   for(const p of projects){
     const label=make('label'),input=make('input');input.type='checkbox';
     const n=keys.filter(k=>tags[k]?.includes(p.ID)).length;
     input.checked=n===keys.length;input.indeterminate=n>0&&n<keys.length;
     label.append(input,document.createTextNode(' '+p.Name));box.append(label);inputs.push([p.ID,input]);
   }
   const note=make('p',keys[0].startsWith('session:')?'会话可在多个项目中查找。不会更改主归属、自动分析范围或仅提示设置。':'同一项工作会出现在多个项目中，只计一次。不会复制卡片或把会话发给其他项目。','att-muted');
   const save=btn('保存标签',async()=>{
     save.disabled=true;
     try{
       const ids=inputs.filter(([,el])=>el.checked).map(([id])=>id);
       if(inputs.some(([,el])=>el.indeterminate)){note.textContent='选中会话原标签不同，请明确勾选或取消半选的项目。';return}
       const ok=await ctx.policy({Action:'tags',Keys:keys,Projects:ids,Revision:db.Revision});
       if(ok){d.close();callback?.()}else note.textContent='未保存，请刷新后重试。';
     }finally{save.disabled=false}
   },true);
   foot.append(btn('清空',()=>{for(const [,el] of inputs)el.checked=el.indeterminate=false}),save);
   d.append(head,note,box,foot);document.body.append(d);d.onclose=()=>d.remove();d.showModal();
 }
 async function open(projectFilter='',entry=null){
 if(typeof projectFilter!=='string')projectFilter='';

  const d=make('dialog','','lib-dialog'),head=make('div','','lib-head'),note=make('div','正在读取本机会话…','lib-note');
  head.append(make('strong','选择对话'),btn('刷新',()=>window.syncOrbitSessions()),btn('关闭',()=>d.close()));d.append(head,note);
  d.onclose=()=>{receive=null;end();d.remove()};document.body.append(d);d.showModal();
  let lib;
  try{lib=await ctx.api('/api/session-library')}catch(e){note.textContent=e.message;return}
  if(!d.open)return;
  let {projects,works}=ctx.info();
  const auto=new Map();
  for(const w of works)if(w.patrol){
    const f=w.patrol,items=auto.get(f.Source)||new Set();items.add(f.Client);items.add(w.project);auto.set(f.Source,items)
  }
  const picked=new Set(),rows=lib.rows,names=new Map(projects.map(x=>[x.ID,x.Name]));
  const filter=make('div','','lib-tools'),search=make('input'),agent=select('助手',[['','全部 Agent'],...[...new Set(rows.map(r=>r.Agent))].map(k=>[k,k])]);
  const scope=select('工作范围',[['','全部范围'],['review','待确认'],['reviewed','自动复核结果'],['learned','沿用手动分类'],['native','原生历史'],['free','未关联'],['included','已纳入'],['excluded','仅提示'],['pinned','手动关联'],...projects.map(p=>[p.ID,p.Name])]);
  search.type='search';search.placeholder='搜索标题、目录或项目';search.setAttribute('aria-label','搜索历史会话');
  const result=make('div','','lib-results'),side=make('div','','lib-side'),body=make('div','','lib-grid'),footer=make('div','','lib-tools lib-foot');
  const count=make('strong'),all=make('input'),caption=make('label','全选筛选结果'),tree=make('div','','lib-tree'),find=make('input');
  find.type='search';find.placeholder='搜索项目或工作';find.setAttribute('aria-label',find.placeholder);
  all.type='checkbox';all.setAttribute('aria-label','全选筛选结果');caption.prepend(all);
  const settings=btn('历史导入',()=>{
    panel.hidden=!panel.hidden;describe();
   });
  const panel=make('div','','lib-note');panel.hidden=true;
  panel.append(make('div','按项目读取 Codex、MiniMax 未归档会话。自动复核发送过滤后的标题、摘录和同项目工作名。待确认会话可补读目标摘要及对话，共最多 6 段。已纳入的会话可按时间补读最多 32 条短片段，用于分项预览。合计每日最多 12 批。'));
  for(const p of projects){
   const switcher=btn((p.HistoryEnabled?'暂停 ':'开启 ')+p.Name,async()=>{
    switcher.disabled=true;
    try{
     await ctx.api('/api/history',{method:'POST',body:{project:p.ID,revision:p.Revision,enabled:!p.HistoryEnabled}});
     d.close();ctx.refresh();
    }catch(e){note.textContent=e.message;switcher.disabled=false}
   });
   panel.append(switcher);
  }
  if(lib.review){
    const option=(title,value)=>{const label=make('label',title),box=make('input');box.type='checkbox';box.checked=value;label.prepend(box);controls.append(label);return box};
    const controls=make('div','','lib-tools');
    const enabled=option('自动复核',lib.review.enabled),learn=option('记住手动调整',lib.review.learn);
    controls.append(btn('保存',async()=>{
     if(enabled.checked&&!confirm('自动复核会使用已开启历史导入的项目和当前 Agent 设置。仅提示与手动指定的会话不会送审。继续？'))return;
     try{await ctx.api('/api/history-review',{method:'POST',body:{Enabled:enabled.checked,Learn:learn.checked,Confirm:true}});d.close();ctx.refresh()}
     catch(e){note.textContent=e.message}
    }), make('small','撤销归并或恢复默认即可取消对应示例。跨月份、集数只沿用分类。'));
    panel.append(controls)
  }
  if(projectFilter)scope.value=projectFilter;
  filter.append(search,agent,scope);
  if(projects.length)filter.append(settings);
  const pending=rows.filter(r=>r.Included&&r.Review&&!r.Project).length;
  if(pending)filter.append(btn('待确认 '+pending,()=>{scope.value='review';search.value='';agent.value='';list()}));body.append(result,side);
  side.append(make('strong','勾选后，点项目或工作导入'),find,tree);
  let shown=[],anchor='',saving=false;
  const actions=[['include','纳入工作'],['exclude','仅提示'],['auto','恢复默认']].map(([v,t])=>btn(t,()=>save([...picked],null,null,v),v==='include'));
  const analyze=btn('AI梳理所选对话',()=>{
    const id=rows.find(r=>picked.has(r.Key))?.Project;
    if(!entry?.eligible(id,[...picked]))return;
    d.close();entry.analyze(id,[...picked]);
  });
  const hint=make('small','','att-muted');
  const resume=btn('交给AI接着做',async()=>{
    if(saving||picked.size!==1)return;
    const [key]=picked,r=rows.find(x=>x.Key===key);
    if(!r)return;
    saving=true;summary();
    try{
      const data=await ctx.api('/api/sessions/turns?sessionKey='+encodeURIComponent(key)).catch(e=>{
        if(r.Native&&r.Goal)return {turns:[]};
        throw e;
      });
      if(!d.open)return;
      const events=(data.turns||[]).filter(t=>t.text&&['user','assistant'].includes(t.role)).slice(-6)
        .map(t=>({kind:t.role,text:t.text,agent:r.Agent,at:t.at,session:key}));
      if(!events.length&&!r.Goal){note.textContent='本机没有可交接的对话内容，请先刷新或打开原对话。';return}
      d.close();window.OrbitShell.continueWork({title:r.Title,sessions:[r.Key],events,progress:events.length?'':r.Goal,projectId:r.Project,project:names.get(r.Project)});
    }catch(e){note.textContent=e.message}
    finally{saving=false;summary()}
  },true);
  if(entry){
    if(!projects.length){
      side.replaceChildren(make('strong','整理成工作清单'),make('p','先建项目并关联对话所在的文件夹。单段交接可以直接进行。','att-muted'),btn('新建项目',()=>{d.close();entry.create()}));
    }
    side.append(hint);
    footer.append(caption,count,resume);
    if(projects.length)footer.append(analyze);
  }else footer.append(caption,count);
  const extra=make('div','','lib-tools');
  extra.append(btn('项目标签',()=>{
    if(!picked.size){note.textContent='先勾选需要标记的会话。';return}
    tagPicker([...picked].map(k=>'session:'+k),projects,{ProjectTags:lib.projectTags,Revision:lib.revision},()=>{d.close();open(scope.value,entry)});
  }),btn('清空',()=>{picked.clear();summary()}),...actions);
  if(entry){
    extra.hidden=true;
    footer.append(btn('更多操作',()=>{extra.hidden=!extra.hidden}));
  }else footer.append(...extra.children);
  d.append(panel,filter,body,footer);
  if(entry)d.append(extra);
  function describe(){
    if(entry&&panel.hidden){
      note.textContent=(lib.warning?lib.warning+' · ':'')+(rows.length
        ?projects.length?'选一段对话交给AI接着做，或勾选同一项目的对话让AI梳理。':'选一段对话即可交接，无需先建项目。'
        :'暂无对话。请在已接入的助手中发一条消息，再点刷新。已有项目可通过「历史导入」读取对话。');
      return;
    }
    note.textContent=(lib.warning?lib.warning+' · ':'')+'原生历史 '+rows.filter(r=>r.Native).length+' 条 · 待确认 '+rows.filter(r=>r.Included&&r.Review&&!r.Project).length+' 条 · '+(lib.review?('自动复核'+(lib.review.enabled?'已开启':'已暂停')+' · '+(lib.review.learn?'记住手动调整':'暂停学习')+(lib.review.state?' · '+lib.review.state:'')):'可拖到右侧指定归属');
  }
  describe();
  d.syncRows=async()=>{
   if(saving)return;
   const next=await ctx.api('/api/session-library');
   if(!d.open||saving)return;
   if(lib.revision!==next.revision){note.textContent='工作归属已有变化，请关闭后重新打开。';return}
   lib=next;
   rows.splice(0,rows.length,...next.rows);
   const keys=new Set(rows.map(r=>r.Key));
   for(const key of picked)if(!keys.has(key))picked.delete(key);
   for(const id of new Set(rows.map(r=>r.Agent)))if(!Array.from(agent.options).some(o=>o.value===id))agent.add(new Option(id,id));
   works=ctx.info().works;
   const scroll=result.scrollTop;
   describe();list();targets();result.scrollTop=scroll;
  };
  function summary(){
   count.textContent='已选 '+picked.size+'  /  筛选 '+shown.length+'  /  共 '+rows.length;
   const n=shown.filter(r=>picked.has(r.Key)).length;
   all.checked=!!n&&n===shown.length;all.indeterminate=n>0&&n!==shown.length;
   if(entry&&projects.length){
     const chosen=rows.filter(r=>picked.has(r.Key)),id=chosen[0]?.Project;
     analyze.disabled=saving||!id||!chosen.every(r=>r.Project===id)||!entry.eligible(id,[...picked]);
     hint.textContent=analyze.disabled?'AI梳理仅支持同一项目最近24段可用片段。未关联的对话请先导入。':'下一步可核对所选对话的片段。';
   }
   resume.disabled=picked.size!==1||saving;
   resume.title='只选一段对话，预览后再发送';
   for(const a of actions)a.disabled=!picked.size||saving;
   for(const row of result.querySelectorAll('.lib-row')){
    const checked=picked.has(row.dataset.key);
    row.classList.toggle('picked',checked);row.querySelector('input').checked=checked;
   }
  }
  function list(){
   const q=search.value.toLowerCase().trim(),v=scope.value;
   shown=rows.filter(r=>(!agent.value||agent.value===r.Agent)&&(!v||v===r.Project||auto.get(r.Key)?.has(names.get(v))||lib.projectTags?.["session:"+r.Key]?.includes(v)||v==='reviewed'&&['Agent 复核','Agent 二次复核','本机空记录检查'].includes(r.Via)||v==='learned'&&r.Via?.startsWith('沿用')||v==='native'&&r.Native||v==='review'&&r.Included&&r.Review&&!r.Project||v==='free'&&!r.Project||v==='excluded'&&!r.Included||v==='included'&&r.Project&&r.Included||v==='pinned'&&r.Pinned)&&
    [r.Title,...(auto.get(r.Key)||[]),...(lib.projectTags?.["session:"+r.Key]||[]).map(id=>names.get(id)),r.Folder,r.Reason||"",r.Goal||"",r.Label,names.get(r.Project)||'',r.Agent].join(' ').toLowerCase().includes(q));
   result.replaceChildren();anchor='';
   if(entry&&!shown.length)result.append(make('p',rows.length?'没有匹配的对话，请调整筛选条件。':'刷新后，可用对话会显示在这里。','lib-note'));
   for(const r of shown){
    const row=make('label','','lib-row'),check=make('input'),content=make('div'),tag=make('small','','lib-tag');
    const target=works.find(w=>w.id===r.Work);
    tag.textContent=!r.Included?'仅提示':r.Project?(names.get(r.Project)||'已失效项目')+(r.Work?' / '+(target?.title||r.Label):''):r.Review||'未关联';
    tag.title=tag.textContent;check.type='checkbox';check.setAttribute('aria-label',r.Title);
    const title=make('strong',r.Title);title.title=r.Title;
    const info=make('small',[r.Agent,r.Native?'历史':'',r.Goal&&r.Goal!==r.Title?r.Goal:'',r.At?new Date(r.At).toLocaleDateString('zh-CN'):'',entry?'':r.Folder].filter(Boolean).join(' · '),'att-muted');info.title=r.Folder;
    content.append(title,info);
    if(auto.has(r.Key)){const msg=make('small','巡检自动标签 · '+[...auto.get(r.Key)].map(n=>'#'+n).join(' '),'lib-tag');msg.style.maxWidth='100%';msg.title=msg.textContent;content.append(msg);if(!r.Project)tag.textContent='按事项关联'}
    const tags=(lib.projectTags?.['session:'+r.Key]||[]).map(id=>names.get(id)).filter(Boolean);
    if(tags.length)content.append(make('small',tags.map(n=>'#'+n).join('  '),'lib-tag'));
    if(r.Via){const why=make('small',r.Via+(r.Reason?' · '+r.Reason:''),'lib-tag');why.style.maxWidth='100%';why.title=why.textContent;content.append(why)}
    row.dataset.key=r.Key;row.draggable=true;
    row.append(check,content,tag);
    if(r.Native||r.Agent==='minimax-code'||r.Agent==='codex'){
     const jump=btn(entry?'打开原对话':'打开',async e=>{
      e.preventDefault();e.stopPropagation();
      try{const res=await ctx.api('/api/sessions/open',{method:'POST',body:{key:r.Key}});if(!res.ok||res.reason)note.textContent=res.reason||'未能打开原会话'}
      catch(err){note.textContent=err.message}
     });
     jump.setAttribute('aria-label','在 Agent 打开 '+r.Title);row.append(jump);
    }
    result.append(row);
    check.onclick=e=>{
     const i=shown.findIndex(x=>x.Key===anchor),j=shown.indexOf(r);
     const range=e.shiftKey&&i>=0?shown.slice(Math.min(i,j),Math.max(i,j)+1):[r];
     for(const x of range)check.checked?picked.add(x.Key):picked.delete(x.Key);
     anchor=r.Key;summary();
    };
    row.ondragstart=e=>drag(e,picked.has(r.Key)?[...picked]:[r.Key]);row.ondragend=end;
   }
   summary();
  }
  function targets(){
   tree.replaceChildren();const q=find.value.trim().toLowerCase();
   for(const p of projects){
    const children=works.filter(w=>w.projectId===p.ID&&(p.Name+' '+w.title).toLowerCase().includes(q));
    if(!children.length&&!p.Name.toLowerCase().includes(q))continue;
    for(const w of [null,...children]){
     const b=btn(w?'↳ '+w.title:(p.Icon||'📁')+' '+p.Name,()=>save([...picked],p,w));
     b.className=w?'lib-work':'lib-project';b.title=b.textContent;drop(b,p,w);tree.append(b);
    }
   }
   if(!tree.childNodes.length)tree.textContent=projects.length?'没有匹配项':'请先新建项目';
  }
  async function save(keys,p,w,choice='include'){
   if(saving)return;
   if(!keys.length){note.textContent='请先勾选会话，或把会话直接拖到右侧。';return}
   saving=true;summary();
   try{
    if(await commit(keys,choice,p,w,lib.revision)){d.close();return}
    if(ctx.info().db?.Revision!==lib.revision)note.textContent='数据有变化，请关闭后重新打开。';
   }finally{saving=false;summary()}
  }
  receive=save;
  all.onchange=()=>{for(const r of shown)all.checked?picked.add(r.Key):picked.delete(r.Key);summary()};
  scope.onchange=agent.onchange=search.oninput=list;find.oninput=targets;
  list();targets();search.focus();
 }
 window.OrbitOrganize={init,open,drag,end,drop,tagPicker};
})();
