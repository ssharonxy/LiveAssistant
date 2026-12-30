// Render only named fields from the collector. Device telemetry is not program quality.
(function(){
  const models={atem_sdk:'ATEM 4K8',dm3_osc:'Yamaha DM3S',hyperdeck:'HyperDeck',
    bmd_camera:'Blackmagic 摄像机',kiloview_dxx:'千视 Dxx'};
  const fields={
    model:'设备',version:'软件版本',firmware:'固件版本',format:'视频制式',timecode:'时间码',
    program_input:'节目输入',preview_input:'预监输入',video_mode:'制式代码',
    scene_a:'场景 A',scene_b:'场景 B',iso:'ISO',white_balance:'白平衡 (K)',gain_db:'增益 (dB)',
    shutter_angle:'快门角度 (°)',shutter_speed:'快门速度分母',
    frame_width:'宽度 (px)',frame_height:'高度 (px)',recording:'录制中',playing:'回放中',
    uptime:'运行秒数',media_slots:'介质槽位',remaining_seconds:'剩余录制秒数',
    remaining_bytes:'剩余字节',preview_count:'预览数量',output_count:'输出窗口数',
    preview_status:'预览状态码',preview_format:'预览格式'
  };
  const esc=v=>String(v).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  function deviceReading(agent,s,now=Date.now()){
    if(!Object.hasOwn(models,s.adapter))return '';
    const r=s.latest||{}, at=Date.parse(r.observed_at);
    const reason=!s.verified?'待核实来源':!(Date.parse(agent.authorized_until)>now)?'授权已过期':
      !['running','degraded'].includes(agent.phase)?'未在采集':
      r.validity!=='valid'?({stale:'读数过期',invalid:'返回无效',unavailable:'暂时无法读取'}[r.validity]||'等待读数'):
      !(at<=now&&now-at<=3000*s.interval_s)?'读数过期':'';
    const title=esc(models[s.adapter])+' · '+esc(s.source_id)+' / '+esc(s.point_id);
    if(reason)return '<p><strong>'+title+'</strong> · '+reason+'</p>';
    const data={...r.details,...r.values};
    const rows=Object.entries(fields).filter(([key])=>Object.hasOwn(data,key)||Object.hasOwn(r.missing||{},key))
      .map(([key,label])=>{
        const v=data[key],text=r.missing?.[key]||v==null?'未知':v===true?'是':v===false?'否':v;
        return '<span>'+label+' <b>'+esc(text)+'</b></span>';
      });
    return '<div class="device-reading"><strong>'+title+'</strong> · '+new Date(at).toLocaleTimeString()+
      '<div class="toolbar">'+rows.join(' ')+'</div><small>仅反映设备状态，节目内容需另行核实。</small></div>';
  }
  if(typeof module!=='undefined')module.exports=deviceReading;
  else window.deviceReading=deviceReading;
})();
