// Response and request shapes of the observation and map-package routes (0.7 maps-topology).
// Source: coordinator contract; to be reconciled with docs/MAPS-TOPOLOGY.md when the backend lands.
// Every route is radio-scoped by the host adapter (?radio= / bridge radio argument).

export type PositionSource='self-report'|'advert'|'observer';
export type Position={lat:number;lon:number;alt?:number;t:number;source:PositionSource};
export type ObservedNode={node:string;name?:string;short?:string;protocol?:string;lastHeard?:number;hops?:number;snr?:number;rssi?:number;position?:Position|null};
export type Trail={node:string;points:Position[]|null};
export type LinkKind='neighbor'|'traceroute'|'route-path';
/** `confirmed` is true only for direct radio evidence (adjacency); route paths are not adjacency. */
export type Link={from:string;to:string;kind:LinkKind;confirmed:boolean;snr?:number;rssi?:number;hops?:number;t?:number};
export type MetricInfo={metric:string;unit:string;count?:number};
export type Series={metric:string;unit:string;points:{t:number;v:number|null}[]|null};
export type TracerouteResult={node:string;route:string[]|null;back?:string[]|null;snr?:(number|null)[]|null;snrBack?:(number|null)[]|null;hops?:number};
export type ExportFormat='geojson'|'kml'|'csv';
export type ExportKind='nodes'|'positions'|'links'|'telemetry';
export type ExportFile={filename:string;mime:string;content:string};
export type Retention={days:number;minDays?:number;maxDays?:number};
export type MapPackage={id:string;name:string;attribution:string;format?:string;minzoom?:number;maxzoom?:number;bounds?:[number,number,number,number];size?:number};
