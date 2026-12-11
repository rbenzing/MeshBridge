// Offline map: MapLibre GL JS over a locally installed map package. There is no online fallback: without a
// package the view shows setup guidance. Markers are HTML elements (no remote glyphs or sprites are needed) and
// trails are a line layer; the style comes from the package (maps/style/{id}).
import {Map as MapLibre,Marker,setWorkerUrl,type StyleSpecification,type GeoJSONSource} from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import type {ObserveHost} from './host';
import type {MapPackage,ObservedNode} from './contract';
import {h,errorText} from './dom';
import {freshness} from './geo';

let workerSet='';
export class MapView{
 private map?:MapLibre;private markers=new Map<string,Marker>();private pending?:{nodes:ObservedNode[];selected:Set<string>;now:number};
 private trail:[number,number][][]=[];private pkgSelect=h('select',{'aria-label':'Map package'});private packages:MapPackage[]=[];
 private canvas=h('div',{className:'obs-map-canvas'});private notice=h('div',{className:'obs-map-notice',role:'status'});
 constructor(private host:ObserveHost,container:HTMLElement,private attribution:HTMLElement,private onSelect:(node:string)=>void){
  container.append(h('div',{className:'toolbar'},h('label',{},'Map package',this.pkgSelect)),this.notice,this.canvas);
  this.pkgSelect.addEventListener('change',()=>void this.show(this.packages.find(p=>p.id===this.pkgSelect.value)));
 }
 async setPackages(pkgs:MapPackage[]){
  this.packages=pkgs;this.pkgSelect.replaceChildren(...pkgs.map(p=>h('option',{value:p.id},p.name)));this.pkgSelect.disabled=!pkgs.length;
  const keep=pkgs.find(p=>p.id===this.pkgSelect.value)??pkgs[0];
  await this.show(keep);
 }
 private async show(pkg?:MapPackage){
  this.destroyMap();
  if(!pkg){
   this.attribution.textContent='';
   this.notice.replaceChildren(h('strong',{},'No offline map package installed.'),h('p',{},'Import a map package (a .pmtiles file whose licence allows offline use) under "Privacy & maps". MeshBridge renders maps only from packages stored on this computer and never loads an online map. The node list below works without a map.'));
   return;
  }
  this.attribution.textContent=`Map data: ${pkg.attribution}`;// always visible, independent of the map control
  try{
   if(workerSet!==this.host.workerUrl){setWorkerUrl(this.host.workerUrl);workerSet=this.host.workerUrl}
   const style=await this.host.get<StyleSpecification>(`maps/style/${encodeURIComponent(pkg.id)}`);
   this.notice.replaceChildren();
   const map=new MapLibre({container:this.canvas,style,attributionControl:{compact:false,customAttribution:pkg.attribution},maplibreLogo:false,
    transformRequest:url=>this.host.resource(url),minZoom:pkg.minzoom??0,maxZoom:Math.max(pkg.maxzoom??14,2),renderWorldCopies:true,
    ...(pkg.bounds?{bounds:pkg.bounds}:{})});
   this.map=map;
   map.on('error',e=>{this.notice.replaceChildren(h('p',{className:'error'},`Map: ${errorText((e as {error?:unknown}).error??e)}`))});
   map.on('load',()=>{
    map.addSource('trail',{type:'geojson',data:{type:'FeatureCollection',features:[]}});
    map.addLayer({id:'trail',type:'line',source:'trail',paint:{'line-color':'#78d6bd','line-width':3}});
    this.applyTrail();if(this.pending)this.setNodes(this.pending.nodes,this.pending.selected,this.pending.now);
   });
  }catch(e){this.notice.replaceChildren(h('p',{className:'error'},`Map rendering unavailable: ${errorText(e)}. Use the node list.`))}
 }
 setNodes(nodes:ObservedNode[],selected:Set<string>,now:number){
  this.pending={nodes,selected,now};const map=this.map;if(!map)return;
  const keep=new Set<string>();
  for(const n of nodes){const p=n.position!;keep.add(n.node);
   let m=this.markers.get(n.node);
   if(!m){const el=h('button',{type:'button',className:'obs-marker',onclick:(e:Event)=>{e.stopPropagation();this.onSelect(n.node)}});m=new Marker({element:el}).setLngLat([p.lon,p.lat]).addTo(map);this.markers.set(n.node,m)}
   m.setLngLat([p.lon,p.lat]);const el=m.getElement();
   const visible=n.short||n.name?.slice(0,4)||n.node.slice(-4);el.textContent=visible;
   el.className=`obs-marker obs-${freshness(n.lastHeard,now)}${selected.has(n.node)?' obs-selected':''}`;
   // The accessible name starts with the visible text (WCAG 2.5.3 label in name).
   el.setAttribute('aria-label',`${visible} (${n.name||n.node}), ${p.source} position; select for distance`);el.setAttribute('aria-pressed',String(selected.has(n.node)));
  }
  for(const [id,m] of this.markers)if(!keep.has(id)){m.remove();this.markers.delete(id)}
 }
 /** Sets the trail and resolves once the map has finished rendering it (or at once without a map). */
 setTrail(segments:[number,number][][]):Promise<void>{this.trail=segments;const map=this.map;if(!map||!map.getSource('trail')){this.applyTrail();return Promise.resolve()}
  return new Promise(resolve=>{map.once('idle',()=>resolve());this.applyTrail();map.triggerRepaint()})}
 private applyTrail(){const src=this.map?.getSource('trail') as GeoJSONSource|undefined;if(!src)return;
  src.setData({type:'FeatureCollection',features:this.trail.filter(s=>s.length>1).map(c=>({type:'Feature',properties:{},geometry:{type:'LineString',coordinates:c}}))})}
 private destroyMap(){for(const m of this.markers.values())m.remove();this.markers.clear();this.map?.remove();this.map=undefined}
 destroy(){this.destroyMap()}
}
