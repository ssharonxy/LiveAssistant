// IPAM owns a separate DOM subtree: collector refreshes cannot reset a planning form.
(() => {
  'use strict';
  const root = document.getElementById('ipam');
  const live = document.getElementById('inventory');
  const topology = live.dataset.view === 'topology';
  const $ = id => document.getElementById('ip-'+id);
  const escape = value => String(value ?? '').replace(/[&<>"']/g, c =>
    ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const option = (id, label) => `<option value="${escape(id)}">${escape(label)}</option>`;
  const btn = (id, label, style='') => `<button type="button" class="${style}" id="ip-${id}">${label}</button>`;
  const input = (key,label,value='',opts='') => `<label>${label}<input name="${key}" value="${escape(value)}" ${opts}></label>`;
  const check = (key,label,checked=false) => `<label class="ip-check"><input type="checkbox" name="${key}" ${checked?'checked':''}>${label}</label>`;
  const select = (key,label,options) => `<label>${label}<select name="${key}">${options}</select></label>`;
  const ref = p => p.device_id+':'+p.port_id;
  const label = p => p.device_name+' / '+p.port_id;
  const networkLabel = s => [s.site_id,s.scope_id,s.name,s.cidr].join(' / ');
  const modes = {static:'静态',dhcp:'DHCP',gateway:'网关',none:'无 IP'};
  const empty = () => ({schema_version:1,subnets:[],ports:[]});
  const fmt = at => at ? new Date(at).toLocaleString() : '—';
  const params = new URLSearchParams(location.search);
  let db, plan, report, netID=params.get('subnet'), key=params.get('port'), offset=0;
  let dirty=false, busy=false, loaded=false, historyRev=0, sample=false;
  const net = () => plan.subnets.find(s=>s.id===netID);
  const current = () => plan.ports.find(p=>ref(p)===key);
  const stat = () => report.statistics.find(c=>c.subnet_id===netID);

  root.innerHTML = `<div id="ip-message" class="ip-note ip-message" role="status"></div>
    <div id="ip-work"></div>
    <dialog id="ip-dialog"><form id="ip-form" class="ip-form" method="dialog">
      <div class="ip-spread"><h2 id="ip-title"></h2>${btn('cancel','关闭')}</div>
      <div class="ip-form" id="ip-body"></div>
      <div class="ip-foot ip-form"><div class="ip-note error" role="alert" id="ip-error"></div>
        <div class="ip-spread"><small id="ip-help"></small><button class="primary" type="submit" id="ip-submit"></button></div></div>
    </form></dialog>`;

  async function request(path, body, method='POST', format='',activityID=activity?.id) {
    const route=path;
    if(path.startsWith('ipam/')&&activityID)path+=(path.includes('?')?'&':'?')+'activity_id='+encodeURIComponent(activityID);
    const res=await window.agentRequest(path,{method:body?method:'GET',signal:AbortSignal.timeout(10000),
      headers:body?{'Content-Type':'application/json'}:{},body:body?JSON.stringify(body):undefined});
    const type=res.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase();
    const expected=['config','csv'].includes(format)?'text/csv':'application/json';
    if((res.ok && type!==expected) || type==='text/html' || (res.status===404 && type!=='application/json')){
      throw Error(`当前地址未提供所需的子网规划接口（HTTP ${res.status}），请检查 Agent 版本和端口。`);
    }
    if(res.ok && format)return res.blob();
    const data=type==='application/json'?await res.json().catch(()=>null):null;
    if(!res.ok){
      if(body?.action==='allocate_selected'&&res.status===400)throw Error('指定网口分配请求无效，请检查所选网口并更新本机 Agent。');
      const problem=data?.report?.issues?.find(i=>!i.warning&&i.code!=='PENDING');
      const error=Error(problem?issueText(problem):data?.error||
        (res.status===401?'会话已更新，请重试':'请求失败 HTTP '+res.status));
      error.status=res.status;
      throw error;
    }
    if(!data || typeof data!=='object' || Array.isArray(data) ||
       (route==='ipam/plan' && (!Number.isInteger(data.revision) || !Array.isArray(data.report?.issues)))){
      throw Error('子网规划接口返回的数据无效，请检查 Agent 服务后重试。');
    }
    return data;
  }
  function message(text='',type=''){
    $('message').className='ip-note ip-message '+type;
    $('message').textContent=text;
  }
  // The editor is inert during a request. Move focus after it becomes interactive.
  let afterRequest;
  function focus(field,error=''){
    afterRequest=()=>{
      if(!field?.isConnected||$('dialog').open)return;
      field.focus();
      if(['ip-success','ip-results'].includes(field.id))field.scrollIntoView({block:'start'});
      if(error&&field.setCustomValidity){
        field.setCustomValidity(error);field.reportValidity();field.setCustomValidity('');
      }
    };
  }
  async function execute(fn) {
    if(busy)return;
    busy=true;
    $('work').inert=true;
    $('error').textContent='';
    $('submit').disabled=true;
    try { await fn(); }
    catch(e){
      if(e.status===409 && db){
        try {
          const latest=await request('ipam/plan');
          modal('台账已被其他页面更新',`<p class="hint">下方显示本页与本机最新 v${latest.revision} 的差异。关闭可保留本页内容，载入新版将放弃本页未保存的编辑。</p>`+
            inventoryDiff(latest.devices,db.devices)+formDiff((latest.draft||latest.current)?.form,g.changed&&!g.studio?g.form:snapshot)+diff(latest.draft?.plan||latest.current?.plan||empty(),g.candidate?.plan||plan),'放弃本页编辑并载入新版',()=>{receive(latest);message();});
          return;
        }catch{message('暂时无法读取最新台账，当前编辑仍保留。','warn');}
      }
      if($('dialog').open)$('error').textContent=e.message;
      else {message(e.message,'error');$('message').scrollIntoView({block:'nearest'});}
    } finally {
      busy=false;$('work').inert=false;$('submit').disabled=false;
      afterRequest?.();afterRequest=null;
    }
  }
  function click(id,fn){if($(id))$(id).onclick=()=>execute(fn);}
  function modal(title,content,submit,fn,help=''){
    $('title').textContent=title;
    $('body').innerHTML=content;
    $('submit').hidden=!submit;
    $('submit').textContent=submit||'';
    $('help').textContent=help;
    $('error').textContent='';
    $('form').onsubmit=e=>{
      e.preventDefault();
      if(!submit)return;
      const values=Object.fromEntries(new FormData(e.target));
      execute(async()=>{if(await fn(values)!==false)$('dialog').close();});
    };
    if(!$('dialog').open)$('dialog').showModal();
    $('dialog').scrollTop=0;
  }
  $('cancel').onclick=()=>{if(!busy)$('dialog').close()};
  $('dialog').oncancel=e=>{if(busy)e.preventDefault()};
  window.addEventListener('beforeunload',e=>{if(unsaved()){e.preventDefault();e.returnValue='';}});

  const catalog=window.Activities;
  let divisionMode=false,activity=null,g,snapshot,expert=false,legacy=false;
  let studioForm, draftDevices;
  const context=()=>({activity,plan,report,snapshot,g,db,focus:key,studioForm,draftDevices});
  const working=()=>db.draft||db.current;
  const typed=()=>$('address')&&!$('address').disabled&&$('address').value!==current()?.ip;
  const unsaved=()=>!sample&&(dirty||typed());
  function changed(){
    dirty=true;
    $('version').textContent='本页有未保存更改';
    if($('publish'))$('publish').disabled=true;
    if($('save'))$('save').disabled=!activity;
    if($('topolink'))$('topolink').hidden=true;
  }
  function receive(data) {
    db=data;plan=structuredClone((topology?db.current:working())?.plan||empty());
    if(db.devices){
      const ports=new Map(db.devices.flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,j])));
      for(const p of plan.ports){
        const j=ports.get(ref(p));
        if(j){p.observed_ip=j.observed_ip||'';p.observed_at=j.observed_at||''}
      }
      if(topology)db={...db,draft:null,report:db.confirmed_report||db.report};
    }
    report=data.report;dirty=false;offset=0;historyRev=0;sample=false;
    snapshot=working()?.form||null;
    studioForm=working()?.studio||null;
    draftDevices=db.draft?.devices||[];
    g=window.IPGuide.initial(plan,snapshot);
    render();
    if($('located'))focus($('located'));
  }
  async function openActivity(next,initial=false){
    const data=next?await request('ipam/plan',null,'GET','',next.id):
      {revision:0,report:{issues:[],statistics:[],valid:true}};
    if(!initial){netID=null;key=null;}
    activity=next;
    if(next){
      catalog.remember(next.id);
      const url=new URL(location.href);
      url.searchParams.set('activity_id',next.id);
      if(!initial){url.searchParams.delete('program_id');if(window.Workspace)window.Workspace.program='main';url.searchParams.delete('ports');url.searchParams.delete('port');url.searchParams.delete('subnet');}
      window.history.replaceState(null,'',url);
    }
    receive(data);loaded=true;message();window.Workspace?.setActivity(next);
  }
  async function load(){
    if(unsaved()&&!confirm('重新载入将放弃当前页面未保存的编辑，继续吗？'))return;
    message('正在读取本机规划…');
    try {
      const list=await catalog.api();
      legacy=list.has_legacy;
      const id=activity?.id||params.get('activity_id')||catalog.selected();
      const next=list.items.find(a=>a.id===id);
      if(loaded&&id&&!next)throw Error('活动已失效，请重新选择。当前输入仍保留。');
      await openActivity(next||null,!loaded);
      if(id&&!next)message('上次选择的活动不可用，请重新勾选活动。','warn');
    } catch(error) {
      if(!loaded){
        const page=topology?'topology.html':'devices.html';
        $('work').innerHTML=btn('retry','重新连接');
        if(!error.status){
          $('work').insertAdjacentHTML('beforeend',`<div class="ip-tools">
            <a class="ip-link" href="http://127.0.0.1:17890/${page}#ipam">打开本机 Agent（默认端口 17890）</a>
            <span class="hint">在项目根目录运行 <code>go run ./network-agent</code> 启动服务。如已指定端口，请使用对应地址。</span></div>`);
        }
        click('retry',load);
      }
      throw error;
    }
  }
  function switchTab(){
    const active=location.hash==='#ipam';
    if(!active&&loaded&&unsaved()){
      if(!confirm('离开规划将放弃当前未保存的更改，继续吗？')){
        window.history.replaceState(null,'',location.pathname+location.search+'#ipam');return;
      }
      loaded=false;dirty=false;$('work').replaceChildren();
    }
    root.hidden=!active;live.hidden=active;
    if(!active&&window.Workspace?.ready)window.Workspace.start();
    for(const a of document.querySelectorAll('#ip-tabs a'))a.setAttribute('aria-current',String(a.hash===(active?'#ipam':topology?'#live':'#inventory')));
    if(!active)endComparison();
    if(active&&(!loaded||!unsaved()))execute(load);
  }
  const base = () => sample||!activity ? {} : {base_revision:db.revision};
  const preview = (p,action='validate',extra={}) => request('ipam/preview',{...base(),plan:p,action,...extra});
  const issueText = i => [i.row?'第 '+i.row+' 行 '+i.field:'',i.ref,i.message,
    i.related_row?'关联第 '+i.related_row+' 行':'',i.candidate?'可尝试 '+i.candidate:''].filter(Boolean).join('　');
  function problems(r) {
    return r.issues.length ? `<div class="ip-issues">${r.issues.map(i=>
      `<div class="ip-note ${i.warning||i.code==='PENDING'?'warn':'error'}">${escape(issueText(i))}</div>`).join('')}</div>` : '';
  }
  function stage(result,notice='已修改本页草案，保存后可在其他页面查看。'){
    const prior=snapshot;
    const editing=g.changed||g.candidate&&!g.candidate.demo;
    if(editing&&g.candidate&&!confirm('修改草案将使新手版预览失效，保留表单并继续吗？'))return false;
    plan=result.plan;report=result.report;dirty=true;
    snapshot=window.IPGuide.sync(result.form===undefined?snapshot:result.form,plan);
    if(editing){
      // Keep unfinished input, but never reuse a preview of an older plan.
      g.candidate=null;g.changed=true;
      const eligible=new Set([...plan.ports,...g.added].filter(p=>p.mode==='static'&&!p.locked&&!p.ip).map(ref));
      g.selected=new Set([...g.selected].filter(k=>eligible.has(k)));
      for(const old of prior?.needs||[]){
        const n=g.form.needs.find(n=>n.id===old.id);
        const updated=snapshot?.needs.find(x=>x.id===old.id);
        if(!n)continue;
        if(!updated){g.form.needs=g.form.needs.filter(x=>x!==n);continue;}
        for(const field of Object.keys(old))if(n[field]===old[field])n[field]=updated[field];
      }
      if(!g.form.needs.length)g.form=window.IPGuide.initial(plan,snapshot).form;
    }else {
      const selected=g.selected, scope=g.studio?.selected||g.scope;
      g=window.IPGuide.initial(plan,snapshot);
      g.selected=selected;
      g.scope=scope;
    }
    historyRev=0;offset=0;
    render();message(sample?'当前为示例，仅在本页预览。重新载入可退出示例。':notice,sample?'warn':'ok');
  }
  // Expert edits and CSV imports must respect the same boundary as one-click planning.
  function checkAddressable(candidate){
    const jacks=new Map((db.devices||[]).flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,j])));
    for(const p of candidate.ports){
      if(p.mode==='none')continue;
      const jack=jacks.get(ref(p));
      if(jack?.mode==='none'||!jack&&Interfaces.signalType(p.port_id)){
        throw Error(label(p)+' 仅登记接线，不能分配 IP。请在设备清单中核对接口类型。');
      }
    }
  }
  async function apply(p,id,selected){
    checkAddressable(p);
    let data=await preview(p);
    const suggested=data.report.issues.find(i=>i.ref===id && i.normalized_cidr);
    if(suggested && $('form').elements.cidr){
      const subnet=p.subnets.find(n=>n.id===id);
      if(!confirm(`输入的 ${subnet.cidr} 含主机地址。使用网络前缀 ${suggested.normalized_cidr} 登记子网吗？此操作不会分配主机地址。`))return false;
      subnet.cidr=suggested.normalized_cidr;
      $('form').elements.cidr.value=subnet.cidr;
      data=await preview(p);
    }
    if(!data.applicable){
      // A draft saved by another client may need several separate repairs.
      const errors=r=>r.issues.filter(i=>!i.warning&&i.code!=='PENDING');
      const previous=errors(report),remaining=errors(data.report);
      const codes=new Set(previous.map(i=>[i.ref,i.field,i.code].join('/')));
      const fresh=remaining.filter(i=>!codes.has([i.ref,i.field,i.code].join('/')));
      if(fresh.length||remaining.length>=previous.length)
        throw Error((fresh.length?fresh:remaining).slice(0,4).map(issueText).join('；'));
    }
    if(id!==undefined)netID=id;
    if(selected!==undefined)key=selected;
    stage(data);
  }
  async function selectActivity(next){
    if(activity?.id===next.id){
      activity=next;
      $('choose').textContent=catalog.label(next)+'　⌄';
      return;
    }
    if(!unsaved()){await openActivity(next);return;}
    if(!activity&&!typed()){
      const data=await request('ipam/plan',null,'GET','',next.id);
      if(!data.revision){
        activity=next;db=data;catalog.remember(next.id);
        const url=new URL(location.href);url.searchParams.set('activity_id',next.id);
        window.history.replaceState(null,'',url);
        g.approved=false;g.candidate=null;
        render();message('已保留本页输入，请核对本场范围后再保存。','ok');
        return;
      }
    }
    modal('切换到 '+next.name,`<p>${escape(activity?.name||'本页')} 还有未保存的更改。关闭可取消切换。</p>`+
      btn('discard','放弃更改并切换','danger'),activity?'保存后切换':'',async()=>{
        await save(next);return false;
      });
    click('discard',async()=>{await openActivity(next);$('dialog').close()});
    return false;
  }
  async function choose(){
    const {items}=await catalog.api();
    modal('勾选已存活动',input('filter','搜索活动','','placeholder="输入名称或场次编号"')+
      `<div class="ip-table" id="ip-choices">${items.map(a=>`<label class="ip-check ip-node"><input type="checkbox" name="choice" value="${a.id}" ${a.id===activity?.id?'checked':''}>${escape(catalog.label(a))}</label>`).join('')||'暂无已存活动，请先新建。'}</div>`+
      (topology?'':btn('create-inside','＋ 新建活动')),items.length?'使用选中活动':'',async v=>{
        const a=items.find(a=>a.id===v.choice);
        if(!a)throw Error('请勾选一场活动。');
        return selectActivity(a);
      });
    const boxes=[...$('choices').querySelectorAll('input')];
    for(const box of boxes)box.onchange=()=>{for(const other of boxes)if(other!==box)other.checked=false};
    const field=$('form').elements.filter;
    field.oninput=()=>{for(const box of boxes){
      box.parentElement.hidden=!box.parentElement.textContent.toLowerCase().includes(field.value.trim().toLowerCase());
      if(box.parentElement.hidden)box.checked=false;
    }};
    click('create-inside',createActivity);
  }
  function createActivity(){
    modal('新建活动',input('name','活动名称与场次','','required maxlength="60" placeholder="年度发布会（上午场）"'),
      '创建并选用',async v=>selectActivity(await catalog.api({name:v.name.trim()})),'活动将同步到系统总览。');
  }
  async function linkLegacy(){
    const data=await request('ipam/plan?legacy=1',null,'GET','',null);
    const p=data.draft?.plan||data.current?.plan;
    if(!p)throw Error('未找到历史规划');
    modal('未关联历史规划 · v'+data.revision,diff(p,empty())+problems(data.report),
      activity&&!db.revision&&!dirty?'关联到 '+activity.name:'',async()=>{
        await catalog.api({id:activity.id,associate_legacy:true});
        legacy=false;await openActivity(activity);
      },'仅可关联到空白活动一次。保留原始文件和历史版本。');
  }
  function adopt(data,toExpert){
    snapshot=data.form;
    if(data.studio){
      studioForm=data.studio;
      draftDevices=data.devices;
    }
    expert=toExpert;divisionMode=false;
    const first=data.assigned?.[0];
    netID=first?.subnet_id||snapshot?.needs[0]?.id||netID;
    key=first?ref(first):key;
    g=window.IPGuide.initial(data.plan,snapshot);
    if(data.studio)g.scope=new Set(data.studio.selected);
    stage(data);
    $('work').scrollIntoView({block:'start'});
  }
  function formDiff(next,old){
    if(JSON.stringify(next||null)===JSON.stringify(old||null))return '';
    const list=d=>d?d.needs.map(n=>n.name+' · 固定 '+n.static+' / 动态 '+n.dynamic+' / 预留 '+n.reserved+' / 扩容 '+n.growth+' / 网关'+(n.gateway?'开':'关')).join('，'):'无';
    return `<div class="ip-note">原需求　${escape(list(old))}<br>新需求　${escape(list(next))}</div>`;
  }
  function inventoryDiff(next=[],before=[]){
    const previous=new Map(before.map(d=>[d.device_id,d]));
    const changes=[];
    for(const d of next){
      const old=previous.get(d.device_id);
      if(!old)changes.push('新增 '+d.name);
      else if(JSON.stringify(old)!==JSON.stringify(d))changes.push('变更 '+d.name+' · '+d.ports.map(j=>j.port_id+' '+(j.observed_ip||'未核实')).join('、'));
      previous.delete(d.device_id);
    }
    for(const d of previous.values())changes.push('移除 '+d.name);
    return changes.length?'<div class="ip-note">清单已变化 · '+changes.map(escape).join('，')+'</div>':'';
  }
  function deviceDiff(devices,previous=db.devices||[]){
    const old=new Map(previous.map(d=>[d.device_id,d]));
    const added=(devices||[]).filter(d=>!old.has(d.device_id));
    const ports=(devices||[]).flatMap(d=>{
      const before=old.get(d.device_id);
      const ids=new Set(before?.ports?.map(j=>j.port_id));
      return before?(d.ports||[]).filter(j=>!ids.has(j.port_id)).map(j=>d.name+' / '+j.port_id):[];
    });
    if(!added.length&&!ports.length)return '';
    return '<div class="ip-note">同步新增设备 '+added.length+' 台 · 已有设备新增接口 '+ports.length+' 个<br>'+
      [...added.map(d=>d.name+' ('+d.device_id+')'),...ports].map(escape).join('、')+'</div>';
  }
  function review(data,next=null){
    if(!activity||sample||data.demo||topology||historyRev)throw Error('请先选择可编辑的活动');
    checkAddressable(data.plan);
    const target=activity,revision=db.revision;
    if(!data.report.valid&&data.report.issues.some(i=>!i.warning&&i.code!=='PENDING'))throw Error('请先处理规划冲突。');
    modal('保存草案 · '+catalog.label(target),deviceDiff(data.devices||draftDevices)+formDiff(data.form,working()?.form)+diff(data.plan,working()?.plan||empty())+problems(data.report),
      next?'确认保存并切换':'确认保存',async()=>{
        const saved=await request('ipam/draft',{base_revision:revision,plan:data.plan,form:data.form,devices:data.devices||draftDevices,studio:data.studio||studioForm},'PUT','',target.id);
        receive(saved);message('草案已保存到 '+target.name+'。确认版本后可导出正式清单。','ok');
        if(next)await openActivity(next);
      });
  }
  async function save(next=null){
    if(expert&&!divisionMode&&(g.changed||g.candidate))throw Error('新手版还有未采用的输入，请切回新手版核对后保存。');
    if(typed())throw Error('请将手填 IP 加入本页草案或还原后再保存。');
    let data=g.candidate;
    if(g.demo)throw Error('请退出示例后再保存。');
    if(!data)data=g.changed?await (g.studio?studio:guide).calculate(context()):{plan,report,form:snapshot};
    review(data,next);
  }
  function diff(next,previous){
    const changes=[];
    let added=0,updated=0,removed=0,unchanged=0;
    for(const [kind,id,title] of [['subnets',s=>s.id,'子网'],['ports',ref,'接口']]){
      const old=new Map(previous[kind].map(x=>[id(x),x]));
      for(const item of next[kind]){
        const before=old.get(id(item));
        old.delete(id(item));
        if(!before){added++;changes.push('新增'+title+'　'+(item.name||label(item))+'　'+(item.cidr||item.ip||modes[item.mode]));continue;}
        const changed=[...new Set([...Object.keys(before),...Object.keys(item)])]
          .filter(k=>JSON.stringify(before[k])!==JSON.stringify(item[k]))
          .map(k=>k+' '+(JSON.stringify(before[k])??'—')+' → '+(JSON.stringify(item[k])??'—'));
        if(changed.length){updated++;changes.push('更新'+title+'　'+id(item)+'　'+changed.join('，'));}
        else unchanged++;
      }
      removed+=old.size;
      for(const [k,item] of old)changes.push('移除'+title+'　'+k+'　'+(item.name||label(item))+'　'+
        [item.ip||item.cidr,item.observed_ip,...(item.source_refs||[])].filter(Boolean).join(' · '));
    }
    return `<div class="ip-table"><h3>变更预览（${changes.length} 项）</h3><small>台账合计　新增 ${added}　更新 ${updated}　移除 ${removed}　未变 ${unchanged}</small>${changes.slice(0,200).map(t=>`<div class="ip-node">${escape(t)}</div>`).join('')}${changes.length>200?'仅列出前 200 项':''}</div>`;
  }
  function confirmPlan(){
    checkAddressable(plan);
    if(g.demo&&!expert)throw Error('请退出示例后再确认。');
    if(typed())throw Error('本页手填 IP 尚未加入草案，请先核对。');
    modal('确认版本 · '+catalog.label(activity),deviceDiff(draftDevices)+formDiff(snapshot,db.current?.form)+diff(plan,db.current?.plan||empty())+input('author','操作员','','required maxlength="60"')+
      input('reason','变更说明','','required maxlength="60"'),'确认并留档',async values=>{
        const state=await request('ipam/confirm',{base_revision:db.revision,...values});
        receive(state);message('已确认版本 v'+state.revision+'。未下发设备配置。','ok');
      },'仅确认已保存的草案');
  }
  async function history(cursor=0){
    const data=await request('ipam/history?cursor='+cursor);
    modal('确认历史',`<p class="hint">共 ${data.total} 版。打开旧版本可查看当时的地址，恢复操作会生成草案。</p>`+
      data.items.map(v=>`<div class="ip-spread ip-node"><div>v${v.revision}　${escape(v.author)}　${escape(v.reason)}
       <br><small>${fmt(v.updated_at)}　${v.subnets} 个子网　${v.ports} 个接口</small></div>${btn('v'+v.revision,'查看')}</div>`).join('')+
       `<div class="ip-line">${cursor?btn('prev','上一页'):''}${cursor+data.items.length<data.total?btn('next','下一页'):''}</div>`);
    click('prev',()=>history(cursor-25));click('next',()=>history(cursor+25));
    for(const v of data.items)click('v'+v.revision,async()=>{
      if(unsaved()&&!confirm('查看历史将替换本页未保存的编辑，继续吗？'))return;
      const item=await request('ipam/history?revision='+v.revision);
      const result=await request('ipam/preview',{plan:item.plan});
      plan=item.plan;snapshot=item.form||null;
      studioForm=item.studio||null;draftDevices=item.devices||[];g=window.IPGuide.initial(plan,snapshot);report=result.report;historyRev=v.revision;dirty=false;sample=false;offset=0;
      $('dialog').close();render();message('正在查看历史版本 v'+historyRev);
    });
  }
  async function download(format){
    const rev=historyRev||db.current?.revision;
    if(!rev)return;
    const blob=await request('ipam/export?revision='+rev+'&format='+format,null,'GET',format);
    const a=document.createElement('a');
    a.href=URL.createObjectURL(blob);a.download=activity.name.replace(/[\\/:*?"<>|]/g,'-')+'-'+activity.id.slice(0,8)+'-v'+rev+'.'+(format==='config'?'配置表.csv':format);a.click();
    setTimeout(()=>URL.revokeObjectURL(a.href),2000);
  }
  function render(){
    endComparison();
    if(!net()&&!(netID===''&&plan.ports.some(p=>!p.subnet_id)))netID=plan.subnets[0]?.id||'';
    const editable=!topology&&!historyRev;
    const version=historyRev?'历史 v'+historyRev:sample?'离线示例 · 未保存':dirty?'本页有未保存更改':db.draft?'草案 v'+db.draft.revision:db.current?'已确认 v'+db.current.revision:'未建台账';
    const published=historyRev||db.current?.revision;
    const link=topology?'devices.html':'topology.html';
    const guided=editable&&(!expert||divisionMode)&&!sample;
    const pendingInput=expert&&!divisionMode&&(g.changed||g.candidate);
    const overview=`<div class="ip-spread ip-heading"><div class="ip-line"><h2>${topology?'子网与设备':'设备子网规划'}</h2>
      ${editable?'<span class="ip-tag">'+(!expert?'新手版':'专家版')+'</span>':''}<small id="ip-version">${version}</small></div>
      ${editable&&!sample?(expert?btn('division',divisionMode?'返回地址格':'多子网向导'):'')+btn('mode',expert?'切换新手版':'切换专家版'):''}</div>
      <div class="ip-spread ip-tools"><div class="ip-line"><b>活动名称</b>
      ${btn('choose',activity?escape(catalog.label(activity))+'　⌄':'勾选已存活动')}
      ${activity?btn('change','切换活动','ip-flat'):!topology?btn('create','＋ 新建活动','ip-flat'):''}</div>
      ${legacy&&!topology?btn('legacy','未关联历史规划'):''}</div>
      ${pendingInput?'<p class="ip-note warn">新手版还有未采用的输入。修改草案后，请切回新手版重新核对方案。</p>':''}
      <div id="ip-area"></div>
      <div id="ip-actions"><div class="ip-tools">
      ${editable&&!guided?btn('new','新建子网','primary')+btn('split','自动划分')+btn('import','导入清单'):''}
      ${editable?btn('save','保存草案')+btn('publish','确认并同步','primary'):historyRev&&!topology?btn('restore','恢复到本页草案'):''}
      ${btn('reload',historyRev?'返回当前版本':sample?'退出示例':'重新载入')}${activity?btn('history','版本历史'):''}
      ${published?btn('config','导出设备配置表')+btn('csv','导出 v'+published+' CSV')+btn('json','导出 v'+published+' JSON'):''}
      ${dirty?guided?'':btn('group-preview','预览子网分组'):activity?`<a id="ip-topolink" class="ip-link" href="${link}?activity_id=${activity.id}#ipam">${topology?'前往设备管理':'按子网查看'} ↗</a>`:''}</div>
      <p class="hint">仅更新本机台账。请核实现场占用、网络隔离与 DHCP 租约，不会向设备下发配置。</p></div>`;
    $('work').innerHTML=overview;
    if(!guided){
      $('area').before($('actions'));
      $('area').insertAdjacentHTML('beforebegin',problems(report));
    }
    click('choose',choose);click('change',choose);click('create',createActivity);click('legacy',linkLegacy);
    click('config',()=>download('config'));click('division',()=>{if(g.changed||g.candidate)throw Error('请先保存或重新载入当前修改');divisionMode=!divisionMode;render()});
    click('mode',()=>{
      if(typed()&&!confirm('手填 IP 还未加入草案，放弃这次手填内容并切换吗？'))return;
      if(divisionMode&&(g.changed||g.candidate))throw Error("请先保存或重新载入多子网修改");divisionMode=false;g.demo=null;expert=!expert;message();render();
    });
    click('group-preview',()=>modal('本页子网分组预览','<div class="ip-groups">'+groupCards(true)+'</div>'));
    click('reload',load);click('history',()=>history());click('save',save);click('publish',confirmPlan);
    click('restore',async()=>{
      // Historical evidence is read-only. Use live observations, including explicit clears.
      const live=new Map((db.devices||[]).flatMap(d=>(d.ports||[]).map(j=>[d.device_id+':'+j.port_id,j])));
      const restored=structuredClone(plan);
      for(const p of restored.ports){
        const j=live.get(ref(p));
        p.observed_ip=j?.observed_ip||'';p.observed_at=j?.observed_at||'';
      }
      const data=await preview(restored);
      draftDevices=draftDevices.map(d=>({...d,ports:(d.ports||[]).map(j=>live.get(d.device_id+':'+j.port_id)||
        {port_id:j.port_id,mode:j.mode,use:j.use})}));
      stage(data,'已载入历史规划和设备快照，实测记录沿用当前清单。请核对差异后保存为新草案。');
    });
    click('csv',()=>download('csv'));click('json',()=>download('json'));
    if(editable){
      $('save').disabled=!activity||!dirty||sample;
      $('publish').disabled=dirty||sample||!db.draft||!report.valid;
      click('new',()=>subnetDialog());click('split',splitDialog);click('import',importDialog);
    }
    if(guided){(divisionMode||!studio?guide:studio).mount(context());return;}
    if(!plan.subnets.length&&!plan.ports.length){
      $('area').innerHTML=`<div class="ip-panel"><div class="ip-empty"><h2>${editable?'从一张地址表开始':'尚未登记子网'}</h2>
        <p class="hint">${editable?'已有网段可直接登记，也可按接口数量、动态池和预留量切分一个父地址块。无需启动采集任务。':'请在设备管理的子网规划中创建并保存草案。'}</p>
        ${editable?`<div class="ip-tools">${btn('start','登记已有网段','primary')}${btn('addnone','登记无 IP 设备')}${btn('demo','体验演播室示例')}</div>`:''}</div></div>`;
      click('start',()=>subnetDialog());click('demo',demo);click('addnone',()=>portDialog());
    }else if(!editable)groups();
    else editor();
  }

  function groups(){
    $('area').className='ip-groups';
    $('area').innerHTML=groupCards(!!historyRev);
  }
  function groupCards(readOnly){
    const all=[...plan.subnets];
    if(plan.ports.some(p=>!p.subnet_id))all.push({id:'',name:'无 IP 设备',site_id:'',scope_id:'',cidr:''});
    return all.map(s=>{
      const ports=plan.ports.filter(p=>p.subnet_id===s.id);
      const c=report.statistics.find(x=>x.subnet_id===s.id);
      return `<article class="ip-panel ip-group"><div class="ip-spread"><h2>${escape(s.name)}</h2><span class="ip-tag">${ports.length} 个接口</span></div>
        <div class="ip-tools">${escape(s.cidr)} ${s.vlan?'VLAN '+s.vlan:''}</div><p class="hint">${escape(s.site_id)}　${escape(s.scope_id)}
        ${c?'　未分配 '+c.free:''}</p><div class="ip-ports">${ports.map(p=>{
          const url='devices.html?'+new URLSearchParams({activity_id:activity?.id,subnet:s.id,port:ref(p)})+'#ipam';
          const name=escape(label(p));
          return `<div class="ip-node ip-spread">${readOnly?name:`<a href="${escape(url)}">${name}</a>`}<span>${escape(p.ip||modes[p.mode])} · 实际 ${escape(p.observed_ip||'未取得')}</span></div>`;
        }).join('')||'<small>尚无接口</small>'}</div></article>`;
    }).join('');
  }
  const kinds={fixed:'已规划',free:'未分配',gateway:'网关',reserved:'预留',dhcp:'动态池',observed:'已观测',edge:'网络 / 广播'};
  // Only converts validated IPv4 values to offsets for paginated presentation.
  const {ordinal,ipText}=window.IPv4;
  function editor(){
    endComparison();
    const s=net(),c=stat();
    const ports=plan.ports.filter(p=>p.subnet_id===netID);
    if(!ports.some(p=>ref(p)===key))key=ports.length?ref(ports.find(p=>!p.ip&&p.mode==='static')||ports[0]):null;
    const a=current();
    $('area').innerHTML=`<div class="ip-columns">
      <article class="ip-panel" id="ip-map">
        <div class="ip-spread"><select id="ip-net" aria-label="选择子网" class="ip-control">${plan.subnets.map(n=>option(n.id,networkLabel(n))).join('')}${plan.ports.some(p=>!p.subnet_id)?option('','无 IP 设备'):''}</select>
          <div class="ip-line">${s?btn('editnet','编辑')+btn('dropnet','删除','danger'):''}</div></div>
        <div id="ip-summary"></div><div id="ip-cells"></div></article>
      <aside class="ip-panel ip-form"><div class="ip-spread"><h2>接口地址</h2>${btn('addport','登记接口','primary')}</div>
        ${a?`<label>设备接口<select id="ip-pick">${ports.map(p=>option(ref(p),label(p))).join('')}</select></label>
          <p>${escape(a.device_id)}　${escape(modes[a.mode])}${a.locked?'　已锁定':''}</p>
          <label>规划 IPv4<input aria-label="规划 IPv4" id="ip-address" value="${escape(a.ip)}" placeholder="待分配" ${a.locked||a.mode!=='static'?'disabled':''}></label>
          <small>现场记录　${escape(a.observed_ip||'未知')} ${escape(fmt(a.observed_at))}</small>
          <div class="ip-line">${a.locked||a.mode!=='static'?'':btn('recommend','推荐候选')+btn('assign','加入本页草案','primary')}${btn('detail','编辑接口')}</div>`:'<p class="hint">请先登记该子网中的设备接口。</p>'}
        <div id="ip-caption" class="ip-note" role="status"></div>
        ${s?btn('batch','批量分配待定 IP')+btn('selected','补齐指定网口'):''}
        <small>只为未分配的静态接口推荐地址，避开网关、预留、动态池和已登记的实测地址。</small>
      </aside></div>
      <article class="ip-panel"><div class="ip-spread"><h2>设备接口清单</h2>
      <div class="ip-line"><input id="ip-search" placeholder="搜索设备、接口或 IP" aria-label="搜索接口"><label class="ip-check"><input id="ip-all" type="checkbox">全部子网</label></div></div>
      <div id="ip-list"></div></article>
      <article class="ip-panel"><div class="ip-spread"><h2>本机网络核对</h2>${btn('compare','刷新对照')}</div>
      <p class="hint">查看选定网卡 IPv4、重复网段与目标出口。仅查询本机路由，不向设备发送探测包。</p><div id="ip-snapshot"></div></article>`;
    $('net').value=netID||'';
    $('net').onchange=e=>{netID=e.target.value;offset=0;key=null;editor()};
    if(a){
      $('pick').value=key;
      $('pick').onchange=e=>{key=e.target.value;editor()};
      $('address').oninput=()=>{highlight();$('caption').textContent='点击“加入本页草案”校验该地址。'};
      click('detail',()=>portDialog(a));
      click('recommend',()=>{
        if(!c?.candidate)throw Error('无可推荐地址');
        $('address').value=c.candidate;offset=Math.floor((ordinal(c.candidate)-ordinal(c.network))/64)*64;
        grid();caption(c.candidate);
      });
      click('assign',async()=>{
        const next=structuredClone(plan);
        next.ports.find(p=>ref(p)===key).ip=$('address').value.trim();
        await apply(next,netID,key);
      });
    }
    click('addport',()=>portDialog());click('editnet',()=>subnetDialog(s));
    click('dropnet',async()=>{
      if(ports.length)throw Error('请先迁移或移除该网段的接口');
      if(confirm('从草案移除 '+s.name+'？'))await apply({...plan,subnets:plan.subnets.filter(n=>n.id!==netID)},null,null);
    });
    click('selected',()=>{
      const pending=ports.filter(p=>p.mode==='static'&&!p.ip&&!p.locked);
      if(!pending.length)throw Error('本子网没有待分配的静态接口');
      modal('补齐指定网口',pending.map((p,i)=>check('target'+i,escape(label(p)+' · '+p.device_id),g.selected.has(ref(p)))).join(''),
        '预览所选网口',async v=>{
          const keys=pending.filter((p,i)=>v['target'+i]).map(ref);
          if(!keys.length)throw Error('请至少选择一个待分配网口');
          const data=await preview(plan,'allocate_selected',{subnet_id:netID,port_keys:keys});
          if(!data.applicable)throw Error(data.report.issues.filter(i=>i.code!=='PENDING').map(issueText).join('；'));
          modal('所选网口分配预览',diff(data.plan,plan),'加入本页草案',()=>{
            if(stage(data)===false)return false;
            for(const k of keys)g.selected.delete(k);
          });
          return false;
        },'只补齐勾选的待定静态口，其他网口保留原值。');
    });
    click('batch',async()=>{
      const data=await preview(plan,'allocate',{subnet_id:netID});
      if(!data.applicable)throw Error(data.report.issues.filter(i=>i.code!=='PENDING').map(issueText).join(' '));
      if(!ports.some(p=>p.mode==='static'&&!p.ip))throw Error('本子网没有待分配的静态接口');
      modal('批量分配预览',diff(data.plan,plan),'加入本页草案',()=>stage(data));
    });
    if(c){
      const stats=[['主机容量',c.usable],['静态分配',c.assigned],['网关、预留与动态池',c.reserved],['未分配',c.free]];
      $('summary').innerHTML=`<div class="ip-metrics">${stats.map(([l,v])=>`<div><b>${v}</b><small>${l}</small></div>`).join('')}</div>
        <p class="hint">网关 ${escape(s.gateway||'未设置')}　${s.vlan?'VLAN '+s.vlan:''}　动态池 ${c.dhcp}　可推荐 ${c.available}</p>
        <div class="ip-line ip-key ip-tools">${Object.entries(kinds).map(([k,t])=>`<span><i class="${k}"></i>${t}</span>`).join('')}</div>`;
      if(c.available_ranges?.length){
        const ranges=document.createElement('details');
        ranges.innerHTML=`<summary>可推荐区间（${c.available_ranges.length}）</summary><div class="ip-issues"></div>`;
        ranges.ontoggle=()=>{
          const body=ranges.lastElementChild;
          if(!ranges.open||body.childElementCount)return;
          for(const range of c.available_ranges){
            const button=document.createElement('button');
            button.textContent=range.first+' – '+range.last;
            button.onclick=()=>{offset=Math.floor((ordinal(range.first)-ordinal(c.network))/64)*64;grid();caption(range.first);};
            body.append(button);
          }
        };
        $('summary').append(ranges);
      }
      if(a?.ip&&ordinal(a.ip)>=ordinal(c.network)&&ordinal(a.ip)<=ordinal(c.broadcast))offset=Math.floor((ordinal(a.ip)-ordinal(c.network))/64)*64;
      grid();
      $('caption').textContent=c.candidate?'首个候选 '+c.candidate+'，现场待核实。':'本子网无剩余候选。';
    }else $('cells').textContent=s?'请更正网段。':'无 IP 设备仅登记接口，不占用地址。';
    $('all').checked=!plan.subnets.length;
    $('all').onchange=()=>list(0);$('search').oninput=()=>list(0);
    list(0);click('compare',compare);
  }
  function highlight(){
    for(const b of $('cells').querySelectorAll('button[data-ip]'))b.classList.toggle('selected',b.dataset.ip===$('address')?.value);
  }
  function caption(ip){
    const b=$('cells').querySelector('[data-ip="'+ip+'"]');
    $('caption').textContent=b?.title||ip;
    highlight();
  }
  function grid(){
    const c=stat(),s=net(),start=ordinal(c.network),size=c.usable+2;
    const ranges=s.ranges||[],owners=new Map(),observed=new Map();
    const same=new Set(plan.subnets.filter(n=>n.site_id===s.site_id&&n.scope_id===s.scope_id).map(n=>n.id));
    for(const p of plan.ports){
      if(p.ip&&p.subnet_id===s.id)owners.set(p.ip,p);
      if(p.observed_ip&&same.has(p.subnet_id))observed.set(p.observed_ip,p);
    }
    const ipGrid=document.createElement('div');ipGrid.className='ip-grid';
    const points=Math.min(size-offset,64);
    for(let i=0;i<points;i++){
      const ip=ipText(start+offset+i),owner=owners.get(ip),seen=observed.get(ip);
      const band=ranges.find(x=>ordinal(x.first)<=ordinal(ip)&&ordinal(ip)<=ordinal(x.last));
      const allowed=!s.static_ranges?.length||s.static_ranges.some(r=>ordinal(r.first)<=ordinal(ip)&&ordinal(ip)<=ordinal(r.last));
      const available=c.available_ranges?.some(r=>ordinal(r.first)<=ordinal(ip)&&ordinal(ip)<=ordinal(r.last));
      const kind=ip===c.network||ip===c.broadcast?'edge':ip===s.gateway?'gateway':band?.kind|| (owner?'fixed':!allowed?'reserved':seen||!available?'observed':'free');
      const b=document.createElement('button');b.className=kind;b.dataset.ip=ip;
      b.textContent='.'+ip.split('.').pop();
      b.title=ip+'　'+kinds[kind]+(owner?'　'+label(owner):'')+(seen?'　实测 '+label(seen):'');
      b.setAttribute('aria-label',b.title);
      b.onclick=()=>{
        if(kind==='free'&&$('address')&&!$('address').disabled)$('address').value=ip;
        caption(ip);
      };
      ipGrid.append(b);
    }
    $('cells').innerHTML=`<div class="ip-spread"><small>${ipText(start+offset)} – ${ipText(start+offset+points-1)}</small>
      ${size>64?`<div class="ip-line">${btn('back','上页')}${btn('forward','下页')}<input id="ip-jump" aria-label="跳转 IP" placeholder="跳转到 IP" size="13">${btn('go','定位')}</div>`:''}</div>`;
    $('cells').append(ipGrid);highlight();
    if(size>64){
      $('back').disabled=!offset;$('forward').disabled=offset+64>=size;
      click('back',()=>{offset-=64;grid()});click('forward',()=>{offset+=64;grid()});
      click('go',()=>{
        const ip=$('jump').value.trim(),n=ordinal(ip)-start;
        if(!Number.isInteger(n)||ipText(n+start)!==ip||n<0||n>=size)throw Error('请输入本子网内的 IPv4 地址');
        offset=Math.floor(n/64)*64;grid();caption(ip);
      });
    }
  }
  function list(page){
    const q=$('search').value.toLowerCase(),all=$('all').checked;
    const rows=plan.ports.filter(p=>(all||p.subnet_id===netID)&&
      [ref(p),label(p),p.ip,p.observed_ip,p.subnet_id].join(' ').toLowerCase().includes(q));
    const part=rows.slice(page,page+50);
    $('list').innerHTML=`<div class="ip-table"><table><thead><tr><th>设备 / 接口</th><th>子网</th><th>规划 IP</th><th>现场记录</th><th>关联来源</th><th>操作</th></tr></thead><tbody>${part.map((p,i)=>{
      const s=plan.subnets.find(n=>n.id===p.subnet_id);
      return `<tr><td>${escape(label(p))}<br><small>${escape(p.device_id)}</small></td><td>${escape(s?.name||'—')}<br>${escape(s?.cidr)}</td>
      <td>${escape(p.ip||modes[p.mode])} ${p.locked?'已锁定':''}</td>
      <td>${escape(p.observed_ip||'未知')}<br><small>${p.observed_at?escape(fmt(p.observed_at)):''}</small></td>
      <td>${escape(p.source_refs?.join('、')||'—')}</td><td><div class="ip-line">${btn('p'+i,'编辑')}${btn('del'+i,'移除','danger')}</div></td></tr>`;
    }).join('')}</tbody></table></div><div class="ip-spread"><small>${rows.length} 个接口</small>
      <div class="ip-line">${page?btn('prevrows','上一页'):''}${page+50<rows.length?btn('nextrows','下一页'):''}</div></div>`;
    part.forEach((p,i)=>{
      click('p'+i,()=>portDialog(p));
      click('del'+i,async()=>{
        if(p.locked)throw Error('请先解锁接口并保存草案');
        if(confirm('从草案移除 '+[label(p),p.ip,p.observed_ip,...(p.source_refs||[])].filter(Boolean).join(' · ')+'？'))await apply({...plan,ports:plan.ports.filter(x=>x!==p)});
      });
    });
    click('prevrows',()=>list(page-50));click('nextrows',()=>list(page+50));
  }

  function confirmScope(site,id){
    const sameSite=plan.subnets.filter(n=>n.site_id===site);
    return !sameSite.length || sameSite.some(n=>n.scope_id===id) ||
      confirm('正在为场地 '+site+' 新建地址域 '+id+'。不同地址域允许重复 IP，已核实网络隔离并继续吗？');
  }
  function subnetDialog(s){
    const first=net();
    const text=kind=>(s?.ranges||[]).filter(x=>x.kind===kind).map(x=>x.first+'-'+x.last).join(', ');
    modal(s?'编辑子网':'新建子网',`<div class="ip-duo">
      ${input('site_id','场地编号',s?.site_id||first?.site_id||'8306','required')}
      ${input('scope_id','地址域',s?.scope_id||first?.scope_id||'main','required')}
      ${input('id','子网编号',s?.id,'required placeholder="mgmt" '+(s?'readonly':''))}
      ${input('name','用途名称',s?.name,'required placeholder="设备管理网"')}
      ${input('cidr','IPv4 子网 CIDR',s?.cidr,'required placeholder="10.83.6.0/26"')}
      ${input('gateway','网关（可选）',s?.gateway,'placeholder="10.83.6.1"')}
      ${input('vlan','VLAN 标签（可选）',s?.vlan||'','type="number" min="1" max="4094"')}
      ${input('interface_id','预期本机出口（可选）',s?.interface_id,'placeholder="en0"')}
      </div>
      <div class="ip-line">${btn('adapter','从本机网卡带入')}<select id="ip-adapters" hidden aria-label="选择本机 IPv4"></select></div>
      <p class="hint">仅已核实隔离的网络使用不同地址域。VLAN 标签不会改变交换机配置。${s?.parent?'父块 '+escape(s.parent):''}</p>
      ${input('authorized','静态授权区间（留空使用全部未排除主机）',(s?.static_ranges||[]).map(x=>x.first+'-'+x.last).join(', '))}
      ${input('reserved','预留地址段',text('reserved'),'placeholder="10.83.6.2-10.83.6.7"')}
      ${input('dhcp','DHCP 地址池',text('dhcp'),'placeholder="10.83.6.40-10.83.6.47"')}
      <small>填写完整起止地址，多个区间用逗号分隔，单个地址可直接填写。</small>`,
      '校验并加入草案',async v=>{
        const ranges=[],static_ranges=[];
        for(const kind of ['authorized','reserved','dhcp']){
          for(const entry of v[kind].split(/[,，]/).map(x=>x.trim()).filter(Boolean)){
            const [first,last=first,...rest]=entry.split('-').map(x=>x.trim());
            if(rest.length)throw Error('区间格式无效');
            if(kind==='authorized')static_ranges.push({first,last});else ranges.push({kind,first,last});
          }
          delete v[kind];
        }
        for(const k in v)v[k]=v[k].trim();
        if(!confirmScope(v.site_id,v.scope_id))return false;
        const item={...s,...v,vlan:Number(v.vlan),ranges,static_ranges};
        const next=structuredClone(plan);
        if(s)next.subnets[plan.subnets.indexOf(s)]=item;else next.subnets.push(item);
        return apply(next,item.id,null);
      });
    click('adapter',async()=>{
      const {data}=await request('ipam/tools',{action:'get_network_interfaces'});
      const list=data.interfaces;
      if(!list.length)throw Error('选定网卡中没有 IPv4 地址');
      const field=$('adapters');field.hidden=false;
      field.innerHTML=option('','本机快照 '+fmt(data.captured_at)+' · 选择网卡与地址')+list.map((x,i)=>option(i,x.id+' '+x.address+'/'+x.prefix_length)).join('');
      field.onchange=()=>{
        if(!field.value)return;
        const x=list[field.value],form=$('form').elements;
        form.interface_id.value=x.id;
        form.cidr.value=x.cidr;
        $('help').textContent='来源 '+x.id+' '+x.address+'，采样于 '+fmt(data.captured_at)+'。请核实网段。';
      };
    });
  }
  function portDialog(p){
    const refOptions=[...new Map(plan.ports.map(x=>[x.device_id,x.device_name])).entries()];
    const linked=p?.source_refs?.join(', ')||'';
    modal(p?'编辑设备接口':'登记设备接口',`<div class="ip-duo">
      ${input('device_id','设备编号',p?.device_id,'required list="ip-devices" placeholder="ENC01" '+(p?'readonly':''))}
      <datalist id="ip-devices">${refOptions.map(([id,name])=>option(id,name)).join('')}</datalist>
      ${input('device_name','设备名称',p?.device_name,'required placeholder="主编码器"')}
      ${input('port_id','接口编号',p?.port_id,'required placeholder="MGMT" '+(p?'readonly':''))}
      ${select('mode','地址类型',Object.entries(modes).map(([k,t])=>option(k,t)).join(''))}
      ${select('subnet_id','子网',option('','未关联')+plan.subnets.map(s=>option(s.id,networkLabel(s))).join(''))}
      ${input('ip','静态地址',p?.ip,'placeholder="留空可批量分配"')}
      </div>
      <div class="ip-line">${check('locked','锁定分配',p?.locked)}${btn('candidate','推荐候选')}</div>
      <p class="hint">编号可用中英文、数字、点、短横线和下划线。设备同名改动会同步到该设备全部接口。</p>
      <div class="ip-duo">${input('observed_ip','实测地址（手工核实）',p?.observed_ip)}
      ${input('source_refs','关联采集源（可选）',linked,'placeholder="多个来源用逗号分隔"')}</div>
      <div class="ip-line">${btn('sources','读取已登记采集源')}<select id="ip-sources" hidden aria-label="选择采集源"></select></div>
      <small>实测地址变更时记录核实时间。只登记同一设备的来源，不填凭据或媒体地址。</small>`,
      '校验并加入草案',async v=>{
        const a={...p,...v,locked:!!v.locked,ip:v.ip?.trim()||'',subnet_id:v.subnet_id||'',
          observed_ip:v.observed_ip?.trim()||'',source_refs:[...new Set(v.source_refs.split(/[,，]/).map(x=>x.trim()).filter(Boolean))]};
        if(p?.locked){a.mode=p.mode;a.subnet_id=p.subnet_id;a.ip=p.ip;}
        a.observed_at=a.observed_ip?(a.observed_ip===p?.observed_ip?p.observed_at:new Date().toISOString()):'';
        if(a.mode==='gateway')a.ip=plan.subnets.find(n=>n.id===a.subnet_id)?.gateway||'';
        const next=structuredClone(plan);
        if(!p && next.ports.some(x=>x.device_id===a.device_id && x.device_name!==a.device_name))throw Error('已有设备名称不一致，请使用原名称或编辑已有接口');
        if(p)next.ports[plan.ports.indexOf(p)]=a;else next.ports.push(a);
        for(const x of next.ports)if(x.device_id===a.device_id)x.device_name=a.device_name;
        await apply(next,a.subnet_id,ref(a));
      },p?.locked?'需先单独解锁并保存，才能更改地址':'');
    const f=$('form').elements;
    f.device_id.onchange=()=>{const match=refOptions.find(([id])=>id===f.device_id.value);if(match)f.device_name.value=match[1];};
    f.mode.value=p?.mode||(net()?'static':'none');f.subnet_id.value=p?.subnet_id||netID||'';
    function sync(){
      const mode=f.mode.value,locked=!!p?.locked;
      f.mode.disabled=locked;
      f.subnet_id.disabled=locked||mode==='none';
      f.subnet_id.required=mode!=='none';
      f.ip.disabled=locked||mode!=='static';
      f.locked.disabled=mode==='none'||mode==='dhcp';
      f.observed_ip.disabled=mode==='none';
      if(p&&db.devices?.some(d=>d.device_id===p.device_id&&d.ports?.some(j=>j.port_id===p.port_id))){
        f.observed_ip.readOnly=true;
        $('help').textContent='请在设备清单中核对实测地址，在采集管理中绑定节目来源。';
      }
      $('candidate').disabled=f.ip.disabled;
    }
    f.mode.onchange=sync;sync();
    click('candidate',()=>{
      const c=report.statistics.find(x=>x.subnet_id===f.subnet_id.value);
      if(!c?.candidate)throw Error('该子网没有可推荐的地址');
      f.ip.value=c.candidate;
    });
    click('sources',async()=>{
      const {agents:data=[]}=await request('ipam/links?settings=1');
      const refs=(data||[]).flatMap(a=>(a.sources||[]).map(x=>[a.mode,a.session_id,a.trial_id,a.collector_id,x.source_id].join('/')));
      if(!refs.length)throw Error('当前没有采集任务，可手工关联或稍后补充');
      const el=$('sources');el.hidden=false;
      el.innerHTML=option('','选择要关联的来源')+refs.map(x=>option(x,x)).join('');
      el.onchange=()=>{if(el.value)f.source_refs.value=[f.source_refs.value,el.value].filter(Boolean).join(', ');};
    });
  }
  let events;
  function endComparison(){
    if(events){events.onclose=null;events.close();events=null;}
  }
  window.addEventListener('pagehide',endComparison);
  async function watchComparison(container){
    const socket=await window.agentEvents();
    if(!container.isConnected){socket.close();return;}
    events=socket;
    const expired=()=>{
      if(events!==socket)return;
      if(container.isConnected)container.insertAdjacentHTML('afterbegin','<p class="ip-note warn">网络已变化或事件连接中断，以下快照已过期，请刷新对照。</p>');
      endComparison();
    };
    socket.onmessage=e=>{if(JSON.parse(e.data).type==='network.changed')expired();};
    socket.onclose=expired;
  }
  async function compare(){
    endComparison();
    const s=net(),a=current();
    $('snapshot').replaceChildren();
    const {data:comparison}=await request('ipam/tools',{action:'compare_network_plan',plan});
    const list=comparison.interfaces;
    const tip=comparison.issues.map(t=>`<p class="ip-note warn">${escape(t)}</p>`);
    for(const x of list){
      tip.push(`<div class="ip-node">${escape(x.id)}　${escape(x.address)}　${escape(x.cidr)}　${escape(x.status)}

        ${s?.cidr===x.cidr?'<span class="ip-tag">与选中网段一致</span>':''}</div>`);
    }
    if(a?.ip&&!sample&&s){
      try{
        const {data}=await request('network/route?target='+encodeURIComponent(a.ip));
        const wrong=s.interface_id&&data.interface_id&&s.interface_id!==data.interface_id;
        tip.push(`<p class="ip-note ${wrong?'warn':''}">${escape(label(a))}　目标 ${escape(a.ip)}　源地址 ${escape(data.source||'未知')}　出口 ${escape(data.interface_id||'未知')}　预期 ${escape(s.interface_id||'未指定')} ${wrong?'　出口不一致':''}</p>`);
      }catch{tip.push('<p class="hint">未取得目标路由，设备可达性未知。</p>');}
    }
    if(s!==net()||a!==current())return;
    $('snapshot').innerHTML=tip.join('')+`<small>${list.length?'快照 '+fmt(comparison.captured_at)+'，仅代表查询时刻。':'选定网卡中没有 IPv4 地址。'}</small>`;
    await watchComparison($('snapshot'));
  }

  function splitDialog(){
    const n=net();
    modal('按需求自动划分子网',`<div class="ip-duo">
      ${input('site_id','场地编号',n?.site_id||'8306','required')}
      ${input('scope_id','地址域',n?.scope_id||'main','required')}</div>
      ${input('parent','获准的私有父地址块','','required placeholder="10.83.6.0/24"')}
      <p class="hint">各列填写互不重复的地址数量。按容量从大到小划分，网关和预留排在前部，动态池排在末尾。不会移动已有子网或分配实际设备。</p>
      <div id="ip-needs" class="ip-form"></div><div class="ip-line">${btn('more','增加用途')}</div>`,
      '预览划分',async v=>{
        const needs=[...$('needs').children].map((el,i)=>{
          const fields=el.querySelectorAll('input');
          return {id:el.dataset.id,name:fields[0].value.trim(),static:+fields[1].value,dynamic:+fields[2].value,
            reserved:+fields[3].value,growth:+fields[4].value,gateway:fields[5].checked};
        });
        if(!confirmScope(v.site_id,v.scope_id))return false;
        const division={parent:v.parent.trim(),site_id:v.site_id,scope_id:v.scope_id,needs};
        const data=await preview(plan,'split',{division});
        // Keep the first compatible expert split editable in the same guided form.
        if(!snapshot&&!g.changed&&needs.every(n=>n.static+n.dynamic>0)&&new Set(needs.map(n=>n.name)).size===needs.length)
          data.form=division;
        if(!data.applicable)throw Error(data.report.issues.filter(i=>i.code!=='PENDING').map(issueText).join(' '));
        const added=data.plan.subnets.slice(plan.subnets.length);
        modal('子网划分预览',added.map(x=>`<div class="ip-node"><h3>${escape(x.name)}　${escape(x.cidr)}</h3>
          网关 ${escape(x.gateway||'无')}　${(x.ranges||[]).map(t=>kinds[t.kind]+' '+escape(t.first)+' – '+escape(t.last)).join('　')}</div>`).join(''),
          '加入本页草案',()=>{netID=added[0].id;stage(data);});
        return false;
      });
    let seq=0;
    function add(name='',counts=[1,0,0,0]){
      const el=document.createElement('div');el.className='ip-need';
      do{el.dataset.id='lan-'+(++seq);}while(plan.subnets.some(s=>s.id===el.dataset.id));
      el.innerHTML=input('purpose','用途',name,'required maxlength="48"')+
        ['静态','动态池','预留','增长'].map((t,i)=>input('count',t,counts[i],'required type="number" min="0" max="16777216"')).join('')+
        check('router','网关',true)+'<button type="button" title="移除此用途">移除</button>';
      el.querySelector('button').onclick=()=>el.remove();
      $('needs').append(el);
    }
    for(const n of window.IPGuide.initial(empty()).form.needs)add(n.name,[n.static,n.dynamic,n.reserved,n.growth]);
    click('more',()=>add());
  }
  function importDialog(){
    modal('导入规划或接口清单',`<label>选择 UTF-8 CSV 或规划 JSON<input type="file" name="file" required accept=".csv,.json"></label>
      <p class="hint">CSV 按设备编号与接口编号合并至已有子网，保留实测记录。JSON 替换整份本页草案，保存前可重新载入。</p>
      <div class="ip-note">device_id,device_name,port_id,scope_id,subnet_id,mode,ip,locked<br>
      ENC01,主编码器,MGMT,main,mgmt,static,10.83.6.10,false</div>
      <small>mode 可为 static、dhcp、gateway、none。锁定接口需先单独解锁并保存。</small>`,
      '检查并预览',async({file})=>{
        if(file.size>4*1024*1024)throw Error('文件最大为 4 MiB');
        const text=new TextDecoder('utf-8',{fatal:true}).decode(await file.arrayBuffer());
        const csv=file.name.toLowerCase().endsWith('.csv');
        const data=await request('ipam/import-preview',{...base(),...(csv?{plan,csv:text}:{plan:JSON.parse(text)})});
        if(!data.applicable)throw Error(data.report.issues.filter(i=>!i.warning&&i.code!=='PENDING').slice(0,12).map(issueText).join('；'));
        if(!csv)data.form=null;
        modal(csv?'合并接口':'替换本页规划',problems(data.report)+diff(data.plan,plan),'加入本页草案',()=>stage(data));
        return false;
      });
  }
  async function demo(){
    if(g.changed||g.candidate)throw Error('新手版还有未采用的输入，请先完成或放弃编辑。');
    const p=empty(),at=i=>'10.83.6.'+i;
    for(const [name,lo,bits,total,res,pool,dyn] of [['设备管理网',0,26,20,6,40,8],['独立返看网',64,27,4,2,80,10],['编码发送网',96,28,6,2,0,0]]){
      const id='demo-'+lo;
      const ranges=[{kind:'reserved',first:at(lo+2),last:at(lo+1+res)}];
      if(dyn)ranges.push({kind:'dhcp',first:at(pool),last:at(pool+dyn-1)});
      p.subnets.push({id,site_id:'示例',scope_id:'main',name,cidr:at(lo)+'/'+bits,gateway:at(lo+1),ranges});
      for(let i=0;i<=total;i++){
        const device_name=i===total?'备用终端':name+'终端 '+(i+1);
        p.ports.push({device_id:id+'-'+i,device_name,port_id:'LAN',subnet_id:id,mode:'static',
          locked:false,ip:i===total?'':at(lo+2+res+i)});
      }
    }
    const data=await request('ipam/preview',{plan:p});sample=true;stage(data,'示例不会写入台账。可试选已规划地址，再推荐候选。点击“重新载入”退出示例。');
  }
  const guide=window.IPGuide.controller({$,btn,input,option,escape,click,ref,label,modal,preview,request,problems,
    empty,render,save:review,adopt,confirmScope,changed,focus,message});
  const studio=window.Studio?.({$,message,focus,click,btn,preview,request,render,changed,problems,review,modal,ref,adopt});
  window.Planner={choose:()=>execute(choose)};
  window.addEventListener('hashchange',switchTab);
  switchTab();
})();
