// Embedded only in the meshbridge_native_smoke Go build. No remote debugging,
// test HTTP server, or simulated Wails binding is used.
(async () => {
 const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
 const wait = async (name, fn) => {
  const until = Date.now()+12000;
  while (Date.now()<until) { const value=fn();if(value)return value;await sleep(100); }
  throw new Error('Timeout: '+name);
 };
 const visible = e => e.getClientRects().length>0 && !e.closest('[hidden]');
 const button = (name,root=document) => [...root.querySelectorAll('button')].find(e=>visible(e)&&e.textContent.trim()===name&&!e.disabled);
 const click = async (name,root=document) => (await wait('button '+name,()=>button(name,root))).click();
 const field = (name,root=document) => [...root.querySelectorAll('label')].find(e=>visible(e)&&e.firstChild?.textContent.trim()===name)?.querySelector('input,textarea,select');
 const fill = async (name,value,root=document) => {
  const e=await wait('field '+name,()=>{const f=field(name,root);return f&&!f.disabled&&f});
  const proto=e.tagName==='SELECT'?HTMLSelectElement.prototype:e.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(proto,'value').set.call(e,value);
  e.dispatchEvent(new Event(e.tagName==='SELECT'?'change':'input',{bubbles:true}));
  await sleep(80);
 };
 const section = title => [...document.querySelectorAll('section')].find(e=>visible(e)&&e.querySelector('h1,h2')?.textContent.trim()===title);
 const contains = (root, str) => root()?.textContent.includes(str);
 const errors=[];const record=e=>errors.push(String(e.message||e.reason||e));
 window.addEventListener('error',record);window.addEventListener('unhandledrejection',record);
 try {
  await wait('native binding',()=>window.go?.main?.Desktop?.Request&&window.runtime?.EventsEmit);
  const version=JSON.parse(await window.go.main.Desktop.Request('version','default','')).version;
  await wait('version render',()=>document.querySelector('header')?.textContent.includes('v'+version));
  await click('Connect');await wait('connected',()=>document.querySelector('#status')?.textContent==='Connected');
  await fill('Input','native-raw-smoke');await click('Send');
  await wait('raw echo',()=>document.querySelector('[aria-label="Radio console"]')?.textContent.includes('[RX] native-raw-smoke'));
  await fill('New radio ID','second');await click('Add radio');
  await wait('second radio',()=>field('Active radio')?.value==='second');
  await wait('isolated console',()=>{const log=document.querySelector('[aria-label="Radio console"]');return log&&!log.textContent.includes('native-raw-smoke')});
  await fill('Protocol','meshtastic');await fill('Profile name','native-smoke-profile');await click('Save profile');
  await wait('profile saved',()=>field('Saved profile')?.value==='native-smoke-profile');
  await click('Connect');await click('Live chat & nodes');
  await wait('mesh ready',()=>contains(()=>section('Meshtastic chat'),'Synchronized'));
  await fill('Message','native-chat-smoke',section('Meshtastic chat'));await click('Send',section('Meshtastic chat'));
  await wait('chat echo',()=>contains(()=>section('Meshtastic chat'),'Echo: native-chat-smoke'));
  await click('History & outbox');await wait('archive',()=>contains(()=>section('Persistent chat & outbox'),'Echo: native-chat-smoke'));
  await click('Disconnect');await wait('offline',()=>contains(()=>section('Persistent chat & outbox'),'offline / not synchronized'));
  await fill('Message','native-offline-draft',section('Persistent chat & outbox'));await click('Save to outbox',section('Persistent chat & outbox'));
  await wait('offline draft',()=>contains(()=>section('Persistent chat & outbox'),'native-offline-draft'));
  await fill('Active radio','default');await wait('raw isolation',()=>document.querySelector('[aria-label="Radio console"]')?.textContent.includes('native-raw-smoke'));
  if(errors.length)throw Error(errors.join('; '));
  window.runtime.EventsEmit('meshbridge:native-smoke-result','PASS');
 } catch(e) {
  window.runtime?.EventsEmit('meshbridge:native-smoke-result',String(e));
 } finally {window.removeEventListener('error',record);window.removeEventListener('unhandledrejection',record);}
})();
