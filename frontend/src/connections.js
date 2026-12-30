window.Connections={async mount(state={}){
  const {api,url,esc,program}=Workspace;
  const $=id=>document.getElementById(id);
  const params=new URLSearchParams(location.search);
  const {devices,revision,links,programs,graphs}=await api('ipam/links');
  if(location.hash==='#ipam')return;
  const port=params.get('port'),device=params.get('device')||port?.split(':')[0];
  const historical=params.get('at'),at=historical?Date.parse(historical):Date.now();
  const byID=new Map(devices.map(d=>[d.device_id,d]));
  const ports=new Map(devices.flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,
    {label:d.name+' / '+j.port_id,type:Interfaces.type(j),device:d.device_id}])));
  const label=k=>ports.get(k)?.label||k;
  const kind={network:'网络',audio:'音频',video:'视频',management:'管理'};
  const active=links.filter(l=>l.program_id===program&&(!historical||Date.parse(l.recorded_at)<=at)
    &&Date.parse(l.start)<=at&&(!l.end||Date.parse(l.end)>at)).map(l=>({
      ...l,a:l.from.split(':')[0],b:l.to.split(':')[0],verified:!!l.confirmed_at&&Date.parse(l.confirmed_at)<=at,
      title:label(l.from)+(l.kind==='network'?' — ':' → ')+label(l.to)
    }));
  const related=l=>!device||(port?[l.from,l.to].includes(port):[l.a,l.b].includes(device));
  const scope=active.filter(related);
  let network=state.network??(params.has('view')?params.get('view')==='network':
    ports.get(port)?.type==='network'||(!scope.some(l=>l.kind!=='network')&&scope.some(l=>l.kind==='network')));
  $('inventory').innerHTML=`<div class="toolbar">
    <button id="signal">信号路径</button><button id="network-links">网络连接</button>
    <a class="button" href="${url('topology.html')}#ipam">按子网</a>
    <select id="program" aria-label="节目">${programs.map(p=>`<option value="${esc(p.program_id)}">${esc(p.name)}</option>`).join('')}</select>
    <select id="medium" aria-label="信号类型"><option value="">全部信号</option><option value="video">仅视频</option><option value="audio">仅音频</option></select>
    <label><input type="checkbox" id="verified"> 仅看已核实</label>
    ${device?`<label><input type="checkbox" id="all"> 展开全场</label>`:''}
    <span class="spacer"></span>
    ${historical?'<a href="'+url('topology.html')+'">返回当前路径</a>':'<button id="add-link" class="primary">补充连接</button>'}</div>
    ${historical||device?`<p>${historical?'历史只读 · '+esc(new Date(at).toLocaleString()):''} ${esc(port?label(port):byID.get(device)?.name||device)}</p>`:''}
    <div id="paths"></div><div id="collected"></div>
    <dialog id="line-info" aria-labelledby="line-title"></dialog>
    <dialog id="link-dialog"><form>
    <h2>补充连接</h2><div class="fields"><label>类型<select name="kind"><option value="video">视频</option><option value="audio">音频</option><option value="network">网络</option></select></label>
    <label>从<select name="from" required></select></label><label>到<select name="to" required></select></label></div>
    <small id="port-hint"></small>
    <div class="fields"><label>角色<input name="role" value="主" required></label><label>生效时间<input name="start" type="datetime-local" required></label></div>
    <label>依据<input name="evidence" required></label><p role="alert"></p>
    <div class="toolbar"><button class="primary">保存待核实关系</button><button type="button" id="cancel-link">取消</button></div></form></dialog>`;
  $('program').value=program;
  $('program').onchange=e=>location.href=url('topology.html',{program_id:e.target.value,view:network?'network':'signal',device,port,at:historical});
  $('verified').checked=!!state.verified;
  if($('all'))$('all').checked=!!state.all;
  $('medium').value=state.medium||'';
  async function change(action,link){
    const result=await api('ipam/links',{base_revision:revision,action,link},'PUT');
    const added=action==='add';
    const selected=added?result.links.at(-1):link;
    if(added)rememberView(link.kind==='network');
    await window.Connections.mount({
      network:added?link.kind==='network':network,
      medium:added&&link.kind!=='network'&&$('medium').value?link.kind:$('medium').value,
      verified:!added&&$('verified').checked,
      all:$('all')?.checked||added&&device&&!(port?[link.from,link.to].includes(port):[link.from,link.to].some(k=>ports.get(k).device===device)),
      selected:action==='end'?null:selected.id
    });
  }
  if($('add-link'))$('add-link').onclick=()=>{
    const dlg=$('link-dialog'),form=dlg.querySelector('form'),fields=form.elements;
    const start=new Date();
    form.reset();
    fields.start.value=new Date(start-start.getTimezoneOffset()*60000).toISOString().slice(0,16);
    fields.kind.value=network?'network':$('medium').value||(ports.get(port)?.type==='audio'?'audio':'video');
    function choices(){
      const type=fields.kind.value;
      const valid=[...ports].filter(([,p])=>Interfaces.accepts(p.type,type));
      const options=valid.map(([k,p])=>`<option value="${esc(k)}">${esc(p.label)} · ${esc(p.device)}</option>`).join('');
      fields.from.innerHTML=fields.to.innerHTML=options;
      const first=valid.find(([k,p])=>port?k===port:p.device===device)||valid[0];
      if(first)fields.from.value=first[0];
      const to=valid.find(([,p])=>p.device!==first[1].device)||valid.find(([k])=>k!==first[0]);
      if(to)fields.to.value=to[0];
      form.querySelector('.primary').disabled=valid.length<2;
      form.querySelector('[role=alert]').textContent='';
      $('port-hint').textContent=valid.length<2?'请先在设备清单登记至少两个可用的'+kind[type]+'接口。':
        type==='network'?'可选仅接线的网络接口。网络连线不区分方向。':'按信号方向选择输出端和输入端。';
    }
    fields.kind.onchange=choices;choices();
    form.onsubmit=async e=>{
      e.preventDefault();
      const l=Object.fromEntries(new FormData(form));
      try{
        if(l.from===l.to)throw Error('请选择不同的两个接口');
        await change('add',{...l,start:new Date(l.start).toISOString(),program_id:program});
      }catch(e){form.querySelector('[role=alert]').textContent=e.message}
    };
    $('cancel-link').onclick=()=>dlg.close();
    dlg.showModal();
  };
  function describe(id,rows){
    const d=byID.get(id);
    if(!d)return {name:id,sub:'采集来源'};
    const jacks=(d.ports||[]).filter(j=>network&&j.observed_ip&&!historical&&rows.some(r=>[r.from,r.to].includes(id+':'+j.port_id)));
    const sub=jacks.length?jacks[0].observed_ip+(jacks.length>1?' +'+(jacks.length-1):''):
      [d.name===id?d.use:id,rows.length+' 条连接'].join(' · ');
    return {name:d.name,sub};
  }
  function detail(rows,id,collector=false){
    const dlg=$('line-info'),d=collector?null:byID.get(id);
    const ips=network&&!historical?d?.ports?.filter(j=>j.observed_ip).map(j=>j.port_id+' '+j.observed_ip+' · '+j.source):[];
    dlg.innerHTML=`<div class="spread"><h2 id="line-title">${esc(d?.name||id||'连接详情')} · ${rows.length} 条</h2><button>关闭</button></div>
      ${d?`<p>${esc([d.device_id,d.model,...ips].filter(Boolean).join(' · '))}</p>`:''}
      ${rows.map(l=>`<article><b>${esc(l.title)}</b>
      <p>${kind[l.kind]} · ${esc(l.role)}${collector?'':' · '+esc(l.evidence)+' · '+new Date(l.start).toLocaleString()+' 起'}</p>
      <div class="spread"><small>${l.verified?'已核实'+(collector?'':' · '+esc(l.confirmed_by)+' · '+new Date(l.confirmed_at).toLocaleString()):'待核实'} ${esc(l.id)}</small>
      ${historical||collector?'':`<div>${!l.verified?'<button data-confirm="'+esc(l.id)+'">现场确认</button>':''} <button data-end="${esc(l.id)}">结束连接</button></div>`}</div></article>`).join('')}`;
    dlg.querySelector('button').onclick=()=>dlg.close();
    dlg.showModal();dlg.scrollTop=0;
  }
  $('line-info').onclick=async e=>{
    const d=e.target.dataset;
    try{
      if(d.confirm){const by=prompt('核实人')?.trim();if(by)await change('confirm',{id:d.confirm,confirmed_by:by})}
      if(d.end&&confirm('结束当前连接并保留历史？'))await change('end',{id:d.end});
    }catch(e){alert(e.message)}
  };
  function draw(){
    const medium=network?'':$('medium').value;
    const only=$('verified').checked;
    const rows=active.filter(l=>($('all')?.checked||related(l))&&network===(l.kind==='network')&&(!medium||l.kind===medium)&&(!only||l.verified));
    const ids=new Set(rows.flatMap(l=>[l.a,l.b]));
    $('signal').className=network?'':'primary';$('network-links').className=network?'primary':'';
    $('signal').setAttribute('aria-pressed',!network);$('network-links').setAttribute('aria-pressed',network);
    $('medium').hidden=network;
    $('paths').innerHTML=`<section class="card chart">
      <div class="spread chart-head"><h2>${network?'网络连接':'信号路径'}拓扑图</h2>
      <span class="muted">${ids.size} 台设备 · ${rows.length} 条连接 · ${rows.filter(l=>!l.verified).length} 条待核实</span>
      <span class="spacer"></span>${rows.length?`<div class="zoom"><button id="minus" aria-label="缩小">−</button><button id="fit">适应宽度</button><button id="plus" aria-label="放大">＋</button></div>`:''}</div>
      ${rows.length?`<div class="chart-key">
      ${network?'<span class="net">网络接线</span>':'<span class="video">视频</span><span class="audio">音频</span>箭头指向接收端'}
      <span>已核实</span><span class="pending">待核实</span>点击设备或连线查看接口和依据<span class="pan-tip">可横向滑动查看全图</span></div>
      <div id="wiring" class="drawing"></div>`:`<p>${historical?'当时路径未知':'尚无符合条件的连接。请检查筛选条件或补充连接。'}</p>`}
      </section>`;
    if(rows.length){
      const box=$('wiring');
      const width=Topology.render(box,rows,network,describe,detail);
      const svg=box.querySelector('svg');
      const zoom=k=>{svg.style.width=Math.max(Math.min(width,box.clientWidth),Math.min(width*2.5,svg.getBoundingClientRect().width*k))+'px'};
      $('minus').onclick=()=>zoom(0.8);$('plus').onclick=()=>zoom(1.25);
      $('fit').onclick=()=>{svg.style.width=Math.min(width,box.clientWidth)+'px';box.scrollLeft=0};
    }
    $('collected').replaceChildren();
    if(!historical&&(!device||$('all')?.checked))graphs.forEach((g,i)=>{
      const sourceRows=g.edges.filter(l=>network===['network','management'].includes(l.kind)&&(!medium||l.kind===medium)&&(!only||l.verified))
        .map(l=>({...l,a:l.from,b:l.to,title:l.from+(network?' — ':' → ')+l.to,role:kind[l.kind],kind:network?'network':l.kind}));
      if(!sourceRows.length)return;
      $('collected').insertAdjacentHTML('beforeend',`<details class="card"><summary>采集登记 · ${esc(g.collector_id)} / ${esc(g.graph_rev)}</summary><div id="graph-${i}" class="drawing"></div></details>`);
      Topology.render($('graph-'+i),sourceRows,network,id=>({name:id,sub:'采集来源'}),(r,n)=>detail(r,n,true));
    });
    const selected=rows.find(l=>l.id===state.selected);
    if(selected)detail([selected]);
    state.selected=null;
  }
  function rememberView(value){
    network=value;
    const here=new URL(location.href);
    here.searchParams.set('view',network?'network':'signal');
    history.replaceState(null,'',here);
  }
  $('signal').onclick=()=>{rememberView(false);draw()};
  $('network-links').onclick=()=>{rememberView(true);draw()};
  if($('all'))$('all').onchange=draw;
  $('medium').onchange=$('verified').onchange=draw;
  draw();
}};
