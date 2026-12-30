// Run against an isolated MOCK instance started by research/reproduce.sh --serve.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync,mkdirSync}=require('node:fs');
const path=require('node:path');
const {chromium}=require('playwright');

test('MOCK archive, aligned playback, evidence, diagnosis, review and export',async t=>{
  const origin='http://127.0.0.1:17890';
  const browser=await chromium.launch({channel:'chrome',headless:true});
  t.after(()=>browser.close());
  const page=await browser.newPage();
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  page.setDefaultTimeout(20000);
  const output=process.env.MOCK_EXPORTS;
  if(output)mkdirSync(output,{mode:0o700});
  const download=async method=>{
    const pending=page.waitForEvent('download');
    await page.click('#download');
    const file=await pending;
    const target=output?path.join(output,method+'.json'):await file.path();
    if(output)await file.saveAs(target);
    const job=JSON.parse(readFileSync(target,'utf8'));
    assert.equal(job.report.mode,'MOCK');
    assert.equal(job.report.method,method);
    assert.equal(job.report.actual_method,method);
    assert.equal(job.trial_id,'T1031');
    assert.deepEqual(job.report.causes,['A02']);
    return job;
  };
  const wait=(id,text)=>page.locator(id).filter({hasText:text}).first().waitFor();
  const run=async text=>{
    await page.click('#diagnose');
    await page.waitForSelector('#download:enabled');
    await wait('#status',text);
  };
  await page.goto(origin+'/index.html');
  await page.getByText('更多',{exact:true}).first().click();
  await page.getByText('科研实验',{exact:true}).click();
  await wait('#task-rows','-lab');
  await page.goto(origin+'/monitor.html?trial_id=T1031&start_s=30&end_s=40');
  await page.waitForURL('**/evidence.html?*');
  await wait('#evidence-status','MOCK');
  await page.click('#more');
  await page.click('#previous');
  await page.selectOption('#point-filter','A2');
  await page.fill('#metric-filter','target_speech');
  await page.click('#window-form button.primary');
  await page.locator('#evidence-rows button').first().click();
  await wait('#evidence-detail','target_speech');
  await page.click('#open-analysis');
  await wait('#mode-label','T1031');
  assert.equal(await page.inputValue('#start'),'30');
  await page.selectOption('#axis','aligned');
  await page.waitForFunction(()=>[...document.querySelectorAll('video')].filter(v=>v.readyState>=1).length===3);
  await page.click('#play');
  await page.waitForFunction(()=>Number(document.querySelector('#clock').value)>30.2);
  await page.click('#play');
  await run('A1 → A2');
  await page.click('#analysis summary');
  await page.check('#mask [value=A2]');
  await run('A1 → A3');
  await page.uncheck('#mask [value=A2]');
  await page.selectOption('#method','e1_plan');
  assert.equal(await page.inputValue('#budget'),'2');
  await run('e1_plan');
  await wait('.causes','A02');
  await page.locator('#refs button').first().click();
  await wait('#result pre','evidence_id');
  await page.fill('#reviewer','mock_reviewer');
  for(const decision of ['confirm','reject','retest']){
    await page.selectOption('#decision',decision);
    const done=page.waitForResponse(r=>r.url().endsWith('/review')&&r.ok());
    await page.click('#submit-review');
    await done;
    await page.waitForSelector('#submit-review:enabled');
  }
  await page.reload();
  await wait('#review-state','3 次复核');
  const data=await download('e1_plan');
  assert.equal(data.report.query_count,2);
  assert.deepEqual(data.reviews.map(r=>r.decision),['confirm','reject','retest']);
  if(output || process.env.TEST_REAL_PYRCA==='1'){
    await page.selectOption('#method','e1_pyrca');
    assert.equal(await page.inputValue('#budget'),'3');
    await run('e1_pyrca');
    assert.equal(await page.locator('.posterior').count(),4);
    const {report}=await download('e1_pyrca');
    assert.equal(report.model_executed,true);
    assert.ok(!report.fallback);
    assert.equal(report.query_count,3);
    assert.ok(Math.abs(report.scores.A02-.882)<1e-12);
  }
  await page.selectOption('#method','agent');
  await run('回退');
  await page.selectOption('#kind','');
  await page.fill('#question','为什么人声缺失');
  await run('E1');
  for(const [tid,kind,end,text] of [['T1023','E2',40,'V2 → P2'],['T1022','E3',75,'P1 → P2'],
                                   ['T1021','E1',75,'adaptive'],['T1030','E3',75,'adaptive']]){
    await page.goto(origin+'/assistant.html?trial_id='+tid+'&start_s='+(end===75?0:30)+'&end_s='+end);
    await wait('#mode-label',tid);
    await page.selectOption('#kind',kind);
    await run(text);
    if(tid==='T1023'){
      await page.selectOption('#method','e2_intent');
      await run('e2_intent');
      await page.click('#analysis summary');
      await page.check('#mask [value=V0]');
      await run('e2_intent');
      await wait('#headline','节目意图未核实');
    }
    if(tid==='T1022'){
      for(const method of ['e3_window_1','e3_window_2']){
        await page.selectOption('#method',method);
        await run(method);
      }
      await page.selectOption('#method','adaptive');
      await page.click('#analysis summary');
      await page.check('#mask [value=P2]');
      await run('P1 → P3');
    }
    if(tid==='T1021'||tid==='T1030')await wait('#headline','未检出');
  }
  await page.goto(origin+'/evidence.html?trial_id=T999999');
  await wait('#evidence-status','不存在');
  assert.deepEqual(errors,[]);
});
