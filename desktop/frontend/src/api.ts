export type Protocol = 'raw'|'meshtastic'|'meshcore';
export type Spec={kind:string;address:string;baud:number;protocol:Protocol};
export type Radio={id:string;spec:Spec;connected:boolean;ready:boolean;auto:boolean;retrying:boolean;lastError?:string};
export type Profile={name:string;spec:Spec;auto:boolean};
export type Port={address:string;name:string;vid?:string;pid?:string};
export type Log={seq:number;time:string;kind:string;text:string;hex?:string};
export type Metrics={battery?:number;voltage?:number;channelUtil?:number;airUtil?:number;uptime?:number};
export type Node={id:number;name:string;short:string;lat?:number;lon?:number;snr?:number;metrics?:Metrics};
export type MeshMessage={from:number;to:number;channel:number;status:string;text:string;outgoing:boolean};
export type Contact={key:string;name:string;role:number;lat?:number;lon?:number};
export type CoreMessage={peer?:string;channel?:number;status:string;text:string;outgoing:boolean;snr?:number};
export type DevicePolicy={multiAck:number;location:number;telemetry:number;manualContacts:number};
export type Core={connected:boolean;ready:boolean;error?:string;historyError?:string;device:{model:string;firmware:string;maxChannels:number;version:number};self:{key:string;name:string;frequency:number;sf:number;policy:DevicePolicy};contacts:Contact[];messages:CoreMessage[];batteryMV:number};
export type ChannelInfo={index:number;name:string;role:number;keyMode:string;uplink:boolean;downlink:boolean};
export type CoreChannel={index:number;name:string;keyConfigured:boolean;revision:string};
export type DisplayInfo={screenOnSeconds:number;carouselSeconds:number;flip:boolean;units:number;oled:number;mode:number;bold:boolean;wakeOnMotion:boolean};
export type AdvertPosition={latE6:number;lonE6:number};
export type RFSettings={frequencyKHz:number;bandwidthHz:number;sf:number;cr:number;power:number};
export type DeviceSettings={self:Core['self'];clock:number;position:AdvertPosition;rf:RFSettings};
export type ContactAdmin={identity:string;pending:{contact:Contact;revision:string}[]|null;saved:Contact[]|null};
export type RestorePreview={current:unknown;desired:unknown;sections:string[];revision:string;applied?:string;channelKeyChanged?:boolean;changedKeySlots?:number[]};
export type State={connected:boolean;spec:Spec;events:Log[];cursor:number;ready:boolean;local:number;nodes:Node[];messages:MeshMessage[];configRecords:number;display?:DisplayInfo;channels:ChannelInfo[];configSections:{kind:string;field:number}[];meshcore?:Core;historyError?:string};
export type Target={protocol?:Protocol;identity?:string;kind?:string;address?:string;network?:string};
export type RecordItem={id:string;target:Target;text:string;conversation:string;sender?:string;outgoing:boolean;status:string;created:string;unread:boolean};
export type UnreadSummary={total:number;byRadio:Record<string,number>;arrivals:number};
export type History={target:Target;ready:boolean;records:RecordItem[];next:number;unread:number;conversations:string[]};
export type ExportKind='console'|'history'|'settings'|'settings-backup'|'meshcore-advert'|'observe-geojson'|'observe-kml'|'observe-csv';

// MeshCore local and remote administration (docs/MESHCORE.md).
export type CoreCapabilities={version:number;known:boolean;advert:boolean;contacts:boolean;tuning:boolean;customVars:boolean;advertPath:boolean;storage:boolean;telemetryEnv:boolean;stats:boolean;autoAdd:boolean;autoAddMaxHops:boolean;repeatFrequencies:boolean;clientRepeat:boolean;pathHashMode:boolean;remoteLogin:boolean;remoteStatus:boolean;remoteTelemetry:boolean;remoteCli:boolean;selfTelemetry?:boolean};
export type CoreTuning={rxDelayBaseMilli:number;airtimeFactorMilli:number};
export type AutoAdd={flags:number;maxHops?:number};
export type CustomVar={name:string;value:string};
export type RadioOptions={clientRepeat?:boolean;pathHashMode?:number;repeatFrequencies:{lowerKHz:number;upperKHz:number}[]|null};
export type Diagnostics={batteryMV:number;storageUsedKB?:number;storageTotalKB?:number;core?:{batteryMV:number;uptimeSecs:number;errFlags:number;queueLen:number};radio?:{noiseFloor:number;lastRssi:number;lastSnr:number;txAirSecs:number;rxAirSecs:number};packets?:Record<string,number>};
export type ContactDetail={contact:Contact;advertPath?:{receivedAt:number;pathLen:number;path:string}};
export type RemoteSession={key:string;name:string;role:string;admin:boolean;accessLevel:string;permissions?:number;firmwareLevel?:number;serverTime?:number;legacy:boolean;loggedInAt:number};
export type RemoteCapabilities={key:string;role:string;login:boolean;status:boolean;telemetry:boolean;cli:boolean;logout:boolean;reason?:string;session?:RemoteSession};
export type RemoteSetting={name:string;roles:string[];writable:boolean;kind:string;options?:string[];min?:number;max?:number;step?:number;zeroAllowed?:boolean;source:string;strandRisk?:boolean;pending?:string};
export type RemoteValue={key:string;name:string;value:string;pending?:string};
export type PasswordKind='admin'|'guest'|'read-only';
/** Shown before any setting marked strandRisk (e.g. radio, tx): the node is reachable only over RF. */
export const strandRiskWarning=(name:string,node:string)=>`STRAND RISK: changing ${name} on ${node} can make the node unreachable. It is reachable only over RF; if the new value does not match the mesh, nobody may be able to reach it again without physical access. Continue only if you can recover it.`;
export type RemoteTelemetry={records:{channel:number;type:number;name:string;values:number[]}[]|null;undecoded:number};
export const contactRoles:Record<number,string>={1:'chat',2:'repeater',3:'room server',4:'sensor'};
/** Remote administration targets: repeaters and room servers (and sensors, which accept login and telemetry). */
export const remoteRoles=[2,3,4];
/** Login passwords are limited to 15 UTF-8 bytes by the companion protocol. */
export const maxRemotePasswordBytes=15;
export const utf8Bytes=(s:string)=>new TextEncoder().encode(s).length;
// Bridge long-route timeout is 160 s plus transport slack (docs/MESHCORE.md "Timeouts").
export const remoteTimeoutSeconds=160;
/** Remote replies can time out; the outcome is then unknown and must never read as success. */
export function remoteError(error:string){return /no response from remote node|timed out|timeout|deadline/i.test(error)?`No response from remote node (timed out). The outcome is unknown; refresh before retrying. (${error})`:error}
/** Static from docs/SETTINGS-BACKUP.md "These settings are not restorable". */
export const notRestorable:[string,string][]=[
 ['Allowed repeat frequencies','Read-only firmware build constants'],
 ['Diagnostics and statistics','Read-only measurements'],
 ['Contacts and pending adverts','Managed through the verified pending-advert review'],
 ['Advert transmission, path reset, contact share and export','Actions, not settings'],
 ['Local CLI-only settings','The local CLI is excluded (it exposes Wi-Fi and BLE secrets)'],
 ['BLE PIN, private key and flood-scope keys','Secrets that MeshBridge never reads or stores'],
 ['Remote repeater or room-server settings','They belong to another node and require its password, which is never stored'],
 ['Settings below their minimum protocol version','They cannot be verified by readback, so they are not backed up'],
 ['Custom variables the firmware no longer reports','Shown in the preview but cannot be restored'],
];
// Meshtastic settings administration (docs/DEVICE-SETTINGS.md 0.6.21, docs/CHANNELS.md).
export type MtAccess='editable'|'read-only'|'unsupported';
export type MtFirmware={section:string;rebootWithoutTransaction:string;rebootFields?:string[];bluetoothDropOnSet?:boolean;rebootOnCommit:boolean;citation:string};
export type MtSectionInfo={id:string;access:MtAccess;note?:string;firmware?:MtFirmware};
export type MtOption={name:string;number:number;deprecated?:boolean;allowed:boolean};
/** FieldMeta (internal/protocol/meshtastic/metadata.go) plus the read value. */
export type MtField={path:string;type:string;access:MtAccess;secret?:boolean;note?:string;options?:MtOption[];min?:number;max?:number;zeroDefault?:boolean;extra?:number[];minBytes?:number;maxBytes?:number;lengths?:number[];printableAscii?:boolean;notBlank?:boolean;redacted?:boolean;set?:boolean;value:unknown};
const utf8Len=(s:string)=>new TextEncoder().encode(s).length;
function base64Len(s:string){if(!/^[A-Za-z0-9+/]*={0,2}$/.test(s)||s.length%4!==0)return -1;try{return atob(s).length}catch{return -1}}
/** Human description of a field's bounds from its metadata. */
export function boundsText(f:MtField){
 const parts:string[]=[];
 if(f.min!==undefined||f.max!==undefined)parts.push(`${f.min??'…'}–${f.max??'…'}`);
 if(f.zeroDefault)parts.push('0 = firmware default');
 if(f.extra?.length)parts.push(`also ${f.extra.map(v=>v===4294967295?`${v} (always on)`:String(v)).join(', ')}`);
 if(f.lengths?.length)parts.push(`exactly ${f.lengths.join(', ')} bytes`);
 else if(f.maxBytes)parts.push(`${f.minBytes?f.minBytes+'–':'up to '}${f.maxBytes} bytes`);
 if(f.printableAscii)parts.push('printable ASCII');
 if(f.notBlank)parts.push('not blank');
 return parts.join('; ');
}
/**
 * Client-side check of one edited value against its metadata, for immediate feedback only; the server stays
 * authoritative (and enforces cross-field rules on write). Returns an error message or ''.
 */
export function validateField(f:MtField,v:unknown):string{
 const t=f.type.replace(/^optional /,'');
 if(f.options){const o=f.options.find(x=>x.name===v);return o&&o.allowed?'':o?`${f.path}: ${o.name} is not allowed`:`${f.path}: unknown value`}
 if(typeof v==='number'){
  if(!Number.isFinite(v))return `${f.path}: enter a number`;
  if(intRanges[t]&&!Number.isInteger(v))return `${f.path}: whole numbers only`;
  if((f.zeroDefault&&v===0)||f.extra?.includes(v))return '';
  if((f.min!==undefined&&v<f.min)||(f.max!==undefined&&v>f.max))return `${f.path} must be ${boundsText(f)}`;
  return '';
 }
 if(typeof v==='string'){
  const n=t==='bytes'?base64Len(v):utf8Len(v);
  if(t==='bytes'&&n<0)return `${f.path}: enter base64`;
  if(f.lengths?.length&&!f.lengths.includes(n))return `${f.path} must be exactly ${f.lengths.join(', ')} bytes (got ${n})`;
  if((f.maxBytes&&n>f.maxBytes)||(f.minBytes&&n<f.minBytes))return `${f.path} must be ${boundsText(f)} (got ${n})`;
  if(f.printableAscii&&!/^[\x20-\x7e]*$/.test(v))return `${f.path}: printable ASCII only`;
  if(f.notBlank&&!v.trim())return `${f.path} must not be blank`;
 }
 return '';
}
export type MtSection={local:number;revision:string;section:string;fields:MtField[];unknownFields:boolean;firmware?:MtFirmware};
export type MtPlan={section:string;strategy:'direct'|'transaction';reboot:boolean;rebootFields?:string[];bluetoothDropOnSet?:boolean;reason:string;citation:string;requiresConfirmReboot:boolean;autoReconnect:boolean};
export type MtResult={section:string;status:string;rebooted:boolean;plan:MtPlan;before:MtSection;after:MtSection};
export type MtRestoreSection={section:string;changes:{path:string;current:unknown;desired:unknown}[]|null;secretChanges?:string[];skipped?:{path:string;reason:string}[];plan?:MtPlan};
export type MtRestorePreview={local:number;model:string;firmware:string;secrets:boolean;revision:string;sections:MtRestoreSection[]|null;unsupported:MtSectionInfo[]|null;applied?:string;result?:MtResult};
/** A write whose reboot/readback did not complete: the change may or may not be applied. Never success. */
export const isUnverified=(error:string)=>error.includes('written, unverified');
/** Integer ranges of the wire types; the server enforces the narrower MeshBridge policy bounds. */
export const intRanges:Record<string,[number,number]>={uint32:[0,4294967295],fixed32:[0,4294967295],int32:[-2147483648,2147483647],sint32:[-2147483648,2147483647],sfixed32:[-2147483648,2147483647]};
export function rebootPrompt(p:MtPlan,what:string){return `${what} REBOOTS the radio: ${p.reason}.${p.rebootFields?.length?` Reboot fields: ${p.rebootFields.join(', ')}.`:''} MeshBridge sends begin/set/commit; the radio restarts, Bluetooth drops${p.bluetoothDropOnSet?' (this section also turns Bluetooth off when set)':''}, and the change is verified only after the automatic reconnect. (${p.citation})`}
export const advertWarning='Adverts include this radio’s location unless location sharing is off in the privacy policy.';
export const repeatOrderWarning='Client repeat can only be enabled on a frequency the firmware allows. When restoring a backup, restore rf-modem before enabling client-repeat; when disabling repeat, restore client-repeat first.';

// Methods bound by desktop/native.go and desktop/main.go. No other native entry point exists.
type Native={
 Request:(route:string,radio:string,body:string)=>Promise<string>;
 Export:(kind:ExportKind,contents:string)=>Promise<boolean>;
 OpenBackup:()=>Promise<string>;
 Confirm:(message:string)=>Promise<boolean>;
 SetUnreadTitle:(total:number)=>Promise<void>;
 /** Native open dialog, then a validated copy into the map package store. Resolves the package name, '' if cancelled. */
 ImportMapPackage:()=>Promise<string>;
};
declare global {interface Window{go?:{main?:{Desktop?:Native}}}}
function binding():Native{const b=window.go?.main?.Desktop;if(!b)throw Error('Native Wails connection unavailable');return b}
export async function api<T=unknown>(route:string,radio='default',body?:unknown):Promise<T>{return JSON.parse(await binding().Request(route,radio,body===undefined?'':JSON.stringify(body))) as T}
/** Writes through a native save dialog to a new file only. Resolves false when the user cancels. */
export function save(kind:ExportKind,contents:string){return binding().Export(kind,contents)}
/** Opens an encrypted settings backup through a native open dialog. Resolves '' when the user cancels. */
export function openBackup(){return binding().OpenBackup()}
/** Native Yes/No confirmation (default No). */
export function ask(message:string){return binding().Confirm(message)}
export function setUnreadTitle(total:number){return binding().SetUnreadTitle(total)}
/** Imports an offline map package chosen in a native open dialog. Resolves the package name, '' when cancelled. */
export function importMapPackage(){return binding().ImportMapPackage()}
export function message(e:unknown):string{return e instanceof Error?e.message:String(e)}
export const defaultSpec:Spec={kind:'simulator',address:'',baud:115200,protocol:'raw'};
export function normalizeSpec(s?:Spec):Spec{return {kind:s?.kind||'simulator',address:s?.address||'',baud:s?.baud||115200,protocol:s?.protocol||'raw'}}
export {meshtasticId as nodeID} from './observe/contract';
export function parseNode(value:string){const s=value.trim().replace(/^!|^0x/i,'');if(!/^[0-9a-f]{1,8}$/i.test(s))throw Error('Invalid hexadecimal node ID');return parseInt(s,16)}
export function sameTarget(a:Target,b:Target){return !!a.identity&&a.protocol===b.protocol&&a.identity===b.identity&&a.kind===b.kind&&a.address===b.address&&!!a.network&&a.network===b.network}
export function targetText(t?:Target){return t?.identity?`${t.protocol} · ${t.identity} · ${t.kind}${t.address?' / '+t.address:''} · ${t.network?'network fingerprint recorded':'network unverified'}`:'No verified identity'}
/**
 * Visual class of a delivery status (internal/session/meshtastic_delivery.go, meshcore/acks.go, chat/store.go).
 * An implicit relay ACK or any other unconfirmed outcome must never look delivered; failures look like errors.
 */
export function deliveryClass(status:string){
 if(/^routing failed|failed|rejected/.test(status))return 'status-failed';
 if(/unconfirmed|uncertain|implicit|ambiguous|ACK timeout|not tracked|awaiting/.test(status)&&!/^mesh acknowledged after ACK timeout$/.test(status))return 'status-unconfirmed';
 if(status==='acknowledged by destination'||/^mesh acknowledged/.test(status))return 'status-delivered';
 return 'status-neutral';
}
export const channelRoles=['Disabled','Primary','Secondary'];

/** Transport kind of the Go-native (OS) Bluetooth LE central. */
export const nativeBLE='ble-native';
export type BleScanResult={address:string;name:string;rssi:number;protocol:Protocol};
export type BleScanStatus={running:boolean;cancelled:boolean;truncated:boolean;error?:string;results:BleScanResult[]|null};
export type BleProblem={title:string;help:string};
// Classifies the native BLE errors returned by internal/transport (gatt.go, ble_windows.go). The API
// returns plain messages, so these fragments must track those error texts.
const bleProblems:[string[],BleProblem][]=[
 [['pairing required'],{title:'Pairing required',help:'Pair the radio in Windows Settings › Bluetooth & devices and enter its PIN there, then connect again.'}],
 [['expected firmware GATT profile','GATT service not found','GATT characteristic not found'],{title:'Firmware profile mismatch',help:'The radio does not expose the selected firmware’s Bluetooth service. Check the firmware selection and that the radio runs Meshtastic or MeshCore companion firmware with Bluetooth enabled.'}],
 [['Bluetooth link lost'],{title:'Bluetooth link lost',help:'The radio disconnected or went out of range. Nothing is resent automatically; reconnect and check message delivery state.'}],
 [['exceeds the Bluetooth write bound','larger than the firmware frame bound'],{title:'Payload too large',help:'The data exceeds the Bluetooth frame limit. Shorten the message; oversized frames are refused rather than split.'}],
 [['adapter off or unavailable'],{title:'Bluetooth adapter off or unavailable',help:'Turn Bluetooth on in Windows Settings › Bluetooth & devices (or connect a Bluetooth adapter) and try again.'}],
 [['Bluetooth operation timed out'],{title:'Bluetooth operation timed out',help:'The outcome is unknown and was not retried; the link was closed. Reconnect before trying again.'}],
 [['not supported on this operating system'],{title:'Native Bluetooth unsupported',help:'Native Bluetooth is implemented for Windows only. Use USB / COM or TCP.'}],
];
export function bleProblem(error?:string):BleProblem|undefined{if(!error)return;for(const [fragments,problem] of bleProblems)if(fragments.some(f=>error.includes(f)))return problem}
