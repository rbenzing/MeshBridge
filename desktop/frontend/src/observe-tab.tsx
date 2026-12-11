import React,{useEffect,useRef} from 'react';
import {api,ask,save} from './api';
import {mountObserve,type ObserveHost} from './observe/index';

/** Desktop adapter for the shared observation views: Wails bridge for routes, native dialogs for files. */
function desktopHost(radio:string,identity:()=>string|undefined):ObserveHost{
 return {
  radio,
  get:route=>api(route,radio),
  post:(route,body)=>api(route,radio,body),
  resource:url=>({url}),// map styles and tiles are served by the embedded asset handler on the app origin
  workerUrl:'maplibre-gl-worker.js',
  confirm:ask,
  async saveExport(f){const ext=f.filename.split('.').pop()?.toLowerCase();if(ext!=='geojson'&&ext!=='kml'&&ext!=='csv')throw Error('Unsupported export file type');
   return await save(`observe-${ext}`,f.content)?`Exported ${f.filename}`:'Export cancelled'},
  async importPackage(){const r=await window.go?.main?.Desktop?.ImportMapPackage?.();if(r===undefined)throw Error('Map package import is not available in this build');return r},
  identity,
 };
}

/** Mounts the shared views for exactly one radio; remounts (never mixes) when the radio changes. */
export function ObserveTab({radio,identity}:{radio:string;identity?:string}){
 const ref=useRef<HTMLDivElement>(null);const id=useRef(identity);id.current=identity;
 useEffect(()=>{if(!ref.current)return;const v=mountObserve(ref.current,desktopHost(radio,()=>id.current));return()=>v.destroy()},[radio]);
 return <section aria-labelledby="observe-title"><h2 id="observe-title">Map, topology and telemetry</h2><div ref={ref}/></section>;
}
