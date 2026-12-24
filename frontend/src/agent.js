// Shared read-only panels. Use text nodes for all device and archive data.
(() => {
  const el = id => document.getElementById(id);
  const view = document.querySelector('.observation').dataset.view;
  const labels = {valid:'有效', invalid:'采集错误', stale:'已过期', unavailable:'不可用', unknown:'未核实',
    starting:'等待开始', ready:'就绪', running:'采集中', degraded:'部分缺测', sealed:'已封存', failed:'记录失败'};
  const modes = {MOCK:'模拟数据 MOCK', LIVE:'现场记录 LIVE', REPLAY:'归档回放 REPLAY'};
  let session;
  async function get(path, signal) {
    session ??= fetch('/api/v1/session', {signal:AbortSignal.timeout(4000)}).then(r => r.json()).then(s => s.token);
    const headers = {'X-LiveAssistant-Token':await session};
    const r = await fetch('/api/v1/' + path, {headers, signal});
    if (!r.ok) {
      if (r.status === 401) session = null;
      throw new Error(({503:'证据服务不可用', 504:'证据查询超时', 413:'请缩小时间窗口'})[r.status] || 'HTTP ' + r.status);
    }
    return r.json();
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
  const time = utc => utc && !utc.startsWith('0001') ? new Date(utc).toLocaleTimeString() : '—';
  const metricNames = {tx_bps:'发送速率',rx_bps:'接收速率',tx_bytes:'发送字节',rx_bytes:'接收字节',
    cpu_busy_pct:'整机 CPU',agent_cpu_pct:'采集进程 CPU',disk_free_bytes:'磁盘可用',interface_up:'接口启用',
    probe_rtt_ms:'探测 RTT',probe_loss_pct:'探测丢包',outputActive:'发送中',send_bps:'编码发送速率'};
  function metrics(s) {
    const box = node('div','');
    for (const [k,u] of Object.entries(s.units)) {
      const r = s.latest, v = r.values[k], status = r.missing?.[k] || r.validity;
      const text = typeof v === 'number' ? (Number.isInteger(v) && !Number.isSafeInteger(v) ? '请查原始计数' : v.toLocaleString() + ' ' + u) : String(v);
      box.append(node('span',(metricNames[k] || k) + ' ' + (v == null ? labels[status] : text), 'value' + (v == null ? ' partial' : '')));
    }
    return box;
  }
  async function refresh() {
    const badge = el('source-mode'), info = el('agent-info'), target = el('live-rows');
    try {
      const agents = (await get('agents',AbortSignal.timeout(4000))).data;
      const agent=agents[0];
      badge.dataset.mode = agent?.mode || '';
      badge.textContent = agent ? modes[agent.mode] : '未开始记录';
      if (!agent) {
        target.replaceChildren();
        info.textContent = '当前仅启用本机网络管理。使用 -record 加载试验配置后可查看采集任务。';
        return;
      }
      info.textContent = agents.map(agent=>[agent.collector_id,agent.session_id + ' / ' + agent.trial_id,labels[agent.phase]||agent.phase,
        '心跳 ' + time(agent.heartbeat),'路径 ' + agent.graph_rev].join('　·　')).join('　/　');
      if (view === 'topology') {
        const kinds = {audio:'音频', video:'视频', management:'管理网', network:'网络'};
        if (!agent.edges?.length) target.textContent = '本轮没有登记连接。';
        else table(target,['来源','去向','链路类型','核验状态'],agent.edges.map(edge =>
          [edge.from,edge.to,kinds[edge.kind],edge.verified ? '已核实' : '待核实']));
        return;
      }
      const sources = agents.flatMap(a=>a.sources).filter(s => view === 'network' ? s.point_id === 'N1' : view === 'monitor' || s.point_id !== 'HOST');
      if (!sources.length) { target.textContent = '本次任务没有配置相关观测点。'; return; }
      table(target,['点位 / 来源','适配器与边界','状态','最后有效','采样 / 失败 / 漏采','观测值'],sources.map(s => {
        const r = s.latest;
        const status = r.validity === 'valid' && Object.keys(r.missing || {}).length ? 'degraded' : r.validity;
        return [s.point_id + ' · ' + s.source_id,[s.adapter,s.interface,s.boundary].filter(Boolean).join(' / '),
          node('span',r.binding === 'route_unverified' ? '出口未核实' : labels[status],status === 'valid' ? 'valid':'partial'),
          time(s.last_valid),[s.samples,s.failed_samples,s.missed_intervals].join(' / '),metrics(s)];
      }));
    } catch {
      session = null;
      badge.textContent = '无法连接 Agent';
      info.textContent = '未取得当前采集状态，正在重试。';
      target.replaceChildren();
    } finally { setTimeout(refresh, 2000); }
  }
  refresh();
  if (view !== 'monitor') return;
  const trial = el('trial'), status = el('evidence-status'), rows = el('evidence-rows'), more = el('more');
  let request, cursor;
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
