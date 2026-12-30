// Non-addressable jacks use the existing inventory conventions, including on older Agents.
window.Interfaces=(()=>{
  const names={network:'网络接口',video:'视频接口',audio:'音频接口',other:'其他信号接口'};
  const uses={network:'物理网络连接',video:'视频',audio:'音频',other:'其他信号'};
  function signalType(id){
    if(/^(?:HDMI|SDI|VIDEO|DVI|VGA|DISPLAYPORT)(?:\d|[-_.]|$)/i.test(id))return 'video';
    if(/^(?:XLR|AUDIO|TRS|RCA)(?:\d|[-_.]|$)/i.test(id))return 'audio';
  }
  function type(p){
    if(p.mode!=='none')return 'network';
    const explicit=Object.keys(uses).find(k=>p.use===uses[k]||p.use?.startsWith(uses[k]+' · '));
    return explicit||signalType(p.port_id)||(/^(?:LAN|WAN|ETH|RJ45|UPLINK|MGMT)(?:\d|[-_.]|$)/i.test(p.port_id)?'network':'other');
  }
  function purpose(p){
    const prefix=uses[type(p)],value=p.use||'';
    if(p.mode!=='none')return value;
    if(value===prefix)return '';
    return value.startsWith(prefix+' · ')?value.slice(prefix.length+3):value;
  }
  function jack(port_id,kind,mode,use='',prior){
    const signal=signalType(port_id);
    if(signal&&kind==='network')throw Error(port_id+' 是信号接口，请选择'+names[signal]);
    if(kind!=='network')mode='none';
    const p={port_id,mode,use};
    if(mode==='none'){
      p.use=prior&&prior.mode===mode&&type(prior)===kind&&purpose(prior)===use
        ?prior.use:[uses[kind],use].filter(Boolean).join(' · ');
    }
    return p;
  }
  const accepts=(type,kind)=>type===kind||type==='other'&&kind!=='network';
  return {names,type,signalType,purpose,jack,accepts};
})();
