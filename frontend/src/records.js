window.Records={async mount(){
  const {id,esc}=Workspace,$=k=>document.getElementById(k);
  $('records').innerHTML=`<form class="toolbar" id="record-form"><select id="scope" aria-label="记录范围">
    ${id?'<option value="activity">本场操作</option>':''}<option value="global">本机全局</option></select>
    <label>开始<input id="from" type="datetime-local"></label><label>结束<input id="to" type="datetime-local"></label>
    <input id="action" aria-label="操作" placeholder="按操作筛选"><button>查询</button></form>
    <p>显示启用记录后的清单、规划、绑定、检查、处理及本机设置操作。</p><div class="sheet" id="log"></div><div class="toolbar" id="pager"></div>`;
  let seq=0;
  async function load(cursor=0){
    const q=new URLSearchParams({cursor,action:$('action').value.trim()});
    if($('scope').value==='activity')q.set('activity_id',id);
    for(const k of ['from','to'])if($(k).value)q.set(k,new Date($(k).value).toISOString());
    const n=++seq;
    try{
      const {items,total}=await agentJSON('records?'+q);
      if(seq!==n)return;
      $('log').innerHTML=items.length?`<table><thead><tr><th>时间</th><th>操作</th><th>修订号</th><th>操作人</th><th>说明</th></tr></thead><tbody>
        ${items.map(v=>`<tr><td>${new Date(v.at).toLocaleString()}</td><td>${esc(v.action)}</td><td>${v.revision||'—'}</td><td>${esc(v.author||'—')}</td><td>${esc(v.note)}</td></tr>`).join('')}</tbody></table>`:'<p>该范围内暂无记录。</p>';
      $('pager').innerHTML=`共 ${total} 条 <button id="prev" ${cursor?'':'disabled'}>上一页</button><button id="next" ${cursor+25>=total?'disabled':''}>下一页</button>`;
      $('prev').onclick=()=>load(cursor-25);$('next').onclick=()=>load(cursor+25);
    }catch(e){$('log').textContent=e.message}
  }
  $('record-form').onsubmit=e=>{e.preventDefault();load()};$('scope').onchange=()=>load();await load();
}};
