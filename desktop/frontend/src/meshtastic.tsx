import React, { useState, useEffect } from 'react';
import {
  api,
  save,
  ask,
  openBackup,
  isUnverified,
  rebootPrompt,
  MtPlan,
  MtRestorePreview,
  MtRestoreSection,
} from './api';
import { settingsWritten } from './state/writes';
import { Run, Field, Check, Records, Item, Status, useLongOp } from './ui';

type Props = { radio: string; run: Run; busy: boolean };
const show = (v: unknown) =>
  v === null || v === undefined ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v);
const remoteTimeout = 160;

/** Progress and result area of a long settings write; "written, unverified" is a distinct warning, never success. */
function WriteOutcome({ op, status }: { op: ReturnType<typeof useLongOp>; status: string }) {
  return (
    <>
      {op.pending && (
        <>
          <progress
            max={remoteTimeout}
            value={Math.min(op.elapsed, remoteTimeout)}
            aria-label="Settings write progress"
          />
          <Status>{`${op.pending.label}… ${op.elapsed} s (a rebooting write waits for the radio to restart and reconnect; up to ${remoteTimeout} s)`}</Status>
        </>
      )}
      {!op.pending && <Status>{status}</Status>}
      {op.error &&
        (isUnverified(op.error) ? (
          <div className="warning" role="alert">
            <strong>Written, unverified</strong>
            <p>{op.error}</p>
            <p>
              The radio may or may not have applied the change. Nothing was retried. Read the section again before any
              further change.
            </p>
          </div>
        ) : (
          <p className="error" role="alert">
            {op.error}
          </p>
        ))}
    </>
  );
}

const restorePlanText = (p?: MtPlan) =>
  p ? (p.reboot ? `reboots (${p.reason})` : `direct, no reboot (${p.reason})`) : 'no plan';

/** Full encrypted Meshtastic settings backup and per-section restore. */
export function MtBackupPanel({ radio }: { radio: string }) {
  const [password, setPassword] = useState(''),
    [includeSecrets, setIncludeSecrets] = useState(false),
    [bundle, setBundle] = useState(''),
    [preview, setPreview] = useState<MtRestorePreview>(),
    [status, setStatus] = useState('');
  const op = useLongOp({ radio });
  const busy = !!op.pending;
  function passphrase() {
    const n = new TextEncoder().encode(password).length;
    if (n < 16 || n > 1024) throw Error('Use a passphrase of 16–1024 bytes');
    return password;
  }
  const create = () =>
    void op.start('Creating backup', async () => {
      const pass = passphrase();
      if (
        includeSecrets &&
        !(await ask(
          'Include channel keys, Wi-Fi and MQTT passwords and the Bluetooth PIN in the encrypted backup? Keep the file and passphrase separate.',
        ))
      )
        return;
      const v = await api('meshtastic/backup', radio, { passphrase: pass, includeSecrets });
      if (await save('settings-backup', JSON.stringify(v, null, 2))) {
        setPassword('');
        setStatus('Full Meshtastic backup exported');
      } else setStatus('Export cancelled');
    });
  const load = () =>
    void op.start('Opening backup', async () => {
      setPreview(undefined);
      const b = await openBackup();
      setBundle(b);
      setStatus(b ? 'Backup loaded. Enter its passphrase and preview.' : 'No backup selected');
    });
  const doPreview = () =>
    void op.start('Previewing restore', async () => {
      setPreview(undefined);
      const v = await api<MtRestorePreview>('meshtastic/restore', radio, { bundle, passphrase: passphrase() });
      setPreview(v);
      setStatus(
        (v.sections ?? []).some((s) => (s.changes ?? []).length || (s.secretChanges ?? []).length)
          ? 'Review the differences, then restore one section at a time.'
          : 'Restorable settings already match.',
      );
    });
  const apply = (s: MtRestoreSection) => {
    const old = preview;
    if (!old) return;
    void op.start('Restoring ' + s.section, async () => {
      const prompt = s.plan?.reboot
        ? `${rebootPrompt(s.plan, `Restoring ${s.section}`)} Continue?`
        : `Restore ${s.section}? ${s.plan?.reason ?? ''}; no reboot.`;
      if (!(await ask(prompt))) return;
      setPreview(undefined);
      const v = await api<MtRestorePreview>('meshtastic/restore', radio, {
        bundle,
        passphrase: passphrase(),
        section: s.section,
        revision: old.revision,
        confirm: true,
        confirmReboot: !!s.plan?.reboot,
        allowSecrets: old.secrets && !!s.secretChanges?.length,
      });
      settingsWritten(radio);
      setStatus(
        `Verified ${v.applied}${v.result?.rebooted ? ' after reboot and reconnect' : ''}. Preview again before another restore.`,
      );
    });
  };
  const changed = (preview?.sections ?? []).filter((s) => (s.changes ?? []).length || (s.secretChanges ?? []).length);
  const skipped = (preview?.sections ?? []).filter((s) => (s.skipped ?? []).length);
  return (
    <section aria-labelledby="mt-backup-title">
      <h2 id="mt-backup-title">Full Meshtastic settings backup</h2>
      <p className="muted">
        Encrypted backup of every readable section. Secrets are excluded unless you opt in. Restore is per section,
        planned like any write; rebooting sections ask for reboot confirmation.
      </p>
      <div className="toolbar">
        <Field label="Full backup passphrase (16–1024 bytes)">
          <input
            type="password"
            autoComplete="new-password"
            maxLength={1024}
            value={password}
            disabled={busy}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Check
          label="Include secrets in the full backup"
          value={includeSecrets}
          disabled={busy}
          onChange={setIncludeSecrets}
        />
        <button disabled={busy} onClick={create}>
          Export full backup
        </button>
      </div>
      <div className="toolbar">
        <button disabled={busy} onClick={load}>
          Open full backup…
        </button>
        <button disabled={busy || !bundle} onClick={doPreview}>
          Preview full restore
        </button>
      </div>
      {preview && (
        <>
          <p>
            Backup of {preview.model} {preview.firmware} · secrets {preview.secrets ? 'included' : 'not included'}
          </p>
          <h3>Sections that differ</h3>
          {changed.length ? (
            changed.map((s) => (
              <div className="record" key={s.section}>
                <strong>{s.section}</strong> · {restorePlanText(s.plan)}
                <ul>
                  {(s.changes ?? []).map((c) => (
                    <li key={c.path}>
                      {c.path}: {show(c.current)} → {show(c.desired)}
                    </li>
                  ))}
                  {(s.secretChanges ?? []).map((p) => (
                    <li key={p}>{p}: secret differs (value not shown)</li>
                  ))}
                </ul>
                <button disabled={busy} onClick={() => apply(s)}>{`Restore ${s.section}`}</button>
              </div>
            ))
          ) : (
            <p>None.</p>
          )}
          {skipped.length > 0 && (
            <>
              <h3>Skipped fields</h3>
              <Records label="Skipped fields">
                {skipped.flatMap((s) =>
                  (s.skipped ?? []).map((k) => (
                    <Item key={s.section + k.path}>
                      {s.section} · {k.path}: {k.reason}
                    </Item>
                  )),
                )}
              </Records>
            </>
          )}
          {(preview.unsupported ?? []).length > 0 && (
            <p className="muted">Not restorable sections: {(preview.unsupported ?? []).map((u) => u.id).join(', ')}</p>
          )}
        </>
      )}
      <WriteOutcome op={op} status={status} />
    </section>
  );
}
