// What the connected radio says about itself, as rows.
import type { Diagnostics, Metrics } from '../../bridge/types.ts';
import { count, duration, statusReadings, type Reading } from '../format.ts';

/** A companion's own counters. They mean the same as a remote node's status, so they get the same words. */
export function companionReadings(d: Diagnostics): Reading[] {
  const { recv, sent, ...packets } = d.packets ?? {};
  const status = {
    batteryMV: d.batteryMV,
    uptimeSecs: d.core?.uptimeSecs,
    noiseFloor: d.radio?.noiseFloor,
    lastRssi: d.radio?.lastRssi,
    lastSnr: d.radio?.lastSnr,
    airTimeSecs: d.radio?.txAirSecs,
    rxAirTimeSecs: d.radio?.rxAirSecs,
    packetsRecv: recv,
    packetsSent: sent,
    ...packets,
    txQueueLen: d.core?.queueLen,
    errEvents: d.core?.errFlags,
  };
  const rows = statusReadings(Object.fromEntries(Object.entries(status).filter(([, v]) => v !== undefined)));
  if (d.storageUsedKB !== undefined && d.storageTotalKB !== undefined)
    rows.splice(1, 0, { label: 'Storage', value: `${count(d.storageUsedKB)} of ${count(d.storageTotalKB)} KB used` });
  return rows;
}

/** What a Meshtastic radio reports about itself now and then; above 100 % means it is not running on its battery. */
export function meshtasticReadings(m: Metrics): Reading[] {
  const rows: [string, number | undefined, (n: number) => string][] = [
    ['Battery', m.battery, (n) => (n > 100 ? 'External power' : `${n} %`)],
    ['Voltage', m.voltage, (n) => `${n.toFixed(2)} V`],
    ['Running for', m.uptime, duration],
    ['Channel in use', m.channelUtil, (n) => `${n.toFixed(1)} % of the time`],
    ['Time spent sending', m.airUtil, (n) => `${n.toFixed(1)} % of the last hour`],
  ];
  return rows.flatMap(([label, n, show]) => (n === undefined || n === null ? [] : [{ label, value: show(n) }]));
}
