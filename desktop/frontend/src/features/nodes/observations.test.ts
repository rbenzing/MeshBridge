import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { Link, ObservedNode } from '../../observe/contract.ts';
import {
  agoText,
  batteryText,
  distanceText,
  filterNodes,
  isPlaced,
  linkText,
  metricText,
  metricTitle,
  namer,
  nextSort,
  positionText,
  roleText,
  routeText,
  sortNodes,
  toggleSelected,
  valueText,
  type PlacedNode,
} from './observations.ts';

const at = '2026-12-27T10:00:00Z';
const node = (id: string, more: Partial<ObservedNode> = {}): ObservedNode => ({
  node: id,
  firmware: 'meshtastic',
  lastHeard: at,
  ...more,
});
const place = (lat: number, lon: number, precisionBits?: number) =>
  ({ lat, lon, precisionBits, observedAt: at, source: 'self-report' }) as const;

test('names: this radio, a known node, a repeater known by a hash, an unknown one', () => {
  const name = namer([node('!00000001', { name: 'Hill' }), node('!00000002', { shortName: 'H2' })], '!00000009');
  assert.deepEqual(['!00000009', '!00000001', '!00000002', 'hash:ab', '!0000000a', '2'.repeat(64)].map(name), [
    'This radio',
    'Hill',
    'H2',
    'Repeater ab…',
    '!0000000a',
    '2'.repeat(12),
  ]);
});

test('filters by text and by what is known about a node', () => {
  const nodes = [
    node('!00000001', { name: 'Hill', position: place(1, 1) }),
    node('!00000002', { stale: true }),
    node('!00000003', { lastHeard: '0001-01-01T00:00:00Z', position: place(0, 0) }),
  ];
  const ids = (q: string, f: Parameters<typeof filterNodes>[2]) => filterNodes(nodes, q, f).map((n) => n.node.at(-1));
  assert.deepEqual(ids('', 'all'), ['1', '2', '3']);
  assert.deepEqual(ids(' HILL ', 'all'), ['1']);
  assert.deepEqual(ids('0000000', 'recent'), ['1']);
  assert.deepEqual(ids('', 'stale'), ['2']);
  // 0,0 is what a radio without a fix reports, not a place.
  assert.deepEqual(ids('', 'nolocation'), ['2', '3']);
});

test('sorting keeps nodes without a value at the end in both directions', () => {
  const nodes = [node('!1', { snr: 2 }), node('!2'), node('!3', { snr: -5 })];
  const order = (direction: 'ascending' | 'descending') =>
    sortNodes(nodes, { key: 'snr', direction }).map((n) => n.node);
  assert.deepEqual(order('ascending'), ['!3', '!1', '!2']);
  assert.deepEqual(order('descending'), ['!1', '!3', '!2']);
  assert.deepEqual(nextSort({ key: 'snr', direction: 'descending' }, 'snr').direction, 'ascending');
  assert.deepEqual(nextSort({ key: 'snr', direction: 'descending' }, 'name').direction, 'ascending');
  assert.deepEqual(nextSort({ key: 'name', direction: 'ascending' }, 'heard').direction, 'descending');
});

test('ages, roles and battery in words', () => {
  const now = Date.parse(at) + 3725_000;
  assert.equal(agoText(at, now), '1 h 2 min ago');
  assert.equal(agoText(at, Date.parse(at) + 20_000), 'Just now');
  assert.equal(agoText(at, Date.parse(at) - 5000), 'Just now'); // a clock that runs ahead
  assert.equal(agoText(undefined, now), 'Never');
  assert.equal(roleText('CLIENT_MUTE'), 'Client mute');
  assert.equal(roleText('chat'), 'Person');
  assert.equal(roleText(''), undefined);
  assert.equal(batteryText(101), 'Plugged in');
  assert.equal(batteryText(87), '87 %');
});

test('a position with reduced precision says so, also in a distance', () => {
  const a = node('!1', { position: place(26.562, -81.862) }) as PlacedNode,
    b = node('!2', { position: place(26.562, -81.852, 13) }) as PlacedNode;
  assert.ok(isPlaced(a));
  assert.equal(positionText(a.position), '26.56200, -81.86200');
  assert.match(positionText(b.position), /accurate to about [\d.]+ km$/);
  assert.match(distanceText(a, b), /^About \d+ m$/);
  assert.match(distanceText(a, a), /^0 m$/);
});

test('only a confirmed link reads as a radio link', () => {
  const link = (more: Partial<Link>): Link => ({
    a: '!1',
    b: '!2',
    kind: 'neighbor',
    observedAt: at,
    source: 'observer',
    confirmed: true,
    ...more,
  });
  assert.equal(linkText(link({})), 'Direct radio link');
  assert.equal(linkText(link({ kind: 'traceroute', confirmed: false })), 'Possible hop');
  assert.equal(linkText(link({ kind: 'route-path', confirmed: false })), 'Known route, not a direct link');
  assert.equal(
    routeText([{ node: '!1' }, { node: '!2', snr: 0 }], (id) => id),
    '!1 → !2 (0 dB)',
  );
  assert.equal(
    routeText(null, (id) => id),
    '',
  );
});

test('every measurement has a name in words', () => {
  assert.equal(metricText('device.battery_level'), 'Battery');
  assert.equal(metricText('environment.soil_temperature'), 'Soil temperature');
  assert.equal(metricText('power.ch1_voltage'), 'Power sensor: ch1 voltage');
  assert.equal(metricText('lpp.1.temperature'), 'Temperature (channel 1)');
  assert.equal(metricText('lpp.2.accelerometer.x'), 'Acceleration X (channel 2)');
  assert.equal(metricText('lpp.3.newSensor'), 'Newsensor (channel 3)');
});

test('a value has its unit, or the words people use for it', () => {
  assert.equal(metricTitle('device.battery_level', '%'), 'Battery (%)');
  assert.equal(metricTitle('radio.hops', 'hops'), 'Hops');
  assert.equal(valueText('device.battery_level', '%', 101), 'Plugged in');
  assert.equal(valueText('device.uptime_seconds', 's', 3720), '1 h 2 min');
  assert.equal(valueText('environment.barometric_pressure', 'hPa', 1013.256), '1,013.26 hPa');
  assert.equal(valueText('radio.hops', 'hops', 0), '0');
});

test('a third node replaces the one selected first', () => {
  assert.deepEqual(toggleSelected([], 'a'), ['a']);
  assert.deepEqual(toggleSelected(['a'], 'b'), ['a', 'b']);
  assert.deepEqual(toggleSelected(['a', 'b'], 'c'), ['b', 'c']);
  assert.deepEqual(toggleSelected(['a', 'b'], 'a'), ['b']);
});
