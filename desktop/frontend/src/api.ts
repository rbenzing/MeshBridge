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
export type LiveDisplay={local:number;revision:string;display:DisplayInfo};
export type ConfigField={name:string;label:string;value:number;min:number;max:number;boolean:boolean;zeroDefault:boolean;editable:boolean};
export type LiveConfig={local:number;section:string;revision:string;fields:ConfigField[]};
export type RestorePreview={current:unknown;desired:unknown;sections:string[];revision:string;applied?:string;channelKeyChanged?:boolean;changedKeySlots?:number[]};
export type State={connected:boolean;spec:Spec;events:Log[];cursor:number;ready:boolean;local:number;nodes:Node[];messages:MeshMessage[];configRecords:number;display?:DisplayInfo;channels:ChannelInfo[];configSections:{kind:string;field:number}[];meshcore?:Core;historyError?:string};
export type Target={protocol?:Protocol;identity?:string;kind?:string;address?:string;network?:string};
export type RecordItem={id:string;target:Target;text:string;conversation:string;sender?:string;outgoing:boolean;status:string;created:string;unread:boolean};
export type UnreadSummary={total:number;byRadio:Record<string,number>;arrivals:number};
export type History={target:Target;ready:boolean;records:RecordItem[];next:number;unread:number;conversations:string[]};
export type ExportKind='console'|'history'|'settings'|'settings-backup';

// Methods bound by desktop/native.go and desktop/main.go. No other native entry point exists.
type Native={
 Request:(route:string,radio:string,body:string)=>Promise<string>;
 Export:(kind:ExportKind,contents:string)=>Promise<boolean>;
 OpenBackup:()=>Promise<string>;
 Confirm:(message:string)=>Promise<boolean>;
 SetUnreadTitle:(total:number)=>Promise<void>;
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
export function message(e:unknown):string{return e instanceof Error?e.message:String(e)}
export const defaultSpec:Spec={kind:'simulator',address:'',baud:115200,protocol:'raw'};
export function normalizeSpec(s?:Spec):Spec{return {kind:s?.kind||'simulator',address:s?.address||'',baud:s?.baud||115200,protocol:s?.protocol||'raw'}}
export function nodeID(n:number){return '!'+n.toString(16).padStart(8,'0')}
export function parseNode(value:string){const s=value.trim().replace(/^!|^0x/i,'');if(!/^[0-9a-f]{1,8}$/i.test(s))throw Error('Invalid hexadecimal node ID');return parseInt(s,16)}
export function sameTarget(a:Target,b:Target){return !!a.identity&&a.protocol===b.protocol&&a.identity===b.identity&&a.kind===b.kind&&a.address===b.address&&!!a.network&&a.network===b.network}
export function targetText(t?:Target){return t?.identity?`${t.protocol} · ${t.identity} · ${t.kind}${t.address?' / '+t.address:''} · ${t.network?'network fingerprint recorded':'network unverified'}`:'No verified identity'}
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
