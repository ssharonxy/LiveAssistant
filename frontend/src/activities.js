// The overview and the planner use one Agent catalog. Only the last selection
// is browser-local. A tab always saves against its own loaded activity ID.
window.Activities=(()=>{
  'use strict';
  const key='liveassistant.activity';
  const selected=()=>{try{return sessionStorage.getItem(key)??localStorage.getItem(key)}catch{return null}};
  const remember=id=>{try{sessionStorage.setItem(key,id)}catch{/* URL still identifies the session */}};
  const label=a=>a.name+' · '+new Date(a.created_at).toLocaleDateString()+' · '+a.id.slice(0,8);
  async function api(body){
    const r=await window.agentRequest('activities',{method:body?(body.id?'PUT':'POST'):'GET',
      headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal:AbortSignal.timeout(10000)});
    if(!r.headers.get('Content-Type')?.includes('application/json'))
      throw Error('当前地址未提供活动和子网规划接口，请更新本机 Agent 并检查端口。');
    const data=await r.json().catch(()=>null);
    if(!r.ok)throw Error(data?.error||'读取活动失败，请重试');
    if(body?!data?.id:!Array.isArray(data?.items))throw Error('活动接口返回的数据无效，请更新 Agent。');
    return data;
  }
  return {api,label,remember,selected};
})();
