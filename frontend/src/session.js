// One same-origin session for the live panels and the independent planner.
(() => {
  let session;
  async function startSession() {
    if (location.protocol === 'file:') throw Error('直接打开 HTML 无法连接 Agent。');
    let response;
    try {
      response = await fetch('/api/v1/session', {signal:AbortSignal.timeout(4000)});
    } catch {
      throw Error('无法连接本机 Agent，请检查服务是否已启动。');
    }
    if (!response.ok || response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase() !== 'application/json') {
      throw Error(`当前地址未提供 Agent 会话接口（HTTP ${response.status}），请检查服务和端口。`);
    }
    const data = await response.json().catch(() => null);
    if (typeof data?.token !== 'string' || !data.token.trim()) {
      throw Error('Agent 会话响应无效，请检查服务版本后重试。');
    }
    return data.token;
  }
  function getToken() {
    return session ??= startSession().catch(error => { session = null; throw error; });
  }
  window.agentEvents = async () => {
    const url = new URL('/api/v1/events', location.href);
    url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    url.searchParams.set('token', await getToken());
    return new WebSocket(url);
  };
  window.agentRequest = async (path, options = {}) => {
    const headers = {...options.headers, 'X-LiveAssistant-Token':await getToken()};
    const response = await fetch('/api/v1/'+path, {...options, headers});
    if (response.status === 401) session = null;
    return response;
  };
})();

window.agentJSON=async(path,body,method='POST',signal=AbortSignal.timeout(10000))=>{
  const r=await agentRequest(path,{method:body?method:'GET',signal,headers:{'Content-Type':'application/json'},body:body?JSON.stringify(body):undefined});
  const json=r.headers.get('Content-Type')?.split(';')[0]==='application/json';
  const data=json?await r.json().catch(()=>null):null;
  if(!r.ok||!data||typeof data!=='object'){
    const error=Error(data?.error||`接口响应无效（HTTP ${r.status}），请检查 Agent 版本和端口后重试。`);
    error.status=r.status;throw error;
  }
  return data;
};
