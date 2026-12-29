// Suggestions and approved memories are separate. Each approval is explicit.
(function(){
 'use strict';
 function mount({el,api,btn,row,txt,opt,stamp,available,who,openSession,project,customer,refreshMain,chosen}){
  const scopes={project:'仅本项目',client:'客户长期共用',uncertain:'待核实'};
  const url='/api/workspaces/memory';
  const node=el('section',{class:'memory-tools',id:'memory-tools'});
  let key='',generation=0,review={},working=false,message='',preview=null,request=null;
  let agent='';
  const changes=new Map();
  function post(Action,fields={},signal){
   const p=project();
   return api(url,{method:'POST',signal,body:{Client:p.Client,ID:p.ID,Revision:p.Revision,Action,...fields}});
  }
  function badge(){
   const b=document.getElementById('desk-memory');
   if(b)b.textContent='提炼记忆'+(review.Ideas?.length?' · '+review.Ideas.length+' 待审':chosen.size?' · '+chosen.size:'');
  }
  function reset(){
   generation++;key='';review={};working=false;preview=null;message='';changes.clear();
   node.replaceChildren();request=null;
  }
  async function sync(force=false){
   const p=project();
   if(!p||working||key===p.ID&&(!force||preview))return;
   if(key!==p.ID)reset();
   key=p.ID;
   const tick=generation;
   try{
    const r=await post('read');
    if(generation!==tick||working||preview)return;
    if(review.Batch!==r.Batch)changes.clear();
    review=r;render();
   }catch(e){if(generation===tick){message=e.message;key='';render();}}
  }
  function prepare(){
   if(!chosen.size||chosen.size>24){message='请先从对话或交接中选择 1 至 24 条材料。';render();return;}
   preview=Array.from(chosen.values(),v=>({Label:v.label,Text:v.text,Ref:v.ref}));
   message='';render();
  }
  async function send(){
   if(working||!preview)return;
   if(!available().includes(agent)){message='该 Agent 当前不可用，请重新选择。';render();return;}
   if(preview.some(v=>!v.Text.trim())){message='有空白摘录，请移除或补充。';render();return;}
   const tick=generation;
   request=new AbortController();
   working=true;message='正在等待 '+who(agent)+'，可先查看其他对话。';render();
   try{
    const result=await post('summarize',{Confirm:true,Agent:agent,Inputs:preview},request.signal);
    if(tick!==generation)return;
    review=result;preview=null;
    message=review.Ideas?.length?'已生成候选。请逐条核对来源、内容和适用范围。':'这批材料没有可提炼的结论。';
   }catch(e){if(tick===generation)message=request.signal.aborted?'已停止等待。请重新打开提炼页核对结果，已提交的请求可能计费。':e.message;}
   finally{if(tick===generation){working=false;request=null;render();}}
  }
  function previewBox(){
   const section=el('section',{class:'desk-box'},el('h3',{text:'核对发给 '+who(agent)+' 的材料'}),
    txt('可直接删减或打码。Orbit 只将编号和下方正文放进总结请求，不添加客户档案、目录和其他会话。来源标签仅在本机显示。'));
   preview.forEach((src,i)=>{
    const field=el('textarea',{rows:3,'aria-label':'摘录 '+(i+1)});
    field.value=src.Text;
    field.oninput=()=>src.Text=field.value;
    section.append(el('label',{class:'memory-input'},(i+1)+'　'+src.Label,field));
   });
   section.append(txt('将使用该客户端当前模型和账户，可能计费。客户端自身的指令、权限和记录设置仍可能生效。候选及来源说明保存到本机待审核区。'),
    row(btn('memory-send','确认发送给 '+who(agent),send,true),btn('memory-cancel','返回选择',()=>{preview=null;message='';render();})));
   return section;
  }
  async function decide(item,action){
   if(working)return;
   const fields=changes.get(item.ID);
   const approve=action==='approve';
   if(approve&&(fields.Scope==='uncertain'||!fields.Body.trim()||!fields.Title.trim())){
    message='请填写标题与结论，并明确这条记忆的适用范围。';render();return;
   }
   const target=fields.Scope==='client'?'客户「'+customer().Notes[0].Title+'」的共用主线':'项目「'+project().Name+'」的本地记忆';
   if(!confirm(approve?'确认写入'+target+'？\n\n'+fields.Title+'\n'+fields.Body:'跳过这条候选？不会写入项目或客户记忆。'))return;
   const tick=generation;working=true;message='';node.inert=true;
   try{
    const result=await post(action,{Confirm:true,Batch:review.Batch,Item:item.ID,...fields});
    if(tick!==generation)return;
    review=result;changes.delete(item.ID);
    message=approve?'已写入'+target+'。':'已跳过，未写入记忆。';
    if(approve&&fields.Scope==='client'){
     try{await refreshMain();}catch{message+='请刷新客户主线查看。';}
    }
   }catch(e){if(tick===generation)message=e.message;}
   finally{if(tick===generation){working=false;node.inert=false;render();}}
  }
  function original(ref,container){
   return async()=>{
    try{
     const p=project();
     const turns=await api('/api/workspaces',{method:'POST',body:{Action:'turns',Client:p.Client,ID:p.ID,Session:ref.Session}});
     const found=turns.find(t=>t.id===ref.Turn);
     if(!found)throw Error('原文已不在现有会话历史中。');
     container.replaceChildren(el('p',{text:found.text}),btn('','打开来源会话',()=>openSession(ref.Session)));
    }catch(e){container.textContent=e.message;}
   };
  }
  function card(item,index){
   if(!changes.has(item.ID))changes.set(item.ID,{Title:item.Title,Body:item.Body,Scope:item.Scope});
   const edits=changes.get(item.ID);
   const title=el('input',{type:'text',maxlength:80,'aria-label':'候选标题',value:edits.Title});
   const body=el('textarea',{rows:3,maxlength:3000,'aria-label':'候选正文'});
   const scope=el('select',{'aria-label':'保存范围'},...Object.entries(scopes).map(([k,v])=>opt(k,v)));
   body.value=edits.Body;scope.value=edits.Scope;
   title.oninput=()=>edits.Title=title.value;body.oninput=()=>edits.Body=body.value;
   const save=btn('','',()=>decide(item,'approve'),true);
   scope.onchange=()=>{
    edits.Scope=scope.value;save.disabled=scope.value==='uncertain';
    save.textContent=save.disabled?'请先明确范围':scope.value==='client'?'确认并回客户主线':'确认保存到本项目';
   };
   scope.onchange();
   const proof=el('div',{class:'memory-proof'});
   for(const i of item.Evidence){
    const src=review.Inputs[i-1];
    const output=el('div');
    proof.append(row(txt('来源 '+i+'　'+src.Label),src.Ref?btn('','核对原文',original(src.Ref,output)):null),output);
   }
   return el('article',{class:'desk-box memory-idea','data-scope':item.Scope},
    row(el('strong',{text:'建议 '+(index+1)}),txt('Agent 建议 · '+scopes[item.Scope],'desk-tag'),scope),
    txt(item.Reason),title,body,proof,row(save,btn('','跳过',()=>decide(item,'dismiss'))));
  }
  function render(){
   node.replaceChildren();node.inert=false;badge();
   if(message)node.append(el('div',{role:'status',class:'memory-notice',text:message}));
   if(working){
    if(request)node.append(row(btn('memory-stop','停止等待',()=>request?.abort())));
    return;
   }
   const ideas=review.Ideas||[];
   if(ideas.length){
    node.append(row(el('h3',{text:'待我审核 · '+ideas.length}),txt(who(review.Agent)+' · '+stamp(review.At))),
     ...ideas.map(card));
   }else if(preview) node.append(previewBox());
   else{
    const ids=available().filter(id=>['codex','zcode','minimax-code'].includes(id));
    const menu=el('select',{id:'memory-agent','aria-label':'总结 Agent'},...ids.map(id=>opt(id,who(id))));
    if(!ids.includes(agent))agent=ids.includes('codex')?'codex':ids[0]||'';
    menu.value=agent;menu.onchange=()=>agent=menu.value;
    const start=btn('memory-prepare','预览语义总结',prepare,true);
    start.disabled=!agent||chosen.size===0;
    node.append(el('div',{class:'desk-box'},row(el('strong',{text:'让 Agent 提炼'}),menu,start),
     txt(!ids.length?'没有可用的总结客户端。仍可使用本地摘录。':'先选择几段对话、交接或资料。Agent 将区分本项目、客户共用和待核实内容，每条由你决定是否保留。')));
   }
   if(review.Local?.length){
    const local=el('details',{class:'desk-box',id:'memory-local'},el('summary',{text:'仅本项目可见 · '+review.Local.length}));
    for(const note of [...review.Local].reverse()){
     const proof=el('div');
     local.append(el('h4',{text:note.Title}),txt(stamp(note.At)),el('p',{text:note.Body}),
      row(...(note.Sources||[]).map((ref,i)=>btn('','原对话 '+(i+1),original(ref,proof)))),proof);
    }
    node.append(local);
   }
  }
  return {node,sync,render,reset,badge,selected(){if(!working)preview=null;badge();}};
 }
 window.OrbitDistill={mount};
})();
