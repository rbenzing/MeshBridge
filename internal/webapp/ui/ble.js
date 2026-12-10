'use strict';
// The browser owns GATT and permission prompts. Go owns the protocol and state.
const bleSessions=new Map(),blePending=new Set();
const bleProfiles={meshtastic:{service:'6ba1b218-15a8-461f-9fa8-5dcae273eafd',tx:'f75c76d2-129e-4dad-a1dd-7866124401e7',rx:'2c55e69e-4993-11ed-b878-0242ac120002',notify:'ed9da18c-a800-4f66-a670-aa7547e34453',pull:true},meshcore:{service:'6e400001-b5a3-f393-e0a9-e50e24dcca9e',tx:'6e400002-b5a3-f393-e0a9-e50e24dcca9e',notify:'6e400003-b5a3-f393-e0a9-e50e24dcca9e',pull:false}};
const bytesToHex=b=>Array.from(b,v=>v.toString(16).padStart(2,'0')).join('');
const hexToBytes=h=>Uint8Array.from(h.match(/../g)||[],v=>parseInt(v,16));
const viewBytes=v=>new Uint8Array(v.buffer,v.byteOffset,v.byteLength).slice();
const delay=ms=>new Promise(resolve=>setTimeout(resolve,ms));
function bleCall(s,path,body){return api('ble/'+path+'?lease='+encodeURIComponent(s.lease),body,s.id)}
function stopBLE(id){const s=bleSessions.get(id);if(!s)return;bleSessions.delete(id);s.stopped=true;s.device.removeEventListener('gattserverdisconnected',s.onDisconnect);s.notify?.removeEventListener('characteristicvaluechanged',s.onNotify);if(s.device.gatt.connected)s.device.gatt.disconnect();if(s.lease)bleCall(s,'close',{}).catch(()=>{})}
async function connectBLE(id,spec){if(!navigator.bluetooth)throw Error('Web Bluetooth unavailable; use a supported Chrome/Edge browser or USB');const p=bleProfiles[spec.protocol];if(!p)throw Error('Select Meshtastic or MeshCore first');if(bleSessions.has(id)||blePending.has(id))throw Error('Bluetooth connection already active or pending');blePending.add(id);let s;try{
 const device=await navigator.bluetooth.requestDevice({filters:[{services:[p.service]}]});if([...bleSessions.values()].some(x=>x.device.id===device.id))throw Error('Device already used by another radio');
 s={id,device,profile:p,queue:[],wake:true,stopped:false,lease:null};bleSessions.set(id,s);s.onDisconnect=()=>stopBLE(id);device.addEventListener('gattserverdisconnected',s.onDisconnect);
 const gatt=await device.gatt.connect();const service=await gatt.getPrimaryService(p.service);s.tx=await service.getCharacteristic(p.tx);s.notify=await service.getCharacteristic(p.notify);if(p.pull)s.rx=await service.getCharacteristic(p.rx);
 s.onNotify=e=>{if(s.stopped)return;if(p.pull){s.wake=true;return}if(s.queue.length>=64){stopBLE(id);return}s.queue.push(viewBytes(e.target.value))};s.notify.addEventListener('characteristicvaluechanged',s.onNotify);await s.notify.startNotifications();if(s.stopped)throw Error('Bluetooth disconnected during setup');
 const r=await api('connect',{...spec,address:device.id,auto:false},id);s.lease=r.lease;if(s.stopped){await bleCall(s,'close',{}).catch(()=>{});throw Error('Bluetooth disconnected during setup')};void pumpBLE(s);
 }catch(e){if(s&&bleSessions.get(id)===s)stopBLE(id);throw e}finally{blePending.delete(id)}}
async function pumpBLE(s){try{let nextDrain=0;while(!s.stopped){const out=await bleCall(s,'next');if(out.hex){const bytes=hexToBytes(out.hex);if(s.tx.properties.write)await s.tx.writeValueWithResponse(bytes);else if(!s.profile.pull&&s.tx.properties.writeWithoutResponse)await s.tx.writeValueWithoutResponse(bytes);else throw Error('Required GATT write property missing');s.wake=true}
 if(s.profile.pull){if(s.wake||Date.now()>=nextDrain){s.wake=false;nextDrain=Date.now()+1000;for(let i=0;i<32&&!s.stopped;i++){const data=viewBytes(await s.rx.readValue());if(!data.length)break;await bleCall(s,'push',{hex:bytesToHex(data)});if(i===31)s.wake=true}}}else{for(let i=0;i<32&&s.queue.length&&!s.stopped;i++){const data=s.queue.shift();await bleCall(s,'push',{hex:bytesToHex(data)})}}
 if(!out.hex&&!s.wake&&!s.queue.length)await delay(100);else if(!s.profile.pull) {s.wake=false;await delay(50)}
 }}catch(e){if(!s.stopped&&s.id===activeRadio)$('error').textContent='Bluetooth: '+e.message; if(bleSessions.get(s.id)===s)stopBLE(s.id)}}
