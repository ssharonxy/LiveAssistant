window.Bindings={async mount(){
  const {api,esc,url,program}=Workspace,$=id=>document.getElementById(id);
  const data=await api('ipam/links?settings=1');
  const {revision,programs,devices,bindings,agents}=data;
  const options=rows=>rows.map(([id,v])=>`<option value="${esc(id)}">${esc(v)}</option>`).join('');
  const stages={production:'导播输出',encoding:'编码发送',return:'观众返看'};
  const ports=devices.flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,d.name+' / '+j.port_id+' · '+d.device_id]));
  const sources=(agents||[]).flatMap(a=>a.sources.map(s=>({a,s})));
  const available=sources.filter(({a,s})=>s.verified&&s.adapter!=='file'&&Date.parse(a.authorized_until)>Date.now());
  const describe=({a,s})=>[a.trial_id,a.session_id,a.collector_id,s.source_id,a.graph_rev,s.adapter].join(' / ');
  $('bindings').innerHTML=`<div class="card"><div class="spread"><h2>本场节目与来源</h2><a href="${url('monitor.html')}">返回直播监测</a></div>
    <p>绑定仅作用于当前活动和节目。清除绑定不会停止本机任务。仅可选已授权的 LIVE 现场来源。</p>
    <div class="toolbar"><select id="program" aria-label="节目">${options(programs.map(p=>[p.program_id,p.name]))}</select>
    <button id="add-program">新增节目</button></div>
    <form id="bind"><div class="fields">
      <label>节目环节<select name="stage">${options(Object.entries(stages))}</select></label>
      <label>设备 / 接口<select name="port" required>${options(ports)}</select></label>
      <label>任务 / 会话 / 实例 / 来源 / 路径<select name="source" required>${options(available.map((v,i)=>[i,describe(v)]))}</select></label>
      <label>预期发送网卡（可选）<input name="expected" placeholder="例如 en0"></label>
    </div><button class="primary" ${!ports.length||!available.length?'disabled':''}>核实并绑定</button>
    ${available.length?'':'尚无可绑定来源。请检查本机任务用途、来源核验及授权有效期。'}</form>
    <p role="alert" id="binding-error"></p>
    ${bindings.map((b,i)=>b.program_id===program?`<div class="spread"><span>${esc(ports.find(([k])=>k===b.port)?.[1])} · ${stages[b.stage]} · ${esc([b.trial_id,b.session_id,b.collector_id,b.source_id,b.graph_rev,b.expected_interface].join(' / '))}
      <small>有效至 ${new Date(b.until).toLocaleString()}</small></span><button data-unbind="${i}">解除绑定</button></div>`:'').join('')}</div>
    <div class="card"><h2>本机现场采集明细</h2><div id="source-info"></div></div>`;
  $('program').value=program;
  $('program').onchange=e=>location.href=url('collection.html',{program_id:e.target.value});
  const target=new URLSearchParams(location.search).get('port');
  if(target)$('bind').elements.port.value=target;
  async function save(action,fields){
    try{
      await api('ipam/links',{action,base_revision:revision,...fields},'PUT');
      location.href=url('collection.html',{program_id:fields.program?.program_id||program});
    }catch(e){$('binding-error').textContent=e.message}
  }
  $('add-program').onclick=()=>{
    const name=prompt('节目名称')?.trim();
    if(name)save('program',{program:{name,program_id:'pg-'+crypto.randomUUID()}});
  };
  $('bind').onsubmit=e=>{
    e.preventDefault();
    const {stage,port,expected,source}=Object.fromEntries(new FormData(e.target));
    const {a,s}=available[source];
    save('bind',{binding:{stage,port,expected_interface:expected.trim(),program_id:program,session_id:a.session_id,trial_id:a.trial_id,collector_id:a.collector_id,graph_rev:a.graph_rev,source_id:s.source_id}});
  };
  for(const btn of document.querySelectorAll('[data-unbind]'))btn.onclick=()=>save('unbind',{binding:bindings[btn.dataset.unbind]});
  async function refresh(list){
    try{
      const items=list??(await api('ipam/links?settings=1')).agents;
      $('source-info').innerHTML=(items||[]).map(a=>`<h3>${esc(a.trial_id)} / ${esc(a.collector_id)} · ${esc(a.phase)} · 心跳 ${a.heartbeat.startsWith('0001')?'—':new Date(a.heartbeat).toLocaleTimeString()}</h3>
        ${a.sources.map(s=>window.deviceReading(a,s)||`<p>${esc(s.source_id)} · ${esc(s.adapter)} · ${esc(s.boundary)} · ${s.verified?'已核实':'未核实'} · ${esc(s.latest.validity)} · 失败 ${s.failed_samples} · 漏采 ${s.missed_intervals} · ${esc(JSON.stringify(s.latest.missing||{}))}</p>`).join('')}`).join('')||'暂无现场采集实例';
    }catch(e){$('source-info').textContent=e.message}
    timer=setTimeout(refresh,4000);
  }
  let timer;refresh(agents);window.addEventListener('pagehide',()=>clearTimeout(timer));
}};
