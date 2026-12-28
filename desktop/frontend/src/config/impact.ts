// Texts about what an action on a radio leads to (docs/ux/05-modes-onboarding-config.md §3.5).

/** Static from docs/SETTINGS-BACKUP.md "These settings are not restorable". */
export const notRestorable: [string, string][] = [
  ['Allowed repeat frequencies', 'Fixed by the firmware.'],
  ['Measurements and counters', 'They are readings, not settings.'],
  ['Contacts', 'You approve and remove them on the Nodes & map page.'],
  ['Bluetooth PIN and private key', 'MeshBridge never reads or stores them.'],
  ['Settings of repeaters and room servers', 'They belong to another node and need its password.'],
  ['Settings your firmware is too old for', 'They could not be checked after a restore.'],
  ['Custom variables the firmware no longer has', 'There is nothing left to restore them to.'],
];
export const advertWarning =
  'It includes this radio’s position unless location sharing is off (Configuration, Privacy & contacts).';
