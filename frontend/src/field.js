window.Field=(()=>{
  const $=id=>document.getElementById(id);
  const {api,esc,url,page,program}=Workspace;
  const query=new URLSearchParams(location.search);
  const stages={production:'导播输出',encoding:'编码发送',return:'观众返看'};
  const monitor=page==='monitor.html',issues=page==='issues.html';
  const time=t=>t?new Date(t).toLocaleString():'未取得';
  const badge=s=>`<span class="badge" data-state="${esc(s)}">${esc(s)}</span>`;
  const meta=f=>`<details data-evidence="${esc(f.issue_id)}"><summary>查看依据</summary>网口 ${esc(f.port)} · ${esc(f.source||'尚无来源')} · ${time(f.observed_at)}
      ${f.stage==='address'?' · 人工核对 8 小时内有效':''}
      ${f.values?'<pre>'+esc(JSON.stringify(f.values,null,2))+'</pre>':''}</details>`;
  const identity=f=>({issue:f.issue_id,device:f.device_id,port:f.port});
  const link=(f,data)=>url('issues.html',{...identity(f),version:data.version,at:data.at});
  const action=f=>f.stage==='address'?`<a href="${url('devices.html',{port:f.port})}">核对地址</a>`:`<a href="${url('collection.html',{port:f.port})}">核实采集来源</a>`;
  let timer,stopped=false;
  function cards(data){
    return `<div class="grid">${Object.entries(stages).map(([stage,title])=>{
      const list=data.findings.filter(f=>f.stage===stage),first=list[0];
      return `<article class="card"><h3>${title}</h3>${badge(first?.status||'待核实')}
        ${list.map(f=>`<p><b>${esc(f.name)}</b> · ${esc(f.reason)}</p><small>最近记录 ${time(f.observed_at)}</small>
          ${meta(f)}${f.status!=='检查正常'?`<a href="${link(f,data)}">去排查 →</a>`:''}`).join('')||`<p>尚无本场现场记录</p><a href="${url('collection.html')}">查看缺少的来源</a>`}</article>`;
    }).join('')}</div>`;
  }
  function overview(data){
    const n=data.devices.length;
    const active=data.findings.some(f=>f.stage==='encoding'&&f.values?.outputActive===true);
    const title=!n?'本场暂无设备':active?'节目发送中':data.counts['需处理']?`开播前还有 ${data.counts['需处理']} 台设备需处理`:!data.version?'准备本场设备':'开播前核对';
    const stats={'本场设备':n};
    for(const k of ['检查正常','需处理','待核实','未纳入'])if(k!=='未纳入'||data.counts[k])stats[k]=data.counts[k];
    const dest=!n?url('devices.html'):active?url('monitor.html'):!data.version||data.unplanned?url('devices.html')+'#ipam':'';
    return `<div class="spread"><h2>${title}</h2>${dest?`<a class="button primary" href="${dest}">${!n?'添加设备':active?'查看直播监测':'规划设备 IP'}</a>`:''}</div>
      <p>待规划 ${data.unplanned} 个网口 · 待核对 ${data.unverified} 个网口 · 仅汇总本节目已登记的适用项目</p>
      <div class="grid">${Object.entries(stats).map(([k,v])=>`<a class="card spread" href="${url('devices.html',{status:k==='本场设备'?'':k})}">${k} <strong class="count" data-count="${k}">${v} 台</strong></a>`).join('')}</div>`;
  }
  function problems(data){
    const filter=query.get('device');
    const selected=query.get('issue');
    const at=query.get('at')||data.at;
    const listed=new Set();
    const rows=data.findings.filter(f=>{
      if(f.status==='检查正常')return false;
      if(issues)return !filter||f.device_id===filter;
      if(listed.has(f.device_id))return false;
      listed.add(f.device_id);
      return true;
    });
    const focus=data.findings.find(f=>f.issue_id===selected);
    const history=[...(data.history||[])].reverse();
    const detail=issues&&focus?`<article class="card"><div class="spread"><h2>${esc(focus.name)} · ${esc(focus.port)}</h2>${badge(focus.status)}</div>
      <p>${esc(focus.reason)}</p><p class="advice">${esc(focus.advice)}</p>${meta(focus)}
      <div class="toolbar">${action(focus)}<a href="${url('topology.html',{port:focus.port,at})}">查看当时连接</a>
      <button class="primary" id="recheck">重新检查此网口</button><button id="review">记录处理</button></div>
      <small>定位时间 ${esc(time(at))} · 当前读数 ${time(data.at)}。没有已核实的归档对应关系时，不自动定位回放。</small></article>`:'';
    const table=rows.length?`<div class="sheet"><table><thead><tr><th>状态</th><th>设备 / 网口</th><th>检查结果</th><th>下一步</th></tr></thead><tbody>
      ${rows.map(f=>`<tr><td>${badge(f.status)}</td><td>${esc(f.name)} ${f.critical?' · 关键':''}<small>${esc(f.port.split(':').at(-1))}</small></td>
      <td>${esc(f.reason)}</td><td><a href="${link(f,data)}">查看问题 →</a> ${action(f)}</td></tr>`).join('')}</tbody></table></div>`:
      '<p class="card">当前范围暂无待处理项。缺少节目环节记录时，请到直播监测查看覆盖情况。</p>';
    if(!issues)return rows.length?table:'';
    const logs=history.map(r=>{
      if(r.action==='处理记录'){
        if(selected&&r.issue_id!==selected)return '';
        return `<p>人工记录 · ${time(r.at)} · ${esc(r.author)} · ${esc(r.issue_id)} · ${esc(r.note)}</p>`;
      }
      const items=r.results.filter(f=>!selected||f.issue_id===selected);
      return items.length?`<details><summary>${time(r.at)} · v${r.version} · ${esc(r.note)}</summary>
        ${items.map(f=>`<p>${badge(f.status)} ${esc(f.name)} · ${esc(f.port)} · ${esc(f.reason)}
          <a href="${url('issues.html',{...identity(f),at:r.at,check_id:r.id})}">定位</a></p>${meta(f)}`).join('')}</details>`:'';
    }).join('');
    return `${filter?`<p><a href="${url('issues.html')}">← 全部问题</a></p>`:''}${detail}${table}
      <div class="card"><h2>检查与处理记录</h2><p>人工记录与检测结论分别显示，证据过期仍须复查。</p>${logs||'尚未记录检查。'}</div>
      <dialog id="review-dialog"><form><h2>记录处理</h2><label>操作人<input name="author" required maxlength="60"></label>
        <label>处理说明<textarea name="note" required maxlength="600"></textarea></label><p role="alert"></p>
        <div class="toolbar"><button class="primary">保存处理记录</button><button type="button" id="cancel">取消</button></div></form></dialog>`;
  }
  function draw(data){
    const programName=data.programs.find(p=>p.program_id===program)?.name;
    $('field-toolbar').innerHTML=`<div class="spread"><div class="toolbar">
      <select id="program" aria-label="节目">${data.programs.map(p=>`<option value="${p.program_id}">${esc(p.name)}</option>`).join('')}</select>
      <span>${data.version?'确认版 v'+data.version:'未确认规划'} · ${data.last_check?'最近检查 '+time(data.last_check.at):'未检查'}</span>
      ${monitor?'现场记录 · '+time(data.at):''}</div>
      <div class="toolbar"><a href="${url('topology.html')}">连接关系</a>${!monitor?`<a href="${url('monitor.html')}">直播监测</a>`:''}
      ${data.findings.length?`<button id="check" class="primary">${data.last_check?'重新检查':'开播前检查'}</button>`:''}</div></div>`;
    $('program').value=program;
    $('program').onchange=e=>location.href=url(page,{program_id:e.target.value});
    const open=new Set([...document.querySelectorAll('[data-evidence][open]')].map(el=>el.dataset.evidence));
    $('field').innerHTML=monitor?`<h2>${esc(programName)}</h2>${cards(data)}<p>仅显示本场已绑定来源。网卡总流量不能代表节目码率，单点异常不能证明观众端受影响。</p>`:
      (issues?'':overview(data))+problems(data);
    for(const el of document.querySelectorAll('[data-evidence]'))el.open=open.has(el.dataset.evidence);
    const base={base_revision:data.revision,version:data.version};
    async function check(keys){
      clearTimeout(timer);
      try{
        const result=await api('field/checks',{...base,port_keys:keys});
        await mount();
        $('notice').textContent='已检查 · '+result.last_check.note+'。仅使用已有记录。';
      }catch(e){
        $('notice').textContent=e.message;
        if(monitor){$('field').textContent='待核实 · 检查失败，正在重试读取现场记录';timer=setTimeout(mount,3000)}
      }
    }
    if($('check'))$('check').onclick=()=>check();
    const selected=query.get('issue');
    const f=data.findings.find(x=>x.issue_id===selected);
    if($('recheck'))$('recheck').onclick=()=>check([f.port]);
    if($('review')){
      const dlg=$('review-dialog'),form=dlg.querySelector('form');
      $('review').onclick=()=>dlg.showModal();$('cancel').onclick=()=>dlg.close();
      form.onsubmit=async e=>{
        e.preventDefault();
        const values=Object.fromEntries(new FormData(form));
        try{
          let anchor=[...(data.history||[])].reverse().find(r=>r.version===data.version&&r.results?.some(x=>x.issue_id===selected&&x.status!=='检查正常'));
          if(!anchor)anchor=(await api('field/checks',{...base,port_keys:[f.port]})).last_check;
          await api('field/reviews',{...base,...values,issue_id:selected,check_id:anchor.id});
          dlg.close();await mount();
        }catch(e){form.querySelector('[role=alert]').textContent=e.message}
      };
    }
  }
  let seq=0;
  async function mount(){
    const current=++seq;clearTimeout(timer);
    try{
      const id=query.get('check_id');
      const data=await api(issues?'field/issues'+(id?'?check_id='+encodeURIComponent(id):''):'field/summary');
      if(stopped||seq!==current)return;
      $('notice').textContent='';
      draw(data);
    }catch(e){
      if(seq!==current)return;
      $('field-toolbar').replaceChildren();$('field').replaceChildren();
      $('notice').textContent='待核实 · '+e.message;
      if(!monitor)throw e;
    }finally{if(monitor&&!stopped&&seq===current)timer=setTimeout(mount,3000)}
  }
  window.addEventListener('pagehide',()=>{stopped=true;clearTimeout(timer)});
  window.addEventListener('pageshow',e=>{if(e.persisted){stopped=false;mount()}});
  return {mount};
})();
