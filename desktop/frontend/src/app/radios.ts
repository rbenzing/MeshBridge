// How a radio session is described in the switcher, breadcrumb and status bar (docs/ux/03 §4.1).
import type { Radio } from '../bridge/types.ts';
import { nativeBLE } from '../bridge/types.ts';
import type { DotState } from '../ui/StatusDot.tsx';

/** Connection state for the status dot: retrying wins over a stale connected flag, and an error shows only when idle. */
export function radioStatus(r: Radio | undefined): DotState {
  if (!r) return 'disconnected';
  if (r.retrying) return 'reconnecting';
  if (r.connected) return r.ready || r.spec.protocol === 'raw' ? 'connected' : 'synchronizing';
  return r.lastError ? 'error' : 'disconnected';
}

const firmware = { raw: 'Raw console', meshtastic: 'Meshtastic', meshcore: 'MeshCore' } as const;

/** The transport as a user names it: "USB COM5", "TCP 192.0.2.1:4403", "Bluetooth", "Simulator". */
export function transportLabel(spec: Radio['spec']): string {
  const address = spec.address.trim();
  switch (spec.kind) {
    case 'serial':
      return address ? `USB ${address}` : 'USB';
    case 'tcp':
      return address ? `TCP ${address}` : 'TCP';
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
  return `${firmware[r.spec.protocol] ?? r.spec.protocol} · ${transportLabel(r.spec)}`;
}
