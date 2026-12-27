(() => {
  const byId = id => document.getElementById(id);
  const phases = {configured:'已配置',ready:'待开始',running:'采集中',stopping:'正在封存',sealed:'采集已结束',
    failed:'采集失败',importing:'归档中',indexed:'已入库',import_failed:'导入失败'};
  const field=Workspace.area==='settings';
  const request=(path,body)=>agentJSON(path,body);
  async function refresh() {
    try {
      const items=(await request('tasks')).items.filter(i=>(i.purpose==='field')===field);
      byId('lab').hidden=false;
      const root=byId('task-rows');
      root.textContent=items.length?"":"暂无本机预配置任务";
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
          button.onclick=async()=>{
            if(!confirm(id+' · '+label+'。该操作影响本机任务及所有关联场次，继续？'))return;
            button.disabled=true;
            try {
              const res=await request(action==='create'?'trials':'trials/'+id+'/'+action,{trial_id:id});
              byId('task-msg').textContent=id+' · '+phases[res.phase]+(field?'。请在下方核实来源。':'。入库后请到证据查询查看。');
            }catch(e){byId('task-msg').textContent=e.message;}
          };
          div.append(button);
        }
        root.append(div);
      }
    } catch {byId('task-rows').replaceChildren();byId('task-msg').textContent='暂时无法读取任务状态';}
    finally {timer=setTimeout(refresh,3000);}
  }
  let timer;window.addEventListener("pagehide",()=>clearTimeout(timer));refresh();
})();
