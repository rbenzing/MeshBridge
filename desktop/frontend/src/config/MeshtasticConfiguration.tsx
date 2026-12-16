import React,{useEffect,useMemo,useState} from 'react';
import {api,message} from '../bridge/api';
import type {MtPlan,MtSection} from '../bridge/types';
import {useStore} from '../state/store';
import {afterApply,dirtyPaths,draftStore,draftsFor,newDraft,setDraft,unsavedCount,updateDraft,type Draft} from '../state/drafts';
import {recalledSection,rememberSection} from '../state/sections';
import {addNotices,beginApply,clearNotice,clearNotices,endApply,writesOf,writeStore,type PanelNotice} from '../state/writes';
import {runJob} from '../state/jobs';
import {Banner} from '../ui/Banner';
import {Button} from '../ui/Button';
import {ReviewDialog,orderUnits,type ReviewUnit} from '../ui/ReviewDialog';
import {Select} from '../ui/Select';
import {Tabs,tabPanelProps} from '../ui/Tabs';
import {describeField} from './catalog/present';
import {panelTitle,tabLabels,tabOfSection,tabPanels} from './catalog/layout';
import {meshtasticTabs,type MeshtasticTab} from './catalog/types';
import {applyMeshtastic,applySequence,type ApplyStep,type Request} from './apply';
import {mtReviewUnit} from './review';
import {plainRefusal,writeOutcome} from '../bridge/errors';
import {baselineOf,clientErrors,planBody,sectionOfUnit} from './units/meshtastic';
import {MtPanel} from './MtPanel';
import {ChannelsTab} from './ChannelsTab';
import './configuration.css';

const rebootWaitSeconds=160;
/** What was reviewed: exactly this is written, whatever is edited while the write runs. */
type Context={view:MtSection;draft:Draft;plan?:MtPlan};
type Review={units:ReviewUnit[];context:Record<string,Context>;applying:boolean;hidden:boolean};

const unitTitle=(section:string)=>/^channel\.(\d+)$/.test(section)?`Channel ${section.slice(8)}`:panelTitle(section);

/**
 * The Meshtastic Configuration page (docs/ux/03 §4.6): tabs of settings panels, one footer for everything unsent. A
 * panel reads its section and keeps edits as drafts; "Review and apply…" lists the drafts with what each change
 * does, and applies them one section at a time. Only a verified read-back counts as success.
 */
export function MeshtasticConfiguration({radio}:{radio:string}){
 const [tab,setTab]=useState<MeshtasticTab>('general'),[module,setModule]=useState(()=>tabPanels('modules')[0]);
 const [review,setReview]=useState<Review>(),[preparing,setPreparing]=useState(false),[problem,setProblem]=useState('');
 const [applyStarted,setApplyStarted]=useState(0),[now,setNow]=useState(0);
 const all=useStore(draftStore,s=>s);
 const {applying,finished,notices}=writesOf(radio,useStore(writeStore,s=>s));
 const drafts=useMemo(()=>draftsFor(radio,all),[radio,all]);
 const count=unsavedCount(radio,all);
 const dirtyTabs=useMemo(()=>new Set(Object.entries(drafts).filter(([,d])=>dirtyPaths(d).length>0).map(([unit])=>tabOfSection(sectionOfUnit(unit)??''))),[drafts]);
 useEffect(()=>{if(!review?.applying)return;const t=setInterval(()=>setNow(Date.now()),500);return()=>clearInterval(t)},[review?.applying]);

 const discard=()=>{
  for(const [unit,d] of Object.entries(drafts))setDraft(radio,unit,newDraft(d.baseline));
  clearNotices(radio);setProblem('');
 };

 const openReview=async()=>{
  setPreparing(true);setProblem('');
  try{
   const units:ReviewUnit[]=[],context:Record<string,Context>={},refused:Record<string,PanelNotice>={};
   for(const [unit,draft] of Object.entries(drafts)){
    const section=sectionOfUnit(unit),view=section&&recalledSection(radio,section);
    if(!section||!view||dirtyPaths(draft).length===0)continue;
    let plan:MtPlan|undefined;
    if(!Object.keys(clientErrors(view,draft)).length){
     try{plan=await api<MtPlan>('meshtastic/section/plan',radio,planBody(view,draft))}
     catch(e){refused[unit]={state:'failed',message:message(e),outcome:writeOutcome(message(e))};continue}
    }
    units.push(mtReviewUnit({unit,title:unitTitle(section),section:view,draft,plan,describe:describeField(section,view.fields)}));
    context[unit]={view,draft,plan};
   }
   addNotices(radio,refused);
   const blocked=Object.keys(refused).length;
   if(blocked)setProblem(`${blocked===1?'One section was':`${blocked} sections were`} refused before anything was sent. The reason is shown on ${blocked===1?'its panel':'their panels'}.`);
   else if(units.length)setReview({units,context,applying:false,hidden:false});
  }catch(e){setProblem(message(e))}
  finally{setPreparing(false)}
 };

 const apply=async()=>{
  if(!review||applying)return;
  setReview({...review,applying:true});beginApply(radio);
  const request:Request=<T,>(route:string,body:unknown)=>api<T>(route,radio,body);
  const steps:ApplyStep[]=orderUnits(review.units).map(u=>({id:u.id,apply:async()=>{
   const {view,draft,plan}=review.context[u.id];
   if(!plan)throw Error('This section was not reviewed; nothing was sent');
   const {after}=await runJob(`Writing ${view.section}`,radio,()=>applyMeshtastic(request,view,draft,plan));
   rememberSection(radio,after);
   updateDraft(radio,u.id,d=>afterApply(d,draft,baselineOf(after)));
   clearNotice(radio,u.id);
  }}));
  await applySequence(steps,(id,state,text,outcome)=>{
   if(state==='applying'){setApplyStarted(Date.now());setNow(Date.now())}
   if(state==='unverified'||state==='failed')addNotices(radio,{[id]:{state,message:text??'',outcome}});
   setReview(r=>r&&{...r,units:r.units.map(u=>u.id===id?{...u,state,message:text&&plainRefusal(text)}:u)});
  });
  setReview(r=>r&&{...r,applying:false});endApply(radio);
 };

 const shown=review&&!review.hidden?{...review,units:review.units.map(u=>{
  const waiting=u.state==='applying'&&review.context[u.id]?.plan?.reboot;
  return waiting?{...u,wait:{label:'Waiting for the radio to restart and reconnect',elapsedSeconds:Math.max(0,Math.round((now-applyStarted)/1000)),boundSeconds:rebootWaitSeconds}}:u;
 })}:undefined;

 const panel=(section:string)=><MtPanel key={section} radio={radio} section={section} reloadKey={finished} notice={notices[`mt:${section}`]} onClearNotice={()=>clearNotice(radio,`mt:${section}`)}/>;
 const blockedBy=applying?'Changes are being applied.':count?undefined:'Nothing has been changed.';
 return <section aria-labelledby="cfg-title" className="cfg" onKeyDown={e=>{if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='s'){e.preventDefault();if(!blockedBy&&!preparing)void openReview()}}}>
  <h2 id="cfg-title" className="mb-visually-hidden">Meshtastic settings</h2>
  <Tabs label="Configuration sections" prefix="cfg" selected={tab} onSelect={id=>setTab(id as MeshtasticTab)}
   tabs={meshtasticTabs.map(id=>({id,label:tabLabels[id],dirty:dirtyTabs.has(id)}))}/>
  <div className="cfg-body" {...tabPanelProps('cfg',tab)}>
   {tab==='channels'?<ChannelsTab radio={radio} reloadKey={finished} notices={notices} onClearNotice={unit=>clearNotice(radio,unit)}/>
    :tab==='modules'?<>
     <label className="cfg-module">Module <Select value={module} options={tabPanels('modules').map(m=>({value:m,label:panelTitle(m)}))} onChange={setModule}/></label>
     {panel(module)}</>
    :tabPanels(tab).map(panel)}
  </div>
  {problem&&<Banner variant="error" inline title="Nothing to review yet">{problem}</Banner>}
  <div className="cfg-footer" role="group" aria-label="Unsaved changes">
   <span className="cfg-footer__summary" role="status">{count?`${count} unsaved change${count===1?'':'s'}`:'No unsaved changes'}</span>
   <Button variant="ghost" onClick={discard} disabledReason={blockedBy}>Discard</Button>
   <Button variant="primary" busy={preparing} onClick={()=>void openReview()} disabledReason={blockedBy}>Review and apply…</Button>
  </div>
  {shown&&<ReviewDialog radio={radio} units={shown.units} applying={shown.applying} onApply={()=>void apply()}
   onCancel={()=>setReview(undefined)} onBackground={()=>setReview(r=>r&&{...r,hidden:true})}/>}
 </section>;
}
