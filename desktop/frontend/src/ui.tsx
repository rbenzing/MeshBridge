import React,{useEffect,ReactNode} from 'react';

/** Runs one user action at a time; errors are reported in the shared alert region. */
export type Run=(task:()=>Promise<void>)=>void;

/** Every form control is wrapped in its visible label so it has an accessible name. */
export function Field({label,children}:{label:string;children:ReactNode}){return <label>{label}{children}</label>}
export function Check({label,value,onChange,disabled=false}:{label:string;value:boolean;onChange:(v:boolean)=>void;disabled?:boolean}){
 return <label className="check"><input type="checkbox" checked={value} disabled={disabled} onChange={e=>onChange(e.target.checked)}/>{label}</label>;
}
/** Scrollable, keyboard-focusable list of device-supplied records (rendered as text only). */
export function Records({label,children}:{label:string;children:ReactNode}){return <div className="records" role="list" aria-label={label} tabIndex={0}>{children}</div>}
export function Item({children}:{children:ReactNode}){return <div className="record" role="listitem">{children}</div>}
export function Status({children}:{children:ReactNode}){return <p role="status" className="statusline">{children}</p>}

export function usePoll(task:()=>Promise<void>,ms:number){
 useEffect(()=>{
  let active=true;let timer:ReturnType<typeof setTimeout>;
  async function tick(){try{await task()}finally{if(active)timer=setTimeout(tick,ms)}}
  void tick();
  return()=>{active=false;clearTimeout(timer)};
 },[task,ms]);
}
