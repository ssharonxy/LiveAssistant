// Single-subnet workflow. The Agent owns allocation, intervals and next-IP suggestions.
window.Studio=ui=>{
  const {$,click,btn,preview,request,render,changed,problems,review,modal,ref,adopt}=ui;
  const {template,expand,rowHTML,rowData,esc,field,modes,uid}=Inventory;
  const {range,ipText}=IPv4;
  const intervals=list=>(list||[]).map(x=>x.first===x.last?x.first:x.first+'–'+x.last).join('、')||'无';
  const inputRanges=list=>(list||[]).map(x=>x.first+'-'+x.last).join(', ');
  function parse(value){
    return value.split(/[,，]/).map(x=>x.trim()).filter(Boolean).map(text=>{
      const [first,last=first,...rest]=text.split('-').map(x=>x.trim());
      if(rest.length||!first||!last)throw Error('区间请填写起始 IP-结束 IP，多段用逗号分隔');
      return {first,last};
    });
  }
  function initial({db,plan,g,studioForm:form,draftDevices}){
    const byID=new Map(draftDevices.map(d=>[d.device_id,d]));
    for(const d of db.devices||[])byID.set(d.device_id,d);
    const devices=[...byID.values()];
    const subnet=plan.subnets[0];
    const selection=new URLSearchParams(location.search).get('ports');
    const selected=selection?.split(',')||(db.draft&&form?.selected);
    const groups=form?.rows?.length?structuredClone(form.rows):!form&&!devices.length&&!plan.ports.length?template():[];
    const batch=form?.batch||uid();
    const minimum=groups.map(()=>0);
    const savedCounts=groups.map(r=>form?.rows?.length?r.count:0);
    // Only regenerate the uncommitted portion of a group. A manually added
    // device with the same name always retains its own identity.
    for(const id of [...byID.keys(),...plan.ports.map(p=>p.device_id)]){
      const m=/^studio-(\d+)-(\d+)-(.+)$/.exec(id);
      if(m&&m[3]===batch&&groups[m[1]])minimum[m[1]]=Math.max(minimum[m[1]],Number(m[2]));
    }
    return {devices,rows:groups,batch,minimum,savedCounts,
      cidr:subnet?.cidr||'',gateway:subnet?.gateway||'',approved:false,
      selected:g.scope||(selected?new Set(selected):null),
      authorized:inputRanges(subnet?.static_ranges),no_dhcp:!!form?.no_dhcp,
      reserved:inputRanges(subnet?.ranges?.filter(r=>r.kind==='reserved')),
      dhcp:inputRanges(subnet?.ranges?.filter(r=>r.kind==='dhcp')),
      site_id:subnet?.site_id||'local',scope_id:subnet?.scope_id||'main'};
  }
  function rows(s){
    const known=new Map(s.devices.map(d=>[d.device_id,d]));
    for(const d of expand(s.rows,[],s.batch)){
      const [,i,n]=d.device_id.split('-');
      // A previous row count is a snapshot, not authorization to recreate
      // missing inventory entries. Only expand newly requested members.
      if(Number(n)>(s.savedCounts[i]||0)&&!known.has(d.device_id))known.set(d.device_id,d);
    }
    return [...known.values()];
  }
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
    const list=[...index.values()];
    s.selected??=new Set(list.filter(p=>p.mode!=='none').map(ref));
    return list;
  }
  const check=data=>{
    if(!data.applicable)throw Error(data.report.issues.filter(i=>!i.warning&&i.code!=='PENDING').map(i=>i.ref+' '+i.message).join(' '));
    return data;
  };
  async function calculate(ctx){
    const {plan,activity,g}=ctx,s=g.studio;
    if(!activity)throw Error('请先选择或新建活动');
    if(s.rows.reduce((n,r)=>n+r.count,0)>10000)throw Error('设备总数不能超过 10000 台');
    if($('area').querySelector(':invalid')||s.rows.some(r=>!r.name||!r.port||!r.use))throw Error('请核实设备名称、用途、数量和接口');
    if(!s.approved)throw Error('请先确认现场网络和设备范围');
    const net=range(s.cidr);
    if(!net||net.cidr!==s.cidr)throw Error(net?'请核实规范网络地址 '+net.cidr:'请填写带前缀的私有 IPv4 网段，例如 192.168.10.0/24');
    if(!s.authorized){
      ui.focus($('area').querySelector('[name=authorized]'));
      throw Error('请填写获准使用的静态地址区间，或核对后选用工作室区间');
    }
    if(!s.dhcp&&!s.no_dhcp){
      ui.focus($('area').querySelector('[name=dhcp]'));
      throw Error('请填写 DHCP 池，或明确确认现场没有动态池');
    }
    const subnet={...(plan.subnets[0]||{id:'studio',name:'现场网络'}),cidr:s.cidr,gateway:s.gateway,
      site_id:s.site_id,scope_id:s.scope_id,static_ranges:parse(s.authorized),ranges:[]};
    if(!subnet.static_ranges.length)throw Error('静态授权区间不能为空');
    for(const kind of ['reserved','dhcp'])for(const r of parse(s[kind]))subnet.ranges.push({...r,kind});
    if(!s.no_dhcp&&!subnet.ranges.some(r=>r.kind==='dhcp'))throw Error('请填写有效的 DHCP 区间');
    const all=ports(plan,s);
    const targets=all.filter(p=>s.selected.has(ref(p))&&p.mode!=='none');
    if(!targets.length)throw Error('请勾选本次规划的网口');
    const existing=new Set(plan.ports.map(ref));
    const candidate={...plan,subnets:[subnet],ports:all.filter(p=>p.mode!=='none'&&s.selected.has(ref(p))||existing.has(ref(p)))};
    for(const p of candidate.ports){
      if(p.mode==='gateway'&&!p.ip)p.ip=subnet.gateway;
      if(s.keepActual&&p.mode==='static'&&!p.locked&&!p.ip&&p.observed_ip&&s.selected.has(ref(p)))p.ip=p.observed_ip;
    }
    const ids=new Set(targets.map(p=>p.device_id));
    const registered=new Set(s.devices.map(d=>d.device_id));
    const devices=rows(s).filter(d=>registered.has(d.device_id)||ids.has(d.device_id)||(d.ports||[]).every(p=>p.mode==='none')||(d.ports||[]).some(j=>existing.has(d.device_id+':'+j.port_id)));
    const selected=targets.map(ref);
    const data=check(await preview(candidate,'plan_devices',{devices,subnet_id:subnet.id,port_keys:selected}));
    const studio={rows:s.rows,batch:s.batch,selected,no_dhcp:s.no_dhcp};
    return {...data,devices,form:null,studio};
  }

  function addressSpace(net,c){
    if(!c||!net)return '';
    const bands=range(net.cidr)?.size===256?'<p class="hint">用途优先区 · .2–9 基础设备　.10–19 管理　.20–29 制作　.30–39 摄像机　.40–49 编码　.50–59 返看　.60 起通用补位，仅限已授权区间。</p>':'';
    const stats=[['已分配',c.assigned],['静态可推荐',c.available],['实测占用（未分配）',c.free-c.available],['网关、地址池及排除区',c.reserved]];
    return `<details class="studio-space"><summary>地址空间与计算过程 · ${c.usable} 个主机位</summary>
      <div class="studio-bar">${stats.map(([name,n])=>`<i style="flex:${n}" title="${name} ${n}"></i>`).join('')}</div>
      <div class="studio-key">${stats.map(([name,n])=>`<span>${name} <b>${n}</b></span>`).join('')}</div>
      <p>网络地址 ${esc(c.network)}　广播地址 ${esc(c.broadcast)}　网关 ${esc(net.gateway||'未登记')}</p>
      <p>静态授权　${esc(intervals(net.static_ranges))}</p>
      <p>DHCP　${esc(intervals(net.ranges?.filter(r=>r.kind==='dhcp')))}　预留　${esc(intervals(net.ranges?.filter(r=>r.kind==='reserved')))}</p>
      ${bands}<p>先保留已有分配，扣除网关、地址池、预留与实测占用，再按用途选址。不同用途的可选数量可能不同。</p>
      <p>剩余静态区间　${esc(intervals(c.available_ranges))}</p></details>`;
  }
  function example(){
    const devices=expand(template(),[],'demo'),ips=[10,11,12,20,21,30,31,32,40,41,50,51];
    modal('工作室示例 · 只读',`<p>192.168.10.0/24 · 网关 192.168.10.1 · 掩码 255.255.255.0</p>
      <p>静态 .2–79，动态 .100–199，其余主机位预留。保留 3 个地址，新增 9 个，余 66 个。示例不会写入活动。</p>
      <div class="ip-table"><table><thead><tr><th>设备 / 网口</th><th>用途</th><th>规划 IP</th><th>结果</th></tr></thead><tbody>${devices.map((d,i)=>`<tr><td>${esc(d.name)} / LAN</td><td>${esc(d.use)}</td><td>192.168.10.${ips[i]}</td><td>${[10,20,21].includes(ips[i])?'保留原址':'新增地址'}</td></tr>`).join('')}</tbody></table></div>`);
  }
  function mount(ctx){
    const {plan,g,activity,db}=ctx;
    if(!activity){$('area').innerHTML='<div class="ip-panel ip-spread">选择活动后，可从 12 台工作室设备模板开始，或带入已有清单。'+btn('example','查看只读示例')+'</div>';click('example',example);return}
    if(plan.subnets.length>1){$('area').innerHTML='<div class="ip-panel">已有多个子网，请切换专家版核实网口归属。</div>';return}
    const s=g.studio??=initial(ctx);
    const result=g.candidate;
    const shown=result?.plan||plan;
    const net=shown.subnets[0];
    const fixed=plan.subnets.length>0;
    const old=new Map(plan.ports.map(p=>[ref(p),p]));
    const devices=rows(s);
    const jacks=new Map(devices.flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,{...j,use:j.use||d.use,placeholder:d.placeholder}])));
    const info=p=>jacks.get(ref(p))||{};
    const kept=p=>old.get(ref(p))?.ip||s.keepActual&&p.ip&&p.ip===info(p).observed_ip;
    const keep=shown.ports.filter(p=>p.ip&&kept(p)).length;
    const added=shown.ports.filter(p=>p.ip&&!kept(p)).length;
    const status=p=>{
      const j=info(p);
      if(p.mode==='none')return '无 IP';
      if(!j.observed_ip)return '待核实';
      if(p.ip&&j.observed_ip!==p.ip||j.observed_mask&&j.observed_mask!==range(net?.cidr)?.mask||
        j.observed_gateway&&j.observed_gateway!==net?.gateway||j.observed_domain&&j.observed_domain!==net?.site_id+':'+net?.scope_id)return '不一致';
      if(j.placeholder)return '身份待确认';
      if(Date.now()-Date.parse(j.observed_at)>8*3600000)return '记录过期';
      return p.mode==='dhcp'?'租约待核实':p.ip?'IP 一致':'待分配';
    };
    const config=p=>[p.device_name,p.device_id,p.port_id,info(p).use,modes[p.mode],p.ip,range(net?.cidr)?.mask,net?.gateway,status(p)].join(' · ');
    const report=result?.report||ctx.report,capacity=report.statistics[0];
    const summary=shown.ports.length?`<div class="ip-panel" id="ip-results" tabindex="-1">
      <div class="ip-spread"><h3>${result?'配置预览':g.changed?'原有配置':db.draft?'已存草案':'设备配置'} · ${new Set(shown.ports.map(p=>p.device_id)).size} 台设备 · ${shown.ports.length} 个接口${result?'，保留 '+keep+' 个地址，新增 '+added+' 个':''}</h3>
      <div class="ip-line"><input id="ip-filter" placeholder="名称、网口或状态" aria-label="筛选配置">${result?btn('adjust','专家版调整')+btn('save-result','保存草案','primary'):''}</div></div>
      <p class="hint">${esc(net?.cidr)}　掩码 ${range(net?.cidr)?.mask||'—'}　网关 ${esc(net?.gateway||'未登记')}　${net?.static_ranges?.length?'剩余可推荐 '+(capacity?.available??'—'):'静态范围待核实'}</p>
      ${problems(report)}<div class="sheet"><table><thead><tr><th>设备 / 网口</th><th>用途</th><th>方式</th><th>规划 IP</th><th>实际 IP</th><th>核对状态</th><th>分配结果</th><th>操作</th></tr></thead><tbody>
      ${shown.ports.map((p,i)=>{
        const j=info(p),state=status(p);
        return `<tr id="ip-row${i}"><td>${esc(p.device_name)} / ${esc(p.port_id)}<small>${esc(p.device_id)}</small></td>
        <td>${esc(j.use)}</td><td>${modes[p.mode]}</td><td>${esc(p.ip||'—')}</td><td>${esc(j.observed_ip||'未取得')}</td>
        <td><span class="badge" data-state="${state==='不一致'?'需处理':state==='IP 一致'?'检查正常':'待核实'}">${state}</span></td>
        <td>${p.locked?'锁定':p.ip?result&&!kept(p)?'新增地址':'保留原址':p.mode==='static'?'待分配':modes[p.mode]}</td>
        <td>${btn('copy'+i,'复制配置')} ${result&&p.mode==='static'&&p.ip&&!p.locked&&!kept(p)?btn('replace'+i,'换一个'):''}</td></tr>`;
      }).join('')}</tbody></table></div>${addressSpace(net,capacity)}</div>`:'';
    $('area').innerHTML=summary+`<div class="ip-panel">
      <div class="ip-spread"><h3>现场网络</h3><div class="ip-line">${btn('example','查看只读示例')}${!fixed?btn('adapter','从本机网卡带入'):''}${btn('policy','填入 /24 工作室区间')}</div></div>
      <div class="fields">${field('cidr','授权网段',s.cidr,fixed?'readonly':'placeholder="192.168.10.0/24"')}
      ${field('gateway','网关（无则留空）',s.gateway)}${field('authorized','静态授权区间',s.authorized,'placeholder="起始 IP-结束 IP"')}
      ${field('dhcp','DHCP 动态地址池',s.dhcp,s.no_dhcp?'disabled':'')}</div>
      <div class="ip-spread"><small>起止 IP 用短横线连接，多段用逗号分隔。仅填写现场获准使用的范围。</small>
      <label class="ip-check"><input type="checkbox" id="ip-no-dhcp" ${s.no_dhcp?'checked':''}>已确认无 DHCP 池</label></div>
      <details><summary>预留范围、场地和地址域</summary><div class="fields">${field('reserved','预留区间',s.reserved)}
      ${field('site_id','场地',s.site_id,fixed?'readonly':'')}${field('scope_id','地址域',s.scope_id,fixed?'readonly':'')}</div>
      <p class="hint">工作室示例预留 .80–99 和 .200–254。使用备用地址前，请先核实权限、解除相应预留并加入静态授权区间。</p></details></div>
      <div class="ip-panel"><div class="ip-spread"><h3>核对本次设备</h3>${btn('add-group','＋ 添加设备组')}</div>
      <div id="ip-breakdown"></div>
      <details id="ip-template" ${s.editing?'open':''}><summary>工作室模板 · 编辑设备、用途和数量</summary><p class="hint">新增设备在确认后同步。已入档或已规划的设备请从清单或专家版调整。</p>${s.rows.map((r,i)=>rowHTML(r,!!s.minimum[i])).join('')}</details>
      <details id="ip-scope"><summary id="ip-total"></summary><div class="fields" id="ip-checks"></div></details>
      <label class="ip-check" id="ip-use-actual"><input type="checkbox" id="ip-keep" ${s.keepActual?'checked':''}>已核实归属，沿用待分配静态口的实测 IP（仍须通过范围与冲突校验）</label>
      <div class="ip-spread"><label class="ip-check"><input id="ip-approved" type="checkbox" ${s.approved?'checked':''}>已核实可互通范围、网关、地址池及设备归属</label>
      ${btn('generate','一键规划 IP','primary')}</div></div>`;
    if($('results')){
      const heads=[...$('results').querySelectorAll('th')];
      for(const row of $('results').querySelectorAll('tbody tr'))[...row.cells].forEach((cell,i)=>cell.dataset.label=heads[i].textContent);
    }
    $('template').hidden=!s.rows.length;
    $('template').ontoggle=()=>{s.editing=$('template').open};
    $('template').querySelectorAll('[name=count]').forEach((el,i)=>el.min=s.minimum[i]||0);
    function update(redraw=true){
      const list=ports(plan,s).filter(p=>p.mode!=='none');
      s.lastKeys=list.map(ref);
      const chosen=list.filter(p=>s.selected.has(ref(p)));
      const byDevice=new Map(rows(s).map(d=>[d.device_id,d]));
      const groups=new Map();
      $('use-actual').hidden=!chosen.some(p=>p.mode==='static'&&!p.ip&&p.observed_ip);
      for(const p of chosen){
        const d=byDevice.get(p.device_id);
        const title=d?.use||'其他';
        if(!groups.has(title))groups.set(title,{ids:new Set(),fixed:0,kept:0,pending:0});
        const group=groups.get(title);
        group.ids.add(p.device_id);
        if(p.mode==='static'){
          group.fixed++;
          if(p.ip||s.keepActual&&p.observed_ip)group.kept++;
          else if(!p.locked)group.pending++;
        }
      }
      const total=key=>[...groups.values()].reduce((sum,g)=>sum+g[key],0);
      $('breakdown').innerHTML=`<div class="studio-groups">${[...groups].map(([name,g])=>`<div><b>${esc(name)} · ${g.ids.size} 台</b><small>${g.fixed} 个静态口 · 保留 ${g.kept} · 待分配 ${g.pending}</small></div>`).join('')}</div>
        <p class="hint">本次 ${new Set(chosen.map(p=>p.device_id)).size} 台设备 · 静态口 ${total('fixed')} · 保留 ${total('kept')} · 待分配 ${total('pending')} · 动态或网关 ${chosen.length-total('fixed')} · 无 IP 设备仅登记</p>`;
      $('total').textContent=`本次范围 · 已选 ${chosen.length} / ${list.length} 个网口，展开调整`;
      $('generate').disabled=!chosen.length||!s.approved;
      if(redraw)$('checks').innerHTML=list.map(p=>`<label class="ip-check"><input type="checkbox" value="${esc(ref(p))}" ${s.selected.has(ref(p))?'checked':''}>${esc(p.device_name)} / ${esc(p.port_id)} · ${esc(p.ip||modes[p.mode])}${p.locked?' · 锁定':''}${p.observed_ip?' · 实测 '+esc(p.observed_ip):''}</label>`).join('');
    }
    update();
    function invalidate(approve=false){
      ui.message();g.changed=true;g.candidate=null;changed();
      if(!approve)s.approved=$('approved').checked=false;
      $('generate').disabled=true;
      if(result)$('results')?.remove();
    }
    $('area').oninput=e=>{
      const el=e.target;
      if(el.id==='ip-filter'){
        shown.ports.forEach((p,i)=>{$('row'+i).hidden=!($('row'+i).textContent+config(p)).includes(el.value.trim())});return;
      }
      const approve=el.id==='ip-approved';
      invalidate(approve);
      if(approve)s.approved=el.checked;
      else if(el.id==='ip-keep')s.keepActual=el.checked;
      else if(el.id==='ip-no-dhcp'){
        const input=$('area').querySelector('[name=dhcp]');
        if(el.checked&&s.dhcp&&!confirm('清空已填写的 DHCP 池并确认无动态池？'))el.checked=false;
        s.no_dhcp=el.checked;input.disabled=s.no_dhcp;
        if(s.no_dhcp)input.value=s.dhcp='';
      }else if(el.closest('#ip-checks')){
        s.selected[el.checked?'add':'delete'](el.value);
        s.keepActual=$('keep').checked=false;
        update(false);return;
      }else if(el.closest('.template-row')){
        const before=new Set(s.lastKeys);
        for(const input of $('template').querySelectorAll('input'))input.setCustomValidity('');
        if($('area').querySelector(':invalid'))return;
        const groups=[...$('area').querySelectorAll('.template-row')].map((row,i)=>{
          const data=rowData(row,s.rows[i]);
          const mode=row.querySelector('[name=mode]');
          if(mode&&Interfaces.signalType(data.port))mode.value=data.mode='none';
          return data;
        });
        el.setCustomValidity(groups.reduce((n,r)=>n+r.count,0)>10000?'设备总数不能超过 10000 台':'');
        if(!el.checkValidity()){ui.message(el.validationMessage,'error');return}
        s.rows=groups;
        for(const p of ports(plan,s))if(!before.has(ref(p))&&p.mode!=='none')s.selected.add(ref(p));
      }else if(el.name)s[el.name]=el.value.trim();
      update(!!el.closest('.template-row'));
    };
    if(ctx.focus&&shown.ports.some(p=>ref(p)===ctx.focus)){
      const index=shown.ports.findIndex(p=>ref(p)===ctx.focus);
      $('row'+index).classList.add('located');$('row'+index).scrollIntoView({block:'center'});
    }
    click('add-group',()=>{
      if(s.rows.length>=500)throw Error('最多可登记 500 个组');
      if($('template').querySelector(':invalid'))throw Error('请先核实当前设备组');
      const index=s.rows.length;
      s.rows.push({name:'新增设备',use:'通用',port:'LAN',count:1,index,mode:'static',group:'custom-'+uid()});
      s.editing=true;
      const before=new Set(s.lastKeys);
      for(const p of ports(plan,s))if(!before.has(ref(p)))s.selected.add(ref(p));
      invalidate();render();ui.focus($('template').querySelector('.template-row:last-child [name=name]'));
    });
    click('example',example);
    click('policy',()=>{
      const n=range(s.cidr);
      if(!n||n.size!==256||n.cidr!==s.cidr)throw Error('请先填写规范的 /24 网段');
      if((s.reserved||s.dhcp||s.authorized||s.no_dhcp)&&!confirm('用工作室示例覆盖静态授权、预留及 DHCP 区间？网关保持不变。'))return;
      const ip=v=>ipText(n.lo+v);
      s.authorized=ip(2)+'-'+ip(79);
      s.reserved=ip(80)+'-'+ip(99)+', '+ip(200)+'-'+ip(254);s.dhcp=ip(100)+'-'+ip(199);s.no_dhcp=false;
      invalidate();render();
    });
    click('adapter',async()=>{
      const {data}=await request('ipam/tools',{action:'get_network_interfaces'});
      modal('选择现场网络',data.interfaces.map((a,i)=>btn('nic'+i,esc(a.id+' · '+a.address+' · '+a.cidr))).join('')||'暂无已选 IPv4 网卡');
      data.interfaces.forEach((a,i)=>click('nic'+i,()=>{s.cidr=a.cidr;invalidate();$('dialog').close();render()}));
    });
    click('generate',async()=>{g.candidate=await calculate(ctx);changed();ui.message();render();ui.focus($('results'))});
    click('save-result',()=>review(result));
    click('adjust',()=>adopt(result,true));
    shown.ports.forEach((p,i)=>{
      click('copy'+i,async()=>{await navigator.clipboard.writeText(config(p));$('copy'+i).textContent='已复制'});
      const button=$('replace'+i);
      if(!button)return;
      const ip=report.next_ip?.[ref(p)];
      button.disabled=!ip;
      button.title=ip?'下一个可用地址 '+ip:'允许区间已用尽';
      click('replace'+i,async()=>{
        const next=structuredClone(result.plan);
        next.ports[i].ip=ip;
        const data=check(await preview(next,'plan_devices',{devices:result.devices,subnet_id:net.id,port_keys:result.studio.selected}));
        g.candidate={...result,...data};render();ui.focus($('replace'+i));
      });
    });
  }
  return {mount,calculate};
};
