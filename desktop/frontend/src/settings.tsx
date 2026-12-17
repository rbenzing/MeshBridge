import React, { useState, useRef } from 'react';
import {
  api,
  save,
  ask,
  openBackup,
  notRestorable,
  repeatOrderWarning,
  Protocol,
  State,
  Core,
  ContactAdmin,
  RestorePreview,
} from './api';
import { Run, Field, Check, Records, Item, Status } from './ui';
import { CoreAdmin, RemoteAdmin } from './meshcore';
import { MtBackupPanel } from './meshtastic';
import { Configuration } from './config/Configuration';
import { MeshcoreConfiguration } from './config/MeshcoreConfiguration';
import { meshtasticModel } from './config/model';
import { settingsWritten } from './state/writes';

type Props = { radio: string; run: Run; busy: boolean };

/** Local radio administration. Every write needs a fresh read, a native confirmation and verified readback. */
export function SettingsView({ radio, state, protocol, run, busy }: Props & { state?: State; protocol: Protocol }) {
  const ready = !!state?.ready && protocol !== 'raw';
  const core = protocol === 'meshcore' ? state?.meshcore : undefined;
  const lastCore = useRef<Core>();
  if (protocol !== 'meshcore') lastCore.current = undefined;
  else if (ready && core) lastCore.current = core;
  const meshtasticSeen = useRef(false);
  if (protocol !== 'meshtastic') meshtasticSeen.current = false;
  else if (ready) meshtasticSeen.current = true;
  return (
    <>
      {/* Meshtastic stays mounted while a rebooting write waits for the radio to come back (not ready meanwhile). */}
      {protocol === 'meshtastic' && state && (ready || state.connected || meshtasticSeen.current) ? (
        <MeshtasticSettings radio={radio} />
      ) : lastCore.current ? (
        <CoreSettings radio={radio} core={lastCore.current} ready={ready} run={run} busy={busy} />
      ) : (
        <section>
          <h2>Radio settings</h2>
          <p>Connect and synchronize a Meshtastic or MeshCore radio to read or change its settings.</p>
        </section>
      )}
      <ReportPanel radio={radio} ready={ready} run={run} busy={busy} />
      {protocol === 'meshcore' && (
        <BackupPanel
          key={radio + protocol + String(ready)}
          radio={radio}
          ready={ready}
          maxChannels={core?.device.maxChannels}
          run={run}
          busy={busy}
        />
      )}
    </>
  );
}

function ReportPanel({ radio, ready, run, busy }: Props & { ready: boolean }) {
  const [status, setStatus] = useState('');
  return (
    <section aria-labelledby="report-title">
      <h2 id="report-title">Configuration report</h2>
      <p>Exports the settings reported by the connected radio with secrets redacted.</p>
      <button
        disabled={busy || !ready}
        onClick={() =>
          run(async () => {
            setStatus('');
            const v = await api('settings/report', radio);
            setStatus(
              (await save('settings', JSON.stringify(v, null, 2)))
                ? 'Configuration report exported'
                : 'Export cancelled',
            );
          })
        }
      >
        Export reported settings (redacted)
      </button>
      <Status>{status}</Status>
    </section>
  );
}

/** Meshtastic: the Configuration page (tabs, drafts, review) and the full backup beneath it. */
function MeshtasticSettings({ radio }: { radio: string }) {
  return (
    <>
      <Configuration key={'mt-config' + radio} radio={radio} model={meshtasticModel} />
      <MtBackupPanel key={'mt-backup' + radio} radio={radio} />
    </>
  );
}

/**
 * MeshCore: the Configuration page, then the panels that act on the radio instead of setting it up. The page stays
 * when the connection ends, so a write that was cut off can still say what happened; `core` is then the last read.
 */
function CoreSettings({ radio, core, ready, run, busy }: Props & { core: Core; ready: boolean }) {
  const id = radio + core.self.key;
  return (
    <>
      <MeshcoreConfiguration key={'mc-config' + id} radio={radio} core={core} />
      {ready && (
        <>
          <ContactAdminPanel key={'contacts' + id} radio={radio} core={core} run={run} busy={busy} />
          <CoreAdmin key={'admin' + id} radio={radio} core={core} run={run} busy={busy} />
          <RemoteAdmin key={'remote' + id} radio={radio} core={core} />
        </>
      )}
    </>
  );
}

function ContactAdminPanel({ radio, core, run, busy }: Props & { core: Core }) {
  const [data, setData] = useState<ContactAdmin>();
  const valid = data?.identity === core.self.key;
  function action(kind?: 'approve' | 'dismiss' | 'remove', key?: string, revision = '') {
    const identity = data?.identity;
    if (kind && !valid) return;
    run(async () => {
      if (kind && !(await ask(`${kind} contact ${key}?`))) return;
      setData(undefined);
      setData(
        kind
          ? await api<ContactAdmin>('meshcore/contacts/set', radio, {
              action: kind,
              key,
              revision,
              identity,
              confirm: true,
            })
          : await api<ContactAdmin>('meshcore/contacts', radio),
      );
    });
  }
  return (
    <section aria-labelledby="contacts-title">
      <h2 id="contacts-title">Contact administration</h2>
      <button disabled={busy} onClick={() => action()}>
        Refresh saved and pending contacts
      </button>
      <p className="muted">
        Pending advertisements are not verified identities. Review the full public key before approval. Dismiss removes
        only the local pending entry.
      </p>
      {valid && data && (
        <>
          <h3>Pending</h3>
          <Records label="Pending contacts" empty="No pending contacts">
            {(data.pending ?? []).map((p) => (
              <Item
                key={p.contact.key}
                actions={
                  <>
                    <button disabled={busy} onClick={() => action('approve', p.contact.key, p.revision)}>
                      Approve
                    </button>
                    <button disabled={busy} onClick={() => action('dismiss', p.contact.key, p.revision)}>
                      Dismiss
                    </button>
                  </>
                }
              >
                <p>
                  {p.contact.name} · {p.contact.key}
                </p>
              </Item>
            ))}
          </Records>
          <h3>Saved</h3>
          <Records label="Saved contacts" empty="No saved contacts">
            {(data.saved ?? []).map((c) => (
              <Item
                key={c.key}
                actions={
                  <button disabled={busy} onClick={() => action('remove', c.key)}>
                    Remove
                  </button>
                }
              >
                <p>
                  {c.name} · {c.key}
                </p>
              </Item>
            ))}
          </Records>
        </>
      )}
    </section>
  );
}

const restorePrompt = (section: string) =>
  `Restore ${section} to this radio? This may replace a channel key or delete an empty-backed slot, restart the radio, or change location sharing. For RF changes confirm the settings are authorized for your location and board/antenna. Reconnect after modem changes.`;

/** MeshCore encrypted local settings backup (Meshtastic uses the full backup in meshtastic.tsx). */
function BackupPanel({ radio, ready, maxChannels, run, busy }: Props & { ready: boolean; maxChannels?: number }) {
  const [password, setPassword] = useState(''),
    [channel, setChannel] = useState(''),
    [allChannels, setAllChannels] = useState(false),
    [bundle, setBundle] = useState(''),
    [preview, setPreview] = useState<RestorePreview>(),
    [status, setStatus] = useState('');
  const core = maxChannels !== undefined && maxChannels > 0;
  function passphrase() {
    const n = new TextEncoder().encode(password).length;
    if (n < 16 || n > 1024) throw Error('Use a passphrase of 16–1024 bytes');
    return password;
  }
  function create() {
    run(async () => {
      const body: { passphrase: string; channel?: number; allChannels?: boolean } = { passphrase: passphrase() };
      if (core && allChannels) {
        if (
          !(await ask('Include every channel secret in the encrypted backup? Keep the file and passphrase separate.'))
        )
          return;
        body.allChannels = true;
      } else if (core && channel !== '') {
        const n = Number(channel);
        if (!Number.isInteger(n) || n < 0 || n >= maxChannels! || n >= 64) throw Error('Invalid channel slot');
        if (!(await ask('Include this channel secret in the encrypted backup? Keep the file and passphrase separate.')))
          return;
        body.channel = n;
      }
      const v = await api('settings/backup', radio, body);
      if (await save('settings-backup', JSON.stringify(v, null, 2))) {
        setPassword('');
        setStatus('Encrypted backup exported');
      } else setStatus('Export cancelled');
    });
  }
  function load() {
    run(async () => {
      setPreview(undefined);
      setStatus('');
      const b = await openBackup();
      setBundle(b);
      setStatus(b ? 'Encrypted backup loaded. Enter its passphrase and preview.' : 'No backup selected');
    });
  }
  function previewRestore() {
    setPreview(undefined);
    run(async () => {
      const v = await api<RestorePreview>('settings/restore', radio, { bundle, passphrase: passphrase() });
      setPreview(v);
      setStatus(v.sections.length ? 'Review differences before restoring.' : 'Supported settings already match.');
    });
  }
  function apply(section: string) {
    const old = preview;
    if (!old) return;
    run(async () => {
      if (!(await ask(restorePrompt(section)))) return;
      setPreview(undefined);
      const v = await api<RestorePreview>('settings/restore', radio, {
        bundle,
        passphrase: passphrase(),
        revision: old.revision,
        section,
        confirm: true,
      });
      settingsWritten(radio);
      setStatus(`Verified ${v.applied}. Preview again before another restore.`);
    });
  }
  return (
    <section aria-labelledby="backup-title">
      <h2 id="backup-title">Encrypted local settings backup</h2>
      <p>
        Backs up supported display or MeshCore name, position, privacy policy, RF, tuning, auto-add, client repeat, path
        hash mode and custom variables (as the companion version allows), and optional selected or all channels with
        their secrets. Not a full radio image. Use the same radio and keep your passphrase safe.
      </p>
      <div className="toolbar">
        <Field label="Backup passphrase (16–1024 bytes)">
          <input
            type="password"
            autoComplete="new-password"
            maxLength={1024}
            value={password}
            disabled={busy || !ready}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        {core && (
          <Field label="Include MeshCore channel slot (optional; blank = exclude)">
            <input
              type="number"
              min={0}
              max={Math.min(63, maxChannels! - 1)}
              step={1}
              placeholder="No channel"
              value={channel}
              disabled={busy || !ready || allChannels}
              onChange={(e) => setChannel(e.target.value)}
            />
          </Field>
        )}
        {core && (
          <Check
            label="Include all channel slots and secrets"
            value={allChannels}
            onChange={setAllChannels}
            disabled={busy || !ready}
          />
        )}
        <button disabled={busy || !ready} onClick={create}>
          Export encrypted backup
        </button>
      </div>
      <div className="toolbar">
        <button disabled={busy || !ready} onClick={load}>
          Open encrypted backup…
        </button>
        <button disabled={busy || !ready || !bundle} onClick={previewRestore}>
          Preview restore
        </button>
      </div>
      {preview && (
        <>
          <pre tabIndex={0} role="region" aria-label="Restore differences">
            {JSON.stringify(
              {
                current: preview.current,
                desired: preview.desired,
                channelKeyChanged: !!preview.channelKeyChanged,
                changedKeySlots: preview.changedKeySlots,
              },
              null,
              2,
            )}
          </pre>
          <h3>Restorable sections that differ</h3>
          {preview.sections.length ? (
            <div className="toolbar">
              {preview.sections.map((section) => (
                <button key={section} disabled={busy || !ready} onClick={() => apply(section)}>
                  Restore {section}
                </button>
              ))}
            </div>
          ) : (
            <p>None: the supported settings already match.</p>
          )}
          {
            <p className="muted">
              Restore order: {repeatOrderWarning} Restore each section separately and preview again in between.
            </p>
          }
        </>
      )}
      {
        <details>
          <summary>Not restorable from a backup</summary>
          <Records label="Settings that are not restorable">
            {notRestorable.map(([what, why]) => (
              <Item key={what}>
                {what}: {why}
              </Item>
            ))}
          </Records>
        </details>
      }
      <Status>{status}</Status>
    </section>
  );
}
