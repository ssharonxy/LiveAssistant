// Shared read-only panels. Use text nodes for all device and archive data.
(() => {
  const el = id => document.getElementById(id);

  const labels = {valid:'有效', invalid:'采集错误', stale:'已过期', unavailable:'不可用', unknown:'未核实',
    starting:'等待开始', ready:'就绪', running:'采集中', degraded:'部分缺测', sealed:'已封存', failed:'记录失败'};
  const modes = {MOCK:'模拟数据 MOCK', LIVE:'归档 · 原现场记录 LIVE', REPLAY:'归档回放 REPLAY'};
  async function get(path, signal) {
    const r = await window.agentRequest(path, {signal});
    if (!r.ok) {
      throw new Error(({503:'证据服务不可用', 504:'证据查询超时', 413:'请缩小时间窗口'})[r.status] || 'HTTP ' + r.status);
    }
    if(!r.headers.get('Content-Type')?.includes('application/json'))throw Error('请核对证据服务和 Agent 端口');
    return r.json().catch(()=>{throw Error('证据接口响应无效')});
  }
  function node(tag, text, style) {
    const n = document.createElement(tag);
    if (style) n.className = style;
    n.textContent = text;
    return n;
  }
  function table(target, headings, rows) {
    const wrap = node('div','','table'), t = document.createElement('table');
    const head = t.createTHead().insertRow(), body = t.createTBody();
    for (const name of headings) head.append(node('th',name));
    for (const values of rows) {
      const tr = body.insertRow();
      for (const v of values) tr.insertCell().append(v ?? '—');
    }
    wrap.append(t);
    target.replaceChildren(wrap);
  }
  const link=new URLSearchParams(location.search);
  for(const k of ['start','end'])if(link.has(k+'_s'))el(k).value=link.get(k+'_s');
  const trial = el('trial'), status = el('evidence-status'), rows = el('evidence-rows'), more = el('more');
  let request, cursor;
  window.addEventListener('pagehide',()=>request?.abort());
  function reset() {
    el("open-analysis").href="assistant.html";
    request?.abort();
    request = new AbortController();
    status.textContent = '正在查询…';
    more.hidden = true;
    rows.replaceChildren();el('media-info').replaceChildren();
    return request.signal;
  }
  function showError(e) { if (e.name !== 'AbortError') status.textContent = e.message; }
  async function list() {
    const signal = reset();
    trial.replaceChildren();
    try {
      let next = 0;
      do {
        const data = await get('trials?limit=500&cursor=' + next,signal);
        if (signal.aborted) return;
        for (const t of data.items) trial.add(new Option([modes[t.mode],t.session_id,t.trial_id].join(' · '),t.trial_id));
        next = data.next_cursor;
      } while (next != null);
      if(link.has('trial_id'))trial.value=link.get('trial_id');
      if (trial.value) query(); else status.textContent = '索引中暂无试验。';
    } catch (e) { showError(e); }
  }
  async function query(offset = 0) {
    const signal = reset();
    if (!trial.value) { status.textContent = '请刷新试验清单'; return; }
    const id = 'trials/' + encodeURIComponent(trial.value);
    const params = new URLSearchParams({start_s:el('start').value,end_s:el('end').value,cursor:offset,limit:100});
    try {
      const [detail, data] = await Promise.all([get(id,signal),get(id+'/evidence?'+params,signal)]);
      if (signal.aborted) return;
      if (detail.sha256 !== data.sha256 || detail.mode !== data.mode) throw new Error('索引已切换，请刷新清单');
      el('open-analysis').href='assistant.html?'+new URLSearchParams({trial_id:trial.value,start_s:el('start').value,end_s:el('end').value});
      const points = [...new Set(detail.points.map(p => p.point))];
      status.textContent = modes[data.mode]+' · '+points.join(' / ')+' · 本页 '+data.items.length+' 条';
      get(id+'/alignments?start_s='+params.get('start_s')+'&end_s='+params.get('end_s'),signal).then(meta=>{
        if(signal.aborted||meta.sha256!==detail.sha256)return;
        const box=el('media-info');
        box.append(node('span',(meta.graph_rev||'未知拓扑')+' · '+meta.anchors.length+' 个锚点 · '+trial.length+' 轮已入库'));
        for(const p of ['P1','P2','P3']){
          const q=meta.quality[p],s=q?.spans?.find(s=>s.end_s>Number(params.get('start_s'))&&s.start_s<Number(params.get('end_s')));
          const summary=[p,q?.boundary,q?.segments?q.segments+' 段':'无媒体',q?.segments?(q.audio?'有音轨':'无音轨'):'',
            s?.fps?s.fps+' fps':'',s?.bitrate_bps?Math.round(s.bitrate_bps/1000)+' kb/s':'',q?.gaps?.length?q.gaps.length+' 处缺口':''];
          box.append(node('span',summary.filter(Boolean).join(' · '),'value'));
        }
      }).catch(()=>{if(!signal.aborted)el('media-info').textContent='媒体详情暂不可用';});
      if (data.items.length) table(rows,['试验秒','点位','指标','数值','有效性','来源','证据编号'],data.items.map(i =>
        [i.trial_offset_s.toFixed(3), i.point_id, i.metric, i.value == null ? '—' : String(i.value)+' '+i.unit,
          labels[i.validity], i.collector_id+' / '+i.source_id, i.evidence_id]));
      cursor = data.next_cursor;
      more.hidden = cursor == null;
    } catch(e) { showError(e); }
  }
  el('window-form').onsubmit = e => {e.preventDefault();query();};
  trial.onchange = () => query();
  for (const id of ['start','end']) el(id).oninput = () => {reset();status.textContent='时间范围已修改，请重新查询';};
  more.onclick = () => query(cursor);
  el('reload').onclick = list;
  list();
})();
