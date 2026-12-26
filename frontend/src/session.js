// One same-origin session for the live panels and the independent planner.
(() => {
  let session;
  function getToken() {
    return session ??= fetch('/api/v1/session', {signal:AbortSignal.timeout(4000)})
      .then(response => response.json()).then(data => data.token)
      .catch(error => { session = null; throw error; });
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
