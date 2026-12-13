import React,{Children,useEffect,useRef,useState,useCallback,ReactNode} from 'react';

/** Runs one user action at a time; errors are reported in the shared alert region. */
export type Run=(task:()=>Promise<void>)=>void;

/** Every form control is wrapped in its visible label so it has an accessible name. */
export function Field({label,children}:{label:string;children:ReactNode}){return <label>{label}{children}</label>}
export function Check({label,value,onChange,disabled=false}:{label:string;value:boolean;onChange:(v:boolean)=>void;disabled?:boolean}){
 return <label className="check"><input type="checkbox" checked={value} disabled={disabled} onChange={e=>onChange(e.target.checked)}/>{label}</label>;
}
/** Scrollable, keyboard-focusable list of device-supplied records (rendered as text only). With `empty`, an empty list shows that note instead of an empty box. */
export function Records({label,children,empty}:{label:string;children:ReactNode;empty?:string}){
 if(empty&&Children.count(children)===0)return <p className="muted">{empty}</p>;
 return <div className="records" role="list" aria-label={label} tabIndex={0}>{children}</div>}
export function Item({children,actions}:{children:ReactNode;actions?:ReactNode}){
 if(!actions)return <div className="record" role="listitem">{children}</div>;
 return <div className="record record-row" role="listitem"><div className="record-body">{children}</div><div className="record-actions">{actions}</div></div>}
export function Status({children}:{children:ReactNode}){return <p role="status" className="statusline">{children}</p>}

export function usePoll(task:()=>Promise<void>,ms:number){
 useEffect(()=>{
  let active=true;let timer:ReturnType<typeof setTimeout>;
  async function tick(){try{await task()}finally{if(active)timer=setTimeout(tick,ms)}}
  void tick();
  return()=>{active=false;clearTimeout(timer)};
 },[task,ms]);
}

export function useMounted(){const m=useRef(true);useEffect(()=>{m.current=true;return()=>{m.current=false}},[]);return m}

/**
 * A long operation (remote node or rebooting settings write, up to 160 s) kept local to its panel, so the rest
 * of the UI stays usable. Errors are passed through `format` and shown in the panel, never as success.
 */
export function useLongOp(format:(error:string)=>string=identity){
 const mounted=useMounted();const [pending,setPending]=useState<{label:string;started:number}>(),[now,setNow]=useState(0),[error,setError]=useState('');
 useEffect(()=>{if(!pending)return;const t=setInterval(()=>setNow(Date.now()),500);return()=>clearInterval(t)},[pending]);
 const start=useCallback(async(label:string,task:()=>Promise<void>)=>{
  setError('');setPending({label,started:Date.now()});setNow(Date.now());
  try{await task()}catch(e){if(mounted.current)setError(format(e instanceof Error?e.message:String(e)))}finally{if(mounted.current)setPending(undefined)}
 },[mounted,format]);
 const elapsed=pending?Math.max(0,Math.round((now-pending.started)/1000)):0;
 return {pending,elapsed,error,setError,start};
}
const identity=(e:string)=>e;
