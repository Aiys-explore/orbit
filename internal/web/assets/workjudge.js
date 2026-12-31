// Manual reviews last one view. Background results are stored by the local service.
(function(){
 'use strict';
 const excerpt=p=>(p.Signals||[]).filter(s=>['user','assistant'].includes(s.kind)&&s.text).slice(0,24).reverse();
 function attach({api,button,node,select,stamp,root,getProjects,getBoard,activate}){
   let snapshot=null;
   const lab=document.createElement('dialog');
   lab.className='att-dialog judge-dialog';
   lab.setAttribute('aria-label','Agent 判断');
   const content=node('div','att-body'),head=node('div','att-head');
   const abort=()=>{controller?.abort();controller=null};
   const close=()=>{abort();lab.close()};
   let controller;
   head.append(node('h2','','Agent 判断'),button('关闭',close));
   lab.append(head,content);
   lab.onclose=()=>{abort();lab.remove();content.replaceChildren()};
   function eligible(id,keys){
     const project=getProjects().find(p=>p.ID===id);
     if(!project||!keys.length)return false;
     const available=new Set(excerpt(project).map(s=>s.session));
     return keys.every(k=>available.has(k));
   }
   async function open(scope,once=false,keys=null){
     head.firstChild.textContent=once?'AI梳理工作':'自动分析设置';
     lab.setAttribute('aria-label',head.firstChild.textContent);
     const projects=getProjects();
     if(!projects.length)return;
     document.body.append(lab);lab.showModal();content.textContent='读取可选模型…';
     let config;
     try{config=await api('/api/work-judge')}catch(e){content.textContent=e.message;return}
     if(!lab.open)return;
     let model='';
     try{model=localStorage.getItem('orbit.judge.model')||''}catch{}
     if(!config.models.includes(model))model='';
     const options=[['','跟随 Codex 配置'],...config.models.map(x=>[x,x])];
     const defaults={ID:'@default',Name:'全局默认 · 未单独设置的项目',Revision:'',analysis:config.defaults?.agent?config.defaults:null};
     const groups=keys?projects.filter(p=>p.ID===scope):once?projects:[defaults,...projects];
     let p=groups.find(x=>x.ID===scope)||projects.find(x=>excerpt(x).length)||projects[0];
     const choices=node('div','att-tools'),preview=node('div','judge-preview'),note=node('p','att-muted');
     note.setAttribute('role','status');
     const project=select('判断项目',groups.map(x=>[x.ID,x.Name]),p.ID,v=>{p=groups.find(x=>x.ID===v);fill();sync()});
     const menu=select('判断模型',options,model,v=>{model=v;displayEngine();try{localStorage.setItem('orbit.judge.model',v)}catch{}});
     const engine=select('判断助手',[['codex','Codex'],['minimax-code','MiniMax Code']],p.analysis?.agent||'codex',displayEngine);
     const mini=select('MiniMax 模型',[...(config.miniModels||['minimax/MiniMax-M4']).map(m=>[m,config.miniLabels?.[m]||m.split('/').at(-1).split('~').at(-1)]),['','跟随 MiniMax Code 配置']],'minimax/MiniMax-M4',displayEngine);
     const strength=select('思考强度',[['','默认强度']],'',()=>{});
     const label=node('label','','思考强度 ');label.append(strength);
     const levels={minimal:'极低',low:'低',medium:'中',high:'高',xhigh:'超高',max:'最高',ultra:'极高'};
     const setting=node('p','att-muted');
     choices.append(project,engine,menu,mini,label);
     const auto=node('div','judge-mode'),status=node('span','att-muted');
     const on=button('开启后台分析',()=>save(true),true),off=button('暂停自动分析',()=>save(false));
     const regroup=button('重新归并',async()=>{
       if(controller||!confirm('用本项目已保存的自动判断配置，重新分析最近已处理的片段（最多 24 段）？将替换有完整证据的自动结果，保留手动工作和修改。会消耗一次模型调用。'))return;
       regroup.disabled=true;
       try{await api('/api/work-judge/settings',{method:'POST',body:{project:p.ID,revision:p.Revision,recheck:true,confirm:true}});snapshot=null;close();root.refreshAttention()}
       catch(e){status.textContent=e.message}finally{regroup.disabled=false}
     });
     auto.append(on,off,regroup,status);
     function displayEngine(){
       menu.hidden=engine.value!=='codex';mini.hidden=!menu.hidden;
       const key=menu.hidden?mini.value:menu.value,values=config.efforts?.[key]||[];
       strength.replaceChildren(new Option(values.length?'跟随配置':'跟随模型',''),...values.map(x=>new Option(levels[x]+' · '+x,x)));
       strength.disabled=!values.length;
       strength.title=values.length?'仅影响 Orbit 工作判断':'先选择支持分档的具体模型';
     }
     function sync(){
       engine.value=p.analysis?.agent||'codex';
       if(p.analysis?.agent==='minimax-code')mini.value=p.analysis.model||'';
       if(p.analysis?.agent==='codex'){menu.value=p.analysis.model||'';model=menu.value}
       if(!p.analysis&&p===defaults&&config.models.includes('gpt-6.3-astra'))model=menu.value='gpt-6.3-astra';
       displayEngine();
       const saved=p.analysis?.effort||(!p.analysis&&p===defaults?'low':'');
       if([...strength.options].some(o=>o.value===saved))strength.value=saved;
       manual.hidden=p===defaults;
       setting.textContent=p===defaults?'一次开启后，现有及新建项目默认自动分析。单独配置或暂停的项目保持原设置。':'此处保存的设置只作用于本项目，优先于全局默认。';
       regroup.hidden=p===defaults||!p.analysis?.enabled||!p.analysis.updated;
       off.hidden=!p.analysis?.enabled;
       on.textContent=p.analysis?.enabled?'更新自动分析设置':'开启后台分析';
       status.textContent=p===defaults?(p.analysis?.enabled?'全局已开启':'尚未启用模型调用'):p.analysis?describe(p.analysis):'本机规则已启用';
     }
     async function save(enabled){
       if(controller)return;
       const a=engine.value,m=a==='codex'?model:mini.value;
       if(enabled&&!confirm('为「'+p.Name+'」开启自动分析？首次读取最近 12 段，以后将新增对话和精简工作摘要发给 '+(a==='codex'?(m||'Codex 当前模型'):(m||'MiniMax Code 当前模型'))+'。可能消耗云端额度。手动勾选不影响后台范围。'))return;
       const controls=[project,engine,menu,mini,strength,on,off,send,flip,...inputs];
       controls.forEach(c=>c.disabled=true);
       const active=new AbortController();controller=active;
       try{
         const report=await api('/api/work-judge/settings',{method:'POST',signal:active.signal,body:{project:p.ID,revision:p.Revision,agent:a,model:m,effort:strength.value,enabled,confirm:true}});
         if(active.signal.aborted)return;
         p.analysis=report;snapshot=null;close();if(p!==defaults)activate(p.ID);for(const x of document.querySelectorAll('.attention'))x.refreshAttention?.();
       }catch(e){status.textContent=e.message}
       finally{if(active===controller){controller=null;controls.forEach(c=>c.disabled=false)}}
     }
     const send=button('确认发送并判断',submit,true);
     const flip=button('全不选',()=>{const on=!inputs.some(x=>x.checked);inputs.forEach(x=>x.checked=on);count()});
     const actions=node('div','att-tools');actions.append(send,flip,note);
     const tip=node('p','att-muted','自动合并 45 秒内的变化，间隔至少 3 分钟，每个项目每天最多 20 次。会发送片段、匿名会话编号、关联工作名称和必要摘要，结果保存在本机。');
     const caption=node('strong','','单次判断 · 仅发送下方勾选的片段');
     const manual=node('details','judge-manual');
     manual.append(node('summary','','单次判断 · 手动选择片段'),caption,actions,preview);
     if(once){
       send.textContent='确认发送并梳理';
       content.replaceChildren(node('p','att-muted','选择项目，核对要发给AI的对话片段。结果仅供预览，不会修改工作或开启后台分析。调用模型可能产生费用。'),choices,actions,preview);
     }else content.replaceChildren(choices,auto,setting,tip,manual);
     let inputs,rows;
     function count(){
       const n=inputs.filter(x=>x.checked).length;
       flip.textContent=n?'全不选':'全选';
       note.textContent=rows.length?'已选 '+n+' / '+rows.length+' 段 · 最多取最近 24 段':'项目暂无可归属的对话片段。';
       send.disabled=!n;
     }
     function fill(){
       preview.replaceChildren();rows=excerpt(p).filter(s=>!keys||keys.includes(s.session));
       const aliases=new Map();
       inputs=rows.map(s=>{
         if(!aliases.has(s.session))aliases.set(s.session,aliases.size+1);
         const label=node('label','att-event'),check=node('input');
         check.type='checkbox';check.checked=true;check.onchange=count;
         label.append(check,node('span','att-muted',stamp(s.at)+' · 会话 '+aliases.get(s.session)+' · '+(s.kind==='user'?'我':s.agent)),node('span','',s.text));
         preview.append(label);return check;
       });count();
     }
     async function submit(){
       const signals=rows.filter((_,i)=>inputs[i].checked);
       if(!signals.length||controller)return;
       const active=new AbortController();controller=active;
       const controls=[project,engine,menu,mini,strength,send,flip,on,off,...inputs];
       controls.forEach(c=>c.disabled=true);note.textContent='正在判断，关闭可取消…';
       try{
         const result=await api('/api/work-judge',{method:'POST',signal:active.signal,body:{project:p.ID,agent:engine.value,model:engine.value==='codex'?model:mini.value,effort:strength.value,signals,confirm:true}});
         if(active.signal.aborted||!lab.open)return;
         if(!result.works?.length){note.textContent='证据不足，未识别出工作。';return}
         const latest=getProjects().find(x=>x.ID===p.ID);
         if(!root.isConnected||!latest||latest.Revision!==p.Revision){note.textContent='项目已变化，请重新选择。';return}
         snapshot={project:p,model:engine.value==='codex'?(model||'Codex 配置'):(mini.value||'MiniMax Code'),signals,works:result.works};
         close();activate(p.ID);
       }catch(e){if(!active.signal.aborted)note.textContent=e.message}
       finally{if(controller===active){controller=null;controls.forEach(c=>c.disabled=false)}}
     }
     fill();sync();
   }
   function describe(a){
     return (a.model||(a.agent==='minimax-code'?'MiniMax Code':'Codex'))+(a.effort?' / '+a.effort:'')+(a.inherited?' · 全局':'')+' · '+a.state+' · 今日 '+a.calls+'/20'+(a.updated?' · '+stamp(a.updated)+' 更新 '+a.last+' 段'+(a.turnMode?(a.contextReads?' · 补读 '+a.contextReads+' 个会话':' · 仅新增片段'):''):'');
   }
   function saved(base){
     let out=base.slice();
     for(const p of getProjects()){
       if(!p.analysis?.works?.length&&!p.analysis?.covered?.length)continue;
       const titles=new Set((p.analysis.works||[]).map(w=>w.title));
       const id=t=>'auto:'+p.ID+':'+t;
       const source=new Set([...(p.analysis.covered||[]),...(p.analysis.works||[]).flatMap(w=>w.evidence||[])].map(n=>p.Signals[n-1]).filter(Boolean).map(x=>x.session+'@'+x.at));
       out=out.filter(j=>{
         if(j.projectId!==p.ID||Object.values(p.Linked||{}).some(l=>l.Work===j.id))return true;
         if(titles.has(j.title))return false;
         if(!j.id.startsWith(p.ID+':title:'))return true;
         // Once the project has model coverage, session headings and unreviewed
         // fragments are evidence, not extra cards. Board overrides apply next.
         if(p.analysis.enabled&&p.analysis.covered?.length)return false;
         const turns=j.events.filter(e=>e.kind==='user'||e.kind==='assistant');
         return !turns.length||turns.some(e=>!source.has(e.session+'@'+e.at));
       });
       for(const w of p.analysis.works||[]){
         const prior=base.find(j=>j.projectId===p.ID&&j.title===w.title);
         if(prior&&Object.values(p.Linked||{}).some(l=>l.Work===prior.id))out=out.filter(j=>j.id!==prior.id);
         const events=(w.evidence||[]).map(n=>p.Signals[n-1]).filter(Boolean).reverse();
         for(const e of prior?.events||[])if(!events.some(x=>x.at===e.at&&x.session===e.session&&x.kind===e.kind))events.push(e);
         events.sort((a,b)=>a.at-b.at);
         const manual=prior&&!prior.id.startsWith(p.ID+':title:');
         const hours=window.OrbitGraph.effort(events);
         const item={...prior,id:prior?.id||id(w.title),title:w.title,projectId:p.ID,project:p.Name,status:manual?prior.status:w.status,
           follow:manual?null:w.follow,change:manual?'':w.change,ready:manual?'':w.ready,
           progress:'Agent 判断 · '+w.progress,waiting:manual?prior.waiting:w.wait,
           next:w.next||'',updated:w.updated||events.at(-1)?.at||prior?.updated||0,
           depends:manual?prior.depends:w.depends.map(t=>base.find(j=>j.projectId===p.ID&&j.title===t)?.id||id(t)),
           sessions:[...new Set([...events.map(x=>x.session).filter(Boolean),...(w.sessionKeys||[])])],events,deliverables:prior?.deliverables||[],
           importance:prior?.importance||1,due:prior?.due||0,hours:events.length?hours:null,estimate:Math.max(hours,prior?.estimate||0),
           reason:prior?.reason||'按当前仍可核对的用户发言估算'};
         out.push(item);
       }
     }
     for(const p of getProjects()){
       if(!p.History?.length)continue;
       const keys=new Set(p.History.map(h=>h.Key));
       out=out.filter(j=>!j.id.startsWith(p.ID+':title:')||!j.sessions?.length||j.sessions.some(k=>!keys.has(k)&&(!p.HistoryEnabled||p.Linked?.[k]))||p.History.some(h=>h.Work===j.id));
       const byID=new Map(out.map(j=>[j.id,j]));
       for(const h of p.History){
         let job=byID.get(h.Work);
         const linked=p.Patrol?.find(f=>f.Target===h.Work);
         if(!job&&!linked&&h.Work.startsWith(p.ID+':history:')){
           const match=out.find(j=>j.projectId===p.ID&&j.id.startsWith('auto:')&&j.sessions.includes(h.Key)&&(j.title===h.Goal||!h.Group));
           if(match)job=match;
         }
         if(!job){
           job={id:h.Work,title:h.Goal,projectId:p.ID,project:p.Name,events:[],sessions:[],deliverables:[],
             due:0,hours:null,importance:1,estimate:0,depends:[],waiting:'',reason:'原生会话索引，未推算工时',native:true};
           out.push(job);
         }else if(!job.native){
           const at=out.indexOf(job);
           job={...job,sessions:[...job.sessions],events:[...job.events]};out[at]=job;
         }
         byID.set(h.Work,job);
         if(linked&&linked.Checks?.length>=2&&/付款/.test(h.Title)){
           const db=getBoard?.()||{};
           // Fold only unedited draft steps supported by this one payment thread.
           for(const step of [...out]){
             if(step.projectId!==p.ID||!step.id.startsWith('auto:')||step.sessions.length!==1||step.sessions[0]!==h.Key||
               !/付款指令草稿|调整正文格式|查看.{0,36}指令/.test(step.title)||step.status!=='done'||step.depends.length||
               db.Cards?.[step.id]||db.ProjectTags?.['work:'+step.id]||out.some(j=>j.depends?.includes(step.id))||
               Object.values(db.Cards||{}).some(c=>c.Depends?.includes(step.id)||c.Merged===step.id||c.Parent===step.id))continue;
             job.events.push(...step.events);
             (job.checks??=[]).push({Title:step.title,Progress:step.progress,Status:step.status,At:step.events.at(-1)?.at});
             out.splice(out.indexOf(step),1);
           }
         }
         if(job.native){
           job.status=h.Status||'unknown';job.progress='历史归并 · '+(h.Summary||'进度待核实');
           job.waiting=job.status==='blocked'?h.Summary:'';
         }
         if(!job.sessions.includes(h.Key))job.sessions.push(h.Key);
         if(h.Parts?.length)job.parts=[...(job.parts||[]),...h.Parts.map(p=>({...p,key:h.Key,pending:h.Pending}))];
         const clock=h.Clock;
         job.events.push({at:clock?.Start||clock?.At||h.At,clock,session:h.Key,agent:h.Agent,kind:'history',text:h.Title+(h.Summary?' · '+h.Summary:'')});
         job.events.sort((a,b)=>a.at-b.at);
       }
     }
     // Agent findings are scoped per item, never copied to the entire thread.
     for(const p of getProjects())for(const f of p.Patrol||[]){
       const id=f.Target||f.ID;
       let w=out.find(x=>x.id===id);
       if(!w&&f.Target){
         const source=p.History?.find(x=>x.Work===id);
         w=source&&out.find(x=>x.projectId===p.ID&&x.sessions.includes(source.Key)&&x.title===source.Goal);
         if(!w)continue;
       }
       if(!w){
         w={id,title:f.Title,projectId:p.ID,project:p.Name,events:[],sessions:[],deliverables:[],due:0,hours:null,importance:1,estimate:0,depends:[],waiting:'',reason:'巡检报告不计入人工投入',native:true};
         out.push(w);
       }else{
         const idx=out.indexOf(w);w={...w,events:[...w.events],sessions:[...w.sessions]};out[idx]=w;
       }
       const last=f.Events.at(-1);
       w.patrol=f;w.tags='#邮箱巡检 #'+f.Client+' #'+f.Topic;
       if(!w.sessions.includes(f.Source))w.sessions.push(f.Source);
       if(!w.events.some(e=>e.at>f.Last)){
         w.status=f.Missing?'unknown':last.Status;
         w.progress='巡检 · '+last.Progress;
         w.waiting=w.status==='blocked'?last.Progress:'';
       }
       for(const e of f.Events)w.events.push({at:e.At,session:f.Source,agent:'minimax-code',kind:'history',text:f.Title+' · '+e.Progress});
       w.events.sort((a,b)=>a.at-b.at);
     }
     return out;
   }
   function overlay(scope,base){
     if(!snapshot||snapshot.project.ID!==scope)return saved(base);
     const p=getProjects().find(x=>x.ID===scope);
     if(!p||p.Revision!==snapshot.project.Revision){snapshot=null;return base}
     const {project,works,signals}=snapshot;
     const ids=new Map(works.map((w,i)=>[w.title,'judge:'+i]));
     return works.map((w,i)=>{
       const events=w.evidence.slice().sort((a,b)=>a-b).map(k=>signals[k-1]);
       const matches=base.filter(j=>j.projectId===scope&&j.title===w.title);
       const local=matches.length===1?matches[0]:null;
       const hours=window.OrbitGraph.effort(events);
       return {title:w.title,id:'judge:'+i,projectId:scope,project:project.Name,status:w.status,
         progress:w.progress,waiting:w.wait,next:w.next||'',updated:events.at(-1)?.at||0,depends:w.depends.map(n=>ids.get(n)),events,
         sessions:[...new Set(events.map(e=>e.session))],deliverables:local?.deliverables||[],
         importance:local?.importance||1,due:local?.due||0,hours,estimate:hours,reason:"按该工作引用的用户发言估算"};
     });
   }
   function tools(top,scope){
     if(getProjects().length)top.append(button('自动分析设置',()=>open(scope||(!getProjects().some(p=>p.analysis&&!p.analysis.inherited)?'@default':'')),true));
     if(!snapshot||snapshot.project.ID!==scope){
       const configured=getProjects().filter(p=>p.analysis&&(!scope||p.ID===scope));
       if(configured.length){
         const span=node('span','att-muted judge-status');
         if(configured.length===1)span.textContent=describe(configured[0].analysis);
         else{
           const enabled=configured.filter(p=>p.analysis.enabled);
           const updated=Math.max(0,...configured.map(p=>p.analysis.updated||0));
           const trouble=configured.map(p=>{
             const s=p.analysis.state||'';
             const tag=/上限/.test(s)?'今日额度已用完':/失败/.test(s)?'调用失败':/暂停/.test(s)?'已暂停':'';
             return tag?p.Name+' '+tag:'';
           }).filter(Boolean);
           span.textContent='后台分析 · 已开启 '+enabled.length+' 个项目'+(updated?' · 最近更新 '+stamp(updated):'')+(trouble.length?' · '+trouble.join('、'):'');
         }
         span.title=configured.map(p=>p.Name+'：'+describe(p.analysis)).join('\n');
         top.append(span);
       }
       return;
     }
     const banner=node('div','judge-info');
     const changed=JSON.stringify(excerpt(getProjects().find(p=>p.ID===scope)))!==JSON.stringify(excerpt(snapshot.project));
     banner.append(node('span','',(changed?'有新对话，以下为上次判断 · ':'')+snapshot.model+' · '+snapshot.signals.length+' 段 · 梳理预览 · 未修改原工作'),
       button('返回本地结果',()=>{snapshot=null;activate(scope)}));
     top.append(banner);
   }
   return {tools,overlay,open,eligible,clear:()=>{snapshot=null}};
 }
 window.OrbitJudge={attach};
})();
