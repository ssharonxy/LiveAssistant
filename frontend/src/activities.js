// The overview and the planner use one Agent catalog. Only the last selection
// is browser-local. A tab always saves against its own loaded activity ID.
window.Activities=(()=>{
  'use strict';
  const key='liveassistant.activity';
  const selected=()=>{try{return localStorage.getItem(key)}catch{return null}};
  const remember=id=>{try{localStorage.setItem(key,id)}catch{/* URL still identifies the session */}};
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
  const home=document.getElementById('activity-home');
  async function overview(){
    const {items}=await api();
    home.innerHTML='<label>活动场次　<select class="field" aria-label="活动场次"></select></label><button>新建活动</button><button>改名</button><a class="field">子网规划 →</a>';
    const menu=home.querySelector('select'),[create,rename]=home.querySelectorAll('button');
    menu.style.maxWidth='100%';
    menu.add(new Option('请选择已保存的活动',''));
    for(const a of items)menu.add(new Option(label(a),a.id));
    menu.value=selected()||'';
    menu.onchange=()=>{
      remember(menu.value);
      rename.disabled=!menu.value;
      home.querySelector('a').href='devices.html'+(menu.value?'?activity_id='+menu.value:'')+'#ipam';
    };
    menu.onchange();
    async function edit(id){
      const name=prompt('活动名称（建议包含场次）',items.find(a=>a.id===id)?.name||'')?.trim();
      if(!name)return;
      try{remember((await api({id,name})).id);await overview();}catch(e){alert(e.message)}
    }
    create.onclick=()=>edit('');
    rename.onclick=()=>edit(menu.value);
  }
  if(home)overview().catch(e=>{home.textContent=e.message});
  return {api,label,remember,selected};
})();
