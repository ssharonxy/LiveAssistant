window.Connections={async mount(){
  const {api,url,esc,program}=Workspace;
  const root=document.getElementById('inventory');
  const $=id=>document.getElementById(id);
  const params=new URLSearchParams(location.search);
  const {devices,revision,links,programs,graphs}=await api('ipam/links');
  const port=params.get('port'),device=params.get('device')||port?.split(':')[0];
  const historical=params.get('at');
  const now=historical?Date.parse(historical):Date.now();
  const labels=new Map(devices.flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,d.name+' / '+j.port_id])));
  const options=[...labels].map(([k,v])=>`<option value="${esc(k)}">${esc(v)} · ${esc(k)}</option>`).join('');
  const kind={network:'网络',audio:'音频',video:'视频'};
  root.innerHTML=`<div class="toolbar"><select id="program" aria-label="节目">${programs.map(p=>`<option value="${p.program_id}">${esc(p.name)}</option>`).join('')}</select>
    <button id="signal">信号路径</button><button id="network-links">网络连接</button><a class="button" href="${url('topology.html')}#ipam">按子网</a>
    <label><input type="checkbox" id="verified"> 仅看已核实</label>
    ${device?'<label><input type="checkbox" id="all"> 展开全场</label>':''}
    ${historical?'<a href="'+url('topology.html')+'">返回当前路径</a>':'<button id="add-link" class="primary">补充连接</button>'}</div>
    <p>${historical?'历史时间 '+esc(new Date(now).toLocaleString()):'当前路径'} ${port?esc(labels.get(port)):''}</p>
    <div id="paths"></div><div id="collected"></div><dialog id="link-dialog"><form>
    <h2>补充连接</h2><div class="fields"><label>从<select name="from" required>${options}</select></label><label>到<select name="to" required>${options}</select></label>
    <label>类型<select name="kind"><option value="video">视频</option><option value="audio">音频</option><option value="network">网络</option></select></label>
    <label>角色<input name="role" value="主" required></label><label>生效时间<input name="start" type="datetime-local" required></label></div>
    <label>依据<input name="evidence" required></label><p role="alert"></p>
    <div class="toolbar"><button class="primary">保存待核实关系</button><button type="button" id="cancel-link">取消</button></div></form></dialog>`;
  $('program').value=program;
  $('program').onchange=e=>location.href=url('topology.html',{program_id:e.target.value});
  async function change(action,link){
    await api('ipam/links',{base_revision:revision,action,link},'PUT');
    $('link-dialog').close();await window.Connections.mount();
  }
  if($('add-link'))$('add-link').onclick=()=>{
    if(labels.size<2)return alert('请先登记两个接口，无 IP 的信号口也可以登记。');
    const form=$('link-dialog').querySelector('form');
    const start=new Date();
    form.elements.start.value=new Date(start-start.getTimezoneOffset()*60000).toISOString().slice(0,16);
    if(port)form.elements.from.value=port;
    form.onsubmit=async e=>{
      e.preventDefault();
      const l=Object.fromEntries(new FormData(form));
      try{if(l.from===l.to)throw Error('请选择不同的两个接口');await change('add',{...l,start:new Date(l.start).toISOString(),program_id:program})}
      catch(e){form.querySelector('[role=alert]').textContent=e.message}
    };
    $('cancel-link').onclick=()=>$('link-dialog').close();
    $('link-dialog').showModal();
  };
  let network=false;
  function draw(){
    const rows=links.filter(l=>l.program_id===program&&(!historical||Date.parse(l.recorded_at)<=now)&&Date.parse(l.start)<=now&&(!l.end||Date.parse(l.end)>now)
      &&(!device||$('all')?.checked||[l.from,l.to].some(k=>k.split(':')[0]===device))
      &&(network===(l.kind==='network')));
    $('paths').innerHTML=rows.map(l=>{
      const verified=l.confirmed_at&&Date.parse(l.confirmed_at)<=now;
      if(!verified&&$('verified').checked)return '';
      return `<article class="card spread" style="border-style:${verified?'solid':'dashed'}"><div><b>${esc(labels.get(l.from))} ${verified?'→':'⇢ ?'} ${esc(labels.get(l.to))}</b>
        <p>${kind[l.kind]} · ${esc(l.role)} · ${esc(l.evidence)} · ${esc(new Date(l.start).toLocaleString())} 起</p>
        <small>${verified?'已核实 · '+esc(l.confirmed_by)+' · '+new Date(l.confirmed_at).toLocaleString():'待核实'} · ${esc(l.id)}</small></div>
        ${historical?'':`<div>${!verified?'<button data-confirm="'+l.id+'">现场确认</button>':''} <button data-end="${l.id}">结束连接</button></div>`}</article>`;
    }).join('')||`<p class="card">${historical?'当时路径未知':'尚无符合条件的连接。地址分组不能证明实际接线。'}</p>`;
    $('signal').className=network?'':'primary';$('network-links').className=network?'primary':'';
    $('collected').innerHTML=historical?'':graphs.map(g=>`<details class="card"><summary>采集登记 · ${esc(g.collector_id)} / ${esc(g.graph_rev)}</summary>${g.edges.map(l=>`<p>${esc(l.from)} ${l.verified?'→':'⇢ ?'} ${esc(l.to)} · ${esc(l.kind)}</p>`).join('')}</details>`).join('');
  }
  $('paths').onclick=async e=>{
    const d=e.target.dataset;
    try{
      if(d.confirm){const by=prompt('核实人')?.trim();if(by)await change('confirm',{id:d.confirm,confirmed_by:by})}
      if(d.end&&confirm('结束当前连接并保留历史？'))await change('end',{id:d.end});
    }catch(e){alert(e.message)}
  };
  $('signal').onclick=()=>{network=false;draw()};$('network-links').onclick=()=>{network=true;draw()};
  if($('all'))$('all').onchange=draw;$('verified').onchange=draw;draw();
}};
