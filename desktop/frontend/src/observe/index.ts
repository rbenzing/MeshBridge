// Shared map, node, topology, telemetry, export and privacy views for both front ends (0.7 maps-topology).
// The React desktop imports this from source; the browser host loads the bundle emitted into
// internal/webapp/ui/observe.js. Framework-free DOM; every radio string is rendered as text.
import './observe.css';
import type {ObserveHost} from './host';
import type {ObservedNode,Link,MetricInfo,Series,TracerouteResult,ExportFormat,ExportKind,ExportFile,Retention,MapPackage,Trail} from './contract';
import {h,s,labelled,errorText,uid,when} from './dom';
import {validCoordinate,distanceMetres,formatDistance,freshness,seriesRuns,trailSegments} from './geo';
import {MapView} from './map';

export type {ObserveHost} from './host';
export {validCoordinate,distanceMetres,trailSegments,seriesRuns,freshness} from './geo';

const RANGES:[string,number][]=[['Last hour',3600],['Last 6 hours',6*3600],['Last 24 hours',86400],['Last 7 days',7*86400],['Last 30 days',30*86400]];
function rangeSelect(id:string,initial=86400){const sel=h('select',{id});for(const [t,v] of RANGES){const o=h('option',{value:v},t);if(v===initial)o.selected=true;sel.append(o)}return sel}
const nowSeconds=()=>Math.floor(Date.now()/1000);
function rangeOf(sel:HTMLSelectElement){const to=nowSeconds();return {from:to-Number(sel.value),to}}
const q=(params:Record<string,string|number|undefined>)=>Object.entries(params).filter(([,v])=>v!==undefined&&v!=='').map(([k,v])=>`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`).join('&');
const nodeLabel=(n:ObservedNode)=>n.name||n.short||n.node;

/** A status line plus an alert line; long operations show elapsed seconds. */
class Feedback{
 status=h('p',{role:'status',className:'statusline'});alert=h('p',{role:'alert',className:'error'});
 private timer?:ReturnType<typeof setInterval>;
 nodes(){return [this.status,this.alert]}
 ok(msg:string){this.stop();this.status.textContent=msg;this.alert.textContent=''}
 fail(e:unknown){this.stop();this.status.textContent='';this.alert.textContent=errorText(e)}
 progress(label:string,limit=160){this.stop();const start=Date.now();this.alert.textContent='';const tick=()=>{this.status.textContent=`${label}… ${Math.round((Date.now()-start)/1000)} s (up to ${limit} s)`};tick();this.timer=setInterval(tick,500)}
 stop(){if(this.timer)clearInterval(this.timer);this.timer=undefined}
}

export type ObserveView={destroy():void};

/** Mounts all observation views for one radio into `root`. Call destroy() before mounting for another radio. */
export function mountObserve(root:HTMLElement,host:ObserveHost):ObserveView{
 root.replaceChildren();
 const state={nodes:[] as ObservedNode[],links:[] as Link[],selected:new Set<string>(),focus:''};
 const views:{id:string;title:string;el:HTMLElement}[]=[];
 const destroyers:(()=>void)[]=[];
 const tablist=h('div',{role:'tablist','aria-label':'Map and observation views',className:'obs-tabs'});
 const panels=h('div',{className:'obs-panels'});
 root.append(h('div',{className:'obs-root'},h('p',{className:'muted obs-scope'},`Observations for radio "${host.radio}" only. MeshBridge shows what this radio heard; it is not complete mesh visibility.`),tablist,panels));
 const select=(id:string)=>{for(const v of views){const on=v.id===id;v.el.hidden=!on;const tab=tablist.querySelector<HTMLButtonElement>(`#tab-${v.id}`)!;tab.setAttribute('aria-selected',String(on));tab.tabIndex=on?0:-1}};
 const add=(id:string,title:string,el:HTMLElement)=>{
  const tab=h('button',{type:'button',role:'tab',id:`tab-${id}`,'aria-controls':`panel-${id}`,onclick:()=>select(id)},title);
  tab.addEventListener('keydown',e=>{const k=(e as KeyboardEvent).key;if(k!=='ArrowRight'&&k!=='ArrowLeft')return;const i=views.findIndex(v=>v.id===id);const n=views[(i+(k==='ArrowRight'?1:views.length-1))%views.length];select(n.id);tablist.querySelector<HTMLButtonElement>(`#tab-${n.id}`)!.focus()});
  el.id=`panel-${id}`;el.setAttribute('role','tabpanel');el.setAttribute('aria-labelledby',`tab-${id}`);
  views.push({id,title,el});tablist.append(tab);panels.append(el);
 };

 // ---- Nodes list (the accessible alternative to the map) and map ----
 const nodesFb=new Feedback();
 const search=h('input',{type:'search',id:uid('node-search'),maxlength:64});
 const filter=h('select',{id:uid('node-filter')},h('option',{value:'all'},'All nodes'),h('option',{value:'recent'},'Recently heard'),h('option',{value:'stale'},'Stale'),h('option',{value:'nolocation'},'No reported location'));
 const list=h('div',{role:'region','aria-label':'Nodes heard by this radio',className:'obs-list'});
 const noLocation=h('div',{role:'region','aria-label':'Nodes without a reported position',className:'obs-list'});
 const distance=h('p',{role:'status',className:'statusline'});
 const trailRange=rangeSelect(uid('trail-range'));
 const trailStatus=new Feedback();
 const mapHost=h('div',{className:'obs-map','aria-label':'Map of node positions (see the node list for the same data)',role:'region'});
 const attribution=h('p',{className:'obs-attribution'});
 const map=new MapView(host,mapHost,attribution,id=>{toggleSelected(id)});
 destroyers.push(()=>map.destroy());
 const toggleSelected=(id:string)=>{if(state.selected.has(id))state.selected.delete(id);else{if(state.selected.size>=2)state.selected.delete([...state.selected][0]);state.selected.add(id)}renderNodes()};
 function renderNodes(){
  const now=nowSeconds(),term=search.value.trim().toLowerCase(),mode=filter.value;
  const matches=state.nodes.filter(n=>!term||n.node.toLowerCase().includes(term)||(n.name??'').toLowerCase().includes(term)||(n.short??'').toLowerCase().includes(term))
   .filter(n=>mode==='all'||(mode==='nolocation'?!hasPosition(n):freshness(n.lastHeard,now)===mode));
  const placed=matches.filter(hasPosition),unplaced=matches.filter(n=>!hasPosition(n));
  list.replaceChildren(...(placed.length?placed.map(n=>nodeRow(n,now)):[h('p',{},'No nodes with a reported position match.')]));
  noLocation.replaceChildren(h('h4',{},`Without a reported position (${unplaced.length}) — never placed on the map`),...unplaced.map(n=>nodeRow(n,now)));
  map.setNodes(placed,state.selected,now);
  const sel=[...state.selected].map(id=>state.nodes.find(n=>n.node===id)).filter((n):n is ObservedNode=>!!n);
  if(sel.length===2&&hasPosition(sel[0])&&hasPosition(sel[1])){const a=sel[0].position!,b=sel[1].position!;distance.textContent=`Great-circle distance ${nodeLabel(sel[0])} ↔ ${nodeLabel(sel[1])}: ${formatDistance(distanceMetres(a.lat,a.lon,b.lat,b.lon))}`}
  else distance.textContent=sel.length?'Select a second node with a position to measure distance.':'Select two nodes to measure the great-circle distance.';
 }
 function nodeRow(n:ObservedNode,now:number){
  const f=freshness(n.lastHeard,now),p=n.position;
  const check=h('input',{type:'checkbox','aria-label':`Select ${nodeLabel(n)}`});check.checked=state.selected.has(n.node);check.addEventListener('change',()=>toggleSelected(n.node));
  const details=[`${n.node}`,`last heard ${when(n.lastHeard)} (${f})`];
  if(n.hops!==undefined)details.push(`${n.hops} hop${n.hops===1?'':'s'}`);
  if(n.snr!==undefined&&n.snr!==null)details.push(`SNR ${n.snr} dB (measured)`);
  if(n.rssi!==undefined&&n.rssi!==null)details.push(`RSSI ${n.rssi} dBm (measured)`);
  if(p&&validCoordinate(p.lat,p.lon))details.push(`${p.lat.toFixed(5)}, ${p.lon.toFixed(5)} · source: ${p.source} · ${when(p.t)}`);
  else if(p)details.push('reported position invalid; not drawn');
  return h('div',{className:`obs-node obs-${f}`},h('label',{className:'check'},check,h('strong',{},nodeLabel(n))),h('span',{className:'muted'},details.join(' · ')),
   hasPosition(n)?h('button',{type:'button',onclick:()=>loadTrail(n)},`Trail for ${nodeLabel(n)}`):null);
 }
 async function loadTrail(n:ObservedNode){
  const {from,to}=rangeOf(trailRange);trailStatus.progress('Loading trail',30);
  try{const t=await host.get<Trail>(`observe/positions?${q({node:n.node,from,to})}`);const pts=t.points??[];
   const started=performance.now();const segs=trailSegments(pts);await map.setTrail(segs);const ms=performance.now()-started;
   const invalid=pts.length-segs.reduce((a,s)=>a+s.length,0);
   trailStatus.ok(`Trail for ${nodeLabel(n)}: ${pts.length} positions in ${segs.length} segment(s)${invalid?`, ${invalid} invalid not drawn`:''}; prepared and rendered in ${ms.toFixed(1)} ms`);
   trailStatus.status.dataset.renderMs=ms.toFixed(1);
  }catch(e){trailStatus.fail(e)}
 }
 search.addEventListener('input',renderNodes);filter.addEventListener('change',renderNodes);
 const mapPanel=h('section',{className:'obs-panel'},h('h3',{},'Map'),mapHost,attribution,
  h('div',{className:'toolbar'},labelled('Search nodes',search),labelled('Show',filter),labelled('Trail time range',trailRange)),distance,...trailStatus.nodes(),...nodesFb.nodes(),
  h('h4',{},'Nodes with a position'),list,noLocation);
 add('map','Map & nodes',mapPanel);

 // ---- Topology ----
 const topoFb=new Feedback(),trFb=new Feedback();
 const graph=h('div',{className:'obs-graph'});const linkTable=h('div',{role:'region','aria-label':'Links',className:'obs-list'});
 const trNode=h('select',{id:uid('tr-node')});const trResult=h('div',{role:'region','aria-label':'Traceroute result',className:'obs-list'});
 function renderTopology(){
  graph.replaceChildren(topologySvg(state.nodes,state.links));
  linkTable.replaceChildren(h('table',{},h('caption',{},'Links seen by this radio'),h('thead',{},h('tr',{},...['From','To','Kind','Evidence','SNR','Hops'].map(t=>h('th',{scope:'col'},t)))),
   h('tbody',{},...state.links.map(l=>h('tr',{className:l.confirmed?'obs-confirmed':'obs-path'},h('td',{},name(l.from)),h('td',{},name(l.to)),h('td',{},l.kind),h('td',{},l.confirmed?'confirmed (direct radio evidence)':'path, not adjacency'),h('td',{},l.snr!==undefined&&l.snr!==null?`${l.snr} dB`:'—'),h('td',{},l.hops??'—'))))));
  trNode.replaceChildren(...state.nodes.map(n=>h('option',{value:n.node},`${nodeLabel(n)} (${n.node})`)));
 }
 const name=(id:string)=>{const n=state.nodes.find(x=>x.node===id);return n?nodeLabel(n):id};
 const trButton=h('button',{type:'button',onclick:async()=>{
  const node=trNode.value;if(!node)return;
  if(!await host.confirm(`Send a traceroute to ${name(node)}? This transmits on RF and asks every relaying node to report; replies can take up to 160 s.`))return;
  trButton.disabled=true;trFb.progress(`Traceroute to ${name(node)}`);
  try{const r=await host.post<TracerouteResult>('observe/traceroute',{identity:host.identity(),node,confirm:true});trFb.ok(`Traceroute to ${name(node)} completed`);trResult.replaceChildren(...tracerouteView(r,name))}
  catch(e){trFb.fail(e);trResult.replaceChildren()}finally{trButton.disabled=false}
 }},'Send traceroute');
 add('topology','Topology',h('section',{className:'obs-panel'},h('h3',{},'Topology'),
  h('p',{className:'warning',role:'note'},'Not complete mesh visibility: only links this radio has evidence for are shown. Solid lines are confirmed neighbours (direct radio evidence, with SNR). Dashed lines are route paths, not adjacency.'),
  graph,...topoFb.nodes(),linkTable,h('h4',{},'Traceroute (Meshtastic)'),h('div',{className:'toolbar'},labelled('Destination',trNode),trButton),...trFb.nodes(),trResult));

 // ---- Telemetry ----
 const telFb=new Feedback();const telNode=h('select',{id:uid('tel-node')});const telMetric=h('select',{id:uid('tel-metric')});const telRange=rangeSelect(uid('tel-range'));
 const chart=h('div',{className:'obs-chart'});const table=h('div',{role:'region','aria-label':'Telemetry data table',className:'obs-list'});
 async function loadMetrics(){telMetric.replaceChildren();chart.replaceChildren();table.replaceChildren();if(!telNode.value)return;
  try{const m=await host.get<MetricInfo[]>(`observe/telemetry/metrics?${q({node:telNode.value})}`);telMetric.replaceChildren(...(m??[]).map(x=>h('option',{value:x.metric},`${x.metric} (${x.unit})`)));if(!(m??[]).length)telFb.ok('No telemetry recorded for this node.');else await loadSeries()}catch(e){telFb.fail(e)}}
 async function loadSeries(){if(!telNode.value||!telMetric.value)return;const {from,to}=rangeOf(telRange);telFb.progress('Loading telemetry',30);
  try{const sr=await host.get<Series>(`observe/telemetry?${q({node:telNode.value,metric:telMetric.value,from,to})}`);const runs=seriesRuns(sr.points??[]);
   chart.replaceChildren(chartSvg(sr,runs,from,to));table.replaceChildren(seriesTable(sr));
   telFb.ok(`${(sr.points??[]).length} samples in ${runs.length} continuous run(s)${runs.length>1?'; gaps are shown as breaks':''}`)}catch(e){telFb.fail(e)}}
 telNode.addEventListener('change',()=>void loadMetrics());telMetric.addEventListener('change',()=>void loadSeries());telRange.addEventListener('change',()=>void loadSeries());
 add('telemetry','Telemetry',h('section',{className:'obs-panel'},h('h3',{},'Telemetry'),h('div',{className:'toolbar'},labelled('Node',telNode),labelled('Metric',telMetric),labelled('Time range',telRange)),...telFb.nodes(),chart,table));

 // ---- Export ----
 const exFb=new Feedback();
 const exFormat=h('select',{id:uid('ex-format')},...(['geojson','kml','csv'] as ExportFormat[]).map(f=>h('option',{value:f},f.toUpperCase())));
 const exKind=h('select',{id:uid('ex-kind')},...(['nodes','positions','links','telemetry'] as ExportKind[]).map(k=>h('option',{value:k},k)));
 const exLocation=h('input',{type:'checkbox',id:uid('ex-location')});// default OFF
 const exRange=rangeSelect(uid('ex-range'),7*86400);
 add('export','Export',h('section',{className:'obs-panel'},h('h3',{},'Export'),
  h('p',{className:'muted'},'Exports contain only this radio’s observations. Locations are excluded unless you opt in; a file with locations can reveal where people and radios are.'),
  h('div',{className:'toolbar'},labelled('Format',exFormat),labelled('Data',exKind),labelled('Time range',exRange),h('label',{className:'check'},exLocation,'Include location (off by default)'),
   h('button',{type:'button',onclick:async()=>{const {from,to}=rangeOf(exRange);const includeLocation=exLocation.checked;
    if(includeLocation&&!await host.confirm('Include node locations in the export? Anyone with the file can see where these radios were.'))return;
    exFb.progress('Exporting',30);try{const f=await host.post<ExportFile>('observe/export',{format:exFormat.value,kind:exKind.value,includeLocation,from,to});exFb.ok(await host.saveExport(f))}catch(e){exFb.fail(e)}}},'Export')),...exFb.nodes()));

 // ---- Privacy, retention and map packages ----
 const privFb=new Feedback(),pkgFb=new Feedback();
 const days=h('input',{type:'number',min:1,max:3650,step:1,id:uid('ret-days'),required:true});
 const pkgList=h('div',{role:'region','aria-label':'Installed map packages',className:'obs-list'});
 async function loadRetention(){try{const r=await host.get<Retention>('observe/retention');days.value=String(r.days);if(r.minDays)days.min=String(r.minDays);if(r.maxDays)days.max=String(r.maxDays)}catch(e){privFb.fail(e)}}
 async function loadPackages(){try{const p=await host.get<MapPackage[]>('maps/packages');renderPackages(p??[]);await map.setPackages(p??[])}catch(e){pkgFb.fail(e)}}
 function renderPackages(p:MapPackage[]){pkgList.replaceChildren(...(p.length?p.map(x=>h('div',{className:'record'},h('strong',{},x.name),` · ${x.format??'map'}${x.size?` · ${(x.size/1048576).toFixed(1)} MiB`:''}`,h('br'),h('small',{},`Attribution: ${x.attribution}`),
   h('button',{type:'button',onclick:async()=>{if(!await host.confirm(`Delete the offline map package "${x.name}"? Maps using it stop rendering until another package is imported.`))return;
    try{await host.post('maps/delete',{id:x.id,confirm:true});pkgFb.ok(`Deleted ${x.name}`);await loadPackages()}catch(e){pkgFb.fail(e)}}},`Delete ${x.name}`))):[h('p',{},'No offline map package installed.')]))}
 add('privacy','Privacy & maps',h('section',{className:'obs-panel'},h('h3',{},'Retention and history'),
  h('div',{className:'toolbar'},labelled('Keep observations for (days)',days),h('button',{type:'button',onclick:async()=>{const d=Number(days.value);if(!Number.isInteger(d)||d<Number(days.min)||d>Number(days.max)){privFb.fail(`Enter ${days.min}–${days.max} days`);return}
    if(!await host.confirm(`Keep observations for ${d} days? Older positions, links and telemetry are deleted.`))return;try{await host.post('observe/retention',{days:d,confirm:true});privFb.ok(`Retention set to ${d} days`)}catch(e){privFb.fail(e)}}},'Save retention'),
   h('button',{type:'button',onclick:async()=>{if(!await host.confirm(`Delete all stored observations (positions, links, telemetry) for radio "${host.radio}"? This cannot be undone.`))return;
    try{await host.post('observe/delete',{confirm:true});privFb.ok('Observation history deleted');await refresh()}catch(e){privFb.fail(e)}}},'Delete observation history')),...privFb.nodes(),
  h('h3',{},'Offline map packages'),
  h('p',{className:'muted'},'Maps are rendered only from packages stored on this computer. MeshBridge never loads an online map.'),
  h('button',{type:'button',onclick:async()=>{pkgFb.progress('Importing map package',120);try{const m=await host.importPackage();pkgFb.ok(m||'No file selected');await loadPackages()}catch(e){pkgFb.fail(e)}}},'Import map package'),...pkgFb.nodes(),pkgList));

 async function refresh(){
  nodesFb.progress('Loading nodes',30);
  try{const [n,l]=await Promise.all([host.get<ObservedNode[]>('observe/nodes'),host.get<Link[]>('observe/links')]);state.nodes=n??[];state.links=l??[];
   nodesFb.ok(`${state.nodes.length} node(s) heard`);renderNodes();renderTopology();
   if(!telNode.options.length){telNode.replaceChildren(...state.nodes.map(x=>h('option',{value:x.node},nodeLabel(x))));void loadMetrics()}}
  catch(e){nodesFb.fail(e)}
 }
 select('map');
 void refresh();void loadPackages();void loadRetention();
 return {destroy(){for(const d of destroyers)d();nodesFb.stop();topoFb.stop();trFb.stop();telFb.stop();exFb.stop();privFb.stop();pkgFb.stop();root.replaceChildren()}};
}

const hasPosition=(n:ObservedNode)=>!!n.position&&validCoordinate(n.position.lat,n.position.lon);

/** Deterministic ring layout by hop count (unknown hops on the outer ring); SVG, no external library. */
function topologySvg(nodes:ObservedNode[],links:Link[]):SVGSVGElement{
 const W=640,H=420,cx=W/2,cy=H/2;const pos=new Map<string,{x:number;y:number}>();
 const rings=new Map<number,ObservedNode[]>();for(const n of nodes){const r=n.hops??9;if(!rings.has(r))rings.set(r,[]);rings.get(r)!.push(n)}
 const order=[...rings.keys()].sort((a,b)=>a-b);
 order.forEach((r,ri)=>{const ring=rings.get(r)!;const radius=r===0&&ring.length===1?0:60+ri*(150/Math.max(1,order.length-1||1));ring.forEach((n,i)=>{const a=2*Math.PI*i/ring.length;pos.set(n.node,{x:cx+radius*Math.cos(a),y:cy+radius*Math.sin(a)})})});
 const svg=s('svg',{viewBox:`0 0 ${W} ${H}`,role:'img','aria-label':`Topology graph: ${nodes.length} nodes, ${links.filter(l=>l.confirmed).length} confirmed links, ${links.filter(l=>!l.confirmed).length} route paths. The link table below lists the same data.`,class:'obs-topology'});
 for(const l of links){const a=pos.get(l.from),b=pos.get(l.to);if(!a||!b)continue;
  const line=s('line',{x1:a.x,y1:a.y,x2:b.x,y2:b.y,class:l.confirmed?'obs-link-confirmed':'obs-link-path'});svg.append(line);
  const label=l.confirmed?(l.snr!==undefined&&l.snr!==null?`${l.snr} dB`:'confirmed'):'path, not adjacency';
  svg.append(s('text',{x:(a.x+b.x)/2,y:(a.y+b.y)/2-4,class:'obs-link-label'},label))}
 for(const n of nodes){const p=pos.get(n.node)!;svg.append(s('g',{},s('circle',{cx:p.x,cy:p.y,r:9,class:'obs-topo-node'}),s('text',{x:p.x+12,y:p.y+4,class:'obs-topo-label'},`${nodeLabel(n)}${n.hops!==undefined?` (${n.hops} hop${n.hops===1?'':'s'})`:''}`)))}
 return svg;
}

function tracerouteView(r:TracerouteResult,name:(id:string)=>string):HTMLElement[]{
 const fmt=(route:string[]|null|undefined,snr:(number|null)[]|null|undefined)=>(route??[]).map((n,i)=>`${name(n)}${snr&&snr[i]!==null&&snr[i]!==undefined?` (${snr[i]} dB)`:''}`).join(' → ')||'no hops reported';
 return [h('p',{},`Towards: ${fmt(r.route,r.snr)}`),h('p',{},`Back: ${r.back?fmt(r.back,r.snrBack):'not reported'}`),h('p',{className:'muted'},'Traceroute hops are a route path at the time of the request, not confirmed adjacency.')];
}

function chartSvg(sr:Series,runs:{t:number;v:number}[][],from:number,to:number):SVGSVGElement{
 const W=640,H=220,L=48,B=28,T=10,R=10;const all=runs.flat();
 const svg=s('svg',{viewBox:`0 0 ${W} ${H}`,role:'img','aria-label':`${sr.metric} (${sr.unit}) from ${new Date(from*1000).toLocaleString()} to ${new Date(to*1000).toLocaleString()}: ${all.length} samples in ${runs.length} run(s). The table below lists every sample.`,class:'obs-chart-svg'});
 if(!all.length){svg.append(s('text',{x:W/2,y:H/2,'text-anchor':'middle'},'No samples in this time range'));return svg}
 let lo=Math.min(...all.map(p=>p.v)),hi=Math.max(...all.map(p=>p.v));if(lo===hi){lo-=1;hi+=1}
 const x=(t:number)=>L+(W-L-R)*(t-from)/Math.max(1,to-from),y=(v:number)=>T+(H-T-B)*(1-(v-lo)/(hi-lo));
 svg.append(s('line',{x1:L,y1:H-B,x2:W-R,y2:H-B,class:'obs-axis'}),s('line',{x1:L,y1:T,x2:L,y2:H-B,class:'obs-axis'}),
  s('text',{x:L-4,y:T+8,'text-anchor':'end',class:'obs-tick'},hi.toFixed(2)),s('text',{x:L-4,y:H-B,'text-anchor':'end',class:'obs-tick'},lo.toFixed(2)),
  s('text',{x:L,y:H-8,class:'obs-tick'},new Date(from*1000).toLocaleString()),s('text',{x:W-R,y:H-8,'text-anchor':'end',class:'obs-tick'},new Date(to*1000).toLocaleString()),
  s('text',{x:L+4,y:T+8,class:'obs-tick'},sr.unit));
 for(const run of runs){if(run.length===1){svg.append(s('circle',{cx:x(run[0].t),cy:y(run[0].v),r:2.5,class:'obs-point'}));continue}
  svg.append(s('polyline',{points:run.map(p=>`${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(' '),class:'obs-series'}))}
 return svg;
}
function seriesTable(sr:Series):HTMLElement{
 const rows=(sr.points??[]).slice().sort((a,b)=>a.t-b.t);
 return h('details',{},h('summary',{},`Show ${rows.length} samples as a table`),h('table',{},h('caption',{},`${sr.metric} (${sr.unit})`),h('thead',{},h('tr',{},h('th',{scope:'col'},'Time'),h('th',{scope:'col'},`Value (${sr.unit})`))),
  h('tbody',{},...rows.map(p=>h('tr',{},h('td',{},new Date(p.t*1000).toISOString()),h('td',{},p.v===null?'— (no sample)':String(p.v)))))));
}
