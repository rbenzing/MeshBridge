// Shapes of the observation and map-package routes. Authoritative contract: docs/MAPS-TOPOLOGY.md.
// Every route is radio-scoped by the host adapter (?radio= / bridge radio argument). Times are RFC 3339 strings.

export type PositionSource = 'self-report' | 'advert' | 'observer';
export type Position = {
  lat: number;
  lon: number;
  alt?: number;
  observedAt: string;
  source: PositionSource;
  precisionBits?: number;
};
export type ObservedNode = {
  node: string;
  firmware: 'meshtastic' | 'meshcore';
  network?: string;
  name?: string;
  shortName?: string;
  role?: string;
  lastHeard?: string;
  stale?: boolean;
  position?: Position;
  battery?: number;
  voltage?: number;
  snr?: number;
  rssi?: number;
  hops?: number;
};
export type LinkKind = 'neighbor' | 'traceroute' | 'route-path';
/** `a` → `b`: snr/rssi were measured by `b` receiving from `a`. route-path is never confirmed (not adjacency). */
export type Link = {
  a: string;
  b: string;
  kind: LinkKind;
  snr?: number;
  rssi?: number;
  observedAt: string;
  source: PositionSource;
  confirmed: boolean;
};
export type Hop = { node: string; snr?: number };
export type TracerouteResult = { route: Hop[] | null; back?: Hop[] | null; durationMs: number };
export type RouteRecord = TracerouteResult & { node: string; observedAt: string };
export type MetricInfo = { metric: string; unit: string; count: number; first: string; last: string };
export type Series = { metric: string; unit: string; points: { t: string; v: number }[] | null };
export type ExportFormat = 'geojson' | 'kml' | 'csv';
export type ExportKind = 'nodes' | 'positions' | 'links' | 'telemetry';
export type ExportFile = { filename: string; mime: string; content: string };
export type Retention = { positionDays: number; telemetryDays: number; linkDays: number; maxRowsPerRadio: number };
export type Stats = { written: number; dropped: number; rejected: number; failed: number; lastError?: string };
export type MapPackage = {
  id: string;
  name: string;
  kind: 'raster' | 'vector';
  format: string;
  minZoom: number;
  maxZoom: number;
  bounds: [number, number, number, number];
  center?: [number, number, number];
  attribution: string;
  sizeBytes: number;
  importedAt: string;
};

/** RFC 3339 → Unix seconds; undefined when absent, unparsable or Go's zero time (0001-01-01: never heard). */
export function seconds(t?: string): number | undefined {
  if (!t) return undefined;
  const ms = Date.parse(t);
  return Number.isFinite(ms) && ms > 0 ? ms / 1000 : undefined;
}

/** A Meshtastic node number in the API's `!xxxxxxxx` form (the traceroute identity). */
export const meshtasticId = (n: number) => '!' + (n >>> 0).toString(16).padStart(8, '0');

export type Freshness = 'recent' | 'stale' | 'unknown';
/** The server decides staleness (more than 2 hours since last heard). */
export const freshnessOf = (n: ObservedNode): Freshness =>
  seconds(n.lastHeard) === undefined ? 'unknown' : n.stale ? 'stale' : 'recent';

/** Export rules from the contract: a positions export needs the location opt-in; KML has no telemetry. */
export function exportProblem(kind: ExportKind, format: ExportFormat, includeLocation: boolean): string {
  if (kind === 'positions' && !includeLocation)
    return 'A positions export contains locations: tick "Include location" to export it.';
  if (kind === 'telemetry' && format === 'kml')
    return 'KML export supports nodes, positions and links; export telemetry as CSV or GeoJSON.';
  return '';
}

/** The time ranges the views offer, in seconds. */
export const RANGES: [string, number][] = [
  ['Last hour', 3600],
  ['Last 6 hours', 6 * 3600],
  ['Last 24 hours', 86400],
  ['Last 7 days', 7 * 86400],
  ['Last 30 days', 30 * 86400],
];

/** A MeshCore contact the radio can trace: a repeater with a stored path (a route-path link ending at it). The radio decides; this only labels the choice. */
export const traceable = (n: ObservedNode, links: Link[]) =>
  n.role === 'repeater' && links.some((l) => l.kind === 'route-path' && l.b === n.node);
