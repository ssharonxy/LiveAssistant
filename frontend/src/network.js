let interfaces=[],closedPage=false;window.addEventListener('pagehide',()=>{closedPage=true});
function showError(e){document.getElementById('error').textContent=e.message||String(e);document.getElementById('agent').className='status bad';document.getElementById('agent').textContent='连接失败'}
function addresses(i){let v4=(i.ipv4||[]).map(a=>`IPv4 ${Workspace.esc(a.address)}/${a.prefix_length}`),v6=(i.ipv6||[]).map(a=>`IPv6 ${Workspace.esc(a.address)}/${a.prefix_length}`);return [...v4,...v6].join('<br>')||'—'}
function render(){let body=document.getElementById('interfaces');body.innerHTML=interfaces.length?interfaces.map(i=>`<tr><td><input type="checkbox" data-id="${Workspace.esc(i.id)}" ${i.selected?'checked':''}></td><td><b>${Workspace.esc(i.name)}</b><br><span class="muted">${Workspace.esc(i.id)} · index ${i.index}</span></td><td>${Workspace.esc(i.type)}</td><td><span class="status ${i.status==='connected'&&i.selected?'':'warn'}">${Workspace.esc(i.status)}</span></td><td>${addresses(i)}</td><td>${i.mtu||'—'}</td></tr>`).join(''):'<tr><td colspan="6" class="empty">没有发现网络接口</td></tr>';let select=document.getElementById('connect-interface');select.innerHTML=interfaces.filter(i=>i.status==='connected'&&i.selected).map(i=>`<option value="${Workspace.esc(i.id)}">${Workspace.esc(i.name)} · ${Workspace.esc(i.type)}</option>`).join('')}
function selectAll(value){document.getElementById("selection-mode").value="specified";document.querySelectorAll('#interfaces input[type=checkbox]').forEach(x=>x.checked=value)}
async function loadInterfaces(){try{let [a,b]=await Promise.all([agentJSON('network/interfaces'),agentJSON('network/snapshot')]);interfaces=a.data||[];
 document.getElementById('selection-mode').value=a.selection_mode;
 const end=new Date(a.authorized_until);
 document.getElementById('authorization').textContent=a.allowed?.length?'授权至 '+end.toLocaleString()+' · '+a.allowed.join('、'):'未配置授权目标';
 document.getElementById('probe').disabled=!(a.allowed?.length&&end>new Date());render();let s=b.data||{};let platformNames={darwin:'macOS',windows:'Windows',linux:'Linux'};document.getElementById('platform').textContent=platformNames[s.platform]||s.platform||'—';document.getElementById('captured').textContent=s.captured_at?new Date(s.captured_at).toLocaleString():'—';let r=s.default_route;document.getElementById('default-route').textContent=r?(r.interface_name||r.interface_id||'未知出口'):'未读取';document.getElementById('agent').className='status';document.getElementById('agent').textContent='已连接';document.getElementById('agent-detail').textContent='正常';document.getElementById('error').textContent=''}catch(e){showError(e)}}
async function saveSelection(){
 const mode=document.getElementById('selection-mode').value;
 const ids=mode==='all'?[]:[...document.querySelectorAll('#interfaces input:checked')].map(x=>x.dataset.id);
 if(mode==='specified'&&!ids.length){document.getElementById('error').textContent='指定模式至少勾选一个接口';return}
 try{
   const {items}=await agentJSON('tasks');
   const tasks=items.map(t=>t.trial_id+'（'+t.phase+'）').join('、')||'暂无已配置任务';
   if(!confirm('将变更本机所有活动的监测范围为 '+(ids.join('、')||'全部接口')+'。可能影响 '+tasks+'。继续保存？'))return;
   await agentJSON('network/selection',{mode,interface_ids:ids},'PUT');
   await loadInterfaces();document.getElementById('error').textContent='监测范围已保存';
 }catch(e){showError(e)}
}
async function queryRoute(){try{let target=document.getElementById('target').value.trim();let r=await agentJSON('network/route?target='+encodeURIComponent(target));let d=r.data||{};document.getElementById('route-result').textContent=`${d.target} → ${d.interface_name||d.interface_id||'未知接口'}${d.source?'，本地地址 '+d.source:''}`}catch(e){document.getElementById('route-result').textContent=e.message}}
async function checkConnectivity(){try{if(!confirm('仅检测已授权目标 '+document.getElementById('connect-address').value+'，使用接口 '+document.getElementById('connect-interface').value+'。继续？'))return;let r=await agentJSON('network/connectivity',{interface_id:document.getElementById('connect-interface').value,network:'tcp',address:document.getElementById('connect-address').value});let d=r.data||{};document.getElementById('connect-result').textContent=d.tcp_available?'TCP 建连成功，耗时 '+d.elapsed_ms+' ms':'TCP 建连失败：'+(d.error||'未知错误')}catch(e){document.getElementById('connect-result').textContent=e.message}}
async function connectEvents(){let ws=await agentEvents();window.addEventListener("pagehide",()=>ws.close());ws.onmessage=e=>{try{let v=JSON.parse(e.data);if(v.type==='network.changed'){let d=v.data||{};let box=document.getElementById('events');if(box.querySelector('.empty'))box.innerHTML='';let row=document.createElement('div');row.className='event';row.textContent=`${new Date(d.timestamp).toLocaleString()} · ${d.event_type} · ${d.interface_id||''}`;box.prepend(row);document.getElementById('error').textContent='网络已变化，请重新核对接口后保存'}}catch(_){}};ws.onclose=()=>{if(!closedPage)setTimeout(()=>connectEvents().catch(showError),3000)}}

document.getElementById('interfaces').onchange=()=>document.getElementById('selection-mode').value='specified';
document.getElementById('selection-mode').onchange=e=>{if(e.target.value==='all'){selectAll(true);e.target.value='all'}};
loadInterfaces();connectEvents().catch(showError);
