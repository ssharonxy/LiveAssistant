(() => {
  const byId = id => document.getElementById(id);
  const phases = {configured:'已配置',ready:'待开始',running:'采集中',stopping:'正在封存',sealed:'采集已结束',
    failed:'采集失败',importing:'归档中',indexed:'已入库',import_failed:'导入失败'};
  let token;
  async function request(path, body) {
    token ??= (await (await fetch('/api/v1/session')).json()).token;
    const r = await fetch('/api/v1/'+path,{headers:{'X-LiveAssistant-Token':token,'Content-Type':'application/json'},
      method:body?'POST':'GET',body:body && JSON.stringify(body),signal:AbortSignal.timeout(4000)});
    if (!r.ok) throw Error('任务请求失败 HTTP '+r.status);
    return r.json();
  }
  async function refresh() {
    try {
      const {items} = await request('tasks');
      byId('lab').hidden=!items.length;
      const root=byId('task-rows');
      root.replaceChildren();
      for (const item of items.sort((a,b)=>a.trial_id.localeCompare(b.trial_id))) {
        const div=document.createElement('div');
        div.className='toolbar';
        const id=item.trial_id;
        div.textContent=[id,item.mode || '本地归档',item.agent_a?'Agent A':'',item.agent_b?'Agent B':'',
          phases[item.phase],item.agent?.phase].filter(Boolean).join(' · ');
        for (const [label,action,show] of [['创建记录','create',item.phase==='configured'],
          ['开始','start',item.phase==='ready'&&(item.agent_a||item.agent_b)],['停止','stop',item.phase==='running'],
          ['校验并导入','import',['sealed','import_failed'].includes(item.phase)||(item.phase==='ready'&&!item.agent_a&&!item.agent_b)]]) {
          if (!show) continue;
          const button=document.createElement('button');
          button.textContent=label;
          button.onclick=async()=>{
            button.disabled=true;
            try {
              const res=await request(action==='create'?'trials':'trials/'+id+'/'+action,{trial_id:id});
              byId('task-msg').textContent=id+' · '+phases[res.phase]+'。入库后请刷新下方清单。';
            }catch(e){byId('task-msg').textContent=e.message;}
          };
          div.append(button);
        }
        root.append(div);
      }
    } catch {token=null;byId('task-rows').replaceChildren();byId('task-msg').textContent='暂时无法读取任务状态';}
    finally {setTimeout(refresh,2000);}
  }
  refresh();
})();
