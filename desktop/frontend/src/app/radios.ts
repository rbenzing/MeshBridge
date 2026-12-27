// How a radio session is described in the switcher, breadcrumb and status bar (docs/ux/03 §4.1).
import type { Protocol, Radio } from '../bridge/types.ts';
import { nativeBLE } from '../bridge/types.ts';
import type { DotState } from '../ui/StatusDot.tsx';

/** Connection state for the status dot: retrying wins over a stale connected flag, and an error shows only when idle. */
export function radioStatus(r: Radio | undefined): DotState {
  if (!r) return 'disconnected';
  if (r.retrying) return 'reconnecting';
  if (r.connected) return r.ready || r.spec.protocol === 'raw' ? 'connected' : 'synchronizing';
  return r.lastError ? 'error' : 'disconnected';
}

const words: Record<DotState, string> = {
  connected: 'Connected',
  synchronizing: 'Synchronizing',
  reconnecting: 'Reconnecting',
  disconnected: 'Not connected',
  error: 'Connection failed',
};
/** The state of a radio where there is room for words. */
export const statusText = (r: Radio) => (r.asleep ? 'Asleep' : words[radioStatus(r)]);

const firmware = { raw: 'Raw console', meshtastic: 'Meshtastic', meshcore: 'MeshCore' } as const;
export const firmwareLabel = (protocol: Protocol) => firmware[protocol] ?? protocol;

/** The transport as a user names it: "USB COM5", "Network 192.0.2.1:4403", "Bluetooth", "Simulator". */
export function transportLabel(spec: Radio['spec']): string {
  const address = spec.address.trim();
  switch (spec.kind) {
    case 'serial':
      return address ? `USB ${address}` : 'USB';
    case 'tcp':
      return address ? `Network ${address}` : 'Network';
    case nativeBLE:
    case 'ble':
      return 'Bluetooth';
    case 'simulator':
      return 'Simulator';
    default:
      return spec.kind;
  }
}

/** Second line of the switcher: "<Firmware> · <transport>" while connected or reconnecting, otherwise "Not connected". */
export function radioSummary(r: Radio | undefined): string {
  if (!r || !(r.connected || r.retrying)) return 'Not connected';
  return `${firmwareLabel(r.spec.protocol)} · ${transportLabel(r.spec)}`;
}
