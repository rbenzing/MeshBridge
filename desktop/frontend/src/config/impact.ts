import type { MtPlan } from '../bridge/types.ts';

// Static impact texts shown before radio writes, moved unchanged from src/api.ts
// (docs/ux/05-modes-onboarding-config.md §3.5; the review dialog uses them as impact callouts).

/** Shown before any setting marked strandRisk (e.g. radio, tx): the node is reachable only over RF. */
export const strandRiskWarning = (name: string, node: string) =>
  `STRAND RISK: changing ${name} on ${node} can make the node unreachable. It is reachable only over RF; if the new value does not match the mesh, nobody may be able to reach it again without physical access. Continue only if you can recover it.`;
/** Static from docs/SETTINGS-BACKUP.md "These settings are not restorable". */
export const notRestorable: [string, string][] = [
  ['Allowed repeat frequencies', 'Read-only firmware build constants'],
  ['Diagnostics and statistics', 'Read-only measurements'],
  ['Contacts and pending adverts', 'Managed through the verified pending-advert review'],
  ['Advert transmission, path reset, contact share and export', 'Actions, not settings'],
  ['Local CLI-only settings', 'The local CLI is excluded (it exposes Wi-Fi and BLE secrets)'],
  ['BLE PIN, private key and flood-scope keys', 'Secrets that MeshBridge never reads or stores'],
  [
    'Remote repeater or room-server settings',
    'They belong to another node and require its password, which is never stored',
  ],
  ['Settings below their minimum protocol version', 'They cannot be verified by readback, so they are not backed up'],
  ['Custom variables the firmware no longer reports', 'Shown in the preview but cannot be restored'],
];
export function rebootPrompt(p: MtPlan, what: string) {
  return `${what} REBOOTS the radio: ${p.reason}.${p.rebootFields?.length ? ` Reboot fields: ${p.rebootFields.join(', ')}.` : ''} MeshBridge sends begin/set/commit; the radio restarts, Bluetooth drops${p.bluetoothDropOnSet ? ' (this section also turns Bluetooth off when set)' : ''}, and the change is verified only after the automatic reconnect.`;
}
export const advertWarning =
  'Adverts include this radio’s location unless location sharing is off in the privacy policy.';
export const repeatOrderWarning =
  'Client repeat can only be enabled on a frequency the firmware allows. When restoring a backup, restore rf-modem before enabling client-repeat; when disabling repeat, restore client-repeat first.';
