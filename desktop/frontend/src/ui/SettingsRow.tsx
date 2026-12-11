import React,{useId,useState,type ReactNode} from 'react';
import {Icon} from './Icon';
import {Tag} from './Tag';
import {Button} from './Button';
import {FieldError,type ControlLink} from './Field';
import './SettingsRow.css';

export type SettingsRowProps={
 label:string;
 /** One line, secondary; the control's description. */
 description?:string;
 /** Extended help revealed inline by "More" (e.g. "Affects: …"). */
 more?:string;
 /** Raw field path, shown as secondary text in Advanced (searchable). */
 rawPath?:string;
 /** Row tags: Restarts radio, Secret, Read-only, Advanced, Customised. */
 tags?:ReactNode;
 /** Draft value differs from the radio's: left warning bar and "Was: …" under the control. */
 was?:string;
 error?:string;
 /** Disabled by a dependency: the control is unavailable and the description ends with the reason. */
 disabledReason?:string;
 /** Search match or arrival from a link: highlighted for 2 s. */
 highlighted?:boolean;
 /** The editable control, bound to the row label and descriptions. */
 control?:(link:ControlLink&{disabledReason?:string})=>ReactNode;
 /** Read-only value, rendered as text (never a disabled input). */
 readOnlyValue?:string;
 /** Stored secret: "Set"/"Not set" with a lock and "Change…" for this write only. */
 secret?:{set:boolean;onChange:()=>void};
};

/**
 * Settings row (04 §5.10): label, tags, description and "More" on the left; the control on the right with the
 * previous value and the validation message under it, in DOM order (06 §1.3.2). Two columns, one below 720 px.
 */
export function SettingsRow({label,description,more,rawPath,tags,was,error,disabledReason,highlighted,control,readOnlyValue,secret}:SettingsRowProps){
 const id=useId(),ids={label:`${id}-l`,desc:`${id}-d`,more:`${id}-m`,was:`${id}-w`,err:`${id}-e`,control:`${id}-c`};
 const [expanded,setExpanded]=useState(false);
 const descText=[description,disabledReason].filter(Boolean).join(' ');
 const describedBy=[descText?ids.desc:'',expanded&&more?ids.more:'',was!==undefined?ids.was:'',error?ids.err:''].filter(Boolean).join(' ')||undefined;
 return <div className="mb-row" data-dirty={was!==undefined||undefined} data-invalid={error?true:undefined} data-highlighted={highlighted||undefined}>
  <div className="mb-row__grid">
   <div className="mb-row__text">
    <div className="mb-row__head">
     {control?<label className="mb-row__label" id={ids.label} htmlFor={ids.control}>{label}</label>:<span className="mb-row__label" id={ids.label}>{label}</span>}
     {readOnlyValue!==undefined&&<Tag>Read-only</Tag>}{secret&&<Tag icon="lock">Secret</Tag>}{tags}
    </div>
    {rawPath&&<code className="mb-row__path">{rawPath}</code>}
    {(descText||more)&&<p className="mb-row__description"><span id={ids.desc}>{descText}</span>
     {more&&<> <button type="button" className="mb-row__more" aria-expanded={expanded} aria-controls={ids.more} onClick={()=>setExpanded(x=>!x)}>{expanded?'Less':'More'}</button></>}</p>}
    {more&&<p className="mb-row__extended" id={ids.more} hidden={!expanded}>{more}</p>}
   </div>
   <div className="mb-row__control">
    {control?.({id:ids.control,describedBy,invalid:!!error,disabledReason})}
    {readOnlyValue!==undefined&&<span className="mb-row__value">{readOnlyValue}</span>}
    {secret&&<span className="mb-row__secret"><span className="mb-row__value"><Icon name="lock"/>{secret.set?'Set':'Not set'}</span>
     <Button size="sm" onClick={secret.onChange} aria-describedby={ids.label}>Change…</Button></span>}
    {was!==undefined&&<span className="mb-row__was"><span aria-hidden="true">Was: {was}</span><span className="mb-visually-hidden" id={ids.was}>Changed from {was}</span></span>}
    {error&&<FieldError id={ids.err}>{error}</FieldError>}
   </div>
  </div>
 </div>;
}
