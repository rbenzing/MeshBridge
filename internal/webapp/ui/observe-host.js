// Browser-host adapter for the shared observation views (bundle: observe.js, built from
// desktop/frontend/src/observe). Uses the page's authenticated API (token, api(), activeRadio from app.js).
import {mountObserve} from './observe.js';

let view=null,mountedRadio=null,identity;
// Map styles and tiles must come from this origin; anything else is rewritten to a same-origin 404.
function resource(url){
 const u=new URL(url,location.href);
 if(u.origin!==location.origin)return {url:'/api/maps/blocked-external-resource'};
 if(u.pathname.startsWith('/api/')){if(!u.searchParams.has('radio'))u.searchParams.set('radio',mountedRadio);return {url:u.href,headers:{Authorization:'Bearer '+token}}}
 return {url:u.href};
}
function download(f){const a=document.createElement('a');a.href=URL.createObjectURL(new Blob([f.content],{type:f.mime||'application/octet-stream'}));a.download=f.filename;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000);return `Downloaded ${f.filename}`}
function pickFile(){return new Promise(resolve=>{const i=document.createElement('input');i.type='file';i.accept='.pmtiles,application/octet-stream';i.onchange=()=>resolve(i.files[0]||null);i.addEventListener('cancel',()=>resolve(null));i.click()})}
function hostFor(radio){
 return {
  radio,
  get:route=>api(route,undefined,radio),
  post:(route,body)=>api(route,body,radio),
  resource,
  workerUrl:new URL('maplibre-gl-worker.js',location.href).href,
  confirm:async message=>confirm(message),
  saveExport:async f=>download(f),
  async importPackage(){
   const file=await pickFile();if(!file)return '';
   const r=await fetch(`/api/maps/import?radio=${encodeURIComponent(radio)}&name=${encodeURIComponent(file.name)}`,{method:'POST',headers:{Authorization:'Bearer '+token,'Content-Type':'application/octet-stream'},body:file});
   const d=await r.json().catch(()=>({}));if(!r.ok)throw Error(d.error||r.statusText);return `Imported ${d.name||file.name}`;
  },
  identity:()=>identity,
 };
}
function mount(){
 if(view){view.destroy();view=null}
 mountedRadio=activeRadio;identity=undefined;
 view=mountObserve(document.getElementById('observeRoot'),hostFor(mountedRadio));
}
document.getElementById('observeOpen').onclick=()=>{const open=document.getElementById('observeRoot').hidden;document.getElementById('observeRoot').hidden=!open;document.getElementById('observeOpen').textContent=open?'Hide map, topology and telemetry':'Show map, topology and telemetry';if(open)mount();else if(view){view.destroy();view=null;mountedRadio=null}};
// One radio at a time: switching radios remounts the views (never mixes observations).
setInterval(async()=>{
 if(!view)return;
 if(mountedRadio!==activeRadio){mount();return}
 try{const s=await api('state?after=999999999999',undefined,mountedRadio);identity=s.meshcore?.self?.key??(s.local?String(s.local):undefined)}catch{identity=undefined}
},2000);
