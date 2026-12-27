(() => {
  const el=id=>document.getElementById(id);
  const node=(tag,text)=>{const n=document.createElement(tag);n.textContent=text;return n;};
  const params=new URLSearchParams(location.search);
  const clock=el('clock'), trial=el('trial'), result=el('result');
  const modes={LIVE:'归档 · 原现场记录 LIVE',MOCK:'模拟数据 MOCK',REPLAY:'归档回放 REPLAY'};
  const states={normal:'窗口内未检出目标异常',no_transition:'未发现目标变化',interval:'观察到变化区间',
    unaligned:'缺少已核实的同段对应关系',conflict:'证据矛盾，需人工复核',missing_upstream:'上游证据不足',
    insufficient_evidence:'证据不足',not_measurable:'延时趋势不可测'};
  let request, playback, run, data, playing=false, frame, previous, revision=0;
  const players=[];
  async function api(path,signal,body,blob=false){
    const response=await window.agentRequest(path,{method:body?'POST':'GET',body:body&&JSON.stringify(body),signal,
      headers:{'Content-Type':'application/json'}});
    if(!response.ok){
      throw Error(({400:'请检查问题、时间范围和预算',403:'授权已失效',404:'无此试验或预览',
        409:'摘要校验失败',429:'任务繁忙',503:'证据服务不可用'})[response.status]||'HTTP '+response.status);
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
  function reset(){
    revision++;request?.abort();request=new AbortController();
    run=null;result.replaceChildren();el('review').hidden=true;el('download').disabled=true;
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
    el('status').textContent=[modes[d.mode],d.kind,d.bounds?.join(' → '),d.interval_s?.map(n=>n.toFixed(1)).join(' – ')+(d.interval_s?' 秒':''),
      d.actual_method+(d.fallback?'（模型不可用或输出无效，已回退）':''),'补查 '+d.query_count+' 次'].filter(x=>x&&x!=='undefined').join('　·　');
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
    if(d.resolution==='uncertain')result.append(node('p','当前证据只支持区间，无法确定单一原因。'));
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
    d.query_log.forEach(q=>result.append(node('p',q.point+' · '+q.metric+' · '+q.refs.length+' 条 · '+q.elapsed_ms+' ms')));
    const refs=node('div',''),detail=node('pre','选择证据号查看原始记录。');refs.id='refs';
    const ids=[...new Set([...(d.boundary_refs||[]),...d.refs])];
    const more=node('button','更多证据');
    let offset=0;
    more.onclick=()=>{
      for(const eid of ids.slice(offset,offset+30)){
        const b=node('button',eid);
        b.onclick=async()=>{
          try{
            const item=await api('trials/'+d.trial_id+'/evidence?evidence_id='+encodeURIComponent(eid),request.signal);
            if(item.sha256!==d.sha256||!item.items.length)throw Error('证据已更新');
            detail.textContent=JSON.stringify(item.items[0],null,2);
            stop();el('axis').value='raw';clock.value=item.items[0].trial_offset_s;display();
          }catch(e){detail.textContent=e.message;}
        };
        refs.append(b);
      }
      offset+=30;more.hidden=offset>=ids.length;
    };
    more.onclick();result.append(refs,more,detail);
    el('download').disabled=false;el('review').hidden=false;
  }
  el('analysis').onsubmit=async e=>{
    e.preventDefault();
    const signal=reset();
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
      if(job.status!=='completed')throw Error('诊断未完成，请检查试验权限与窗口。');
      if(data&&data.sha256!==job.report.sha256)throw Error('索引已切换，请刷新页面');
      run=job;render(job);
    }catch(err){error(err,signal);}
    finally{if(!signal.aborted)el('diagnose').disabled=false;}
  };
  el('download').onclick=()=>{
    const a=document.createElement('a');
    a.href=URL.createObjectURL(new Blob([JSON.stringify(run,null,2)],{type:'application/json'}));
    a.download=run.trial_id+'-'+run.run_id+'.json';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000);
  };
  el('submit-review').onclick=async()=>{
    const signal=request.signal;
    try{
      const r=await api('diagnoses/'+run.run_id+'/review',signal,{operator:el('reviewer').value,decision:el('decision').value,note:el('note').value});
      if(signal.aborted)return;
      (run.reviews??=[]).push(r.review);el('review-state').textContent=r.persisted?'已追加复核记录':'保留在本次会话，请导出 JSON 保存。';
    }catch(e){error(e,signal);}
  };
  for(const name of ['start','end'])el(name).value=params.get(name+'_s')||el(name).value;
  el('analysis').onchange=e=>['trial','start','end'].includes(e.target.id)?load():reset();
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
    }catch(e){error(e,signal);}
  })();
})();
