const test=require('node:test');
const assert=require('node:assert/strict');
const render=require('../src/device-readings.js');
const now=Date.parse('2026-12-30T12:00:00Z');
const agent={phase:'running',authorized_until:new Date(now+10000).toISOString()};
function source(){
  return {adapter:'hyperdeck',point_id:'P1',source_id:'deck',verified:true,interval_s:5,
    latest:{validity:'valid',observed_at:new Date(now).toISOString(),values:{recording:false,uptime:0},
      details:{model:'<unsafe>',token:'not-visible'},missing:{playing:'unavailable'}}};
}
test('field status renders only escaped, whitelisted, current measurements',()=>{
  const s=source(),html=render(agent,s,now);
  assert.match(html,/&lt;unsafe&gt;/);
  assert.doesNotMatch(html,/not-visible|<unsafe>/);
  assert.match(html,/录制中 <b>否/);
  assert.match(html,/运行秒数 <b>0/);
  assert.match(html,/回放中 <b>未知/);
  assert.equal(render(agent,{...s,adapter:'network'},now),'');
});
test('expired, inactive, stale, unverified and failed sources hide readings',()=>{
  const s=source();
  for(const row of [render(agent,s,now+11000),render({...agent,phase:'sealed'},s,now),
      render(agent,{...s,verified:false},now),render(agent,{...s,interval_s:1},now+5000),
      render(agent,{...s,latest:{...s.latest,validity:'unavailable'}},now)]){
    assert.doesNotMatch(row,/unsafe|录制中/);
    assert.match(row,/过期|待核实|未在采集|无法读取/);
  }
});
