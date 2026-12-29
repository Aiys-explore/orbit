/* Customer chronology. Horizontal distance is event order, not elapsed time. */
(function(){
  'use strict';
  const verbs={client:'客户档案',note:'共享备忘',open:'新建任务',cycle:'周期任务',claim:'认领',handoff:'交接',review:'复核',merge:'并回主线',close:'独立结束',next:'下一期'};
  const colors=['#63e1d4','#ff9286','#88baff','#d7aeff','#9ed788'];
  const gold='#ffcb7d';
  const finished=n=>n && ['close','merge'].includes(n.Kind);
  const stamp=n=>new Date(n.At).toLocaleString('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false});
  function sample(){
    const data=[
      [1,'','client','远岚资本','虚构客户 · 月报以月末工作日为基准，提交前单独核对现金、份额与估值。'],
      [2,'A','cycle','月度净值报告','整理六月对账与估值材料。','基金甲'],
      [3,'A','claim','','已接手现金和份额核对。','','Codex'],
      [5,'B','open','临时余额证明','仅核对指定日期的余额。','基金乙'],
      [6,'','note','沟通习惯','优先提供一页差异清单。邮件附件用日期和版本号区分。'],
      [8,'B','handoff','','已备好余额明细，交由另一位同事检查。','','MiniMax'],
      [10,'C','open','估值口径更新','梳理估值来源和例外处理。','基金甲'],
      [12,'A','review','','两份底稿现金差异 10 美元，待核银行未达项。','','MiniMax'],
      [14,'B','close','','已核对本次数据，无需改变客户长期口径。'],
      [17,'C','review','','核对新版估值依据及审批记录。','','Codex'],
      [20,'C','merge','','估值例外需保留来源、估值日和复核人，自下期开始沿用。'],
      [24,'A','handoff','','差异已解释，移交下月继续跟踪。','','Codex'],
      [28,'A','next','','七月准备 · 沿用已核实的估值口径。']
    ];
    const branches=new Map();
    return {Client:'demo',Notes:data.map(([day,Branch,Kind,Title,Body,Group='',Agent=''],i)=>{
      if (Branch && Title) branches.set(Branch,{Title,Group});
      return {ID:'s'+i,Client:'demo',Branch,Kind,Title,Body,Group,Agent,At:new Date(2026,5,day,9+i%8,15).getTime(),...branches.get(Branch)};
    })};
  }
  function branchList(notes) {
    const map=new Map();
    for (const n of notes) {
      if (!n.Branch) continue;
      if (!map.has(n.Branch)) map.set(n.Branch,{...n,events:[],color:colors[map.size%colors.length]});
      const row=map.get(n.Branch);
      row.events.push(n);
      row.last=n;
    }
    return [...map.values()];
  }
  function mapView({el,notes,branches,selected,show,select}){
    const svg=(tag,props,parent,text)=>{
      const n=document.createElementNS('http://www.w3.org/2000/svg',tag);
      for(const [k,v] of Object.entries(props)) n.setAttribute(k,String(v));
      if (text!=null) n.textContent=text;
      parent.append(n);return n;
    };
    const scroller=el('div',{class:'line-scroll'});
    const titleWidth=174, step=65;
    const w=Math.max(1050,titleWidth+notes.length*step+72);
    const up=Math.ceil(branches.length/2);
    const h=Math.max(275,branches.length*85+158);
    const mid=branches.length===0?140:up*85+72;
    const pos=new Map(notes.map((n,i)=>[n.ID,titleWidth+28+i*step]));
    const layer=el('div',{class:'line-map',style:'width:'+w+'px;height:'+h+'px'});
    scroller.append(layer);
    const canvas=svg('svg',{viewBox:'0 0 '+w+' '+h,width:w,height:h,'aria-hidden':'true'},layer);
    const defs=svg('defs',{},canvas);
    const blur=svg('filter',{id:'orbit-soft',x:'-20%',y:'-50%',width:'140%',height:'200%'},defs);
    svg('feGaussianBlur',{stdDeviation:'4'},blur);
    let seed=73;
    const rand=()=>((seed=seed*16807%2147483647)-1)/2147483646;
    const dust=svg('g',{},canvas);
    for(let i=0;i<Math.min(720,w*h/850);i++) {
      svg('circle',{cx:rand()*w,cy:rand()*h,r:.25+rand()*.8,fill:'#dcefff',opacity:.06+rand()*.26},dust);
    }
    for(let i=0;i<notes.length;i++){
      const n=notes[i],x=pos.get(n.ID);
      svg('path',{d:'M'+x+' 37V'+(h-18),stroke:'#c0d9ed','stroke-opacity':.095,'stroke-dasharray':'2 6'},canvas);
      if (i%2===0) svg('text',{x,y:26,fill:'#a9bed4','font-size':12,'text-anchor':'middle'},canvas,stamp(n).split(' ')[0]);
    }
    const marker=(n,x,y,c)=>{
      const button=el('button',{type:'button',class:'line-node '+n.Kind,style:'left:'+x+'px;top:'+y+'px;--track:'+c,
        title:stamp(n)+' · '+verbs[n.Kind]+' · '+n.Title,'aria-label':stamp(n)+' '+n.Title+' '+verbs[n.Kind],
        'aria-pressed':String(selected.ID===n.ID),on:{click:()=>select(n)}});
      layer.append(button);
      if (show) {
        const caption=n.Kind==='open'||n.Kind==='cycle'?'发起':n.Kind==='client'?'建立档案':verbs[n.Kind];
        svg('text',{x,y:y+(n.Kind==='merge'?30:-18),'font-size':12,'text-anchor':'middle',fill:c},canvas,caption);
      }
    };
    const stroke=(d,color,opacity=1)=>{
      // Fine filaments around the core keep crossing branches traceable.
      for (const offset of [-4,-2,2,4]) {
        svg('path',{d,fill:'none',stroke:color,'stroke-width':.65,transform:'translate(0 '+offset+')','stroke-opacity':opacity*(Math.abs(offset)===2?.48:.2)},canvas);
      }
      for(const [width,alpha] of [[12,.09],[6,.14],[2.4,.94],[.75,1]]) {
        svg('path',{d,fill:'none',stroke:width<1?'#fff9ea':color,'stroke-opacity':alpha*opacity,'stroke-width':width,'stroke-linecap':'round',...(width===12?{filter:'url(#orbit-soft)'}:{})},canvas);
      }
    };
    const label=(text,sub,y,color,item)=>{
      const b=el('button',{type:'button',class:'line-label',style:'top:'+y+'px;--track:'+color,title:text,'aria-pressed':String(selected.Branch===item.Branch),on:{click:()=>select(item)}},
        el('strong',{text}),el('small',{text:sub}));
      layer.append(b);
    };
    for (let k=-2;k<=2;k++) {
      svg('path',{d:'M'+titleWidth+' '+(mid+k*3)+' Q'+w*.55+' '+(mid-k*4)+' '+(w-19)+' '+(mid+k*2),fill:'none',stroke:gold,'stroke-opacity':.32,'stroke-width':.7},canvas);
    }
    stroke('M'+titleWidth+' '+mid+'H'+(w-19),gold);
    svg('path',{d:'M'+(w-29)+' '+(mid-5)+'l11 5 -11 5',fill:'none',stroke:gold,'stroke-width':2},canvas);
    label('客户主线','共享记忆 · 长期保留',mid,gold,notes[0]);
    for (const n of notes) if (!n.Branch) marker(n,pos.get(n.ID),mid,gold);
    branches.forEach((b,i)=>{
      const dir=i%2===0?-1:1;
      const y=mid+dir*85*(1+Math.floor(i/2));
      const x=pos.get(b.ID),end=pos.get(b.last.ID);
      const merged=b.last.Kind==='merge',closed=b.last.Kind==='close';
      const last=merged?end-50:closed?end:w-56;
      const c=b.color;
      const start=x-49;
      const curve='M'+start+' '+mid+' C'+(start+30)+' '+mid+' '+(x-28)+' '+y+' '+x+' '+y+' H'+Math.max(x,last);
      const back=merged?' C'+(end-15)+' '+y+' '+(end-40)+' '+mid+' '+end+' '+mid:'';
      stroke(curve+back,c,closed?.62:1);
      if (!closed&&!merged) svg('path',{d:'M'+last+' '+y+'h40',stroke:c,'stroke-width':2,'stroke-dasharray':'4 5'},canvas);
      label(b.Title,(b.Group?b.Group+' · ':'')+(merged?'已并回':closed?'已结束':b.Kind==='cycle'?'周期任务':'进行中'),y,c,b.last);
      for (const n of b.events) marker(n,pos.get(n.ID),n.Kind==='merge'?mid:y,c);
    });
    return scroller;
  }

  function mount({$,el,api,copyText,agentName,recent,available,openSession,startSession,standalone=false}) {
    const host=$('project-space');
    const button=(text,id,run,primary=false)=>el('button',{id,type:'button',class:primary?'btn primary':'btn sm',text,on:{click:run}});
    const option=(value,text)=>el('option',{value,text});
    const picker=el('select',{id:'client-list','aria-label':'选择客户'});
    const tool=el('div',{class:'line-controls'},picker);
    const filter=el('select',{id:'project-filter','aria-label':'按所属项目筛选'});
    const activeOnly=el('input',{id:'project-active',type:'checkbox'});
    const filters=el('div',{class:'line-filters'},filter,el('label',{},activeOnly,'只看进行中'));
    filter.onchange=activeOnly.onchange=()=>paint();
    function resetFilters(){filter.value='';activeOnly.checked=false;}
    const scene=el('div',{class:'line-scene'});
    const info=el('div',{class:'line-info'});
    const notice=el('p',{class:'line-notice',role:'status'});
    const editor=el('section',{class:'line-editor',hidden:true});
    let db=sample(), selected=db.Notes[7],loaded=false,labels=true,busy=false;
    const isDemo=()=>db.Client==='demo';
    const tree=el('div',{id:'desk-tree'},filters,scene,info);
    const intro=el('section',{class:'desk-box',id:'desk-intro',hidden:true},
      el('h2',{text:'从正在做的工作开始'}),
      el('div',{text:'创建一个客户或工作区，再关联已有文件夹。对话和交接会随工作进展出现，无需提前规划任务。'}),
      el('div',{class:'desk-row'},button('新建工作区','desk-begin',()=>$('client-new').click(),true),
       button('查看示例','desk-example',()=>{tree.hidden=!tree.hidden;$('desk-example').textContent=tree.hidden?'查看示例':'收起示例';})));
    const desk=standalone?null:window.OrbitDesk?.mount({$,el,api,agentName,recent,available,openSession,startSession,host,tree,customer:()=>db,
      refreshMain:async()=>{
        const client=db.Client;
        const fresh=await api('/api/projects?client='+encodeURIComponent(client));
        if(db.Client!==client||busy||!editor.hidden)return;
        db=fresh;selected=db.Notes.at(-1);paint();
      },
      commit:async(Title,Body,Client,Workspace,Sources,Task)=>{
        if(busy||!editor.hidden||Client!==db.Client||isDemo())throw Error('请先核对当前客户及未保存的记录。');
        busy=true;tool.inert=true;
        try{
          db=await api('/api/projects',{method:'POST',body:{Kind:'note',Title,Body,Client,Workspace,Sources,Task,Revision:db.Notes.at(-1).ID}});
          selected=db.Notes.at(-1);paint();
        }finally{busy=false;tool.inert=false;}
      }
    });
    function choose(n){
      if(!editor.hidden||busy)return;
      selected=n;
      if(n.Branch&&!Array.from(scene.querySelectorAll('.line-node')).some(b=>b.dataset.id===n.ID)){resetFilters();paint();return;}
      for(const b of scene.querySelectorAll('.line-node')) b.setAttribute('aria-pressed',String(b.dataset.id===n.ID));
      for(const b of scene.querySelectorAll('.line-label')) b.setAttribute('aria-pressed',String(b.dataset.branch===n.Branch));
      showInfo();
    }
    function showInfo(){
      const n=selected;
      const group=n.Branch;
      const branch=branchList(db.Notes).find(b=>b.Branch===group);
      const related=db.Notes.filter(t=>group?t.Branch===group:!t.Branch||t.Kind==='merge');
      const card=el('article',{class:'line-card'},
        el('div',{class:'line-kicker',text:(n.Group?n.Group+'  /  ':'')+verbs[n.Kind]+(n.Agent?'  ·  '+n.Agent:'')+'  ·  '+stamp(n)}),
        el('h3',{text:n.Title}),el('p',{text:n.Body||'尚未填写说明。'}));
      const actions=el('div',{class:'ext-row'});
      if(!isDemo()){
        if(branch && !finished(branch.last)){
          actions.append(button('认领 / 交接','project-record',()=>edit('handoff')),
            button('去分工','project-delegate',()=>{
              if (($('flow-goal').value && $('flow-goal').value!==n.Title) || $('flow-material').value.trim()) {
                notice.textContent='分工面板有未清空的草稿。请先核对草稿，避免混入其他客户的材料。';
                return;
              }
              $('dispatch-show').click();
              if (!$('flow-goal').value) {
                $('flow-goal').value=n.Title;
                $('flow-goal').dispatchEvent(new Event('input',{bubbles:true}));
              }
              $('flow-goal').focus();
            }),
            button('结束或并回','project-finish',()=>edit('close')));
        } else if (!branch) actions.append(button('新增共享备忘','client-memo',()=>edit('note')));
        actions.append(button('复制档案路径','project-path',()=>copyText(db.Path,'已复制本机档案路径')));
      }
      if(!isDemo()&&n.Workspace&&n.Sources?.length) {
        const trace=el('div',{class:'desk-proof'});
        n.Sources.forEach((ref,i)=>actions.append(button('原对话 '+(i+1),'',async()=>{
          try{
            const turns=await api('/api/workspaces',{method:'POST',body:{Action:'turns',Client:db.Client,ID:n.Workspace,Session:ref.Session}});
            const found=turns.find(t=>t.id===ref.Turn);
            if(!found)throw Error('原文已不在会话历史内。');
            trace.replaceChildren(el('p',{text:found.text}),button('打开来源会话','',()=>openSession(ref.Session)));
          }catch(e){trace.textContent=e.message;}
        })));
        card.append(trace);
      }
      card.append(actions);
      const log=el('article',{class:'line-card line-log'},el('h3',{text:(group?'分支记录':'客户记忆')+' · '+related.length}));
      for (const e of related.slice().reverse()) {
        log.append(el('button',{type:'button','aria-pressed':String(e.ID===n.ID),on:{click:()=>choose(e)}},
          el('time',{text:stamp(e).split(' ')[0]}),el('b',{text:verbs[e.Kind]}),el('span',{text:e.Body||e.Title})));
      }
      info.replaceChildren(card,log);
    }
    function paint(){
      const all=branchList(db.Notes);
      const group=filter.value;
      filter.replaceChildren(option('','全部项目'),...[...new Set(all.map(b=>b.Group).filter(Boolean))].map(g=>option(g,g)));
      filter.value=group;
      filters.hidden=!all.length;
      const branches=all.filter(b=>(!group||b.Group===group)&&(!activeOnly.checked||!finished(b.last)));
      const visible=new Set(branches.map(b=>b.Branch));
      const notes=db.Notes.filter(n=>!n.Branch||visible.has(n.Branch));
      if(!notes.includes(selected))selected=branches.at(-1)?.last||notes[0];
      const active=branches.filter(b=>!finished(b.last)).length;
      const top=el('div',{class:'line-heading'},
        el('div',{},el('span',{class:'line-eyebrow',text:isDemo()?'示例客户  /  只读预览':'客户时间线'}),
        el('h2',{text:notes[0].Title})),
        el('div',{class:'line-stat'},el('strong',{text:String(active)}),' 进行中',el('strong',{text:String(branches.length-active)}),' 已结束或并回'));
      const toggle=button(labels?'隐藏节点名':'显示节点名','line-toggle',()=>{labels=!labels;paint();});
      const bar=el('div',{class:'line-legend'},
        el('span',{text:'●  事件'}),el('span',{text:'■  独立结束'}),el('span',{text:'◆  并回主线'}),el('span',{text:'┄  继续跟踪'}),
        el('small',{text:'按事件顺序排列'}),toggle);
      const old=scene.querySelector('.line-scroll')?.scrollLeft;
      const map=mapView({el,notes,branches,selected,show:labels,select:choose});
      scene.replaceChildren(top,map,bar);
      const arranged=[...notes.filter(n=>!n.Branch),...branches.flatMap(b=>b.events)];
      map.querySelectorAll('.line-node').forEach((b,i)=>b.dataset.id=arranged[i].ID);
      map.querySelectorAll('.line-label').forEach((b,i)=>b.dataset.branch=i?branches[i-1].Branch:'');
      if (old) map.scrollLeft=old;
      if (!isDemo()) {
        const b=map.querySelector('[aria-pressed=true].line-node');
        if(b){map.scrollLeft=Math.max(0,b.offsetLeft-map.clientWidth*.72);map.scrollTop=Math.max(0,b.offsetTop-map.clientHeight*.5);}
      }
      showInfo();
      picker.value=db.Client;
      if(!standalone) {
        $('project-manage').hidden=isDemo();
        $('client-new').textContent=isDemo()?'从我的项目开始':'新建客户 / 工作区';
        $('project-new').disabled=isDemo();
        desk?.load(db.Client);
        intro.hidden=!isDemo();
        if(isDemo())tree.hidden=$('desk-example').textContent!=='收起示例';
        $('client-new').hidden=isDemo();
        $('project-new').hidden=isDemo();
      }
    }
    async function load(id){
      if(busy)return;
      busy=true;picker.disabled=true;filters.inert=tool.inert=true;info.inert=true;
      editor.hidden=true;notice.textContent='正在读取本机档案…';
      try {
        const list=await api('/api/projects');

        const key=id||list[0]?.Client;
        const data=!key||key==='demo'?sample():await api('/api/projects?client='+encodeURIComponent(key));
        resetFilters();db=data;selected=isDemo()?db.Notes[7]:db.Notes.at(-1);
        picker.replaceChildren(...list.map(c=>option(c.Client,c.Title+' · '+c.Client.slice(-4))),option('demo','示例 · 远岚资本'));
        paint();loaded=true;notice.textContent='';
      }catch(err){notice.textContent=err.message;picker.value=db.Client;}
      finally{busy=false;picker.disabled=false;filters.inert=tool.inert=false;info.inert=false;}
    }
    function edit(kind,prefill=""){
      if(busy || standalone || (kind!=='client' && isDemo()))return;
      const event=selected;
      const branch=branchList(db.Notes).find(b=>b.Branch===event.Branch);
      const form=el('form',{class:'line-form'});
      const field=(name,node)=>el('label',{class:'field'},name,node);
      const input=(name,max=80)=>el('input',{type:'text',id:'project-'+name,maxlength:max,autocomplete:'off'});
      const title=input('title'),group=input('group',60),agent=input('agent',40);
      const body=el('textarea',{id:'project-body',rows:3,maxlength:9600});
      body.value=prefill;
      const type=el('select',{id:'project-kind'});
      const choices=kind==='open'?['open','cycle']:kind==='close'?['close','merge']:
        kind==='handoff'?['claim','handoff','review',...(branch?.Kind==='cycle'?['next']:[])]:[kind];
      type.append(...choices.map(k=>option(k,verbs[k])));type.value=kind;
      const create=['client','open','note'].includes(kind);
      const help=el('p',{class:'meta-line'});
      const save=button('保存记录','project-save',()=>{},true);
      save.type='submit';
      const back=button('取消','project-cancel',()=>{editor.hidden=true;if(desk)desk.view.inert=false;intro.inert=false;picker.disabled=false;filters.inert=tool.inert=false;info.inert=false;});
      const context=kind==='client'?'新建客户':db.Notes[0].Title+(create?'':' / '+event.Title);
      form.append(el('h3',{text:context}),field('记录类型',type));
      if (create) form.append(field(kind==='client'?'客户或工作区名称':kind==='note'?'备忘标题':'任务名称',title));
      if(kind==='open') {
        const groups=[...new Set(db.Notes.map(n=>n.Group).filter(Boolean))];
        group.value=filter.value;
        group.setAttribute('list','project-groups');
        form.append(field('所属项目（可选）',group),el('datalist',{id:'project-groups'},...groups.map(g=>option(g,g))));
      }
      if(kind==='note'){
        title.setAttribute('list','memo-types');
        form.append(el('datalist',{id:'memo-types'},...['客户基本信息','联系人与邮箱','沟通记录','操作习惯'].map(g=>option(g,g))));
      }
      if(kind==='handoff') form.append(field('负责人或交接对象',agent));
      const update=()=>{
        const merge=type.value==='merge', end=type.value==='close';
        help.textContent=merge?'将结束分支。只有下方摘要进入客户主线，原始记录留在任务文件夹。':
          end?'将结束分支并保留历史，不写入共享记忆。':
          kind==='client'?'仅创建本地档案，不读取客户文件，也不会自动发给 Agent。':
          kind==='handoff'?'这是一条交接记录，不会向 Agent 发送指令。':'保存在此客户的本机档案中。';
        save.textContent=merge?'确认并回主线':end?'确认结束分支':'保存记录';
      };
      type.onchange=update;update();
      form.append(field(kind==='client'?'客户简介（可选）':kind==='close'?'结论或并回摘要':'说明与依据',body),help,el('div',{class:'ext-row'},save,back));
      editor.replaceChildren(form);editor.hidden=false;
      if(desk)desk.view.inert=true;intro.inert=true;
      picker.disabled=true;filters.inert=tool.inert=true;info.inert=true;
      (create?title:body).focus();
      form.onsubmit=async ev=>{
        ev.preventDefault();
        if(busy)return;
        const action=type.value;
        if (['close','merge'].includes(action) && !window.confirm('确认'+verbs[action]+'「'+event.Title+'」？此分支将停止追加，原始记录保留。'))return;
        if (body.value.length>9600) {help.textContent='请将摘要精简至 9600 字以内。';return;}
        const payload={Kind:action,Title:title.value,Group:group.value,Agent:agent.value,Body:body.value};
        if (kind!=='client') Object.assign(payload,{Client:db.Client,Revision:db.Notes.at(-1).ID,Branch:event.Branch});
        busy=true;form.inert=true;
        try{
          const data=await api('/api/projects',{method:'POST',body:payload});
          if(create || action==='merge'||action==='close')resetFilters();
          db=data;selected=data.Notes.at(-1);
          if (kind==='client') picker.prepend(option(db.Client,selected.Title+' · '+db.Client.slice(-4)));
          editor.hidden=true;if(desk)desk.view.inert=false;intro.inert=false;picker.disabled=false;filters.inert=tool.inert=false;info.inert=false;
          paint();notice.textContent='已保存到本机。';
        }catch(e){help.textContent=e.message;}
        finally{busy=false;form.inert=false;}
      };
    }
    const dueBox=el('div',{class:'desk-row',id:'desk-due'});
    async function updateDue(){
      if(standalone||host.hidden||document.hidden)return;
      try{
       const [rows,clients]=await Promise.all([api('/api/workspaces/due'),api('/api/projects')]);
       dueBox.hidden=!rows.length;
       dueBox.replaceChildren(el('strong',{text:'已到期'}),...rows.map(r=>{
         const c=clients.find(v=>v.Client===r.Client);
         return button((c?.Title||'客户')+' / '+r.Name+' · '+r.Count,'',async()=>{
          if(busy||!editor.hidden)return;
          if(desk.busy()&&!confirm('切换将清空未保存的项目草稿，继续？'))return;
          await load(r.Client);
          if(db.Client===r.Client)await desk.openPlans(r.Client,r.ID);
         });
       }));
      }catch{dueBox.hidden=true;}
    }
    dueBox.hidden=true;
    if(!standalone){setInterval(updateDue,30000);host.addEventListener('due-change',updateDue);}
    const view=visible=>{
      host.hidden=!visible;$('tasks').hidden=visible;
      $('project-show').setAttribute('aria-pressed',String(visible));
      $('dispatch-show').setAttribute('aria-pressed',String(!visible));
      if(visible && !loaded && !standalone) load();
      if(visible)updateDue();
      if(visible) $('office-planner')?.cancelPreview?.();
    };
    if(!standalone){
      tool.append(button('新建客户 / 工作区','client-new',()=>{if(!desk?.busy()||confirm('新建客户会清空当前的项目草稿，继续？'))edit('client');}),button('新建分支','project-new',()=>{desk?.showMain();edit('open');}),
        button('刷新','project-refresh',async()=>{
          if(desk?.busy()&&!confirm('刷新会清空未保存的项目草稿，继续？'))return;
          const id=$('desk-picker')?.value;
          await load(db.Client);
          await desk?.load(db.Client,id,true);
        }));
      tool.append(button('新建 Agent 任务','project-draft',()=>view(false)));
      picker.onchange=()=>{
        if(desk?.busy()&&!confirm('切换客户将清空未保存的项目草稿，继续？')){picker.value=db.Client;return;}
        load(picker.value);
      };
      // Link only on an explicit user action. The editor requires a
      // second confirmation and never commits a report on its own.
      host.reviewDraft=(text)=>{
        const branch=branchList(db.Notes).find(b=>b.Branch===selected.Branch);
        if(!loaded || isDemo() || !branch || finished(branch.last) || busy || !editor.hidden) return false;
        compact(false);view(true);edit('handoff',text);$('project-kind').value='review';editor.scrollIntoView({block:'nearest'});
        return true;
      };
      const manage=button('项目管理','project-manage',()=>compact(!host.classList.contains('focused-project')));
      function compact(on){
        host.classList.toggle('focused-project',on);
        manage.textContent=on?'项目管理':'收起管理';
        manage.setAttribute('aria-expanded',String(!on));
      }
      host.prepend(manage);
      host.openProject=async(p,tab)=>{
        if(busy||!editor.hidden)return false;
        if(desk?.busy()&&!confirm('切换将清空未保存的项目草稿，继续？'))return false;
        if(!loaded||db.Client!==p.Client)await load(p.Client);
        if(db.Client!==p.Client)return false;
        compact(true);view(true);
        await desk.navigate(p.Client,p.ID,tab);
        return true;
      };
      host.createProject=async()=>{
        if(busy||!editor.hidden||desk?.busy())return false;
        if(!loaded)await load();
        compact(false);view(true);
        if(isDemo())edit('client');else $('desk-new').click();
        return true;
      };
      $('project-show').onclick=()=>{compact(false);view(true)};
      $('dispatch-show').onclick=()=>view(false);
    }
    host.append(...(standalone?[]:[tool,notice,editor,dueBox,intro,...(desk?[desk.view]:[])]),tree);
    if(standalone)paint();
  }
  window.OrbitProjects={mount};
})();
