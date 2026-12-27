// Run with node --test frontend/test/ipam.test.cjs (Node 20+).
const test = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {join} = require('node:path');
const vm = require('node:vm');
const {setImmediate} = require('node:timers/promises');

const html = status => new Response('<!DOCTYPE html><title>Error</title>', {status, headers:{'Content-Type':'text/html'}});
const session = () => Response.json({token:'test'});
const scripts=['session.js','activities.js','ipv4.js','ipam-guided.js','ipam.js'];
const catalog=()=>Response.json({items:[{name:'测试场',id:'test',created_at:'2026-01-01'}]});
const plan = () => Response.json({revision:0, report:{issues:[],statistics:[],valid:true}});

// Only the initial load and retry controls are needed for these requests.
async function openPlanner(fetch, view='devices') {
  const elements = {live:{dataset:{view},nextElementSibling:{}}};
  const document = {
    querySelectorAll:()=>[],
    getElementById:id=>['activity-home','ip-address','ip-located'].includes(id)?null:elements[id]??={
      before(){},addEventListener(){},setAttribute(){},querySelectorAll(){return []},scrollIntoView(){},insertAdjacentHTML(_,html){this.innerHTML+=html;}}
  };
  const location = new URL('http://localhost/'+view+'.html?activity_id=test#ipam');
  const context = vm.createContext({window:{addEventListener(){},history:{replaceState(){}}},document,location,fetch,crypto,URL,AbortSignal,URLSearchParams,structuredClone});
  for(const file of scripts){
    vm.runInContext(readFileSync(join(__dirname,'../src',file),'utf8'),context,{filename:file});
  }
  await setImmediate();
  return elements;
}

for(const status of [200,404]){
  test('HTML session HTTP '+status+' can be retried without caching a bad token',async()=>{
    const responses=[html(status),session(),catalog(),plan()];
    const requests=[];
    const page=await openPlanner(async(path,options)=>{
      requests.push(path);
      if(path.includes('/plan?'))assert.equal(options.headers['X-LiveAssistant-Token'],'test');
      return responses.shift();
    });
    assert.match(page['ip-message'].textContent,/Agent 会话接口/);
    assert.match(page['ip-work'].innerHTML,/17890\/devices.html#ipam/);
    await page['ip-retry'].onclick();
    assert.deepEqual(requests,['/api/v1/session','/api/v1/session','/api/v1/activities','/api/v1/ipam/plan?activity_id=test']);
    assert.equal(page['ip-message'].textContent,'');
    assert.match(page['ip-work'].innerHTML,/未建台账/);
  });
}

test('topology rejects HTML and malformed JSON instead of displaying an empty plan',async()=>{
  const responses=[session(),catalog(),html(200),catalog(),new Response('<!DOCTYPE html>',{headers:{'Content-Type':'application/json'}}),catalog(),plan()];
  const page=await openPlanner(async()=>responses.shift(),'topology');
  assert.match(page['ip-message'].textContent,/子网规划接口/);
  assert.match(page['ip-work'].innerHTML,/17890\/topology.html#ipam/);
  await page['ip-retry'].onclick();
  assert.match(page['ip-message'].textContent,/数据无效/);
  assert.doesNotMatch(page['ip-work'].innerHTML,/未建台账/);
  await page['ip-retry'].onclick();
  assert.match(page['ip-work'].innerHTML,/子网与设备/);
});

test('a storage error keeps its server message',async()=>{
  const responses=[session(),catalog(),Response.json({error:'无法读取台账'},{status:503})];
  const page=await openPlanner(async()=>responses.shift());
  assert.equal(page['ip-message'].textContent,'无法读取台账');
  assert.doesNotMatch(page['ip-work'].innerHTML,/17890/);
});

test('CIDR display, free block boundaries, and sparse address recommendations',()=>{
  const context=vm.createContext({window:{},crypto,structuredClone});
  for(const file of ['ipv4.js','ipam-guided.js'])vm.runInContext(readFileSync(join(__dirname,'../src',file),'utf8'),context);
  const {IPv4,IPGuide}=context.window;
  for(const cidr of ['10.0.0.0/8','172.16.0.0/12','192.168.255.252/30']){
    const r=IPv4.range(cidr);
    assert.equal(r.cidr,cidr);
    assert.equal(IPv4.ordinal(IPv4.ipText(r.hi)),r.hi);
  }
  for(const cidr of ['192.168.1.5','192.168.0.0/15','172.32.0.0/12','10.0.0.0/31','10.0.0.999/24','10.0.00.0/24'])assert.equal(IPv4.range(cidr),null);
  const r=IPv4.range('192.168.10.0/24');
  assert.equal(r.mask,'255.255.255.0');
  assert.deepEqual(Array.from(IPv4.blocks(r.cidr,r.lo+112,r.hi)),['192.168.10.112/28','192.168.10.128/25']);
  const holes=[{first:'10.0.0.8',last:'10.0.0.8'},{first:'10.0.0.10',last:'10.0.0.11'}];
  assert.equal(IPGuide.nextIP(holes,'10.0.0.8'),'10.0.0.10');
  assert.equal(IPGuide.nextIP(holes,'10.0.0.11'),'');
  const plan={subnets:[],ports:[]};
  const form=IPGuide.initial(plan).form;
  const edit=IPGuide.initial(plan,form);
  edit.form.needs[2].static=8;
  assert.equal(form.needs[2].static,4);
  assert.equal(IPGuide.initial(plan).form.needs[2].static,4);
});
