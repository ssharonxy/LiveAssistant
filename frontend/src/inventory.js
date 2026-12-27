window.Inventory=(()=>{
  const groups=[['助手主机','管理',1],['管理电脑','管理',2],['视频切换台','制作',1],['调音台','制作',1],
    ['摄像机','摄像机',3],['主编码器','编码',1],['备用编码器','编码',1],['返看终端','返看',2]];
  const modes={static:'静态',dhcp:'DHCP',none:'无 IP',gateway:'网关'};
  const esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const key=p=>p.device_id+':'+p.port_id;
  const uid=()=>crypto.randomUUID().slice(0,12);
  const $=id=>document.getElementById(id);
  const field=(name,label,value='',attrs='')=>`<label>${label}<input name="${name}" value="${esc(value)}" ${attrs}></label>`;
  const mode=value=>`<label>地址方式<select name="mode">${Object.entries(modes).map(([k,v])=>`<option value="${k}" ${k===value?'selected':''}>${v}</option>`).join('')}</select></label>`;
  function template(devices=[]){
    return groups.map(([name,use,count],i)=>{
      const existing=devices.filter(d=>d.group===name);
      const first=existing[0];
      return {group:name,name:first?.name.replace(/\d{2}$/,'')||name,use:first?.use||use,
        count:devices.length?existing.length:count,port:first?.ports[0]?.port_id||'LAN',mode:first?.ports[0]?.mode||'static',index:i};
    });
  }
  function expand(rows,devices=[],batch=uid()){
    const out=devices.filter(d=>!rows.some(r=>r.group===d.group));
    for(const r of rows){
      const old=devices.filter(d=>d.group===r.group);
      if(!Number.isInteger(r.count)||r.count<0||r.count>500)throw Error('每组数量应在 0 至 500 之间');
      for(let i=0;i<r.count;i++){
        const suffix=String(i+1).padStart(2,'0');
        const id=`studio-${r.index}-${String(i+1).padStart(3,'0')}-${batch}`;
        out.push(old[i]||{device_id:id,group:r.group,name:(r.name||r.use||'设备')+(r.count>1?suffix:''),use:r.use||'通用',
          placeholder:true,role:r.index===5?'主':r.index===6?'备':'',critical:[2,5].includes(r.index),ports:[{port_id:r.port,mode:r.mode}]});
      }
    }
    return out;
  }
  function rowHTML(r,countsOnly=false){
    const ro=countsOnly?'readonly':'';
    return `<div class="fields template-row">${field('name','设备名称',r.name,ro)}${field('use','用途',r.use,ro)}
      ${field('count','数量',r.count,'type="number" min="0" max="500" required')}${field('port','接口',r.port,ro+' required')}
      ${countsOnly?'':mode(r.mode)}</div>`;
  }
  function rowData(el,r){
    const read=k=>el.querySelector('[name='+k+']')?.value.trim();
    return {...r,name:read('name'),use:read('use'),count:Number(read('count')),port:read('port'),mode:read('mode')||r.mode};
  }

  async function mount(){
    const ui=window.Workspace;
    const root=$('inventory');
    if(!root||location.hash==='#ipam')return;
    const {url,api}=ui;
    const activityID=ui.id;
    const db=await api('ipam/inventory');
    const devices=db.devices, planned=new Map(db.current?.plan.ports.map(p=>[key(p),p]));
    const picked=new Set();
    let summary;
    try{summary=await api('field/summary')}catch{/* Inventory is independent of live telemetry. */}
    if(location.hash==='#ipam'||ui.id!==activityID)return;
    const status=new Map(summary?.revision===db.revision?summary.devices.map(d=>[d.device_id,d.status]):[]);
    function dialog(title,html,save){
      const dlg=$('device-dialog');
      dlg.innerHTML=`<form><div class="spread"><h2>${title}</h2><button type="button" id="cancel-edit">取消</button></div>
        ${html}<p role="alert"></p><button class="primary">保存到本场清单</button></form>`;
      $('cancel-edit').onclick=()=>dlg.close();
      const form=dlg.querySelector('form');
      form.onsubmit=async e=>{
        e.preventDefault();
        const btn=form.querySelector('.primary');
        btn.disabled=true;
        try{
          const data=save(new FormData(form));
          if(!data)return;
          await api('ipam/inventory',{base_revision:db.revision,devices:data},'PUT');
          dlg.close();await mount();
        }catch(e){form.querySelector('[role=alert]').textContent=e.message}
        finally{btn.disabled=false}
      };
      dlg.showModal();
    }
    function edit(d){
      const ports=d?.ports||[{port_id:'LAN',mode:'static'}];
      const jack=(p,i)=>`<fieldset data-jack><legend>接口 ${i+1}</legend><div class="fields">
        ${field('port','接口编号',p.port_id,'required '+(d&&i<ports.length?'readonly':''))}${mode(p.mode)}${field('purpose','网口用途',p.use)}
        ${field('actual','实际 IP',p.observed_ip)}
        ${field('observed_mask','实测掩码',p.observed_mask,'placeholder="255.255.255.0"')}
        ${field('observed_gateway','实测网关',p.observed_gateway)}
        ${field('observed_domain','实测地址域（场地:地址域）',p.observed_domain,'placeholder="local:main"')}${field('source','核对来源',p.source||'人工核对')}
        ${field('at','核对时间',p.observed_at?localTime(p.observed_at):'','type="datetime-local" step="1"')}
        <button type="button" data-remove>移除接口</button></div></fieldset>`;
      dialog(d?'编辑与核对 · '+esc(d.device_id):'添加设备',`<div class="fields">
        ${field('name','名称',d?.name,'required') }${field('use','用途',d?.use||'通用','required list="uses"') }${field('model','型号',d?.model)}
        ${field('role','角色',d?.role)}<label>主备关联<select name="peer"><option value="">无</option>${devices.filter(x=>x!==d).map(x=>`<option value="${esc(x.device_id)}" ${d?.peer===x.device_id?'selected':''}>${esc(x.name)} · ${esc(x.device_id)}</option>`).join('')}</select></label>
        <label><input type="checkbox" name="critical" ${d?.critical?'checked':''}> 关键设备</label>
        <label><input type="checkbox" name="placeholder" ${d?.placeholder?'checked':''}> 身份待确认</label></div>
        <p>核对设备身份和网口后填写实测值。时间留空时，新增或更改地址按保存时间记录。实测参数按现场核对结果填写，未核实可留空。</p>
        <div id="jacks">${ports.map(jack).join('')}</div><button type="button" id="add-jack">＋ 接口</button>`,f=>{
        const obj={...d,device_id:d?.device_id||'dev-'+uid(),name:f.get('name').trim(),use:f.get('use').trim(),model:f.get('model').trim(),
          role:f.get('role').trim(),peer:f.get('peer'),critical:f.has('critical'),placeholder:f.has('placeholder'),ports:[]};
        for(const el of document.querySelectorAll('[data-jack]')){
          const read=k=>el.querySelector('[name='+k+']').value.trim();
          const j={port_id:read('port'),use:read('purpose'),mode:read('mode')};
          const prior=ports.find(x=>x.port_id===j.port_id);
          if(read('actual')){
            const at=read('at');
            const fields=['observed_mask','observed_gateway','observed_domain'];
            for(const k of fields)j[k]=read(k);
            const changed=prior?.observed_ip!==read('actual')||fields.some(k=>(prior?.[k]||'')!==j[k]);
            const useNow=!at||changed&&prior?.observed_at&&localTime(prior.observed_at)===at;
            Object.assign(j,{observed_ip:read('actual'),observed_at:(useNow?new Date():new Date(at)).toISOString(),source:read('source')});
          }
          obj.ports.push(j);
        }
        return d?devices.map(x=>x===d?obj:x):[...devices,obj];
      });
      let seq=ports.length;
      $('add-jack').onclick=()=>$('jacks').insertAdjacentHTML('beforeend',jack({port_id:'LAN'+(seq+1),mode:'static'},seq++));
      $('jacks').onclick=e=>{if(e.target.hasAttribute('data-remove')&&confirm('移除此接口及核对信息？已引用的接口无法删除。'))e.target.closest('fieldset').remove()};
    }
    function batch(studio){
      const rows=studio?template(devices):[{group:'batch-'+uid(),name:'',use:'通用',count:1,port:'LAN',mode:'static',index:0}];
      const adjust=studio&&!!devices.length;
      dialog(studio?'工作室模板':'批量录入',`<p>${adjust?'仅调整数量，已有设备保留名称与核对信息。其他字段请逐台编辑。':'生成后可逐台补全档案。'}</p><div id="groups">${rows.map(r=>rowHTML(r,adjust)).join('')}</div>
        ${studio?'':'<button id="more-group" type="button">＋ 设备组</button>'}`,()=>{
        const next=expand([...$('groups').children].map((el,i)=>rowData(el,rows[i])),devices);
        const removed=devices.filter(d=>!next.includes(d));
        if(removed.length&&!confirm('将移除以下设备，已锁定或关联的接口须先解除引用。\n'+removed.map(d=>d.name+' '+d.ports.map(p=>[p.port_id,planned.get(d.device_id+':'+p.port_id)?.ip,p.observed_ip,p.source].filter(Boolean).join(' ')).join('、')).join('\n')))return;
        return next;
      });
      if(!studio)$('more-group').onclick=()=>{
        const r={...rows[0],group:'batch-'+uid(),index:rows.length};rows.push(r);$('groups').insertAdjacentHTML('beforeend',rowHTML(r));
      };
    }
    root.innerHTML=`<div class="toolbar"><input id="find-device" aria-label="搜索设备" placeholder="名称、型号或 IP">
      <select id="filter-device" aria-label="筛选状态"><option value="">全部状态</option><option>需处理</option><option>待核实</option><option>检查正常</option><option>未纳入</option></select>
      <button id="add-device">添加设备</button><button id="batch">批量录入</button><button id="import-dev">导入</button>
      ${!devices.length||devices.some(d=>groups.some(g=>g[0]===d.group))?'<button id="studio">工作室模板</button>':''}
      <button class="primary" id="plan-selection">一键规划 IP</button>
      ${db.current?'<button id="precheck">开播前检查</button>':''}</div>
      <p id="device-count"></p><div id="device-list" class="sheet"></div><dialog id="device-dialog"></dialog>
      <datalist id="uses">${['管理','制作','摄像机','编码','返看','网络基础','通用'].map(s=>'<option>'+s+'</option>').join('')}</datalist>`;
    if($('precheck'))$('precheck').onclick=async()=>{
      const button=$('precheck');
      button.disabled=true;
      try{
        const result=await api('field/checks',{base_revision:db.revision,version:db.current.revision,
          port_keys:picked.size?[...picked]:undefined});
        if(activityID!==ui.id||location.hash==='#ipam')return;
        $('notice').textContent='已检查 · '+result.last_check.note+'。仅使用已有记录。';
        await mount();
      }catch(e){$('notice').textContent=e.message}
      finally{button.disabled=false}
    };
    $('add-device').onclick=()=>edit();
    $('batch').onclick=()=>batch(false);
    if($('studio'))$('studio').onclick=()=>batch(true);
    $('import-dev').onclick=()=>{
      dialog('导入设备',`<p>每行按名称、用途、型号、网口、地址方式排列，以英文逗号或制表符分隔。后 3 项可省略，地址方式可填 static、dhcp、none。每行新建一台设备。</p>
        <input type="file" id="dev-file" accept=".csv,.txt"><textarea name="lines" id="dev-lines" required rows="8" placeholder="摄像机01,摄像机,,LAN,static"></textarea>`,f=>{
        const data=f.get('lines').trim().split(/\r?\n/).filter(Boolean).map((line,i)=>{
          const [name,use,model='',port_id='LAN',mode='static',...extra]=line.split(/[,\t]/).map(s=>s.trim());
          if(!name||!use||extra.length||!modes[mode])throw Error('请核对第 '+(i+1)+' 行');
          return {device_id:'dev-'+uid(),name,use,model,ports:[{port_id,mode}]};
        });
        return [...devices,...data];
      });
      $('dev-file').onchange=async()=>{$('dev-lines').value=await $('dev-file').files[0].text()};
    };
    const params=new URLSearchParams(location.search);
    $('filter-device').value=params.get('status')||'';
    $('find-device').value=params.get('port')||'';
    function list(){
      const q=$('find-device').value.toLowerCase(),filter=$('filter-device').value;
      const result=[];
      devices.forEach((d,i)=>{
        const state=status.get(d.device_id)||'待核实';
        if(filter&&state!==filter)return;
        const rows=d.ports?.length?d.ports:[{port_id:'',mode:'none'}];
        const matches=rows.filter(p=>[d.name,d.model,d.device_id+':'+p.port_id,p.observed_ip,planned.get(d.device_id+':'+p.port_id)?.ip].join(' ').toLowerCase().includes(q));
        if(!matches.length)return;
        result.push(`<tr><td><strong>${esc(d.name)}</strong> ${esc(d.role)} ${d.critical?' · 关键':''} ${d.placeholder?' · 身份待确认':''}
          <small>${esc(d.use)} · ${esc(d.model)} ${esc(d.device_id)}</small></td>
          <td><span class="badge" data-state="${state}">${state}</span></td><td>${matches.map(p=>{
            const k=d.device_id+':'+p.port_id,a=planned.get(k);
            return `<div class="portline"><label><input type="checkbox" value="${esc(k)}" ${picked.has(k)?'checked':''} ${p.mode==='none'?'disabled':''}> ${esc(p.port_id||'无接口')}</label>
              <span>${esc(a?.ip||modes[p.mode])}${a?.locked?' · 锁定':''}</span><span>${esc(p.observed_ip||'未取得')} ${a?.ip&&p.observed_ip&&a.ip!==p.observed_ip?'<b class="danger">不一致</b>':''}</span></div>`;
          }).join('')}</td><td><button data-edit="${i}">编辑 / 核对</button> <a href="${url('topology.html',{device:d.device_id})}">连接</a> <a href="${url('issues.html',{device:d.device_id})}">检查</a></td></tr>`);
      });
      $('device-count').textContent=`本场共 ${devices.length} 台 · 当前显示 ${result.length} 台 · ${db.current?'确认版 v'+db.current.revision:'尚未确认规划'}`;
      $('device-list').innerHTML=result.length?`<table><thead><tr><th>设备</th><th>检查状态</th><th><div class="portline"><span>接口</span><span>规划 IP</span><span>实际 IP</span></div></th><th>操作</th></tr></thead><tbody>${result.join('')}</tbody></table>`:'<p>暂无符合条件的设备。可添加设备，或从工作室模板开始。</p>';
    }
    $('find-device').oninput=$('filter-device').onchange=list;
    $('device-list').onclick=e=>{if(e.target.dataset.edit!=null)edit(devices[e.target.dataset.edit])};
    const planningURL=()=>url('devices.html',picked.size?{ports:[...picked].join(',')}:{})+'#ipam';
    const updateLinks=()=>{
      $('ip-tabs').querySelector('a[href*="#ipam"]').href=planningURL();
      if($('precheck'))$('precheck').textContent=picked.size?'检查所选网口（'+picked.size+'）':'开播前检查';
    };
    updateLinks();
    $('device-list').onchange=e=>{
      if(e.target.type!=='checkbox')return;
      picked[e.target.checked?'add':'delete'](e.target.value);
      updateLinks();
    };
    $('plan-selection').onclick=()=>{
      if(!picked.size&&!confirm(devices.length?'未勾选网口，将带入本场全部适用网口，进入后可调整范围。':'本场为空，使用可编辑的 12 台工作室模板？'))return;
      location.href=planningURL();
    };
    list();
  }
  function localTime(value){
    const date=new Date(value);
    return new Date(date-date.getTimezoneOffset()*60000).toISOString().slice(0,19);
  }
  return {mount,template,expand,rowHTML,rowData,modes,esc,key,uid,field,localTime};
})();
