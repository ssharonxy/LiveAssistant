// Exercise the real controller against a minimal event/element double without a browser.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const read=name=>fs.readFileSync(path.join(__dirname,'../src',name),'utf8');
const html=read('assistant.html');
const methods=[...html.matchAll(/<option value="(e[123]_\w+)" data-budget="(\d)"/g)]
  .map(([,value,budget])=>({value,dataset:{budget}}));

function controller(savedJob){
  const downloads=[];
  class Element {
    value='';children=[];textContent='';
    append(...v){this.children.push(...v)}
    prepend(v){this.children.unshift(v)}
    add(v){if(!this.value)this.value=v.value}
    replaceChildren(){this.children=[]}
    get selectedOptions(){return methods.filter(m=>m.value===this.value)}
    querySelectorAll(q){return q==='[data-budget]'?methods:[]}
    setAttribute(){}
    pause(){}
    click(){downloads.push({name:this.download,blob:require('node:buffer').resolveObjectURL(this.href)})}
  }
  const el=Object.fromEntries([...html.matchAll(/ id="([\w-]+)"/g)].map(([,id])=>[id,Object.assign(new Element(),{id})]));
  for(const [k,value] of Object.entries({kind:'E1',method:'adaptive',budget:'3',start:'30',end:'40'}))el[k].value=value;
  const location=new URL('http://localhost/assistant.html?trial_id=T1031');
  if(savedJob)location.searchParams.set('run_id',savedJob.run_id);
  const env={URL,URLSearchParams,AbortController,Blob,location,cancelAnimationFrame(){},
    setTimeout(fn){fn()},
    history:{replaceState(a,b,url){location.href=url.href}},
    Option:class {constructor(label,value){this.value=value}},
    document:{getElementById:k=>el[k],createElement:()=>new Element(),querySelectorAll:()=>[],addEventListener(){}},
    window:{agentRequest:async (p,{body})=>{
      const item={trial_id:'T1031',sha256:savedJob?.report.sha256??'test',
        context_sha256:savedJob?.report.context_sha256??'ctx',mode:'MOCK'};
      let data;
      if(p.startsWith('trials?'))data={items:[item]};
      else if(p.includes('/alignments'))data={...item,quality:{},clips:[],anchors:[]};
      else if(savedJob && p==='diagnoses/'+savedJob.run_id)data=savedJob;
      else if(p.endsWith('/review'))data={persisted:true,review:JSON.parse(body)};
      else {
        const opts=JSON.parse(body);
        data={trial_id:item.trial_id,run_id:'R1',status:'completed',report:{...item,...opts,
          method_version:'e1-1.0',status:'interval',actual_method:opts.method,query_count:2,elapsed_ms:1,
          causes:['A02'],scores:{A02:.88},candidates:[],refs:[],query_log:[],facts:{},next_checks:[]}};
      }
      return Response.json(data);
    }}};
  vm.runInNewContext(read('study.js'),env);
  return {el,location,downloads,change:(k,value)=>{el[k].value=value;el.analysis.onchange({target:el[k]})}};
}

if(process.env.TEST_PYRCA_REPORT){
  test('restore a real MOCK PyRCA report, refresh reviews and reject stale exports',async()=>{
    const report=JSON.parse(fs.readFileSync(process.env.TEST_PYRCA_REPORT,'utf8'));
    assert.equal(report.mode,'MOCK');
    assert.equal(report.trial_id,'T1031');
    assert.equal(report.model_executed,true);
    assert.equal(report.actual_method,'e1_pyrca');
    assert.deepEqual(report.causes,['A02']);
    const job={trial_id:report.trial_id,run_id:'R101',status:'completed',report,
      reviews:['confirm','reject','retest'].map(decision=>({operator:'mock',decision,note:''}))};
    const {el,downloads,location}=controller(job);
    await new Promise(setImmediate);
    assert.equal(location.searchParams.get('run_id'),job.run_id);
    assert.match(el['review-state'].textContent,/3 次复核/);
    assert.equal(el.method.value,'e1_pyrca');
    assert.equal(el.budget.readOnly,true);
    assert.equal(el.result.children.filter(n=>n.className==='posterior').length,4);
    assert.equal(el.download.disabled,false);
    job.reviews.push({operator:'second',decision:'retest',note:''});
    await el.download.onclick();
    assert.equal(downloads.length,1);
    assert.equal(downloads[0].name,'T1031-R101.json');
    assert.deepEqual(JSON.parse(await downloads[0].blob.text()),job);
    job.report.context_sha256='changed';
    await el.download.onclick();
    assert.match(el.status.textContent,/失效/);
    assert.equal(downloads.length,1);
  });
}

test('E1 budgets, review state and stale result invalidation',async()=>{
  const {el,location,change}=controller();
  await new Promise(setImmediate);
  assert.equal(methods.length,12);
  for(const {value,dataset} of methods.filter(m=>m.value.startsWith("e1_"))){
    change('method',value);
    assert.equal(el.budget.value,dataset.budget);
    assert.equal(el.budget.readOnly,true);
  }
  await el.analysis.onsubmit({preventDefault(){}});
  assert.equal(el.download.disabled,false,el.status.textContent);
  assert.equal(location.searchParams.get('run_id'),'R1');
  assert.ok(el.result.children.some(n=>n.className==='causes'));
  await el['submit-review'].onclick();
  assert.match(el['review-state'].textContent,/已追加/);
  change('kind','E3');
  assert.equal(el.method.value,'adaptive');
  assert.equal(el.budget.value,'3');
  assert.equal(el.download.disabled,true);
  assert.equal(location.searchParams.has('run_id'),false);
  assert.equal(el.review.hidden,true);
});

test('pilot methods are scoped to the selected task and restore the manual budget', async()=>{
  const {el,change}=controller();
  await new Promise(setImmediate);
  el.budget.value='5';
  for(const [kind,m,budget] of [['E2','e2_intent','1'],['E3','e3_window_1','1'],['E3','e3_window_2','2']]){
    change('kind',kind);
    assert.equal(methods.find(x=>x.value===m).disabled,false);
    change('method',m);
    assert.equal(el.budget.value,budget);
    assert.equal(el.protocol.hidden,false);
    assert.match(el.protocol.textContent,new RegExp(kind));
  }
  change('kind','');
  assert.equal(el.method.value,'adaptive');
  assert.equal(el.budget.value,'5');
  assert.ok(methods.every(m=>m.disabled));
});

// Optional controller-level replay. These are Blob captures, not browser downloads.
if(process.env.MOCK_CONTROLLER_DIR){
  test('two- and three-query MOCK reports survive the actual export handler',async()=>{
    const root=process.env.MOCK_CONTROLLER_DIR;
    for(const [method,cost] of [['e1_plan',2],['e1_pyrca',3]]){
      const report=JSON.parse(fs.readFileSync(path.join(root,method+'.json'),'utf8'));
      assert.equal(report.mode,'MOCK');
      assert.equal(report.actual_method,method);
      assert.equal(report.query_count,cost);
      const job={trial_id:'T1031',run_id:'R'+cost,status:'completed',report,reviews:[]};
      const {el,downloads}=controller(job);
      await new Promise(setImmediate);
      await el.download.onclick();
      assert.equal(downloads.length,1);
      const raw=await downloads[0].blob.text();
      assert.deepEqual(JSON.parse(raw),job);
      fs.writeFileSync(path.join(root,method+'.controller.json'),raw,{flag:'wx',mode:0o600});
    }
  });
}
