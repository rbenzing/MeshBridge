// Creating and restoring encrypted settings backups. The two firmwares have their own routes and options; the
// Maintenance page sees one shape.
import { api } from '../../bridge/api.ts';
import { coreOutcome, plainCoreRefusal, writeOutcome, type WriteOutcome } from '../../bridge/errors.ts';
import type { MtRestorePreview, MtSectionInfo, RestorePreview } from '../../bridge/types.ts';
import { coreRequest } from '../../config/model.ts';
import { utf8Bytes } from '../../config/validate.ts';
import { meshcoreRestore, meshtasticRestore, type RestorePlan, type RestoreSection } from './restore.ts';

type Opened = { bundle: string; passphrase: string };
export type BackupModel = {
  /** Returns the encrypted file's content. `options` are the firmware's own. */
  create: (passphrase: string, options: Record<string, unknown>) => Promise<unknown>;
  /** What the backup would change on the connected radio. */
  preview: (b: Opened) => Promise<RestorePlan>;
  /** Restores one section; resolves only after the radio confirmed it. */
  restore: (b: Opened, plan: RestorePlan, s: RestoreSection) => Promise<unknown>;
  outcome: (message: string) => WriteOutcome;
};

export const meshtasticBackup = (radio: string): BackupModel => ({
  create: (passphrase, options) => api('meshtastic/backup', radio, { passphrase, ...options }),
  preview: async (b) => {
    const preview = await api<MtRestorePreview>('meshtastic/restore', radio, b);
    return meshtasticRestore(preview, await api<MtSectionInfo[]>('meshtastic/sections', radio));
  },
  restore: (b, plan, s) =>
    api('meshtastic/restore', radio, {
      ...b,
      section: s.id,
      revision: plan.revision,
      confirm: true,
      confirmReboot: s.restarts,
      allowSecrets: s.secrets.length > 0,
    }),
  outcome: writeOutcome,
});

export const meshcoreBackup = (radio: string): BackupModel => {
  const request = coreRequest(radio);
  return {
    create: (passphrase, options) => request('settings/backup', { passphrase, ...options }),
    preview: async (b) => meshcoreRestore(await request<RestorePreview>('settings/restore', b)),
    restore: (b, plan, s) =>
      request('settings/restore', { ...b, section: s.id, revision: plan.revision, confirm: true }),
    outcome: coreOutcome,
  };
};

/** Why a passphrase cannot be used; the server accepts 16–1024 bytes. */
export function passphraseProblem(passphrase: string): string | undefined {
  const n = utf8Bytes(passphrase);
  return n < 16
    ? 'Enter a passphrase of at least 16 characters.'
    : n > 1024
      ? 'This passphrase is too long.'
      : undefined;
}

/** Fragments of the backend's texts (internal/vault, internal/radios, desktop/native.go) with what they mean for the person. */
export const backupProblems: [fragment: string, plain: string][] = [
  ['settings backup authentication failed', 'The passphrase is wrong, or the file is damaged.'],
  ['invalid backup file', 'This file is not a MeshBridge settings backup.'],
  ['invalid settings bundle', 'This file is not a MeshBridge settings backup.'],
  ['settings bundle too large', 'This file is not a MeshBridge settings backup.'],
  ['settings backup format', 'This backup was made for the other firmware or by another version of MeshBridge.'],
  ['differs or is unsupported', 'The channels of this radio do not match the backup.'],
  [
    'firmware differs',
    'This backup was made on another radio or with another firmware version, so it does not fit here.',
  ],
  ['restore preview expired', 'The settings of the radio changed after the differences were read. Show them again.'],
  ['connect and synchronize', 'Connect the radio first.'],
];
export function plainBackup(e: string): string {
  return backupProblems.find(([fragment]) => e.includes(fragment))?.[1] ?? plainCoreRefusal(withoutWrapper(e));
}
/** The server puts this in front of every failed MeshCore restore, also when nothing was sent. */
const withoutWrapper = (e: string) => e.replace(/^restore not verified; read live settings before retrying: /, '');
