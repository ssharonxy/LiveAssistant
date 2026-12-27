window.Workspace=(()=>{
  const $=id=>document.getElementById(id);
  const esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const page=location.pathname.split('/').pop()||'index.html';
  const params=new URLSearchParams(location.search);
  const pages={
    field:{'index.html':'活动总览','devices.html':'设备管理','monitor.html':'直播监测','issues.html':'故障排查'},
    settings:{'network.html':'网络接入','collection.html':'采集管理','audit.html':'运行记录'},
    lab:{'experiments.html':'试验任务','evidence.html':'证据查询','assistant.html':'回放与诊断'}
  };
  const area=Object.keys(pages).find(k=>pages[k][page])||'field';
  const current=page==='topology.html'?'devices.html':page;
  const isPlanner=()=>['devices.html','topology.html'].includes(page)&&location.hash==='#ipam';
  const ui={esc,page,area,id:params.get('activity_id')||Activities.selected(),program:params.get('program_id')||'main',setActivity,url,api,start};
  function url(path,extra={}){
    const q=new URLSearchParams();
    if(ui.id)q.set('activity_id',ui.id);
    if(ui.program!=='main')q.set('program_id',ui.program);
    for(const [k,v] of Object.entries(extra))if(v!=null&&v!=='')q.set(k,v);
    return path+(q.size?'?'+q:'');
  }
  function api(path,body,method){
    if(!ui.id)throw Error('请选择本场活动');
    return agentJSON(path+(path.includes('?')?'&':'?')+new URLSearchParams({activity_id:ui.id,program_id:ui.program}),body,method);
  }
  function setActivity(a){
    ui.activity=a;ui.id=a?.id;
    if(a){
      Activities.remember(a.id);
      const here=new URL(location.href);here.searchParams.set('activity_id',a.id);history.replaceState(null,'',here);
    }
    nav();
  }
  function nav(){
    const home=()=>{try{const u=new URL(sessionStorage.getItem('field.return'),location.origin);if(u.origin===location.origin&&[...Object.keys(pages.field),'topology.html'].includes(u.pathname.slice(1)))return esc(u.pathname+u.search+u.hash)}catch{}return url('index.html')};
    const entry=(p,name)=>`<a href="${area==='lab'?p:url(p)}" ${p===current?'aria-current="page"':''}>${name}</a>`;
    $('shell').innerHTML=`<header><nav><a class="brand" href="${url('index.html')}">LiveAssistant</a>
      ${Object.entries(pages[area]).map(([p,name])=>entry(p,name)).join('')}
      <span class="spacer"></span>${area==='field'?entry('network.html','设置')+'<details><summary>更多</summary><a href="experiments.html">科研实验</a></details>':`<a href="${home()}">返回现场工作 →</a>`}</nav></header>
      <div class="spread page-title"><h1>${area==='settings'?'系统设置 / ':area==='lab'?'科研实验 / ':''}${page==='topology.html'?'连接关系':pages[area][page]}</h1>
      ${area==='lab'?'<b>独立试验 · 归档与模拟数据不计入现场</b>':`<div class="toolbar"><button class="plain" id="activity-menu">${esc(ui.activity?Activities.label(ui.activity):'选择或新建活动')} ▾</button>${ui.activity?'<button class="plain" id="rename">改名</button>':''}</div>`}</div>`;
    if($('activity-menu'))$('activity-menu').onclick=()=>isPlanner()?window.Planner.choose():choose();
    if($('rename'))$('rename').onclick=async()=>{
      const name=prompt('活动名称',ui.activity.name)?.trim();
      if(!name)return;
      try{setActivity(await Activities.api({id:ui.id,name}));if(isPlanner())$('ip-choose').textContent=Activities.label(ui.activity)}catch(e){alert(e.message)}
    };
    if($('ip-tabs')){
      $('ip-tabs').innerHTML=`<a href="${url('devices.html')}">设备清单</a><a href="${url('devices.html')}#ipam">IP 规划</a><a href="${url('topology.html')}">连接关系</a>`;
      $('ip-tabs').children[page==='topology.html'?2:isPlanner()?1:0].setAttribute('aria-current','true');
    }
    if(area==='field')try{sessionStorage.setItem('field.return',location.pathname+location.search+location.hash)}catch{}
  }
  async function choose(){
    const dialog=document.createElement('dialog');
    document.body.append(dialog);
    dialog.onclose=()=>dialog.remove();
    dialog.innerHTML=`<form><div class="spread"><h2>选择活动场次</h2><button type="button">取消</button></div>
      <input id="query" aria-label="搜索活动" placeholder="搜索活动名称或编号"><div id="choices"></div>
      <label>或新建活动<input id="new-name" maxlength="60" placeholder="输入活动名称与场次"></label>
      <p role="alert"></p><button class="primary">确认进入</button></form>`;
    dialog.querySelector('button').onclick=()=>dialog.close();
    dialog.showModal();
    const error=dialog.querySelector('[role=alert]');
    try{
      const {items}=await Activities.api();
      $('choices').innerHTML=items.map(a=>`<label><input type="radio" name="choice" value="${a.id}" ${a.id===ui.id?'checked':''}> ${esc(Activities.label(a))}</label>`).join('');
      $('query').oninput=()=>{for(const l of $('choices').children){l.hidden=!l.textContent.includes($('query').value);if(l.hidden)l.firstChild.checked=false}};
      dialog.querySelector('form').onsubmit=async e=>{
        e.preventDefault();
        const button=e.target.querySelector('.primary');button.disabled=true;
        try{
          const name=$('new-name').value.trim();
          const id=name?(await Activities.api({name})).id:new FormData(e.target).get('choice');
          if(!id)throw Error('请选择或新建活动');
          await agentJSON('ipam/inventory?activity_id='+encodeURIComponent(id));
          location.href=page+'?activity_id='+id;
        }catch(e){error.textContent=e.message;button.disabled=false}
      };
    }catch(e){error.textContent=e.message}
  }
  async function start(){
    nav();
    if(area==='lab'||isPlanner())return;
    const msg=$('notice');
    try{
      const {items}=await Activities.api();
      if(isPlanner())return;
      const a=items.find(x=>x.id===ui.id);
      setActivity(a);
      if(!a&&area==='field'){
        msg.innerHTML='<div class="card"><h2>从一场活动开始</h2><p>选择已保存的场次，或新建活动后登记设备。</p><button class="primary">选择或新建活动</button></div>';
        msg.querySelector('button').onclick=choose;return;
      }
      msg.replaceChildren();
      if(page==='devices.html')await Inventory.mount();
      else if(page==='topology.html')await window.Connections.mount();
      else if(area==='field')await window.Field.mount();
      else if(page==='collection.html'&&a)await window.Bindings.mount();
      else if(page==='audit.html')await window.Records.mount();
    }catch(e){
      msg.innerHTML=`<p role="alert">${esc(e.message)}</p><button>重新连接</button>`;
      msg.querySelector('button').onclick=start;
    }
  }
  document.addEventListener('DOMContentLoaded',()=>{
    ui.ready=true;
    if(page==='devices.html'&&location.hash==='#live')return location.replace(url('collection.html'));
    if(page==='monitor.html'&&params.has('trial_id'))return location.replace('evidence.html'+location.search);
    start();
  });
  return ui;
})();
