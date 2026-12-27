// Single-network workflow. The expert editor and this view share the same
// in-memory plan, review dialog, revision guard and version history.
window.Studio=ui=>{
  const {$,click,btn,preview,request,render,changed,problems,review,modal,ref}=ui;
  const {template,expand,rowHTML,rowData,esc,field,modes,uid}=Inventory;
  const {range,ipText}=IPv4;
  function initial({db,plan}){
    const byID=new Map((db.draft?.devices||[]).map(d=>[d.device_id,d]));
    for(const d of db.devices||[])byID.set(d.device_id,d);
    const devices=[...byID.values()];
    const subnet=plan.subnets[0];
    const scope=new URLSearchParams(location.search);
    const selection=scope.get('ports');
    const s={devices,rows:!devices.length&&!plan.ports.length?template():null,batch:uid(),
      cidr:subnet?.cidr||'',gateway:subnet?.gateway||'',approved:false,selected:selection?new Set(selection.split(',')):null,
      reserved:'',dhcp:'',site_id:subnet?.site_id||'local',scope_id:subnet?.scope_id||'main'};
    for(const kind of ['reserved','dhcp'])s[kind]=(subnet?.ranges||[]).filter(r=>r.kind===kind).map(r=>r.first+'-'+r.last).join(', ');
    return s;
  }
  function rows(s){return s.rows?expand(s.rows,[],s.batch):s.devices}
  function ports(plan,s){
    const index=new Map(plan.ports.map(p=>[ref(p),{...p}]));
    for(const d of rows(s))for(const j of d.ports||[]){
      const k=d.device_id+':'+j.port_id;
      let p=index.get(k);
      if(!p){
        p={device_id:d.device_id,port_id:j.port_id,mode:j.mode,ip:'',locked:false,subnet_id:j.mode==='none'?'':plan.subnets[0]?.id||'studio'};
        index.set(k,p);
      }
      p.device_name=d.name;p.observed_ip=j.observed_ip||'';p.observed_at=j.observed_at||'';
    }
    return [...index.values()];
  }
  function selection(plan,s){
    const all=ports(plan,s);
    s.selected??=new Set(all.filter(p=>p.mode!=='none').map(ref));
    return all;
  }
  async function calculate(ctx){
    const {plan,activity,g}=ctx,s=g.studio;
    if(!activity)throw Error('请先选择或新建活动');
    if($('area').querySelector(':invalid'))throw Error('请核实数量和接口');
    if(!s.approved)throw Error('请先确认现场网络和设备范围');
    const net=range(s.cidr);
    if(!net||net.cidr!==s.cidr)throw Error('请填写规范的私有 IPv4 网段和前缀长度，例如 192.168.10.0/24');
    const subnet={...(plan.subnets[0]||{id:'studio',name:'现场网络'}),cidr:s.cidr,gateway:s.gateway,
      site_id:s.site_id,scope_id:s.scope_id,ranges:[]};
    for(const kind of ['reserved','dhcp']){
      for(const interval of s[kind].split(/[,，]/).map(x=>x.trim()).filter(Boolean)){
        const ends=interval.split('-').map(x=>x.trim());
        if(ends.length>2)throw Error('请核实区间，每组使用起始 IP-结束 IP');
        subnet.ranges.push({kind,first:ends[0],last:ends[1]??ends[0]});
      }
    }
    const all=selection(plan,s);
    const targets=all.filter(p=>s.selected.has(ref(p))&&p.mode!=='none');
    if(!targets.length)throw Error('请勾选本次规划的网口');
    const existing=new Set(plan.ports.map(ref));
    const candidate={...plan,subnets:[subnet],ports:all.filter(p=>s.selected.has(ref(p))||existing.has(ref(p)))};
    for(const p of candidate.ports)if(p.mode==='gateway'&&!p.ip)p.ip=subnet.gateway;
    const selectedIDs=new Set(targets.map(p=>p.device_id));
    const devices=rows(s).filter(d=>!s.rows||selectedIDs.has(d.device_id)||d.ports.every(p=>p.mode==='none'));
    const data=await preview(candidate,'plan_devices',{devices,subnet_id:subnet.id,port_keys:targets.map(ref)});
    if(!data.applicable)throw Error(data.report.issues.filter(i=>!i.warning&&i.code!=='PENDING').map(i=>i.message).join(' '));
    return {...data,devices,form:null,studio:true};
  }
  function mount(ctx){
    const {plan,g,activity,db}=ctx;
    if(!activity){$('area').innerHTML='<div class="ip-panel">选择活动后，可从 12 台工作室设备模板开始，或带入已有清单。</div>';return}
    if(plan.subnets.length>1){$('area').innerHTML='<div class="ip-panel">已有多个子网，请切换专家版核实网口归属。</div>';return}
    const s=g.studio??=initial(ctx);
    const all=new Map(selection(plan,s).map(p=>[ref(p),p]));
    const result=g.candidate;
    const shown=result?.plan||plan;
    const occupancy=shown.ports.filter(p=>p.ip).length;
    const keep=plan.ports.filter(p=>p.ip).length;
    const net=shown.subnets[0];
    const fixed=plan.subnets.length>0;
    const old=new Map(plan.ports.map(p=>[ref(p),p]));
    const use=new Map(rows(s).map(d=>[d.device_id,d.use]));
    const config=p=>[p.device_name,p.device_id,p.port_id,use.get(p.device_id),modes[p.mode],p.ip,range(net?.cidr)?.mask,net?.gateway].join(' · ');
    const summary=shown.ports.length?`<div class="ip-panel" id="ip-results" tabindex="-1">
      <div class="ip-spread"><h3>${result?'配置预览':db.draft?'已存草案':'设备配置'} · ${shown.ports.length} 个接口${result?'，保留 '+keep+' 个地址，新增 '+(occupancy-keep)+' 个':''}</h3>
      <input id="ip-filter" placeholder="名称、网口或状态" aria-label="筛选配置">${result?btn('save-result','保存草案','primary'):''}</div>
      <p class="hint">${esc(net?.cidr)}　掩码 ${range(net?.cidr)?.mask||'—'}　网关 ${esc(net?.gateway||'未登记')}　剩余可推荐 ${(result?.report||ctx.report).statistics[0]?.available??'—'}</p>
      ${result?problems(result.report):''}<div class="sheet"><table><thead><tr><th>设备 / 网口</th><th>用途</th><th>方式</th><th>规划 IP</th><th>实际 IP</th><th>分配结果</th><th>操作</th></tr></thead><tbody>
      ${shown.ports.map((p,i)=>{
        const j=all.get(ref(p)),actual=j?.observed_ip;
        return `<tr id="ip-row${i}"><td>${esc(p.device_name)} / ${esc(p.port_id)}<small>${esc(p.device_id)}</small></td>
        <td>${esc(use.get(p.device_id))}</td><td>${modes[p.mode]}</td><td>${esc(p.ip||'—')}</td><td>${esc(actual||'未取得')} ${actual&&p.ip&&actual!==p.ip?'· 不一致':''}</td>
        <td>${p.locked?'锁定':p.ip?result&&!old.get(ref(p))?.ip?'新增地址':'保留原址':modes[p.mode]}</td>
        <td>${btn('copy'+i,'复制配置')} ${result&&p.mode==='static'&&!p.locked&&!old.get(ref(p))?.ip?btn('replace'+i,'换址'):''}</td></tr>`;
      }).join('')}</tbody></table></div></div>`:'';
    $('area').innerHTML=summary+`<div class="ip-panel">
      <div class="ip-spread"><h3>现场网络</h3>${!fixed?btn('adapter','从本机网卡带入'):''}</div>
      <div class="fields">${field('cidr','授权网段',s.cidr,fixed?'readonly':'placeholder="192.168.10.0/24"')}
      ${field('gateway','网关（无则留空）',s.gateway)}${field('dhcp','DHCP 池（无则留空）',s.dhcp)}</div>
      <details><summary>预留范围、场地和地址域</summary><div class="fields">${field('reserved','预留区间',s.reserved)}
      ${field('site_id','场地',s.site_id,fixed?'readonly':'')}${field('scope_id','地址域',s.scope_id,fixed?'readonly':'')}</div></details>
      <p class="hint">区间用起始 IP-结束 IP，多段用逗号隔开。请将未授权地址列入预留。/24 默认按用途分配，通用补位为 .60 至 .79，其他前缀使用全部未排除的主机地址。</p>
      ${!fixed?btn('policy','填入 /24 工作室区间'):''}
      ${s.rows?'<details id="ip-template"><summary>工作室模板 · 编辑设备、用途和数量</summary><p>确认版本后同步清单。默认管理 3 台、制作 2 台、摄像机 3 台、编码 2 台、返看 2 台。</p>'+s.rows.map(r=>rowHTML(r)).join('')+'</details>':''}
      <details id="ip-scope"><summary id="ip-total"></summary><div class="fields" id="ip-checks"></div></details>
      <div class="ip-spread"><label class="ip-check"><input id="ip-approved" type="checkbox" ${s.approved?'checked':''}>已核实可互通范围、网关、地址池及设备归属</label>
      ${btn('generate','一键规划 IP','primary')}</div></div>`;
    if($('results')){
      const heads=[...$('results').querySelectorAll('th')];
      for(const row of $('results').querySelectorAll('tbody tr'))[...row.cells].forEach((cell,i)=>cell.dataset.label=heads[i].textContent);
    }
    function update(){
      const list=selection(plan,s).filter(p=>p.mode!=='none');
      s.lastKeys=list.map(ref);
      const count=list.filter(p=>s.selected.has(ref(p))).length;
      $('total').textContent=`本次范围 · 已选 ${count} / ${list.length} 个网口，展开调整`;
      $('generate').disabled=!count||!s.approved;
      $('checks').innerHTML=list.map(p=>`<label class="ip-check"><input type="checkbox" value="${esc(ref(p))}" ${s.selected.has(ref(p))?'checked':''}>${esc(p.device_name)} / ${esc(p.port_id)} · ${esc(p.ip||modes[p.mode])}</label>`).join('');
    }
    update();
    function invalidate(){
      g.changed=true;g.candidate=null;changed();
      if(result&&$('results'))$('results').remove();
    }
    $('area').oninput=e=>{
      const el=e.target;
      if(el.id==='ip-filter'){
        shown.ports.forEach((p,i)=>{$('row'+i).hidden=!($('row'+i).textContent+config(p)).includes(el.value.trim())});return;
      }
      invalidate();
      if(el.id==='ip-approved')s.approved=el.checked;
      else {
        s.approved=false;$('approved').checked=false;
        if(el.closest('#ip-checks')){
          s.selected[el.checked?'add':'delete'](el.value);
          const list=$('checks').querySelectorAll('input');
          $('total').textContent=`本次范围 · 已选 ${[...list].filter(v=>v.checked).length} / ${list.length} 个网口，展开调整`;
          $('generate').disabled=true;return;
        }
        else if(el.closest('.template-row')){
          const before=new Set(s.lastKeys);
          s.rows=[...$('area').querySelectorAll('.template-row')].map((row,i)=>rowData(row,s.rows[i]));
          for(const row of s.rows)row.count=Number.isInteger(row.count)?Math.max(0,Math.min(500,row.count)):0;
          if($('area').querySelector(':invalid')){$('generate').disabled=true;return}
          for(const p of ports(plan,s))if(!before.has(ref(p)))s.selected.add(ref(p));
        }else if(el.name)s[el.name]=el.value.trim();
      }
      update();
    };
    if(ctx.focus&&shown.ports.some(p=>ref(p)===ctx.focus)){
      const index=shown.ports.findIndex(p=>ref(p)===ctx.focus);
      $('row'+index).classList.add('located');$('row'+index).scrollIntoView({block:'center'});
    }
    click('policy',()=>{
      const n=range(s.cidr);
      if(!n||n.size!==256)throw Error('请先填写 /24 网段');
      const ip=v=>ipText(n.lo+v);
      s.reserved=ip(80)+'-'+ip(99)+', '+ip(200)+'-'+ip(254);s.dhcp=ip(100)+'-'+ip(199);
      s.approved=false;invalidate();render();
    });
    click('adapter',async()=>{
      const {data}=await request('ipam/tools',{action:'get_network_interfaces'});
      modal('选择现场网络',data.interfaces.map((a,i)=>btn('nic'+i,esc(a.id+' · '+a.address+' · '+a.cidr))).join('')||'暂无已选 IPv4 网卡');
      data.interfaces.forEach((a,i)=>click('nic'+i,()=>{s.cidr=a.cidr;s.approved=false;invalidate();$('dialog').close();render()}));
    });
    click('generate',async()=>{g.candidate=await calculate(ctx);changed();render();ui.focus($('results'))});
    click('save-result',()=>review(result));
    shown.ports.forEach((p,i)=>{
      click('copy'+i,async()=>{await navigator.clipboard.writeText(config(p));$('copy'+i).textContent='已复制'});
      click('replace'+i,()=>{
        modal('更换候选 · '+p.device_name,field('ip','静态地址',p.ip,'required'),'重新校验',async v=>{
          const next=structuredClone(result.plan);
          next.ports[i].ip=v.ip.trim();
          const data=await preview(next,'plan_devices',{devices:result.devices,subnet_id:net.id,port_keys:next.ports.filter(v=>s.selected.has(ref(v))).map(ref)});
          if(!data.applicable||data.report.issues.some(x=>x.code==='OBSERVED_USED'&&x.ref===ref(p)))throw Error(data.report.issues.map(x=>x.message).join(' '));
          g.candidate={...result,...data};render();
        });
      });
    });
  }
  return {mount,calculate};
};
