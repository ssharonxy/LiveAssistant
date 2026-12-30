// Layout follows recorded connections only. Keep a device in one place even
// when a return feed or several audio channels link it to the same neighbour.
window.Topology=(()=>{
  const W=176,H=56,dx=342,dy=82;
  const palette={video:'#2968bb',audio:'#8751b1',network:'#048171',source:'#567388'};
  const short=(value,max)=>Array.from(value).length<=max?value:Array.from(value).slice(0,max-1).join('')+'…';
  function layout(rows,network){
    const nodes=new Map(),pairs=new Map(),edges=[];
    function node(id){
      if(!nodes.has(id))nodes.set(id,{id,adj:new Map(),rows:[]});
      return nodes.get(id);
    }
    for(const r of rows){
      const from=node(r.a),to=node(r.b);
      from.rows.push(r);
      if(to!==from)to.rows.push(r);
      const key=JSON.stringify([r.a,r.b].sort());
      if(!pairs.has(key)){
        const pair={from,to,edges:[],both:false};
        pairs.set(key,pair);
        if(from!==to){from.adj.set(to,pair);to.adj.set(from,pair)}
      }
      const pair=pairs.get(key);
      if(pair.to===from)pair.both=true;
      let e=pair.edges.find(e=>e.kind===r.kind&&e.verified===r.verified);
      if(!e){
        e={from,to,rows:[],kind:r.kind,verified:r.verified,pair};
        edges.push(e);pair.edges.push(e);
      }
      e.rows.push(r);
    }
    // Traverse from the busiest junction. Give neighbouring hubs their own
    // horizontal band, then place branches in successive columns.
    const ordered=[...nodes.values()].sort((a,b)=>b.adj.size-a.adj.size);
    const bands=[];
    function band(){const b=new Map();bands.push(b);return b}
    function place(n,b,col){
      n.col=col;n.band=b;
      if(!b.has(col))b.set(col,[]);
      b.get(col).push(n);
    }
    for(const root of ordered){
      if(root.band)continue;
      place(root,band(),0);
      const queue=[root];
      for(const parent of queue){
        let side=-1;
        for(const [child,pair] of parent.adj){
          if(child.band)continue;
          if(!parent.col&&child.adj.size>=4){
            place(child,band(),0);
          }else{
            let direction=Math.sign(parent.col);
            if(!direction){
              if(network){direction=side;side*=-1}
              else if(pair.both&&child.adj.size>1)direction=1;
              else direction=pair.from===parent?1:-1;
            }
            place(child,parent.band,parent.col+direction);
          }
          queue.push(child);
        }
      }
    }
    let y=12,min=0,max=0;
    for(const b of bands){
      const height=Math.max(...Array.from(b.values(),col=>col.length))*dy;
      for(const [i,col] of b){
        min=Math.min(min,i);max=Math.max(max,i);
        col.forEach((n,j)=>{n.y=y+height/2+(j-(col.length-1)/2)*dy});
      }
      y+=height;
    }
    for(const n of ordered)n.x=36+W/2+(n.col-min)*dx;
    return {nodes:ordered,edges,width:(max-min)*dx+W+72,height:y+12};
  }
  function wire(e,i,prefix,esc){
    const {from:a,to:b,rows,kind,verified,pair}=e;
    const color=palette[kind],sign=Math.sign(b.x-a.x);
    const lane=pair.edges.indexOf(e)-(pair.edges.length-1)/2;
    const offset=lane*24;
    let path,x,y;
    if(sign){
      const x1=a.x+sign*W/2,x2=b.x-sign*W/2;
      // Leave the label on a straight section at the less crowded endpoint.
      const first=a.adj.size<=b.adj.size;
      const inset=(n,other)=>Math.max(-21,Math.min(21,(other.y-n.y)*0.13));
      const socket=Math.max(-21,Math.min(21,offset));
      const y1=a.y+(first||offset?socket:inset(a,b)),y2=b.y+(!first||offset?socket:inset(b,a));
      const start=first?x1+88*sign:x1,end=first?x2:x2-88*sign;
      const mid=(start+end)/2;
      path=`M${x1} ${y1} ${first?'H'+start:''} C${mid} ${y1} ${mid} ${y2} ${end} ${y2} ${first?'':'H'+x2}`;
      x=first?x1+52*sign:x2-52*sign;
      y=first?y1:y2;
    }else if(a===b){
      x=a.x;y=a.y-H/2-9;
      path=`M${x-55} ${a.y-H/2} c0 -26 110 -26 110 0`;
    }else{
      const v=Math.sign(b.y-a.y);
      x=a.x+lane*Math.min(88,150/Math.max(1,pair.edges.length-1));y=(a.y+b.y)/2;
      path=`M${x} ${a.y+v*H/2} V${b.y-v*H/2}`;
    }
    const marker=`url(#${prefix}-${kind})`;
    const arrows=kind==='network'?'':`marker-end="${marker}" ${rows.some(r=>r.a!==a.id)?'marker-start="'+marker+'"':''}`;
    const label=rows.length>1?rows.length+' 条'+(kind!=='network'&&rows.some(r=>r.a!==a.id)?' · 双向':''):short(rows[0].role||'',6);
    const title=esc(rows.map(r=>r.title).join(' / '));
    return `<g role="button" tabindex="0" data-edge="${i}" aria-label="${title}" style="--wire:${color}">
      <title>${title}</title><path class="hit" d="${path}"/>
      <path class="wire" d="${path}" ${verified?'':'stroke-dasharray="6 4"'} ${arrows}/>
      ${label?`<g transform="translate(${x} ${y})"><rect x="-40" y="-11" width="80" height="22" rx="7"/><text y="4">${esc(label)}</text></g>`:''}</g>`;
  }
  function render(box,rows,network,describe,open){
    const {esc}=Workspace;
    const {nodes,edges,width,height}=layout(rows,network);
    const prefix=box.id;
    box.innerHTML=`<svg viewBox="0 0 ${width} ${height}" role="group" aria-label="${network?'网络连接':'信号路径'}拓扑图" style="--width:${width}px">
      <defs>${Object.entries(palette).map(([k,c])=>`<marker id="${prefix}-${k}" markerUnits="userSpaceOnUse" markerWidth="10" markerHeight="10" refX="9" refY="5" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 Z" fill="${c}"/></marker>`).join('')}</defs>
      ${edges.map((e,i)=>wire(e,i,prefix,esc)).join('')}
      ${nodes.map((n,i)=>{
        const {name,sub}=describe(n.id,n.rows);
        const title=esc([name,sub,n.rows.length+' 条连接'].join(' · '));
        return `<g tabindex="0" role="button" aria-label="${title}" data-node="${i}" transform="translate(${n.x} ${n.y})" class="${n.adj.size>=4?'hub':''}">
          <title>${title}</title><rect x="-${W/2}" y="-${H/2}" width="${W}" height="${H}" rx="10"/>
          <text y="-3">${esc(short(name,10))}</text><text y="16">${esc(short(sub,20))}</text></g>`;
      }).join('')}</svg>`;
    const target=e=>e.target.closest('[data-node],[data-edge]');
    function highlight(el){
      const n=nodes[el?.dataset.node],edge=edges[el?.dataset.edge];
      const related=new Set(n?[n,...n.adj.keys()]:edge?[edge.from,edge.to]:[]);
      for(const g of box.querySelectorAll('[data-node]'))g.classList.toggle('faded',!!el&&!related.has(nodes[g.dataset.node]));
      for(const g of box.querySelectorAll('[data-edge]')){
        const item=edges[g.dataset.edge];
        g.classList.toggle('faded',!!el&&(edge?item!==edge:item.from!==n&&item.to!==n));
      }
    }
    box.onpointerover=box.onfocusin=e=>highlight(target(e));
    box.onpointerleave=box.onfocusout=()=>highlight(null);
    box.onclick=e=>{
      const el=target(e);
      if(!el)return;
      const n=nodes[el.dataset.node];
      open(n?n.rows:edges[el.dataset.edge].rows,n?.id);
    };
    box.onkeydown=e=>{
      if(target(e)&&['Enter',' '].includes(e.key)){e.preventDefault();box.onclick(e)}
    };
    return width;
  }
  return {render,layout};
})();
