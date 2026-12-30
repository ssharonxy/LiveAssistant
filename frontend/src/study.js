(() => {
  const el=id=>document.getElementById(id);
  const node=(tag,text)=>{const n=document.createElement(tag);n.textContent=text;return n;};
  const params=new URLSearchParams(location.search);
  const clock=el('clock'), trial=el('trial'), result=el('result');
  const modes={LIVE:'归档 · 原现场记录 LIVE',MOCK:'模拟数据 MOCK',REPLAY:'归档回放 REPLAY'};
  const states={intent_unknown:'节目意图未核实，不能判定错源',outside_scope:'不符合四类同症条件，建议使用自适应规则',normal:'窗口内未检出目标异常',no_transition:'未发现目标变化',interval:'观察到变化区间',
    unaligned:'缺少已核实的同段对应关系',conflict:'证据矛盾，需人工复核',missing_upstream:'上游证据不足',
    insufficient_evidence:'证据不足',not_measurable:'延时趋势不可测'};
  let request, playback, run, data, playing=false, frame, previous, inspection=0;
  let manualBudget=el('budget').value;
  function syncProtocol(){
    const method=el('method'),budget=el('budget');
    const kind=el('kind').value;
    for(const option of method.querySelectorAll('[data-budget]')){
      option.disabled=option.value.slice(0,2).toUpperCase()!==kind;
      if(option.disabled&&option.value===method.value)method.value='adaptive';
    }
    const fixed=method.selectedOptions[0]?.dataset.budget;
    if(!budget.readOnly)manualBudget=budget.value;
    budget.readOnly=!!fixed;
    budget.value=fixed||manualBudget;
    el('protocol').hidden=!fixed;
    if(fixed)el('protocol').textContent={
      E1:'受控 E1 · 仅在应有发言且三主点同时缺失时比较四类原因。读数误差为假设值，遮蔽会减少可选点，失读仍计费。',
      E2:'节目意图 E2 · V0 提供独立参照。导播输出异常时查 V1，编码输出异常时查 V2。失读仍计费。',
      E3:'时延增长 E3 · 请选择至少 30 秒。窗口须匹配至少 24 秒，分段时延与端到端时延使用同一窗口。'
    }[kind];
  }
  syncProtocol();
  const players=[];
  async function api(path,signal,body,blob=false){
    const response=await window.agentRequest(path,{method:body?'POST':'GET',body:body&&JSON.stringify(body),signal,
      headers:{'Content-Type':'application/json'}});
    if(!response.ok){
      throw Error(({400:'请检查问题、时间范围和预算',403:'授权已失效',404:'无此试验或预览',
        504:'证据服务超时',413:'请缩小时间窗',409:'摘要校验失败',429:'任务繁忙',503:'证据服务不可用'})[response.status]||'HTTP '+response.status);
    }
    if(blob)return response.blob();
    if(!response.headers.get('Content-Type')?.includes('application/json'))throw Error('请检查 Agent 版本和端口');
    return response.json().catch(()=>{throw Error('科研接口响应无效')});
  }
  function clear(p){
    p.video.pause();
    p.abort?.abort();
    if(p.url){p.video.removeAttribute('src');p.video.load();URL.revokeObjectURL(p.url);}
    p.url=null;p.id=null;
  }
  function stop(){
    playing=false;cancelAnimationFrame(frame);
    el('play').textContent='播放';
    players.forEach(p=>p.video.pause());
  }
  function position(point,t){
    if(el('axis').value==='raw')return t;
    const a=data.anchors;
    let lo=0,hi=a.length;
    while(lo<hi){const mid=(lo+hi)>>1;if(a[mid].content_s<t)lo=mid+1;else hi=mid;}
    const left=a[lo-1],right=a[lo];
    if(right?.content_s===t)return right.times[point];
    if(!left||!right||left.segment!==right.segment||right.content_s-left.content_s>data.max_gap_s)return null;
    const x=left.times[point],y=right.times[point];
    if(x==null||y==null||x>=y)return null;
    return x+(y-x)*(t-left.content_s)/(right.content_s-left.content_s);
  }
  function sync(p,t){
    const at=position(p.point,t);
    const clip=data.clips.find(c=>c.point===p.point&&at!=null&&c.start_s<=at&&at<c.end_s);
    p.target=clip?at-clip.start_s:null;
    if(!clip){
      if(p.id)clear(p);
      p.caption.textContent=at==null?'无匹配锚点':'该时段无授权预览';
      return;
    }
    p.video.muted=el('sound').value!==p.point;
    if(clip.id!==p.id){
      clear(p);
      p.id=clip.id;
      const controller=p.abort=new AbortController();
      p.caption.textContent='正在校验片段…';
      api('media/'+clip.id+'/clip?trial_id='+trial.value,controller.signal,null,true).then(blob=>{
        if(controller.signal.aborted)return;
        p.url=URL.createObjectURL(blob);p.video.src=p.url;
      }).catch(e=>{if(!controller.signal.aborted)p.caption.textContent=e.message;});
    }
    if(p.video.readyState<1||!p.url)return;
    if(Math.abs(p.video.currentTime-p.target)>(playing?.16:.035)&&!p.video.seeking)p.video.currentTime=p.target;
    p.caption.textContent=at.toFixed(2)+' s · '+(clip.audio?'含音轨':'无音轨')+' · '+(clip.video?'视频':'音频');
    if(playing&&p.video.paused&&!p.video.ended)p.video.play().catch(()=>{p.caption.textContent='需手动允许播放';});
  }
  function display(){
    const t=Number(clock.value);
    el('time').textContent=t.toFixed(2)+' s';
    if(data)players.forEach(p=>sync(p,t));
  }
  function tick(now){
    if(!playing)return;
    clock.value=Number(clock.value)+(now-previous)/1000;
    previous=now;display();
    if(Number(clock.value)>=Number(clock.max))stop();
    else frame=requestAnimationFrame(tick);
  }
  for(const [point,label] of [['P1','导播节目'],['P2','编码会话'],['P3','独立返看']]){
    const fig=node('figure',''), video=document.createElement('video'),caption=node('figcaption','等待试验');
    video.muted=true;video.playsInline=true;video.onloadedmetadata=display;
    video.onerror=()=>{caption.textContent='片段解码失败';};
    fig.append(node('strong',point+'　'+label),video,caption);el('players').append(fig);
    players.push({point,video,caption});
  }
  el('play').onclick=()=>{
    if(playing){stop();return;}
    if(Number(clock.value)>=Number(clock.max))clock.value=clock.min;
    playing=true;previous=performance.now();el('play').textContent='暂停';frame=requestAnimationFrame(tick);
  };
  clock.oninput=()=>{stop();display();};
  el('axis').onchange=()=>{stop();display();};
  el('sound').onchange=display;
  document.addEventListener('visibilitychange',()=>{if(document.hidden)stop();});
  window.onpagehide=()=>{request?.abort();playback?.abort();stop();players.forEach(clear);};
  for(const id of ['P1','P2','P3','A1','A2','A3','V0','V1','V2','D1','N1']){
    const label=node('label',id+' '), input=document.createElement('input');
    input.type='checkbox';input.value=id;label.prepend(input);el('mask').append(label);
  }
  function bookmark(id){
    const url=new URL(location.href);
    if(id){
      url.searchParams.set('run_id',id);
      url.searchParams.set('trial_id',trial.value);
      for(const name of ['start','end'])url.searchParams.set(name+'_s',el(name).value);
    }else if(url.searchParams.has('run_id'))url.searchParams.delete('run_id');
    else return;
    history.replaceState(null,'',url);
  }
  function reset(){
    bookmark(null);
    inspection++;request?.abort();request=new AbortController();
    run=null;el('submit-review').disabled=false;result.replaceChildren();el('review').hidden=true;el('download').disabled=true;
    el('diagnose').disabled=false;el('headline').textContent='诊断结果';el('review-state').textContent='';
    el('status').textContent='选择时间范围，运行诊断。';
    return request.signal;
  }
  function error(e,signal){if(!signal.aborted)el('status').textContent=e.message;}
  async function load(){
    reset();playback?.abort();playback=new AbortController();
    const signal=playback.signal;
    stop();players.forEach(clear);data=null;
    el('quality').textContent=el('mode-label').textContent=el('basis').textContent='';
    el('play').disabled=true;
    const start=Number(el('start').value),end=Number(el('end').value);
    if(start<0||end<=start||end-start>600){el('status').textContent='请选择 0 至 600 秒长的有效窗口';return;}
    try{
      const item=await api('trials/'+trial.value+'/alignments?start_s='+start+'&end_s='+end,signal);
      if(signal.aborted)return;
      if(item.trial_id!==trial.value)throw Error('预览与当前试验不一致');
      data=item;
      el('mode-label').textContent=modes[item.mode]+' · '+item.session_id+' / '+trial.value+(item.graph_rev?' · '+item.graph_rev:'');
      el('basis').textContent=({reviewed:'已复核锚点',fingerprint:'指纹匹配',mock_assumption:'模拟锚点',unverified:'未对齐'})[data.basis]+' · '+data.anchors.length+' 个锚点';
      el('quality').textContent=players.map(({point})=>{
        const q=item.quality[point];
        return point+' '+(q?.segments?(q.boundary||'测试图')+' · '+q.segments+' 段，'+(q.gaps?.length||0)+' 处空缺':'无媒体');
      }).join('　/　');
      clock.min=start;clock.max=end;clock.value=start;
      el('play').disabled=!data.clips.length;display();
    }catch(e){error(e,signal);}
  }
  function plot(curves){
    const canvas=node('canvas','延时趋势图');canvas.width=1000;canvas.height=220;
    const ctx=canvas.getContext('2d'), values=Object.values(curves).flatMap(c=>c.samples);
    if(!values.length)return;
    const low=Math.min(...values.map(v=>v[0])),high=Math.max(low+1,...values.map(v=>v[0]));
    const max=Math.max(1,...values.map(v=>v[1]));
    ctx.font='15px sans-serif';ctx.lineWidth=2;
    for(let i=0;i<4;i++){
      ctx.strokeStyle='#253550';ctx.fillStyle='#a9c4df';ctx.beginPath();
      const y=185-50*i;
      ctx.fillText((i*max/3).toFixed(1)+'s',4,y);ctx.moveTo(58,y);ctx.lineTo(980,y);ctx.stroke();
    }
    ctx.fillText(low+' s',58,210);ctx.fillText(high+' s',915,210);
    const names={d12:'PGM → P2',d23:'P2 → 返看',d13:'PGM → 返看'};
    Object.entries(curves).forEach(([k,c],i)=>{
      ctx.fillStyle=ctx.strokeStyle=['#72dfb2','#70b4ff','#ffcc78'][i];
      ctx.fillText(names[k]+'　覆盖 '+(c.coverage*100).toFixed(0)+'%　±'+c.error_s.toFixed(2)+'s',60+i*310,20);
      ctx.beginPath();let last=-Infinity;
      for(const [x,y] of c.samples){
        ctx[x-last>(data?.max_gap_s||2)?'moveTo':'lineTo'](58+(x-low)*920/(high-low),185-y*150/max);
        last=x;
      }
      ctx.stroke();
    });
    result.append(canvas);
  }
  function render(report){
    const d=report.report;
    el('headline').textContent=states[d.status]||d.status;
    if(d.status==='missing_upstream'&&d.causes?.length)el('headline').textContent='上游已缺失，未观察到变化边界';
    el('status').textContent=[modes[d.mode],d.kind,d.bounds?.join(' → '),d.interval_s?.map(n=>n.toFixed(1)).join(' – ')+(d.interval_s?' 秒':''),
      d.actual_method+(d.fallback?'（模型不可用或输出无效，已回退）':''),'补查 '+d.query_count+' 次'].filter(x=>x&&x!=='undefined').join('　·　');
    if(d.protocol_version){
      result.append(node('p',d.protocol_version+' · '+d.elapsed_ms+' ms · 补查费用 '+d.query_count+' / '+d.budget));
      if(d.kind==='E2'){
        const labels={V01:'导播误选',V02:'编码前输入替换',V03:'编码器内部选源'};
        if(d.source_candidates.length)result.append(node('h3','待核实的错源位置'),
          node('p',d.source_candidates.map(k=>k+' '+labels[k]).join(' 或 ')));
        if(!d.intent_verified&&d.different_flags?.length)
          result.append(node('p','匹配标记不同的区段：'+d.different_flags.map(p=>p.join(' → ')).join('、')));
      }else{
        const trend=d.delays?.d13?.trend;
        result.append(node('p',trend?'共同窗口 '+trend.start_s+'–'+trend.end_s+' 秒 · 匹配 '+
          Math.round(trend.coverage*30)+'/30 秒 · 三段时延中位数 '+trend.medians_s.map(x=>x.toFixed(2)).join(' → ')+' 秒':
          '没有满足 30 秒匹配条件的窗口，请检查时间锚点与覆盖率。'));
      }
    }
    if(d.method_version){
      const names={A01:'话筒接收端无输出',A02:'调音台通道静音',A03:'连接支路中断',A04:'导播台关闭音频'};
      const reasons={ambiguous:'多个原因与读数相容',conflict:'读数相互矛盾',below_threshold:'最高后验未超过单判阈值',
        no_auxiliary_evidence:'没有有效辅助点读数',outside_scope:'症状不满足受控实验条件'};
      result.append(node('p',d.method_version+' · '+d.elapsed_ms+' ms · 补查费用 '+d.query_count+' / '+d.budget+
        (d.fallback?' · '+d.method+' '+(d.fallback==='model_timeout'?'超时':'不可用')+'，已使用严格规则':' · 无回退')));
      if(d.causes.length){
        result.append(node('h3',d.abstention?'保留候选，暂不单判':'优先排查（需现场核实）'));
        const list=node('ol','');list.className='causes';
        for(const code of d.causes)list.append(node('li',code+'　'+names[code]));
        result.append(list);
      }
      if(d.abstention)result.append(node('p','未单判 · '+(reasons[d.abstention]||states[d.abstention]||d.abstention)));
      if(Object.keys(d.scores).length){
        result.append(node('h3','四类互斥假设下的后验分数 · 未经现场标定'));
        for(const [code,value] of Object.entries(d.scores)){
          const line=node('div',''),meter=node('meter','');
          line.className='posterior';meter.max=1;meter.value=value;meter.setAttribute('aria-label',names[code]);
          line.append(node('span',code+' '+names[code]),meter,node('output',value.toFixed(5)));
          result.append(line);
        }
      }
    }
    result.append(node('h3','观测事实'));
    const route=data?.paths?.[d.kind]||(d.kind==='E3'?['P1','P2','P3']:[]);
    const chain=node('div','');chain.className='route';
    route.forEach((point,i)=>{
      const b=node('button',point);
      if(d.bounds&&i>=route.indexOf(d.bounds[0])&&i<=route.indexOf(d.bounds[1]))b.className='suspect';
      b.onclick=()=>{inspect.textContent=JSON.stringify({point,observations:d.observations?.[point]||'未查询或已遮蔽',
          boundary:data?.quality?.[point]?.boundary||'未知'},null,2)};
      if(i)chain.append(' → ');chain.append(b);
    });
    const inspect=node('pre','点击路径上的点位查看来源和观测。');
    if(route.length)result.append(chain,inspect);
    if(d.interval_s){
      const jump=node('button','跳转到异常起点');
      jump.onclick=()=>{stop();el('axis').value='aligned';clock.value=d.interval_s[0];display();};
      result.append(jump);
    }
    if(d.resolution==='uncertain'&&!d.method_version)result.append(node('p','当前证据只支持区间，无法确定单一原因。'));
    if(d.sequence)result.append(node('p',d.sequence.map(([p,v])=>p+' '+(v==null?'未知':v?'符合':'缺失或偏离')).join('　→　')));
    if(d.delays){
      plot(d.delays);
      for(const [name,c] of Object.entries(d.delays))result.append(node('p',name+'　'+(c.trend?'增长 '+c.trend.growth_s.toFixed(2)+' 秒，斜率 '+c.trend.slope.toFixed(3)+' s/s':'不可测')));
    }
    if(Object.keys(d.facts).length)result.append(node('pre',JSON.stringify(d.facts,null,2)));
    result.append(node('h3','候选区间与限制'),node('p',d.candidates.map(pair=>pair.join(' → ')).join('　或　')||'没有可核实的候选区间'));
    if(d.model_proposal)result.append(node('p',d.model_proposal==='abstain'?'模型拒判，需复核':'模型建议复核 '+d.model_proposal+'，仅供参考'));
    for(const [k,label] of [['missing','缺测'],['conflicts','矛盾'],['masked','遮蔽'],['unqueried','未查询']]){
      if(d[k]?.length)result.append(node('p',label+'　'+d[k].join(' / ')));
    }
    d.next_checks.forEach(text=>result.append(node('p',text)));
    result.append(node('h3','补查记录与证据'));
    d.query_log.forEach(q=>result.append(node('p',q.point+' · '+q.metric+' · '+q.refs.length+' 条 · '+({ok:'有效',unavailable:'失读',conflict:'冲突'}[q.result]||q.result)+' · 费用 '+q.cost+' · '+q.elapsed_ms+' ms')));
    const refs=node('div',''),detail=node('pre','选择证据号查看原始记录。');refs.id='refs';
    const ids=[...new Set([...(d.boundary_refs||[]),...Object.values(d.event_refs||{}).flat(),...d.refs])];
    const more=node('button','更多证据');
    let offset=0;
    more.onclick=()=>{
      for(const eid of ids.slice(offset,offset+30)){
        const b=node('button',eid);
        b.onclick=async()=>{
          const current=++inspection;
          try{
            const item=await api('trials/'+d.trial_id+'/timeline?evidence_id='+encodeURIComponent(eid),request.signal);
            if(current!==inspection)return;
            if(item.sha256!==d.sha256||!item.items.length)throw Error('证据已更新');
            detail.textContent=JSON.stringify(item.items[0],null,2);
            const row=item.items[0],t=row.content_s??row.trial_offset_s;
            if(t<+clock.min||t>+clock.max){detail.textContent+='\n位置超出当前窗口';return;}
            stop();el('axis').value=row.content_s==null?'raw':'aligned';clock.value=t;display();
          }catch(e){if(current===inspection)detail.textContent=e.message;}
        };
        refs.append(b);
      }
      offset+=30;more.hidden=offset>=ids.length;
    };
    more.onclick();result.append(refs,more,detail);
    el('download').disabled=false;el('review').hidden=false;
    bookmark(report.run_id);
    if(report.reviews?.length)el('review-state').textContent='已记录 '+report.reviews.length+' 次复核。';
  }
  el('analysis').onsubmit=async e=>{
    e.preventDefault();
    const signal=reset();
    if(!data){el('status').textContent='请等待试验信息加载完成，或重新选择试验。';return;}
    el('diagnose').disabled=true;el('status').textContent='正在读取同段证据…';
    try{
      const body={trial_id:trial.value,start_s:+el('start').value,end_s:+el('end').value,method:el('method').value,
        kind:el('kind').value,query_budget:+el('budget').value,question:el('question').value,
        hide:[...document.querySelectorAll('#mask input:checked')].map(i=>i.value)};
      let job=await api('diagnoses',signal,body);
      for(let i=0;i<150&&job.status==='running';i++){
        await new Promise(resolve=>setTimeout(resolve,400));
        job=await api('diagnoses/'+job.run_id,signal);
      }
      if(signal.aborted)return;
      if(job.status!=='completed')throw Error(({403:'试验授权已过期',404:'试验不存在',413:'请缩小时间窗',
        503:'证据服务不可用',504:'诊断超时'})[job.failure_status]||(job.status==='running'?'等待超时，请稍后重试':'诊断未完成，请检查试验权限与窗口。'));
      if(job.trial_id!==body.trial_id||job.report.trial_id!==body.trial_id||job.report.method!==body.method)throw Error('诊断结果与请求不一致');
      if(data&&(data.sha256!==job.report.sha256||data.context_sha256!==job.report.context_sha256))throw Error('索引已切换，请刷新页面');
      run=job;render(job);
    }catch(err){error(err,signal);}
    finally{if(!signal.aborted)el('diagnose').disabled=false;}
  };
  el('download').onclick=async()=>{
    if(!run)return;
    const signal=request.signal;
    el('download').disabled=true;el('submit-review').disabled=true;
    try{
      // Recheck authorization and include reviews appended since the page loaded.
      const fresh=await api('diagnoses/'+run.run_id,signal);
      if(signal.aborted)return;
      if(fresh.run_id!==run.run_id||fresh.status!=='completed'||fresh.trial_id!==run.trial_id||
        fresh.report.sha256!==run.report.sha256||fresh.report.context_sha256!==run.report.context_sha256)
        throw Error('诊断已失效，请重新查询');
      const a=document.createElement('a');
      a.href=URL.createObjectURL(new Blob([JSON.stringify(fresh,null,2)],{type:'application/json'}));
      a.download=fresh.trial_id+'-'+fresh.run_id+'.json';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000);
    }catch(err){error(err,signal);}
    finally{if(!signal.aborted){el('download').disabled=false;el('submit-review').disabled=false;}}
  };
  el('submit-review').onclick=async()=>{
    const signal=request.signal;
    el('submit-review').disabled=true;el('download').disabled=true;
    try{
      const r=await api('diagnoses/'+run.run_id+'/review',signal,{operator:el('reviewer').value,decision:el('decision').value,note:el('note').value});
      if(signal.aborted)return;
      (run.reviews??=[]).push(r.review);el('review-state').textContent=r.persisted?'已追加复核记录':'保留在本次会话，请导出 JSON 保存。';
    }catch(e){error(e,signal);}
    finally{if(!signal.aborted){el('submit-review').disabled=false;el('download').disabled=false;}}
  };
  for(const name of ['start','end'])el(name).value=params.get(name+'_s')||el(name).value;
  el('analysis').onchange=e=>{
    if(['kind','method'].includes(e.target.id))syncProtocol();
    if(['trial','start','end'].includes(e.target.id))load();else reset();
  };
  for(const name of ['start','end','budget'])el(name).oninput=reset;
  el('question').oninput=reset;
  (async()=>{
    const signal=reset();
    try{
      let cursor=0;
      do{
        const res=await api('trials?limit=500&cursor='+cursor,signal);
        for(const t of res.items)trial.add(new Option(t.session_id+' / '+t.trial_id+' · '+modes[t.mode],t.trial_id));
        cursor=res.next_cursor;
      }while(cursor!=null);
      if(!trial.value)throw Error('索引中暂无可用试验');
      if(params.has('trial_id'))trial.value=params.get('trial_id');
      if(!trial.value)throw Error('指定试验不存在');
      await load();
      const id=params.get('run_id');
      if(data&&trial.value===params.get('trial_id')&&/^R[0-9]+$/.test(id)){
        const active=request.signal;
        try{
          const job=await api('diagnoses/'+id,active);
          if(active.aborted)return;
          const d=job.report;
          if(job.status!=='completed'||job.trial_id!==trial.value||d.trial_id!==trial.value||
            d.sha256!==data.sha256||d.context_sha256!==data.context_sha256||
            d.window_s[0]!==+el('start').value||d.window_s[1]!==+el('end').value)throw Error('诊断与当前试验不一致');
          el('kind').value=d.kind;el('method').value=d.method;el('budget').value=d.budget;
          syncProtocol();
          for(const input of el('mask').querySelectorAll('input'))input.checked=d.masked.includes(input.value);
          run=job;render(job);
        }catch(err){if(!active.aborted)el('status').textContent='上次诊断已过期或不可用，请重新运行。';}
      }
    }catch(e){error(e,signal);}
  })();
})();
