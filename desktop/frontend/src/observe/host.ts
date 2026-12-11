import type {ExportFile} from './contract';

/**
 * What a front end provides to the shared observation views. One host instance serves exactly one radio, so views
 * never mix radios: the desktop passes the Wails bridge (radio argument), the browser host its authenticated
 * fetch (?radio=). All strings from radios are rendered as text by the views.
 */
export interface ObserveHost{
 radio:string;
 get<T>(route:string):Promise<T>;
 post<T>(route:string,body:unknown):Promise<T>;
 /** The bridge spells the retention write `observe/retention/set`; the browser API POSTs `observe/retention`. */
 retentionSetRoute:string;
 /** Absolute URL of a package's MapLibre style (desktop: asset handler /maps/; browser: /api/maps/). */
 styleUrl(id:string):string;
 /** MapLibre transformRequest: adds credentials to same-origin map requests only; anything else is blocked. */
 resource(url:string):{url:string;headers?:Record<string,string>};
 /** Same-origin URL of the MapLibre worker module (maplibre-gl-worker.js); CSP allows only same-origin workers. */
 workerUrl:string;
 confirm(message:string):Promise<boolean>;
 /** Native save dialog (desktop) or download (browser). Resolves to a short status line. */
 saveExport(file:ExportFile):Promise<string>;
 /** Native open dialog + Go import (desktop) or file upload (browser). Resolves to a status line ('' if cancelled). */
 importPackage():Promise<string>;
 /** The radio's identity in `!xxxxxxxx` form for RF actions (traceroute), or undefined when unknown. */
 identity():string|undefined;
 /** The radio's current firmware protocol ('meshtastic', 'meshcore', 'raw'), or undefined when disconnected. */
 protocol():string|undefined;
}
