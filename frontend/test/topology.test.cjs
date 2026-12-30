const {test}=require('node:test');
const assert=require('node:assert/strict');
const {readFileSync}=require('node:fs');
const {join}=require('node:path');
const vm=require('node:vm');
const window={};
for(const file of ['interfaces.js','topology.js']){
  vm.runInNewContext(readFileSync(join(__dirname,'../src',file),'utf8'),{window},{filename:file});
}
const {Interfaces,Topology}=window;
test('signal and physical network jacks remain distinct without assigning addresses',()=>{
  for(const [id,kind] of [['HDMI-OUT','video'],['SDI-IN','video'],['XLR-1','audio'],['OUT-CH5','audio'],['TO-CAM','network']]){
    const jack=Interfaces.jack(id,kind,kind==='network'?'none':'static','演播室');
    assert.equal(jack.mode,'none');
    assert.equal(Interfaces.type(jack),kind);
    assert.equal(Interfaces.purpose(jack),'演播室');
    assert.equal(Interfaces.accepts(kind,'network'),kind==='network');
  }
  assert.equal(Interfaces.type({mode:'none',port_id:'LAN'}),'network');
  assert.equal(Interfaces.type({mode:'none',use:'视频',port_id:'IN1'}),'video');
  assert.equal(Interfaces.type({mode:'none',use:'物理网络连接',port_id:'TO-DECK'}),'network');
  assert.equal(Interfaces.type({mode:'dhcp',port_id:'MGMT'}),'network');
  assert.throws(()=>Interfaces.jack('HDMI-1','network','static'),/信号接口/);
});
test('a return feed, parallel channels and verification states retain every link',()=>{
  const rows=[
    {a:'a',b:'b',kind:'video',verified:false},
    {a:'b',b:'a',kind:'video',verified:false},
    {a:'b',b:'a',kind:'audio',verified:false},
    {a:'b',b:'a',kind:'audio',verified:true},
    {a:'b',b:'a',kind:'audio',verified:true},
    {a:'b',b:'c',kind:'video',verified:true},
    {a:'c',b:'a',kind:'video',verified:true},
    {a:'d',b:'d',kind:'audio',verified:true}
  ];
  const {nodes,edges}=Topology.layout(rows,false);
  assert.equal(nodes.length,4);
  assert.equal(edges.length,6);
  assert.equal(edges[0].rows.length,2);
  assert.equal(edges[0].pair.both,true);
  assert.equal(new Set(edges.flatMap(e=>e.rows)).size,rows.length);
  assert.equal(nodes.find(n=>n.id==='d').rows.length,1);
});
test('network graph keeps every registered endpoint once and invents no edges',()=>{
  const rows=Array.from({length:10},(_,i)=>({a:'leaf'+i,b:'switch',kind:'network',verified:false}));
  const {nodes,edges}=Topology.layout(rows,true);
  assert.equal(nodes.length,11);
  assert.equal(edges.length,10);
  assert.equal(new Set(nodes.map(n=>n.x+','+n.y)).size,11);
  assert.equal(Topology.layout([],true).nodes.length,0);
});
