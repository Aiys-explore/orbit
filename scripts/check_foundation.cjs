// No browser, service, live sessions or filesystem writes.
'use strict';
const assert=require('node:assert/strict');
const test=require('node:test');
const fs=require('node:fs');
const vm=require('node:vm');
const path=require('node:path');
const nop=()=>{};
function el(tag,attrs={},...children){
 const node={tag,dataset:{},isConnected:true,children:[],...attrs,
  append(...kids){this.children.push(...kids.flat().filter(Boolean))},
  replaceChildren(...kids){this.children=[];this.append(...kids)},
  get options(){return this.children},
  get selectedOptions(){return this.children.filter(c=>c.value===this.value)},
  querySelectorAll:()=>[],querySelector:()=>null,focus:nop,setAttribute:nop,scrollIntoView:nop};
 node.append(...children);
 return node;
}
function find(root,name){
 if(root.id===name||root.text===name)return root;
 for(const child of root.children||[]){
  const hit=find(child,name);
  if(hit)return hit;
 }
}
test('project setup, attention contract and confirmed file creation',async()=>{
 const project={ID:'p',Client:'c',Name:'Report',Revision:'rev',Folders:['C:\\work']};
 const sessions=[{key:'codex:test',agent:'codex',cwd:'C:\\work',status:'done'}];
 const calls=[];
 const result={files:[{Kind:'readme',Path:'README.md',Folder:'C:\\work',Text:'# Weekly report\n估值口径待复核\n规则 token=example'}],
  outputs:[{Path:'report.xlsx',Folder:'C:\\work',At:123,Size:300}],warnings:[]};
 const api=async(url,{body})=>{
  assert.equal(url,'/api/workspaces');
  calls.push(body);
  switch(body.Action){
   case 'list':return [project];
   case 'read':return {project,sessions:[],projectSessions:sessions};
   case 'pickFolder':return {folder:'C:\\work'};
   case 'files':case 'discover':return result;
   case 'createDocument':return {created:body.Filename};
   default:throw Error(body.Action);
  }
 };
 let contract,confirmed=false,timer;
 const window={OrbitAttention:{mount:(pane,options)=>contract=options},
  OrbitDistill:{mount:()=>({reset:nop,sync:nop,badge:nop})}};
 const context=vm.createContext({window,TextEncoder,setInterval:nop,setTimeout:cb=>timer=cb,clearTimeout:nop,confirm:()=>confirmed});
 for(const script of ['foundation','workspaces']){
  vm.runInContext(fs.readFileSync(path.join(__dirname,'../internal/web/assets',script+'.js'),'utf8'),context);
 }
 const desk=window.OrbitDesk.mount({el,api,openSession:nop,tree:el('div'),customer:()=>({Notes:[{Title:'Test'}]}),recent:()=>['C:\\old']});
 const get=id=>find(desk.view,id);
 const click=id=>get(id).on.click();
 await desk.load('c');
 await click('desk-attention');
 assert.equal(contract.projects[0].ID,'p');
 assert.equal(contract.projects[0].Folders,project.Folders);
 assert.equal(contract.projects[0].Changes.length,0);
 assert.equal(contract.projects[0].Events.length,0);
 assert.equal(contract.sessions,sessions);
 assert.equal(contract.api,api);
 assert.equal(contract.openSession,nop);
 await click('desk-new');
 await click('desk-browse');
 await timer();
 assert.equal(get('desk-name').value,'work');
 assert.equal(calls.at(-1).Action,'discover');
 assert.equal(calls.at(-1).Folders[0],'C:\\work');
 await click('desk-cancel');
 await click('desk-files');
 await new Promise(resolve=>setImmediate(resolve));
 await click('起草');
 const draft=get('foundation-body');
 assert.match(draft.value,/Weekly report/);
 assert.match(draft.value,/report.xlsx/);
 assert.match(draft.value,/估值口径待复核/);
 assert.doesNotMatch(draft.value,/token=example/);
 draft.value='Reviewed';
 await click('foundation-save');
 assert.equal(calls.filter(c=>c.Action==='createDocument').length,0);
 confirmed=true;
 await click('foundation-save');
 const writes=calls.filter(c=>c.Action==='createDocument');
 assert.equal(writes.length,1);
 const [write]=writes;
 assert.equal(write.Body,'Reviewed');
 assert.equal(write.Filename,'MEMORY.md');
 assert.equal(write.Folder,project.Folders[0]);
 assert.equal(write.Revision,'rev');
 assert.equal(write.Confirm,true);
});
