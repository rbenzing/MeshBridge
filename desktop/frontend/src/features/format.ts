// Measurements in words and units, shared by the pages that show what a radio reports.
import type { RemoteTelemetry } from '../bridge/types.ts';

export const count = (n: number) => n.toLocaleString('en-US');
export const volts = (millivolts: number) => `${(millivolts / 1000).toFixed(2)} V`;

/** "3 d 4 h", "12 min 5 s": the two largest units, which is as exact as a person needs. */
export function duration(seconds: number): string {
  const units: [number, string][] = [
    [86400, 'd'],
    [3600, 'h'],
    [60, 'min'],
    [1, 's'],
  ];
  const at = units.findIndex(([size]) => seconds >= size);
  if (at < 0) return '0 s';
  const [size, name] = units[at],
    next = units[at + 1];
  const rest = next && Math.floor((seconds % size) / next[0]);
  return `${Math.floor(seconds / size)} ${name}${rest ? ` ${rest} ${next[1]}` : ''}`;
}

/** Label and unit of every reading the backend decodes (internal/protocol/meshcore/telemetry.go lppTypes). */
export const readings: Record<string, [label: string, unit?: string]> = {
  digitalInput: ['Digital input'],
  digitalOutput: ['Digital output'],
  analogInput: ['Analog input'],
  analogOutput: ['Analog output'],
  genericSensor: ['Sensor'],
  luminosity: ['Brightness', 'lx'],
  presence: ['Presence'],
  temperature: ['Temperature', '°C'],
  relativeHumidity: ['Humidity', '%'],
  accelerometer: ['Acceleration', 'g'],
  barometricPressure: ['Air pressure', 'hPa'],
  voltage: ['Voltage', 'V'],
  current: ['Current', 'A'],
  frequency: ['Frequency', 'Hz'],
  percentage: ['Percentage', '%'],
  altitude: ['Altitude', 'm'],
  concentration: ['Concentration', 'ppm'],
  power: ['Power', 'W'],
  distance: ['Distance', 'm'],
  energy: ['Energy', 'kWh'],
  direction: ['Direction', '°'],
  unixTime: ['Time'],
  gyrometer: ['Rotation', '°/s'],
  colour: ['Colour'],
  gps: ['Position'],
  switch: ['Switch'],
};

export type Reading = { label: string; value: string };
/** Telemetry records as rows. The channel only matters when a node reports the same kind of reading twice. */
export function telemetryReadings(t: RemoteTelemetry): Reading[] {
  const records = t.records ?? [];
  return records.map((r) => {
    const [label, unit] = readings[r.name] ?? [r.name];
    const repeated = records.filter((x) => x.name === r.name).length > 1;
    const value =
      r.name === 'unixTime'
        ? new Date(r.values[0] * 1000).toLocaleString()
        : r.name === 'gps'
          ? `${r.values[0]}, ${r.values[1]} · ${r.values[2]} m`
          : `${r.values.join(', ')}${unit ? ` ${unit}` : ''}`;
    return { label: repeated ? `${label} (channel ${r.channel})` : label, value };
  });
}
export const undecodedNote = (n: number) =>
  n
    ? `${n} reading${n === 1 ? '' : 's'} came in a format MeshBridge does not know and ${n === 1 ? 'is' : 'are'} not shown.`
    : '';

/** Counters and measurements by the names of RemoteStatus (internal/protocol/meshcore/remote.go). */
const status: Record<string, [label: string, format?: (n: number) => string]> = {
  batteryMV: ['Battery', volts],
  uptimeSecs: ['Running for', duration],
  packetsRecv: ['Packets received', count],
  recvFlood: ['Received from the whole mesh', count],
  recvDirect: ['Received by a known route', count],
  packetsSent: ['Packets sent', count],
  sentFlood: ['Sent to the whole mesh', count],
  sentDirect: ['Sent by a known route', count],
  floodDups: ['Duplicates, whole mesh', count],
  directDups: ['Duplicates, known route', count],
  recvErrors: ['Damaged packets', count],
  txQueueLen: ['Packets waiting to be sent', count],
  airTimeSecs: ['Time spent sending', duration],
  rxAirTimeSecs: ['Time spent receiving', duration],
  lastRssi: ['Last signal strength', (n) => `${n} dBm`],
  lastSnr: ['Last signal to noise', (n) => `${n} dB`],
  noiseFloor: ['Background noise', (n) => `${n} dBm`],
  posted: ['Messages posted', count],
  postPushes: ['Messages delivered', count],
  errEvents: ['Error flags', (n) => (n ? `Code ${n}` : 'None')],
};
/** A status answer as rows, in the order above. The role is already in the node's heading. */
export function statusReadings(s: Record<string, unknown>): Reading[] {
  const known = Object.entries(status)
    .filter(([key]) => typeof s[key] === 'number')
    .map(([key, [label, format = String]]) => ({ label, value: format(s[key] as number) }));
  const others = Object.keys(s).filter((key) => key !== 'role' && !(key in status));
  return [...known, ...others.map((key) => ({ label: key, value: String(s[key]) }))];
}
