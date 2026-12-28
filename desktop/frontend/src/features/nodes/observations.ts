// What the page says about observed nodes, links and measurements, and which of them it shows. Pure functions; the
// shapes come from observe/contract.ts, the drawing from observe/.
import {
  freshnessOf,
  seconds,
  type Hop,
  type Link,
  type ObservedNode,
  type Position,
  type PositionSource,
} from '../../observe/contract.ts';
import { distanceMetres, formatDistance, precisionRadiusMetres, validCoordinate } from '../../observe/geo.ts';
import { duration, readings } from '../format.ts';

export const shortNode = (id: string) => (id.startsWith('!') ? id : id.slice(0, 12));
export const nodeName = (n: ObservedNode) => n.name || n.shortName || shortNode(n.node);
/** Names a node anywhere on the page; MeshCore routes can name a repeater by the start of its key only. */
export const namer = (nodes: ObservedNode[], self?: string) => {
  const byID = new Map(nodes.map((n) => [n.node, nodeName(n)]));
  return (id: string) =>
    id === self ? 'This radio' : id.startsWith('hash:') ? `Repeater ${id.slice(5)}…` : (byID.get(id) ?? shortNode(id));
};

export type PlacedNode = ObservedNode & { position: Position };
export const isPlaced = (n: ObservedNode): n is PlacedNode =>
  !!n.position && validCoordinate(n.position.lat, n.position.lon);

export type NodeFilter = 'all' | 'recent' | 'stale' | 'nolocation';
export const nodeFilters: { value: NodeFilter; label: string }[] = [
  { value: 'all', label: 'All nodes' },
  { value: 'recent', label: 'Heard in the last 2 hours' },
  { value: 'stale', label: 'Not heard for 2 hours' },
  { value: 'nolocation', label: 'Without a location' },
];
export function filterNodes(nodes: ObservedNode[], query: string, filter: NodeFilter) {
  const text = query.trim().toLowerCase();
  return nodes.filter(
    (n) =>
      [n.node, n.name, n.shortName].some((x) => x?.toLowerCase().includes(text)) &&
      (filter === 'all' || (filter === 'nolocation' ? !isPlaced(n) : freshnessOf(n) === filter)),
  );
}

/** The columns a table of nodes can be sorted by. */
const sortValues = {
  name: (n: ObservedNode) => nodeName(n).toLowerCase(),
  id: (n: ObservedNode) => n.node,
  heard: (n: ObservedNode) => seconds(n.lastHeard),
  hops: (n: ObservedNode) => n.hops,
  snr: (n: ObservedNode) => n.snr,
  rssi: (n: ObservedNode) => n.rssi,
  battery: (n: ObservedNode) => n.battery,
};
export type SortKey = keyof typeof sortValues;
export type NodeSort = { key: SortKey; direction: 'ascending' | 'descending' };
/** Nodes in order; those without a value stay at the end in both directions. */
export function sortNodes(nodes: ObservedNode[], { key, direction }: NodeSort) {
  const value = sortValues[key],
    sign = direction === 'ascending' ? 1 : -1;
  return [...nodes].sort((a, b) => {
    const x = value(a),
      y = value(b);
    if (x === undefined || y === undefined) return Number(x === undefined) - Number(y === undefined);
    return x === y ? a.node.localeCompare(b.node) : x < y ? -sign : sign;
  });
}
/** What a click on a header does: turn the order round, or start with what is most useful for that column. */
export const nextSort = (sort: NodeSort, key: SortKey): NodeSort =>
  sort.key === key
    ? { key, direction: sort.direction === 'ascending' ? 'descending' : 'ascending' }
    : { key, direction: ['name', 'id', 'hops'].includes(key) ? 'ascending' : 'descending' };

const words = (name: string) => {
  const text = name.replaceAll('_', ' ').toLowerCase();
  return text.charAt(0).toUpperCase() + text.slice(1);
};
/** CLIENT_MUTE → "Client mute"; the MeshCore "chat" is a person. */
export const roleText = (role?: string) => (role ? (role === 'chat' ? 'Person' : words(role)) : undefined);
export const sourceText: Record<PositionSource, string> = {
  'self-report': 'sent by the node',
  advert: 'from its announcement',
  observer: 'measured by this radio',
};
/** "5 min ago"; "Never" for a node that is only known from somebody else. */
export function agoText(time: string | undefined, now = Date.now()) {
  const at = seconds(time);
  if (at === undefined) return 'Never';
  const age = now / 1000 - at;
  return age < 60 ? 'Just now' : `${duration(Math.floor(age / 60) * 60)} ago`;
}
/** A Meshtastic radio reports 101 % while it is powered from outside. */
export const batteryText = (percent: number) => (percent > 100 ? 'Plugged in' : `${percent} %`);
export function positionText(p: Position) {
  const radius = precisionRadiusMetres(p.precisionBits);
  return `${p.lat.toFixed(5)}, ${p.lon.toFixed(5)}${radius ? `, accurate to about ${formatDistance(radius)}` : ''}`;
}
export function distanceText(a: PlacedNode, b: PlacedNode) {
  const [p, q] = [a.position, b.position],
    rough = precisionRadiusMetres(p.precisionBits) || precisionRadiusMetres(q.precisionBits);
  return `${rough ? 'About ' : ''}${formatDistance(distanceMetres(p.lat, p.lon, q.lat, q.lon))}`;
}

/** How sure a link is. A stored route or a hop without a signal value must never read as a radio link. */
export const linkText = (l: Link) =>
  l.confirmed ? 'Direct radio link' : l.kind === 'route-path' ? 'Known route, not a direct link' : 'Possible hop';
export const routeText = (hops: Hop[] | null | undefined, name: (id: string) => string) =>
  (hops ?? []).map((h) => `${name(h.node)}${h.snr === undefined ? '' : ` (${h.snr} dB)`}`).join(' → ');

const metrics: Record<string, string> = {
  'device.battery_level': 'Battery',
  'device.voltage': 'Battery voltage',
  'device.channel_utilization': 'Channel in use',
  'device.air_util_tx': 'Time spent sending',
  'device.uptime_seconds': 'Running for',
  'radio.rx_snr': 'Signal to noise',
  'radio.rx_rssi': 'Signal strength',
  'radio.hops': 'Hops',
  'environment.barometric_pressure': 'Air pressure',
  'environment.relative_humidity': 'Humidity',
  'environment.iaq': 'Indoor air quality',
};
const groups: Record<string, string> = {
  power: 'Power sensor',
  air_quality: 'Air quality',
  local_stats: 'Radio statistics',
  health: 'Health',
};
/** The name of a measurement (docs/MAPS-TOPOLOGY.md, Telemetry). One nobody has named here still reads as words. */
export function metricText(metric: string): string {
  if (metrics[metric]) return metrics[metric];
  const [group, ...rest] = metric.split('.');
  if (group === 'lpp') {
    const [channel, type, axis] = rest,
      label = readings[type]?.[0] ?? words(type ?? '');
    return `${label}${axis ? ` ${axis.toUpperCase()}` : ''} (channel ${channel})`;
  }
  const label = words(rest.join(' '));
  return groups[group] ? `${groups[group]}: ${label.charAt(0).toLowerCase()}${label.slice(1)}` : label;
}
const unitText = (unit: string) => (unit === 'count' || unit === 'hops' ? '' : unit);
/** "Battery (%)" for the title of a chart or a column. */
export const metricTitle = (metric: string, unit: string) =>
  `${metricText(metric)}${unitText(unit) ? ` (${unitText(unit)})` : ''}`;
export function valueText(metric: string, unit: string, value: number) {
  if (metric === 'device.battery_level') return batteryText(value);
  if (unit === 's') return duration(value);
  return [Number(value.toFixed(2)).toLocaleString('en-US'), unitText(unit)].filter(Boolean).join(' ');
}

/** Two nodes at most can be selected on the map; a third one replaces the one selected first. */
export const toggleSelected = (selected: string[], id: string) =>
  selected.includes(id) ? selected.filter((x) => x !== id) : [...selected.slice(-1), id];
