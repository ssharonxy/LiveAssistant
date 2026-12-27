// State and views for the guided planner. All allocation and validation run
// against the complete plan on the Agent, including ports outside this form.
window.IPGuide=(()=>{
  'use strict';
  const {range,blocks,ordinal,ipText}=window.IPv4;
  const colors=['#65a5ff','#ffc16b','#49cbb9','#b299fd','#f188a2'];
  const color=i=>colors[i%colors.length];
  const id=()=> 'use-'+crypto.randomUUID();
  const need=(name='',fixed=1,dynamic=0,reserved=0,growth=0)=>({id:id(),name,static:fixed,dynamic,reserved,growth,gateway:true});
  function template(s){
    return {site_id:s?.site_id||'local',scope_id:s?.scope_id||'main',parent:s?.parent||'',
      needs:[need('设备管理网',20,8,6,4),need('视频传输网',6,0,2,2),need('返看网络',4,10,2,3)]};
  }
  function initial(plan,snapshot){
    return {form:snapshot?structuredClone(snapshot):template(plan.subnets[0]),
      editing:!plan.subnets.length&&!plan.ports.length,approved:false,changed:false,added:[],selected:new Set(),candidate:null};
  }
  function nextIP(ranges,ip){
    const n=ordinal(ip)+1;
    for(const r of ranges||[])if(n<=ordinal(r.last))return ipText(Math.max(n,ordinal(r.first)));
    return '';
  }
  // Preserve the independent requested quantities across expert edits.
  function sync(snapshot,plan){
    if(!snapshot)return null;
    const d=structuredClone(snapshot);
    d.needs=d.needs.filter(n=>plan.subnets.some(s=>s.id===n.id));
    for(const n of d.needs){
      const s=plan.subnets.find(s=>s.id===n.id);
      n.name=s.name;n.gateway=!!s.gateway;n.dynamic=n.reserved=0;
      for(const r of s.ranges||[])n[r.kind==='dhcp'?'dynamic':'reserved']+=ordinal(r.last)-ordinal(r.first)+1;
    }
    return d.needs.length?d:null;
  }

  function controller(ui){
    const {$,btn,input,option,escape,click,ref,label,modal,preview,request,problems,empty,render,
      save,adopt,confirmScope}=ui;
    const dot=i=>`<i class="ip-dot" style="background:${color(i)}"></i>`;
    const fail=(text,el)=>{
      if(el){
        for(let p=el.parentElement;p;p=p.parentElement)if(p.tagName==='DETAILS')p.open=true;
        ui.focus(el,text);
      }
      throw Error(text);
    };
    function check(data){
      const i=data.report.issues.find(x=>!x.warning&&x.code!=='PENDING');
      if(!data.applicable||i){
        const row=[...document.querySelectorAll('#ip-needs [data-row]')].find(el=>el.dataset.row===i?.ref);
        const field=i?.field==='parent'?$('parent'):row?.querySelector(i?.field==='name'?'input[name=name]':'input[name=static]');
        fail(i?i.message:'当前方案不可采用，请核对输入',field);
      }
      return data;
    }
    async function calculate(ctx,demo=false){
      const {g,plan,snapshot,activity}=ctx;
      const base=structuredClone(plan);
      let form=snapshot;
      if(!activity&&!demo)fail('请先勾选已存活动或新建活动。',$('choose'));
      if(demo){
        form=template();form.parent='192.168.10.0/24';
        return {...check(await request('ipam/preview',{plan:empty(),action:'guided',division:form},'POST','',null)),form,demo};
      }
      let data;
      if(g.editing){
        form=structuredClone(g.form);
        if(!range(form.parent))fail('请向管理员确认带前缀的私有网段，例如 192.168.10.0/24，最长 /30。',$('parent'));
        if(range(form.parent).cidr!==form.parent)fail('请核实网络地址 '+range(form.parent).cidr,$('parent'));
        if(!g.approved)fail('请确认该范围获准用于本场活动。',$('approved'));
        const names=new Set();
        for(const [i,n] of form.needs.entries()){
          n.name=n.name.trim();
          if(!n.name||names.has(n.name))fail('请填写不重复的用途名称',$('name'+i));
          names.add(n.name);
          for(const field of ['static','dynamic','reserved','growth']){
            const v=n[field];
            if(!Number.isInteger(v)||v<0||v>16777216)fail('请填写非负整数，最大 16777216',$(field+i));
          }
          if(!n.static&&!n.dynamic)fail('固定网口和动态池至少需要一项',$('static'+i));
        }
        if(g.added.some(p=>!form.needs.some(n=>n.id===p.subnet_id)))throw Error('用途已被移除，请先移除清单中未关联的网口。');
        if(!confirmScope(form.site_id,form.scope_id))throw Error('请核实地址域');
        const removed=new Set(snapshot?.needs.filter(n=>!form.needs.some(x=>x.id===n.id)).map(n=>n.id));
        base.subnets=base.subnets.filter(s=>!removed.has(s.id));
        data=check(await preview(base,'guided',{division:form,added_ports:g.added}));
      }else data=check(await preview(base));

      const before=data.report,groups=new Map();
      for(const p of data.plan.ports)if(g.selected.has(ref(p))){
        if(!groups.has(p.subnet_id))groups.set(p.subnet_id,[]);
        groups.get(p.subnet_id).push(ref(p));
      }
      if([...groups.values()].flat().length!==g.selected.size)throw Error('网口已更新，请重新勾选');
      for(const [subnet_id,port_keys] of groups){
        data=check(await preview(data.plan,'allocate_selected',{subnet_id,port_keys}));
      }
      const assigned=data.plan.ports.filter(p=>g.selected.has(ref(p)));
      if(assigned.some(p=>!p.ip))throw Error('所选网口未全部分配，请更新 Agent 后重试');
      const ranges=assigned.length===1?before.statistics.find(c=>c.subnet_id===assigned[0].subnet_id)?.available_ranges:null;
      return {...data,form,ranges,assigned};
    }

    function networkSpace(plan,d){
      const whole=range(d?.parent);
      if(!whole)return '';
      const parts=[];
      const segments=plan.subnets.filter(s=>s.site_id===d.site_id&&s.scope_id===d.scope_id)
        .map(s=>({s,...range(s.cidr)})).filter(n=>n.lo<=whole.hi&&n.hi>=whole.lo).sort((a,b)=>a.lo-b.lo);
      let at=whole.lo,free=0;
      function gap(end){
        if(end<at)return;
        free+=end-at+1;
        parts.push({size:end-at+1,title:'未划分 · '+blocks(d.parent,at,end).join('、'),bg:'#455b75'});
      }
      for(const n of segments){
        gap(n.lo-1);
        const i=d.needs.findIndex(x=>x.id===n.s.id);
        parts.push({size:Math.min(whole.hi,n.hi)-Math.max(whole.lo,n.lo)+1,
          title:(i<0?'既有 · ':'')+n.s.name+' '+n.s.cidr,bg:i<0?'#acb7cd':color(i)});
        at=n.hi+1;
      }
      gap(whole.hi);
      return `<section class="ip-panel"><div class="ip-spread"><h3>地址空间　${escape(d.parent)}</h3><span>未划分 ${free} / ${whole.size} 个地址</span></div>
        <div class="ip-track">${parts.map(x=>`<i style="width:${x.size/whole.size*100}%;background:${x.bg}"></i>`).join('')}</div>
        <div class="ip-line">${parts.map(x=>`<small><i class="ip-dot" style="background:${x.bg}"></i>${escape(x.title)}（${x.size}）</small>`).join('')}</div></section>`;
    }
    function cards({plan,report,form},focus){
      const byId=new Map(plan.subnets.map(s=>[s.id,s]));
      const needs=new Map(form?.needs.map(n=>[n.id,n]));
      const rows=[...needs.keys(),...byId.keys()];
      const unlinked=plan.ports.filter(p=>!p.subnet_id);
      const networks=[...new Set(rows)].map((id,i)=>{
        const s=byId.get(id),n=needs.get(id),c=report.statistics.find(c=>c.subnet_id===id);
        if(!s||!c)return '';
        const ports=plan.ports.filter(p=>p.subnet_id===id);
        const pending=ports.filter(p=>p.mode==='static'&&!p.ip).length;
        const lines=[['网关',s.gateway||'无'],['掩码',range(s.cidr)?.mask],
          ['主机范围',ipText(ordinal(c.network)+1)+' – '+ipText(ordinal(c.broadcast)-1)],
          ...(s.ranges||[]).map(r=>[r.kind==='dhcp'?'动态池':'预留',r.first+' – '+r.last]),
          ['可推荐区间',c.available_ranges?.map(r=>r.first+' – '+r.last).join('、')||'无']];
        return `<article class="ip-panel ip-result"><details ${ports.some(p=>ref(p)===focus)?'open':''}>
          <summary><span>${dot(i)}<b>${escape(s.name)}</b>　${escape(s.cidr)}</span><span>查看详情</span></summary>
          <div class="ip-table">${lines.map(([k,v])=>`<p>${k}　${escape(v)}</p>`).join('')}
          ${ports.map(p=>`<p class="ip-node" ${ref(p)===focus?'id="ip-located" tabindex="-1"':''}>${escape(label(p))}　${escape(p.ip||(p.mode==='static'?'待分配':'DHCP'))}${p.locked?' · 已锁定':''}</p>`).join('')}</div>
          ${btn('copy'+i,'复制地址信息')}</details>
          <div class="ip-track"><i style="background:${color(i)};width:${Math.min(100,100*(n?.static??c.assigned)/c.usable)}%"></i></div>
          <div class="ip-spread hint">${n?'固定需求 '+n.static+' 个':''} <span>主机容量 ${c.usable}</span><span>已分配 ${c.assigned}　待分配 ${pending}　可推荐 ${c.available}</span></div></article>`;
      }).join('');
      if(!unlinked.length)return networks;
      return networks+`<section class="ip-panel"><h3>无 IP 设备</h3>${unlinked.map(p=>
        `<p class="ip-node" ${ref(p)===focus?'id="ip-located" tabindex="-1"':''}>${escape(label(p))}</p>`).join('')}</section>`;
    }
    function wireCards(){
      for(const b of document.querySelectorAll('.ip-result button'))b.onclick=async()=>{
        try{await navigator.clipboard.writeText(b.parentElement.innerText.replace(b.innerText,'').trim());b.textContent='已复制';}
        catch{b.textContent='请选中地址手动复制';}
      };
    }
    function showResult(ctx){
      const {g}=ctx,data=g.demo||g.candidate;
      $('save').hidden=!!data;
      if(!data)return;
      const {form,assigned=[],demo}=data;
      const one=assigned.length===1?assigned[0]:null;
      const fixed=form?.needs.reduce((v,n)=>v+n.static,0);
      $('result').innerHTML=`<div class="ip-spread ip-tools" id="ip-success" tabindex="-1" role="status"><h2>${demo?'示例':'规划成功'} · ${data.plan.subnets.length} 个子网</h2>
        ${fixed!=null?'本次满足 '+fixed+' 个固定地址需求':''}<span class="ip-tag">${demo?'仅供体验':'预览未保存'}</span></div>
        ${assigned.length?`<div class="ip-panel"><h3>推荐地址 · ${assigned.length} 个网口</h3>
        <div class="ip-table">${assigned.map(p=>`<p>${escape(label(p))}　<b>${escape(p.ip)}</b></p>`).join('')}</div>
        <div class="ip-line">${one?btn('nextip','换一个'):''}${btn('use','确认使用','primary')}<small id="ip-nextnote">仅加入本页草案</small></div></div>`:''}
        ${problems(data.report)}${cards(data)}${networkSpace(data.plan,form)}
        <div class="ip-spread">${btn('backform',demo?'退出示例':'重新规划')}${demo?'':`<div class="ip-line">${btn('adjust','专家版调整')}${btn('save-result','保存草案','primary')}</div>`}</div>`;
      wireCards();
      click('backform',()=>{if(demo)g.demo=null;else g.candidate=null;render();ui.focus($('parent')||$('generate'));});
      if(demo)return;
      click('adjust',()=>adopt(data,true));
      click('save-result',()=>save(data));
      click('use',()=>adopt(data,false));
      if(one){
        const ip=nextIP(data.ranges,one.ip);
        $('nextip').disabled=!ip;
        if(!ip)$('nextnote').textContent='没有更多候选地址';
        click('nextip',async()=>{
          const next=structuredClone(data.plan);
          next.ports.find(p=>ref(p)===ref(one)).ip=ip;
          const result=check(await preview(next));
          g.candidate={...data,...result,assigned:[result.plan.ports.find(p=>ref(p)===ref(one))]};
          showResult(ctx);ui.focus($('success'));
        });
      }
    }
    function mount(ctx){
      const {g,plan,report,snapshot,focus}=ctx,d=g.form;
      const ports=[...plan.ports,...g.added];
      const touch=()=>{
        g.changed=true;g.candidate=null;g.demo=null;
        $('save').hidden=false;$('result').replaceChildren();ui.message();ui.changed();
      };
      const refresh=()=>{touch();render();};
      const step=(n,i)=>`<div class="ip-step">${btn('minus'+i,'−')}<input type="number" min="0" max="16777216" name="static" aria-label="第 ${i+1} 行固定网口数量" id="ip-static${i}" value="${escape(n.static)}">${btn('plus'+i,'＋')}</div>`;
      const row=(n,i)=>`<div class="ip-purpose" data-row="${escape(n.id)}"><div class="ip-line">${dot(i)}<input name="name" id="ip-name${i}" aria-label="第 ${i+1} 行用途名称" maxlength="60" value="${escape(n.name)}" placeholder="用途名称"></div>
        ${step(n,i)}${btn('remove'+i,'移除','ip-flat')}</div>`;
      const choices=[...new Set(plan.subnets.map(s=>s.parent||s.cidr))];
      const waiting=new Set(ports.filter(p=>p.mode==='static'&&!p.ip&&!p.locked));
      const portRow=p=>{
        const sub=d.needs.find(n=>n.id===p.subnet_id)||plan.subnets.find(n=>n.id===p.subnet_id);
        const k=ref(p);
        return `<div class="ip-spread ip-node"><label class="ip-check"><input data-key="${escape(k)}" type="checkbox" ${waiting.has(p)?'':'disabled'} ${g.selected.has(k)?'checked':''}>
          ${escape(label(p))} · ${escape(sub?.name||'无子网')}　${escape(p.ip||(p.mode==='static'?'待分配':p.mode))}${p.locked?' · 已锁定':''}</label>
          ${g.added.includes(p)?btn('drop'+g.added.indexOf(p),'移除'):''}</div>`;
      };
      const inventory=`<details id="ip-inventory" ${g.open?'open':''}><summary>选择设备（可选） · 已选 <span id="ip-selected">${g.selected.size}</span> 个网口</summary>
        <small>只为勾选的待定静态网口分配 IP。固定需求已包含清单中的网口。</small>
        <div class="ip-table">${ports.map(portRow).join('')||'暂无网口，可只填数量。'}</div>${g.editing?btn('addport','新增设备网口'):''}</details>`;
      const advanced=(n,i)=>`<div class="ip-extra"><span id="ip-title${i}">${escape(n.name)}</span>
        ${[['dynamic','动态池'],['reserved','预留'],['growth','扩容']].map(([field,title])=>input(field,title,n[field],`type="number" id="ip-${field}${i}" min="0" max="16777216"`)).join('')}
        <label class="ip-check"><input type="checkbox" id="ip-gateway${i}" ${n.gateway?'checked':''}>网关</label></div>`;
      $('area').innerHTML=(g.editing?`<section class="ip-panel ip-form" id="ip-guided">
        <div class="ip-line"><b>可用网络</b><input aria-label="可用网络" list="ip-ranges" id="ip-parent" value="${escape(d.parent)}" placeholder="例如 192.168.10.0/24">
        <datalist id="ip-ranges">${choices.map(c=>option(c,c)).join('')}</datalist>
        ${btn('adapter','从本机网卡带入','ip-flat')}<select id="ip-adapters" aria-label="选择网卡" hidden></select></div>
        <small id="ip-range-note"></small>
        <label class="ip-check"><input type="checkbox" id="ip-approved" ${g.approved?'checked':''}>已确认这个范围可用于本场活动</label>
        <div id="ip-needs"><div class="ip-purpose"><b>用途名称</b><b>固定网口数量</b>${btn('more','＋ 新增用途','ip-flat')}</div>${d.needs.map(row).join('')}</div>
        <details id="ip-advanced" ${g.advanced?'open':''}><summary>更多设置</summary>
        <div class="ip-duo">${input('site_id','场地编号',d.site_id,'id="ip-site_id"')}${input('scope_id','地址域',d.scope_id,'id="ip-scope_id"')}</div>
        ${d.needs.map(advanced).join('')}<small>预留在前，动态池在后。扩容只影响所需容量。仅在物理隔离已核实后另建地址域。</small></details>
        ${inventory}<div class="ip-spread">${btn('example','体验示例','ip-flat')}${btn('generate','一键生成规划方案','primary')}</div></section>`:
        `<div class="ip-spread ip-tools"><span>${plan.subnets.length} 个子网　${waiting.size} 个网口待分配</span>${btn('editform',snapshot?'编辑本场规划':'新增用途规划')}</div>
        ${waiting.size?`<section class="ip-panel">${inventory}${btn('generate','分配 IP','primary')}</section>`:''}
        ${problems(report)}${cards({plan,report,form:snapshot},focus)}${networkSpace(plan,snapshot)}`)+
        '<div id="ip-result"></div>';
      wireCards();
      click('editform',()=>{g.editing=true;g.candidate=null;render();});
      if($('inventory')){
        $('inventory').ontoggle=e=>{g.open=e.target.open};
        for(const box of $('inventory').querySelectorAll('[data-key]'))box.onchange=()=>{
          if(box.checked)g.selected.add(box.dataset.key);else g.selected.delete(box.dataset.key);
          $('selected').textContent=g.selected.size;touch();
        };
      }
      async function generate(demo){
        if(!demo&&!g.editing&&!g.selected.size)fail('请先展开清单并勾选待分配的网口',$('inventory').querySelector('summary'));
        const data=await calculate(ctx,demo);
        g.demo=demo?data:null;
        if(!demo)g.candidate=data;
        ui.message();
        if(!demo)ui.changed();
        showResult(ctx);ui.focus($('success'));
      }
      click('generate',()=>generate(false));click('example',()=>generate(true));
      showResult(ctx);
      if(!g.editing)return;
      function hint(){
        const r=range(d.parent);
        $('range-note').textContent=!d.parent?'填写获准使用的私有网段，或选择已登记的范围。':r?
          `${ipText(r.lo)} – ${ipText(r.hi)}　掩码 ${r.mask}　共 ${r.size} 个地址`:'请填写带前缀长度的私有 IPv4 网段，最长 /30。';
      }
      hint();
      $('advanced').ontoggle=e=>{g.advanced=e.target.open};
      for(const k of ['parent','site_id','scope_id'])$(k).oninput=()=>{
        d[k]=$(k).value.trim();$('approved').checked=g.approved=false;hint();touch();
      };
      $('approved').onchange=()=>{g.approved=$('approved').checked;touch()};
      click('adapter',async()=>{
        const {data}=await request('ipam/tools',{action:'get_network_interfaces'});
        const list=data.interfaces.filter(x=>range(x.cidr));
        if(!list.length)throw Error('没有可用的私有 IPv4 网卡候选，请手动填写。');
        const menu=$('adapters');menu.hidden=false;
        menu.innerHTML=option('','选择网卡')+list.map(x=>option(x.cidr,x.id+' · '+x.cidr)).join('');
        menu.onchange=()=>{if(menu.value){$('parent').value=menu.value;$('parent').oninput()}};
      });
      d.needs.forEach((n,i)=>{
        for(const k of ['name','static','dynamic','reserved','growth','gateway']){
          const field=$(k+i);
          field.addEventListener('input',()=>{
            n[k]=k==='gateway'?field.checked:k==='name'||field.value===''?field.value:Number(field.value);
            if(k==='name')$('title'+i).textContent=n.name;
            touch();
          });
        }
        for(const [op,delta] of [['plus',1],['minus',-1]]){
          $(op+i).setAttribute('aria-label',(delta>0?'增加':'减少')+'第 '+(i+1)+' 行网口');
          click(op+i,()=>{
            $('static'+i).value=n.static=Math.max(0,Math.min(16777216,Number(n.static)+delta));touch();
          });
        }
        $('remove'+i).disabled=d.needs.length===1;
        click('remove'+i,()=>{
          const linked=ports.filter(p=>p.subnet_id===n.id);
          if(linked.length)throw Error('请先迁移或移除关联的网口：'+linked.slice(0,5).map(label).join('、'));
          d.needs.splice(i,1);refresh();
        });
      });
      click('more',()=>{d.needs.push(need());refresh();ui.focus($('name'+(d.needs.length-1)))});
      g.added.forEach((p,i)=>click('drop'+i,()=>{g.added.splice(i,1);g.selected.delete(ref(p));refresh()}));
      click('addport',()=>{
        modal('新增静态网口',input('device_id','设备编号','','required list="ip-devices" placeholder="ENC01"')+
          `<datalist id="ip-devices">${ports.map(p=>option(p.device_id,p.device_name)).join('')}</datalist>`+
          input('device_name','设备名称','','required placeholder="主编码器"')+input('port_id','网口编号','','required placeholder="MGMT"')+
          `<label>所属用途<select name="subnet_id">${d.needs.map(n=>option(n.id,n.name)).join('')}</select></label>`,
          '加入清单',v=>{
            for(const k in v)v[k]=v[k].trim();
            if(ports.some(p=>ref(p)===ref(v)))throw Error('网口已登记，请勾选已有网口。');
            if(ports.some(p=>p.device_id===v.device_id&&p.device_name!==v.device_name))throw Error('同一设备的名称应一致。');
            g.added.push({...v,mode:'static',ip:'',locked:false});g.open=true;refresh();
          },'新增后勾选需要分配地址的网口。');
        const f=$('form').elements;
        f.device_id.onchange=()=>{const p=ports.find(p=>p.device_id===f.device_id.value);if(p)f.device_name.value=p.device_name};
      });
    }
    return {mount,calculate};
  }
  return {controller,initial,sync,nextIP};
})();
