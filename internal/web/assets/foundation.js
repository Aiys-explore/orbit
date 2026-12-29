(function(){
 'use strict';
 const labels={memory:'项目记忆',handoff:'交接',skill:'技能',sop:'SOP'};
 const kinds=Object.keys(labels);
 const icons=['📁','📊','📚','💼','🧩','🎬','🛠️','🌱'];
 function mount({el,btn,txt,row,opt,post,edit,draw,stamp,say}){
  function setup(paths,name,prev){
   const icon=el('select',{id:'desk-icon','aria-label':'项目图标'},opt('','无图标'),...icons.map(i=>opt(i,i)));
   icon.value=prev?.Icon||'';
   const summary=el('div',{class:'foundation-summary','aria-live':'polite'});
   let timer,version=0,suggestion='';
   function scan(){
    clearTimeout(timer);
    const tick=++version;
    const Folders=paths.value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean);
    summary.replaceChildren();
    if(!Folders.length)return;
    const base=Folders[0].replace(/["\\/]+$/g,'').split(/[\\/]/).at(-1);
    if(!prev&&(!name.value||name.value===suggestion))name.value=suggestion=base;
    summary.append(txt('正在检查目录…'));
    timer=setTimeout(async()=>{
     if(!summary.isConnected)return;
     try{
      const result=await post('discover',{Folders,ID:prev?.ID||''});
      if(tick!==version||!summary.isConnected)return;
      const counts=kinds.map(k=>{
       const count=result.files.filter(f=>f.Kind===k).length;
       return txt(labels[k]+' · '+(count||'未发现'),count?'desk-tag':'desk-meta');
      });
      summary.replaceChildren(row(...counts,txt('交付物候选 · '+result.outputs.length)),
       txt('关联后在「项目资料与交付物」编辑草稿，写入前逐份确认。'),...result.warnings.map(v=>txt(v)));
     }catch(e){if(tick===version)summary.textContent=e.message;}
    },350);
   }
   const choose=btn('desk-browse','选择文件夹',async()=>{
    choose.disabled=true;
    try{
     const {folder}=await post('pickFolder');
     if(!folder||!choose.isConnected)return;
     paths.value=[...new Set([...paths.value.split(/\r?\n/).map(v=>v.trim()).filter(Boolean),folder])].join('\n');
     scan();
    }catch(e){summary.textContent=e.message;}
    finally{choose.disabled=false;}
   });
   paths.oninput=scan;
   scan();
   return {icon,summary,scan,choose};
  }

  function draft(project,folder,kind,docs,outputs,source){
   const entries=docs.filter(f=>f.Folder===folder);
   const names=new Set(entries.map(f=>f.Path.toUpperCase()));
   const stem=kind.toUpperCase();
   let Filename=stem+'.md';
   if(source||entries.some(f=>f.Kind===kind)){
    let n=1;
    do{Filename=stem+'-'+String(n++).padStart(3,'0')+'.md';}while(names.has(Filename));
   }
   const local=outputs.filter(o=>o.Folder===folder).slice(0,5);
   const refs=entries.filter(f=>f.Text).slice(0,6).map(f=>{
    const heading=f.Text.split(/\r?\n/).find(line=>/^#{1,3}\s/.test(line));
    return '- '+f.Path+(heading?' · '+heading.replace(/^#+\s*/,'').slice(0,120):'');
   });
   const match={
    memory:/约定|范围|口径|例外|目标|要求|规则|scope|policy|must/i,
    handoff:/进度|完成|交接|待办|待确认|后续|下一步|阻塞|未决|todo|next|\[ \]/i,
    skill:/适用|输入|输出|验收|步骤|操作|input|output|usage/i,
    sop:/复核|检查|负责人|流程|核对|确认|验证|步骤|check|review|^\d+[.)、]/i
   };
   const excerpts=[];
   for(const entry of entries){
    if(source||excerpts.length>=5)break;
    const lines=entry.Text.split(/\r?\n/);
    const index=lines.findIndex(line=>line.length<=200&&match[kind].test(line)&&
     !/密码|密钥|令牌|secret|token|password|credential|api[_ -]?key|https?:|[a-z\d_=-]{30}/i.test(line));
    if(index>=0)excerpts.push('> '+lines[index].trim()+'\n> 来源 '+entry.Path+' 第 '+(index+1)+' 行');
   }
   const outline={
    memory:'## 目标与范围\n待确认\n\n## 已确认约定与例外\n待核实',
    handoff:'## 当前进度\n待核实\n\n## 待办与接手人\n- [ ] 核对最新产出及未决事项',
    skill:'## 适用场景与输入\n待确认\n\n## 执行步骤\n1. 核对输入版本和范围\n2. 补充项目操作步骤\n\n## 验收条件\n待确认',
    sop:'## 触发条件与负责人\n待确认\n\n## 操作与复核\n- [ ] 确认资料版本\n- [ ] 补充实际操作步骤\n- [ ] 复核结果并记录异常'
   };
   const text=el('textarea',{rows:14,maxlength:32768,'aria-label':'资料草稿',id:'foundation-body'});
   text.value=['# '+project.Name+' · '+labels[kind], '项目目录　'+folder,
    source?'补充自 '+source.Path+'\n\n'+source.Text: outline[kind],
    excerpts.length?'## 相关原句（待核实）\n'+excerpts.join('\n\n'):'',
    refs.length?'## 目录资料\n'+refs.join('\n'):'',
    local.length?'## 最近产出候选（待核对）\n'+local.map(o=>'- '+o.Path+' · '+stamp(o.At)).join('\n'):''
   ].filter(Boolean).join('\n\n');
   const target=folder+(folder.includes('\\')?'\\':'/')+Filename;
   const note=txt('');
   const cancel=btn('','取消',()=>edit());
   const save=btn('foundation-save','确认新建文件',async()=>{
    const Body=text.value;
    if(!Body.trim()||new TextEncoder().encode(Body).length>32768){note.textContent='请填写正文，最多 32 KiB。';return;}
    if(!confirm('确认在以下位置新建文件？已有文件不会被覆盖。请核对草稿中的路径及敏感信息。\n'+target))return;
    save.disabled=cancel.disabled=text.disabled=true;
    try{
     await post('createDocument',{ID:project.ID,Client:project.Client,Revision:project.Revision,Folder:folder,Filename,Kind:kind,Body,Confirm:true});
     if(!save.isConnected)return;
     edit();draw();say('已新建 '+target);
    }catch(e){note.textContent=e.message;}
    finally{save.disabled=cancel.disabled=text.disabled=false;}
   },true);
   edit(el('section',{class:'desk-box foundation-editor'},el('strong',{text:labels[kind]+' · 本地草稿'}),
    txt(target),txt('依据目录清单、标题和相关原句起草。请核实后保存，项目内的规则文件可能被其他工具读取。'),
    text,note,row(save,cancel)));
  }
  function render(body,project,result){
   const {files,outputs,warnings}=result;
   body.append(row(el('strong',{text:'项目资料'}),btn('foundation-refresh','重新扫描',draw)),...warnings.map(v=>txt(v)));
   for(const folder of project.Folders){
    const grid=el('div',{class:'foundation-grid'});
    for(const kind of kinds){
     const count=files.filter(f=>f.Folder===folder&&f.Kind===kind).length;
     grid.append(el('section',{class:'desk-box'},el('strong',{text:labels[kind]}),txt(count?count+' 份':'未发现'),
      btn('',count?'新增补充':'起草',()=>draft(project,folder,kind,files,outputs))));
    }
    body.append(txt(folder),grid);
   }
   const list=el('details',{class:'desk-box foundation-outputs'},el('summary',{text:'自动关联交付物 · '+outputs.length}));
   list.append(txt('按项目根目录、输出目录和文件名识别候选，仅列文件信息。按修改时间排序，不代表已验收。'));
   for(const o of outputs){
    const path=o.Folder+(o.Folder.includes('\\')?'\\':'/')+o.Path;
    const msg=txt('');
    list.append(row(el('code',{text:path}),txt(stamp(o.At)+' · '+Math.ceil(o.Size/1024)+' KiB'),
     btn('','复制路径',async()=>{try{await navigator.clipboard.writeText(path);msg.textContent='已复制';}catch{msg.textContent='请手动复制路径';}}),msg));
   }
   body.append(list);
  }
  function manage(doc,project,result,f){
   if(!kinds.includes(f.Kind)||f.Limited||!f.Text)return;
   doc.append(btn('','以此为底稿新建版本',()=>draft(project,f.Folder,f.Kind,result.files,result.outputs,f)));
  }
  return {setup,render,manage};
 }
 window.OrbitFoundation={mount};
})();
