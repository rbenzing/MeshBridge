import React,{useState,useEffect} from 'react';
import {api,save,ask,openBackup,message,isUnverified,intRanges,rebootPrompt,MtSectionInfo,MtSection,MtField,MtPlan,MtResult,MtRestorePreview,MtRestoreSection} from './api';
import {Run,Field,Check,Records,Item,Status,useMounted,useLongOp} from './ui';

type Props={radio:string;run:Run;busy:boolean};
const show=(v:unknown)=>v===null||v===undefined?'':typeof v==='object'?JSON.stringify(v):String(v);
const same=(a:unknown,b:unknown)=>JSON.stringify(a)===JSON.stringify(b);
const remoteTimeout=160;

/** Progress and result area of a long settings write; "written, unverified" is a distinct warning, never success. */
function WriteOutcome({op,status}:{op:ReturnType<typeof useLongOp>;status:string}){
 return <>
  {op.pending&&<><progress max={remoteTimeout} value={Math.min(op.elapsed,remoteTimeout)} aria-label="Settings write progress"/><Status>{`${op.pending.label}… ${op.elapsed} s (a rebooting write waits for the radio to restart and reconnect; up to ${remoteTimeout} s)`}</Status></>}
  {!op.pending&&<Status>{status}</Status>}
  {op.error&&(isUnverified(op.error)
   ?<div className="warning" role="alert"><strong>Written, unverified</strong><p>{op.error}</p><p>The radio may or may not have applied the change. Nothing was retried. Read the section again before any further change.</p></div>
   :<p className="error" role="alert">{op.error}</p>)}
 </>;
}

/** Meshtastic section browser, channels, owner and full backup. All writes are planned by the server first. */
export function MeshtasticAdmin({radio,run,busy}:Props){
 const [sections,setSections]=useState<MtSectionInfo[]>(),[selected,setSelected]=useState('config.device'),[error,setError]=useState('');const mounted=useMounted();
 useEffect(()=>{api<MtSectionInfo[]>('meshtastic/sections',radio).then(v=>{if(mounted.current)setSections(v)},e=>{if(mounted.current)setError(message(e))})},[radio,mounted]);
 const info=sections?.find(s=>s.id===selected);
 return <>
  <section aria-labelledby="mt-sections-title"><h2 id="mt-sections-title">Meshtastic settings</h2>
   <p className="muted">Each write rereads the section, sends the values you read as the expected values, is planned by MeshBridge from the firmware reboot table, and is verified by readback. Only writes that reboot the radio ask for reboot confirmation.</p>
   <p className="error" role="alert">{error}</p>
   <Field label="Settings section"><select value={selected} onChange={e=>setSelected(e.target.value)}>{(sections??[]).map(s=><option key={s.id} value={s.id}>{s.id}{s.access==='editable'?'':` (${s.access})`}</option>)}</select></Field>
   {info&&<p>{info.access==='editable'?'Editable':info.access==='read-only'?'Read only in MeshBridge':'Unsupported in MeshBridge (shown, never written)'}{info.note?` · ${info.note}`:''}{info.firmware?` · firmware: ${info.firmware.rebootWithoutTransaction==='never'?'saves without rebooting':info.firmware.rebootWithoutTransaction==='always'?'reboots after every set':`reboots when ${(info.firmware.rebootFields??[]).join(', ')} change`}${info.firmware.bluetoothDropOnSet?'; turns Bluetooth off when set':''} (${info.firmware.citation})`:''}</p>}
   <SectionEditor key={selected} radio={radio} section={selected} editable={info?.access==='editable'}/>
  </section>
  <ChannelsPanel radio={radio} run={run} busy={busy} onEdit={n=>setSelected('channel.'+n)}/>
  <section aria-labelledby="mt-owner-title"><h2 id="mt-owner-title">Owner</h2>
   <p className="muted">Long name 1–39 bytes, short name 1–4 bytes, not blank. Changing a name reboots the radio (firmware saves owner changes with a restart).</p>
   <SectionEditor radio={radio} section="owner" editable/>
  </section>
  <MtBackupPanel radio={radio}/>
 </>;
}

function ChannelsPanel({radio,run,busy,onEdit}:Props&{onEdit:(n:number)=>void}){
 const [slots,setSlots]=useState<MtSection[]>();
 const value=(s:MtSection,p:string)=>s.fields.find(f=>f.path===p);
 return <section aria-labelledby="mt-channels-admin-title"><h2 id="mt-channels-admin-title">Channels</h2>
  <p className="muted">Eight slots. Channel edits are saved without a reboot. Keys are redacted; edit a key only with the per-write secret opt-in in the section editor. One-byte keys are public.</p>
  <button disabled={busy} onClick={()=>run(async()=>{setSlots(await api<MtSection[]>('meshtastic/channels',radio))})}>Read all channels</button>
  {slots&&<Records label="Channel slots">{slots.map((s,i)=><Item key={i}>Slot {i} · {show(value(s,'role')?.value)} · {show(value(s,'settings.name')?.value)||'(no name)'} · key {value(s,'settings.psk')?.set?'set':'not set'}
   <button type="button" onClick={()=>onEdit(i)}>{`Edit channel ${i}`}</button></Item>)}</Records>}
 </section>;
}

function typed(f:MtField,text:string):unknown{
 const t=f.type.replace(/^optional /,'');
 if(intRanges[t]||t==='float'||t==='double')return text===''?NaN:Number(text);
 return text;
}

/** Typed editor for one section, driven only by the field metadata returned with the read. */
function SectionEditor({radio,section,editable}:{radio:string;section:string;editable:boolean}){
 const [view,setView]=useState<MtSection>(),[edits,setEdits]=useState<Record<string,unknown>>({}),[reveal,setReveal]=useState(false),[secretEdit,setSecretEdit]=useState(false),[secrets,setSecrets]=useState<Record<string,string>>({}),[status,setStatus]=useState('');
 const op=useLongOp();const busy=!!op.pending;
 const read=(withSecrets:boolean)=>op.start('Reading '+section,async()=>{setStatus('');const v=await api<MtSection>(`meshtastic/section?section=${encodeURIComponent(section)}${withSecrets?'&secrets=1':''}`,radio);setView(v);setEdits({});setSecrets({});setReveal(false);setStatus(withSecrets?'Section read with secrets revealed (hide them when done)':'Section read')});
 const hideSecrets=()=>setView(v=>v&&{...v,fields:v.fields.map(f=>f.secret?{...f,value:null,redacted:true}:f)});
 const apply=()=>{
  if(!view)return;const changes:Record<string,unknown>={},expected:Record<string,unknown>={};
  for(const f of view.fields){
   if(f.access!=='editable')continue;
   if(f.secret){if(secretEdit&&secrets[f.path])changes[f.path]=secrets[f.path];continue}
   if(f.path in edits&&!same(edits[f.path],f.value)){changes[f.path]=edits[f.path];expected[f.path]=f.value}
  }
  const n=Object.keys(changes).length;if(!n){setStatus('No changes');return}
  const allowSecrets=Object.keys(changes).some(p=>view.fields.find(f=>f.path===p)?.secret);
  // The plan parses the same edit as the write, so a secret change needs the opt-in there too.
  const base={local:view.local,section,changes,allowSecrets};
  setSecrets({});
  void op.start('Writing '+section,async()=>{
   setStatus('');
   const plan=await api<MtPlan>('meshtastic/section/plan',radio,base);
   const prompt=plan.reboot?`${rebootPrompt(plan,`Writing ${n} change(s) to ${section}`)} Continue?`:`Write ${n} change(s) to ${section}? ${plan.reason}; no reboot.${allowSecrets?' This includes a secret.':''}`;
   if(!await ask(prompt)){setStatus('Write cancelled');return}
   const r=await api<MtResult>('meshtastic/section/set',radio,{...base,revision:view.revision,expected,confirm:true,confirmReboot:plan.reboot});
   setView(r.after);setEdits({});setSecretEdit(false);
   setStatus(r.status==='verified'?`Verified ${section}${r.rebooted?' after reboot and reconnect':' (no reboot)'}`:`Write returned status ${r.status}`);
  });
 };
 return <div className="mt-editor">
  <div className="toolbar">
   <Check label="Reveal secrets on the next read" value={reveal} onChange={setReveal} disabled={busy}/>
   <button type="button" disabled={busy} onClick={()=>read(reveal)}>{`Read ${section}`}</button>
   {view?.fields.some(f=>f.secret&&!f.redacted)&&<button type="button" onClick={hideSecrets}>Hide secrets</button>}
  </div>
  {view&&<>
   {view.unknownFields&&<p className="muted">The radio reported fields newer than the pinned schema; they are preserved on write.</p>}
   <form onSubmit={e=>{e.preventDefault();apply()}}>
    <div className="mt-fields">{view.fields.map(f=><FieldRow key={f.path} f={f} value={f.path in edits?edits[f.path]:f.value} disabled={busy||!editable} onChange={v=>setEdits({...edits,[f.path]:v})} secretEdit={secretEdit} secret={secrets[f.path]??''} onSecret={v=>setSecrets({...secrets,[f.path]:v})}/>)}</div>
    {editable&&view.fields.some(f=>f.secret&&f.access==='editable')&&<Check label="Edit secrets in this write" value={secretEdit} disabled={busy} onChange={v=>{setSecretEdit(v);if(!v)setSecrets({})}}/>}
    {editable&&<button disabled={busy}>{`Apply ${section} and verify`}</button>}
   </form>
  </>}
  <WriteOutcome op={op} status={status}/>
 </div>;
}

function FieldRow({f,value,disabled,onChange,secretEdit,secret,onSecret}:{f:MtField;value:unknown;disabled:boolean;onChange:(v:unknown)=>void;secretEdit:boolean;secret:string;onSecret:(v:string)=>void}){
 const t=f.type.replace(/^optional /,'');
 const tag=<small className="field-type">{f.type}{f.access!=='editable'?` · ${f.access}`:''}{f.secret?' · secret':''}</small>;
 if(f.secret)return <div className="field-row field-secret"><span>{f.path} {tag}</span><span>{f.redacted?`redacted (${f.set?'set':'not set'})`:<code>{show(f.value)}</code>}</span>
  {secretEdit&&f.access==='editable'&&<Field label={`New ${f.path} (base64)`}><input type="password" autoComplete="off" value={secret} disabled={disabled} onChange={e=>onSecret(e.target.value)}/></Field>}</div>;
 if(f.access!=='editable'||t.startsWith('repeated')||!/^(bool|string|bytes|float|double|enum |u?int32|s?fixed32|sint32)/.test(t))
  return <div className={`field-row field-${f.access}`}><span>{f.path} {tag}</span><span>{show(f.value)}</span></div>;
 if(t==='bool')return <div className="field-row"><Check label={f.path} value={value===true} disabled={disabled} onChange={onChange}/>{tag}</div>;
 const range=intRanges[t];
 if(range||t==='float'||t==='double')return <div className="field-row"><Field label={f.path}><input type="number" step={range?1:'any'} min={range?.[0]} max={range?.[1]} required disabled={disabled} value={Number.isNaN(value)?'':show(value)} onChange={e=>onChange(typed(f,e.target.value))}/></Field>{tag}</div>;
 return <div className="field-row"><Field label={f.path}><input disabled={disabled} value={show(value)} onChange={e=>onChange(e.target.value)}/></Field>{tag}{t.startsWith('enum ')&&<small className="muted"> enum name; the radio validates it</small>}</div>;
}

const restorePlanText=(p?:MtPlan)=>p?(p.reboot?`reboots (${p.reason})`:`direct, no reboot (${p.reason})`):'no plan';

/** Full encrypted Meshtastic settings backup and per-section restore. */
function MtBackupPanel({radio}:{radio:string}){
 const [password,setPassword]=useState(''),[includeSecrets,setIncludeSecrets]=useState(false),[bundle,setBundle]=useState(''),[preview,setPreview]=useState<MtRestorePreview>(),[status,setStatus]=useState('');
 const op=useLongOp();const busy=!!op.pending;
 function passphrase(){const n=new TextEncoder().encode(password).length;if(n<16||n>1024)throw Error('Use a passphrase of 16–1024 bytes');return password}
 const create=()=>void op.start('Creating backup',async()=>{
  const pass=passphrase();
  if(includeSecrets&&!await ask('Include channel keys, Wi-Fi and MQTT passwords and the Bluetooth PIN in the encrypted backup? Keep the file and passphrase separate.'))return;
  const v=await api('meshtastic/backup',radio,{passphrase:pass,includeSecrets});
  if(await save('settings-backup',JSON.stringify(v,null,2))){setPassword('');setStatus('Full Meshtastic backup exported')}else setStatus('Export cancelled');
 });
 const load=()=>void op.start('Opening backup',async()=>{setPreview(undefined);const b=await openBackup();setBundle(b);setStatus(b?'Backup loaded. Enter its passphrase and preview.':'No backup selected')});
 const doPreview=()=>void op.start('Previewing restore',async()=>{setPreview(undefined);const v=await api<MtRestorePreview>('meshtastic/restore',radio,{bundle,passphrase:passphrase()});setPreview(v);setStatus((v.sections??[]).some(s=>(s.changes??[]).length||(s.secretChanges??[]).length)?'Review the differences, then restore one section at a time.':'Restorable settings already match.')});
 const apply=(s:MtRestoreSection)=>{const old=preview;if(!old)return;void op.start('Restoring '+s.section,async()=>{
  const prompt=s.plan?.reboot?`${rebootPrompt(s.plan,`Restoring ${s.section}`)} Continue?`:`Restore ${s.section}? ${s.plan?.reason??''}; no reboot.`;
  if(!await ask(prompt))return;
  setPreview(undefined);
  const v=await api<MtRestorePreview>('meshtastic/restore',radio,{bundle,passphrase:passphrase(),section:s.section,revision:old.revision,confirm:true,confirmReboot:!!s.plan?.reboot,allowSecrets:old.secrets&&!!s.secretChanges?.length});
  setStatus(`Verified ${v.applied}${v.result?.rebooted?' after reboot and reconnect':''}. Preview again before another restore.`);
 })};
 const changed=(preview?.sections??[]).filter(s=>(s.changes??[]).length||(s.secretChanges??[]).length);
 const skipped=(preview?.sections??[]).filter(s=>(s.skipped??[]).length);
 return <section aria-labelledby="mt-backup-title"><h2 id="mt-backup-title">Full Meshtastic settings backup</h2>
  <p className="muted">Encrypted backup of every readable section. Secrets are excluded unless you opt in. Restore is per section, planned like any write; rebooting sections ask for reboot confirmation.</p>
  <div className="toolbar">
   <Field label="Full backup passphrase (16–1024 bytes)"><input type="password" autoComplete="new-password" maxLength={1024} value={password} disabled={busy} onChange={e=>setPassword(e.target.value)}/></Field>
   <Check label="Include secrets in the full backup" value={includeSecrets} disabled={busy} onChange={setIncludeSecrets}/>
   <button disabled={busy} onClick={create}>Export full backup</button>
  </div>
  <div className="toolbar"><button disabled={busy} onClick={load}>Open full backup…</button><button disabled={busy||!bundle} onClick={doPreview}>Preview full restore</button></div>
  {preview&&<>
   <p>Backup of {preview.model} {preview.firmware} · secrets {preview.secrets?'included':'not included'}</p>
   <h3>Sections that differ</h3>
   {changed.length?changed.map(s=><div className="record" key={s.section}><strong>{s.section}</strong> · {restorePlanText(s.plan)}
    <ul>{(s.changes??[]).map(c=><li key={c.path}>{c.path}: {show(c.current)} → {show(c.desired)}</li>)}{(s.secretChanges??[]).map(p=><li key={p}>{p}: secret differs (value not shown)</li>)}</ul>
    <button disabled={busy} onClick={()=>apply(s)}>{`Restore ${s.section}`}</button></div>):<p>None.</p>}
   {skipped.length>0&&<><h3>Skipped fields</h3><Records label="Skipped fields">{skipped.flatMap(s=>(s.skipped??[]).map(k=><Item key={s.section+k.path}>{s.section} · {k.path}: {k.reason}</Item>))}</Records></>}
   {(preview.unsupported??[]).length>0&&<p className="muted">Not restorable sections: {(preview.unsupported??[]).map(u=>u.id).join(', ')}</p>}
  </>}
  <WriteOutcome op={op} status={status}/>
 </section>;
}
