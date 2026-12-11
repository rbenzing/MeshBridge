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
 /** Rewrites a map resource URL (style, tile) for this host and adds credentials; never points off-origin. */
 resource(url:string):{url:string;headers?:Record<string,string>};
 /** Same-origin URL of the MapLibre worker module (maplibre-gl-worker.js); CSP allows only same-origin workers. */
 workerUrl:string;
 confirm(message:string):Promise<boolean>;
 /** Native save dialog (desktop) or download (browser). Resolves to a short status line. */
 saveExport(file:ExportFile):Promise<string>;
 /** Native open dialog + Go import (desktop) or file upload (browser). Resolves to a status line ('' if cancelled). */
 importPackage():Promise<string>;
 /** Current radio identity used to authorize RF actions such as traceroute. */
 identity():string|undefined;
}
