import {test} from 'node:test';
import assert from 'node:assert/strict';
import {buildCommands,type CommandSources} from './commands.ts';
import type {Radio} from '../bridge/types.ts';

const radio=(id:string,connected=false):Radio=>({id,spec:{kind:'simulator',address:'',baud:115200,protocol:'meshtastic'},connected,ready:connected,auto:false,retrying:false});
function sources(over:Partial<CommandSources>={}){
 const calls:string[]=[];
 const s:CommandSources={
  pages:[{id:'messages',title:'Messages',icon:'message-square',group:'workspace'},{id:'nodes',title:'Nodes & map',icon:'map',group:'workspace'},{id:'radios',title:'Radios',icon:'radio',group:'application'}],
  radios:[radio('default',true),radio('radio-2')],active:'default',notifications:{enabled:false},
  onPage:id=>calls.push('page '+id),onRadio:id=>calls.push('radio '+id),onAddRadio:()=>calls.push('add'),onTheme:t=>calls.push('theme '+t),onNotifications:()=>calls.push('notifications'),
  ...over};
 return {commands:buildCommands(s),calls};
}

test('Go to lists every page with its location and workspace shortcut', ()=>{
 const {commands,calls}=sources();
 const goTo=commands.filter(c=>c.group==='Go to');
 assert.deepEqual(goTo.map(c=>[c.label,c.location,c.shortcut]),[['Messages','Selected radio','Ctrl+1'],['Nodes & map','Selected radio','Ctrl+2'],['Radios','Application',undefined]]);
 goTo[1].run();assert.deepEqual(calls,['page nodes']);
});

test('Radios offers every other session and waits while another action runs', ()=>{
 let {commands,calls}=sources();
 const radios=commands.filter(c=>c.group==='Radios');
 assert.deepEqual(radios.map(c=>[c.label,c.location,c.disabledReason]),[['Switch to radio-2','Not connected',undefined]]);
 radios[0].run();assert.deepEqual(calls,['radio radio-2']);
 ({commands}=sources({busyReason:'Another action is running'}));
 assert.equal(commands.find(c=>c.id==='radio:radio-2')?.disabledReason,'Another action is running');
});

test('Actions add a radio, set the theme and toggle notifications', ()=>{
 const {commands,calls}=sources();
 for(const id of ['action:add-radio','action:theme-dark','action:notifications'])commands.find(c=>c.id===id)!.run();
 assert.deepEqual(calls,['add','theme dark','notifications']);
 assert.equal(commands.find(c=>c.id==='action:notifications')?.label,'Turn native notifications on');
 assert.equal(sources({notifications:{enabled:true}}).commands.find(c=>c.id==='action:notifications')?.label,'Turn native notifications off');
 assert.equal(sources({notifications:undefined}).commands.find(c=>c.id==='action:notifications')?.disabledReason,'Notification settings are not loaded yet');
 assert.ok(commands.every(c=>c.group!=='Settings'),'settings arrive with the S5 field catalog');
});
