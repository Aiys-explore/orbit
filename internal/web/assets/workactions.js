// Action guidance is local. Only use evidence for this work, never the entire session.
(function(){
 'use strict';
 function describe(w){
   const progress=(w.progress||'').replace(/^(历史归并|Agent 判断) · /,'');
   const context=[w.waiting,progress,w.title].filter(Boolean).join(' ');
   const parts=(w.parts||[]).filter(x=>!x.pending);
   let q=w.ready||w.waiting||progress||w.title,how='查看最近记录，核对仍未解决的问题，再更新工作状态。',kind='review',done='标记已处理',match;
   const message=/邮件|发信|邮箱|客户回复|回复草稿|微信回复|回信|回邮|Outlook/i.test(context);
   const explicit=progress.match(/^(?:请|需要你|请你)(.{3,90})$/)?.[1];
   if(/审批|批准/.test(context)&&!/审批通过|已批准/.test(context)){
     q=explicit||'核对「'+w.title+'」的审批请求';how='在原对话核对请求内容和影响，回到发起审批的应用操作。';
   }else if(w.ready){
     how='前置条件有了变化。先核对最新回复，再继续「'+w.title+'」。';
   }else if(/利率|汇款路径/.test(context)&&/待确认|核实|确认/.test(context)){
     match=/汇款路径|利率/;
     const fields=['利率','费用','汇款路径'].filter(k=>context.includes(k));
     q='确认'+fields.join('、');
     how='对照原文件逐项核实'+fields.join('、')+'。有疑问可记录在工作笔记中。';
     if(parts.some(x=>/缴款通知/.test(x.Title)&&/汇款路径/.test(x.Progress)))how='对照缴款通知和协议，核实适用利率、是否收取费用，以及汇款路径是否正确。';
     done='已核实';
   }else if(/发布状态|是否.{0,3}发布|发布回执/.test(context)){
     match=/发布/;kind='publish';q='确认作品是否已经发布';
     how='在'+(parts.some(x=>/小红书/.test(x.Title))?'小红书':'发布平台')+'的作品管理中核对状态。仅预约或保存草稿时，请保留为进行中。';
     done='标记已发布';
   }else if(/听点|复听|试听/.test(context)){
     match=/复听|听点|音频验收/;kind='listen';q='复听待确认的音频片段';
     how='从最近的验收记录找出异常课次和时间点，逐段对照原音。若没有清单，可以先请助手整理。';
     done='复听通过';
   }else if(message){
     kind='mail';match=/邮件|草稿|客户回复|微信回复/;
     const chat=parts.find(x=>/微信/.test(x.Progress)&&[...w.title.matchAll(/[一-龥]{2,}/g)].some(m=>[...m[0]].some((_,i)=>i&&x.Title.includes(m[0].slice(i-1,i+1))&&!['回复','客户','核对'].includes(m[0].slice(i-1,i+1)))));
     if(/微信/.test(context)||chat||!/邮件|邮箱|Outlook|回邮|发信/i.test(context)&&!parts.some(x=>/邮件/.test(x.Progress))){
       kind='reply';match=/微信回复/;q='核对客户回复是否已发出';how='在'+(chat||/微信/.test(context)?'微信聊天':'原沟通')+'记录中核对回复。已经回复就标记已回复，未回复可先查看拟稿记录。';done='标记已回复';
     }else{
       const sent=/未确认发送|是否.{0,3}发送|未推断发出|是否.{0,3}发出/.test(context);
       q=sent?'确认'+(/询问/.test(context)?'询问邮件':'邮件')+'是否已发送':'审核'+(/回复/.test(context)?'回复':'邮件')+'草稿';
       how=sent?'先查 Outlook「已发送邮件」，核对收件人和主题。找不到时再查草稿箱，避免重复发送。':'在 Outlook 草稿箱找到对应回复，核对收件人、正文和附件。发送后再标记已发送。';
       done='标记已发送';
     }
   }else if(!w.waiting&&(!progress||/待核实|^等待确认$/.test(progress))){
     q='核对「'+w.title+'」还需要你做什么';how='记录中没有具体问题。查看原始请求，或改为待整理。';
   }
   if(explicit&&!w.ready&&!w.waiting)q=explicit;
   const relevant=match?parts.filter(x=>match.test(x.Title+' '+x.Progress)):[];
   const exact=relevant.filter(x=>x.Status==='decision');
   const evidence=(exact.length?exact:relevant).slice(-3);
   if(kind==='mail'&&!/草稿|未确认发送|是否.{0,3}发送|拟回复/.test(context)&&!evidence.some(x=>/草稿/.test(x.Progress))){
     q=w.waiting||explicit||'核对「'+w.title+'」的邮件进展';
     how='在邮件中核对最新往来和待办，确认还需要采取的操作。';done='标记已处理';
   }
   const keyword=w.title.replace(/(?:的)?(?:发票材料复核|材料复核|复核|与客户回复|修订与发布准备)$/,'').trim()||w.title;
   return {q,how,kind,done,keyword,evidence,progress};
 }
 window.OrbitActions={describe};
})();
