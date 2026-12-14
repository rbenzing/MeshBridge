// Command palette sources (docs/ux/03 §5.1, S4b skeleton): pages, radio sessions and app actions. The Settings
// group comes with the S5 field catalog.
import type {Command} from '../ui/CommandPalette.tsx';
import type {IconName} from '../ui/Icon.tsx';
import type {Radio} from '../bridge/types.ts';
import type {ThemePreference} from './theme.ts';
import {radioSummary} from './radios.ts';

type PageInfo={id:string;title:string;icon:IconName;group:'workspace'|'application'};
export type CommandSources={
 pages:readonly PageInfo[];radios:Radio[];active:string;
 /** Set while another action runs; switching radio and app actions wait for it. */
 busyReason?:string;
 notifications?:{enabled:boolean};
 onPage:(id:string)=>void;onRadio:(id:string)=>void;onAddRadio:()=>void;onTheme:(t:ThemePreference)=>void;onNotifications:()=>void;
};

const themes:[ThemePreference,string][]=[['system','Use the system theme'],['light','Use the light theme'],['dark','Use the dark theme']];

export function buildCommands(s:CommandSources):Command[]{
 const workspace=s.pages.filter(p=>p.group==='workspace');
 const goTo=s.pages.map((p):Command=>{const i=workspace.indexOf(p);return {id:'page:'+p.id,group:'Go to',label:p.title,icon:p.icon,
  location:p.group==='workspace'?'Selected radio':'Application',shortcut:i>=0&&i<9?`Ctrl+${i+1}`:undefined,run:()=>s.onPage(p.id)}});
 const radios=s.radios.filter(r=>r.id!==s.active).map((r):Command=>({id:'radio:'+r.id,group:'Radios',label:`Switch to ${r.id}`,icon:'radio',
  location:radioSummary(r),disabledReason:s.busyReason,run:()=>s.onRadio(r.id)}));
 const actions:Command[]=[
  {id:'action:add-radio',group:'Actions',label:'Add radio…',icon:'plus',location:'Radios',aliases:['new radio','session'],run:s.onAddRadio},
  ...themes.map(([t,label]):Command=>({id:'action:theme-'+t,group:'Actions',label,icon:t==='dark'?'moon':t==='light'?'sun':'monitor',aliases:['theme','appearance','dark mode'],run:()=>s.onTheme(t)})),
  {id:'action:notifications',group:'Actions',label:s.notifications?.enabled?'Turn native notifications off':'Turn native notifications on',aliases:['notifications'],
   disabledReason:s.busyReason??(s.notifications?undefined:'Notification settings are not loaded yet'),run:s.onNotifications},
 ];
 return [...goTo,...radios,...actions];
}
