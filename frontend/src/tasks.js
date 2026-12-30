(() => {
  const byId = id => document.getElementById(id);
  const phases = {configured:'已配置',ready:'待开始',running:'采集中',stopping:'正在封存',sealed:'采集已结束',
    failed:'采集失败',importing:'归档中',indexed:'已入库',import_failed:'导入失败'};
  const field=Workspace.area==='settings';
  const request=(path,body)=>agentJSON(path,body);
  const busy=new Set();
  let disposed=false;
  async function refresh() {
    try {
      const items=(await request('tasks')).items.filter(i=>(i.purpose==='field')===field);
      if(disposed)return;
      byId('lab').hidden=false;
      const root=byId('task-rows');
      root.textContent=items.length?"":field?"暂无本机预配置任务":"未发现科研任务。请检查 Agent 启动参数 -lab 及预授权科研配置。已有归档仍可查询。";
      for (const item of items.sort((a,b)=>a.trial_id.localeCompare(b.trial_id))) {
        const div=document.createElement('div');
        div.className='toolbar';
        const id=item.trial_id;
        div.textContent=[id,item.mode || '本地归档',item.agent_a?'Agent A':'',item.agent_b?'Agent B':'',
          phases[item.phase],item.agent?.phase].filter(Boolean).join(' · ');
        for (const [label,action,show] of [['创建记录','create',item.phase==='configured'],
          ['开始','start',item.phase==='ready'&&(item.agent_a||item.agent_b)],['停止','stop',item.phase==='running'],
          ['校验并导入','import',['sealed','import_failed'].includes(item.phase)||(item.phase==='ready'&&!item.agent_a&&!item.agent_b)]]) {
          if (!show||field&&action==='import') continue;
          const button=document.createElement('button');
          button.textContent=label;
          button.disabled=busy.has(id);
          button.onclick=async()=>{
            if(busy.has(id))return;
            if(!confirm(id+' · '+label+'。该操作影响本机任务及所有关联场次，继续？'))return;
            busy.add(id);button.disabled=true;
            try {
              const res=await request(action==='create'?'trials':'trials/'+id+'/'+action,{trial_id:id});
              byId('task-msg').textContent=id+' · '+phases[res.phase]+(field?'。请在下方核实来源。':'。入库后请到证据查询查看。');
            }catch(e){byId('task-msg').textContent=id+' · '+(e.status===409?'任务状态已变更或授权到期，请核对采集状态':e.message);}
            finally{busy.delete(id);button.disabled=false;}
          };
          div.append(button);
        }
        root.append(div);
      }
    } catch {byId('task-rows').replaceChildren();byId('task-msg').textContent='暂时无法读取任务状态';}
    finally {if(!disposed)timer=setTimeout(refresh,3000);}
  }
  let timer;window.addEventListener("pagehide",()=>{disposed=true;clearTimeout(timer)});window.addEventListener('pageshow',e=>{if(e.persisted){disposed=false;refresh()}});refresh();
})();
