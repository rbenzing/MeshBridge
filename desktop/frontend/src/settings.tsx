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
  CoreChannel,
  DeviceSettings,
  DevicePolicy,
  RFSettings,
  ContactAdmin,
  RestorePreview,
} from './api';
import { Run, Field, Check, Records, Item, Status } from './ui';
import { CoreAdmin, RemoteAdmin } from './meshcore';
import { MtBackupPanel } from './meshtastic';
import { MeshtasticConfiguration } from './config/MeshtasticConfiguration';

type Props = { radio: string; run: Run; busy: boolean };

/** Local radio administration. Every write needs a fresh read, a native confirmation and verified readback. */
export function SettingsView({ radio, state, protocol, run, busy }: Props & { state?: State; protocol: Protocol }) {
  const ready = !!state?.ready && protocol !== 'raw';
  const core = protocol === 'meshcore' ? state?.meshcore : undefined;
  const meshtasticSeen = useRef(false);
  if (protocol !== 'meshtastic') meshtasticSeen.current = false;
  else if (ready) meshtasticSeen.current = true;
  return (
    <>
      {/* Meshtastic stays mounted while a rebooting write waits for the radio to come back (not ready meanwhile). */}
      {protocol === 'meshtastic' && state && (ready || state.connected || meshtasticSeen.current) ? (
        <MeshtasticSettings radio={radio} />
      ) : ready && core ? (
        <CoreSettings radio={radio} core={core} run={run} busy={busy} />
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
      <MeshtasticConfiguration key={'mt-config' + radio} radio={radio} />
      <MtBackupPanel key={'mt-backup' + radio} radio={radio} />
    </>
  );
}

function CoreSettings({ radio, core, run, busy }: Props & { core: Core }) {
  return (
    <>
      <DevicePanel key={'device' + radio + core.self.key} radio={radio} core={core} run={run} busy={busy} />
      <ContactAdminPanel key={'contacts' + radio + core.self.key} radio={radio} core={core} run={run} busy={busy} />
      <ChannelSettings key={'channels' + radio + core.self.key} radio={radio} core={core} run={run} busy={busy} />
      <CoreAdmin key={'admin' + radio + core.self.key} radio={radio} core={core} run={run} busy={busy} />
      <RemoteAdmin key={'remote' + radio + core.self.key} radio={radio} core={core} />
    </>
  );
}

type DeviceMode = 'read' | 'name' | 'clock' | 'position' | 'policy' | 'rf' | 'power';
const devicePrompts: Record<Exclude<DeviceMode, 'read'>, string> = {
  name: 'Rename this radio?',
  clock: 'Set the radio clock to this computer’s time?',
  position: 'Set coordinates which may be shared in future radio advertisements?',
  policy: 'Change contact, telemetry and advertised-location policy? Other radios may receive location or telemetry.',
  rf: 'Confirm these RF settings are authorized for your location, board and antenna. Modem changes require reconnect.',
  power:
    'Confirm these RF settings are authorized for your location, board and antenna. Power changes are verified by readback.',
};
const telemetryOptions = ['Deny', 'Contact flags', 'Allow all'];

function policySupported(p: DevicePolicy | undefined, version: number) {
  return (
    !!p &&
    p.manualContacts <= 1 &&
    (version < 5 ||
      (p.location <= 1 && (p.telemetry & 240) === 0 && (p.telemetry & 3) <= 2 && ((p.telemetry >> 2) & 3) <= 2)) &&
    (version < 7 || p.multiAck <= 1)
  );
}

function DevicePanel({ radio, core, run, busy }: Props & { core: Core }) {
  const [data, setData] = useState<DeviceSettings>(),
    [name, setName] = useState(''),
    [lat, setLat] = useState(''),
    [lon, setLon] = useState(''),
    [policy, setPolicy] = useState<DevicePolicy>(),
    [rf, setRF] = useState<RFSettings>();
  const valid = data?.self.key === core.self.key;
  const version = core.device.version;
  const supported = policySupported(data?.self.policy, version);
  function act(mode: DeviceMode) {
    const old = data;
    if (mode !== 'read' && (!old || !valid)) return;
    run(async () => {
      if (mode !== 'read' && !(await ask(devicePrompts[mode]))) return;
      setData(undefined);
      const v =
        mode === 'read'
          ? await api<DeviceSettings>('meshcore/device', radio)
          : await api<DeviceSettings>('meshcore/device/set', radio, {
              identity: old!.self.key,
              expectedName: old!.self.name,
              name: mode === 'name' ? name : '',
              syncClock: mode === 'clock',
              confirm: true,
              ...(mode === 'position'
                ? {
                    position: { latE6: Math.round(Number(lat) * 1e6), lonE6: Math.round(Number(lon) * 1e6) },
                    expectedPosition: old!.position,
                  }
                : {}),
              ...(mode === 'policy' ? { policy, expectedPolicy: old!.self.policy } : {}),
              ...(mode === 'rf'
                ? { rf: { ...rf, power: old!.rf.power }, expectedRF: old!.rf }
                : mode === 'power'
                  ? { rf: { ...old!.rf, power: rf!.power }, expectedRF: old!.rf }
                  : {}),
            });
      setData(v);
      setRF(v.rf);
      setPolicy(v.self.policy);
      setName(v.self.name);
      setLat(String(v.position.latE6 / 1e6));
      setLon(String(v.position.lonE6 / 1e6));
    });
  }
  const off = busy || !valid;
  return (
    <section aria-labelledby="device-title">
      <h2 id="device-title">Device administration</h2>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          act('name');
        }}
      >
        <button type="button" disabled={busy} onClick={() => act('read')}>
          Read device
        </button>
        <Field label="Advertised name">
          <input value={name} maxLength={31} required disabled={off} onChange={(e) => setName(e.target.value)} />
        </Field>
        <button disabled={off}>Rename and verify</button>
        <button type="button" disabled={off} onClick={() => act('clock')}>
          Sync clock
        </button>
      </form>
      <Status>
        {data ? `${data.self.name} · radio clock ${new Date(data.clock * 1000).toISOString()}` : 'Read device first.'}
      </Status>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          act('position');
        }}
      >
        <Field label="Advertised latitude">
          <input
            type="number"
            min={-90}
            max={90}
            step={0.000001}
            value={lat}
            required
            disabled={off}
            onChange={(e) => setLat(e.target.value)}
          />
        </Field>
        <Field label="Advertised longitude">
          <input
            type="number"
            min={-180}
            max={180}
            step={0.000001}
            value={lon}
            required
            disabled={off}
            onChange={(e) => setLon(e.target.value)}
          />
        </Field>
        <button disabled={off}>Set advertised position</button>
      </form>
      <p className="muted">
        Coordinates may be shared in future radio advertisements; there is no automatic location lookup.
      </p>
      <h3>Local RF settings</h3>
      <p className="muted">
        Use only settings authorized for your location and board/antenna. Changing modem settings may disconnect you
        from your mesh; reconnect to rebuild the network proof. Hardware limits and legal compliance are not inferred
        from the radio.
      </p>
      {rf && (
        <>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              act('rf');
            }}
          >
            <fieldset disabled={off}>
              <legend>Modem</legend>
              <Field label="Frequency (kHz)">
                <input
                  type="number"
                  min={1}
                  step={1}
                  required
                  value={rf.frequencyKHz}
                  onChange={(e) => setRF({ ...rf, frequencyKHz: Number(e.target.value) })}
                />
              </Field>
              <Field label="Bandwidth (Hz)">
                <select value={rf.bandwidthHz} onChange={(e) => setRF({ ...rf, bandwidthHz: Number(e.target.value) })}>
                  {[62500, 125000, 250000, 500000].map((v) => (
                    <option key={v} value={v}>
                      {v}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Spreading factor">
                <input
                  type="number"
                  min={7}
                  max={12}
                  required
                  value={rf.sf}
                  onChange={(e) => setRF({ ...rf, sf: Number(e.target.value) })}
                />
              </Field>
              <Field label="Coding rate">
                <input
                  type="number"
                  min={5}
                  max={8}
                  required
                  value={rf.cr}
                  onChange={(e) => setRF({ ...rf, cr: Number(e.target.value) })}
                />
              </Field>
              <button>Apply modem and verify</button>
            </fieldset>
          </form>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              act('power');
            }}
          >
            <fieldset disabled={off}>
              <legend>Transmit power</legend>
              <Field label="TX power (dBm)">
                <input
                  type="number"
                  min={0}
                  max={22}
                  step={1}
                  required
                  value={rf.power}
                  onChange={(e) => setRF({ ...rf, power: Number(e.target.value) })}
                />
              </Field>
              <button>Apply power and verify</button>
            </fieldset>
          </form>
        </>
      )}
      <h3>Companion privacy and contact policy</h3>
      {policy && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            act('policy');
          }}
        >
          <fieldset disabled={off || !supported || version < 3}>
            <legend>Policy (firmware v{version})</legend>
            <Check
              label="Manually approve contacts"
              value={policy.manualContacts === 1}
              onChange={(v) => setPolicy({ ...policy, manualContacts: Number(v) })}
            />
            <fieldset disabled={version < 5}>
              <legend>Location and telemetry (v5+)</legend>
              <Check
                label="Share location in adverts (v5+)"
                value={policy.location === 1}
                onChange={(v) => setPolicy({ ...policy, location: Number(v) })}
              />
              <Field label="Base telemetry (v5+)">
                <select
                  value={policy.telemetry & 3}
                  onChange={(e) =>
                    setPolicy({ ...policy, telemetry: (policy.telemetry & ~3) | Number(e.target.value) })
                  }
                >
                  {telemetryOptions.map((v, i) => (
                    <option key={i} value={i}>
                      {v}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Location telemetry (v5+)">
                <select
                  value={(policy.telemetry >> 2) & 3}
                  onChange={(e) =>
                    setPolicy({ ...policy, telemetry: (policy.telemetry & ~12) | (Number(e.target.value) << 2) })
                  }
                >
                  {telemetryOptions.map((v, i) => (
                    <option key={i} value={i}>
                      {v}
                    </option>
                  ))}
                </select>
              </Field>
            </fieldset>
            <fieldset disabled={version < 7}>
              <legend>Acknowledgements (v7+)</legend>
              <Check
                label="Extra ACKs (v7+)"
                value={policy.multiAck === 1}
                onChange={(v) => setPolicy({ ...policy, multiAck: Number(v) })}
              />
            </fieldset>
            <button>Apply policy and verify</button>
          </fieldset>
        </form>
      )}
      <p className="muted">
        Read device first. Sharing location or allowing telemetry may disclose information to other radios. Use contact
        administration to approve received advertisements.
      </p>
    </section>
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

function ChannelSettings({ radio, core, run, busy }: Props & { core: Core }) {
  const [index, setIndex] = useState(1),
    [slot, setSlot] = useState<CoreChannel>(),
    [name, setName] = useState(''),
    [secret, setSecret] = useState(''),
    [result, setResult] = useState('');
  const max = core.device.maxChannels;
  const valid = !!slot && slot.index === index && core.ready;
  function apply(del: boolean) {
    const old = slot;
    if (!old || !valid) return;
    run(async () => {
      if (
        !(await ask(
          `Apply ${del ? 'deletion' : 'change'} to ${radio}, slot ${index}? Existing channel access may be lost.`,
        ))
      )
        return;
      const request = {
        identity: core.self.key,
        index,
        expectedName: old.name,
        revision: old.revision,
        name: del ? '' : name,
        secret: del ? '' : secret,
        delete: del,
        confirm: true,
      };
      setSecret('');
      setSlot(undefined);
      const v = await api<CoreChannel>('meshcore/channel/set', radio, request);
      setName(v.name);
      setResult(`Verified slot ${v.index}: ${v.name || '(empty)'}. Read again to edit.`);
    });
  }
  return (
    <section aria-labelledby="channel-admin-title">
      <h2 id="channel-admin-title">MeshCore channel administration</h2>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          apply(false);
        }}
      >
        <Field label="Slot">
          <input
            type="number"
            min={0}
            max={max - 1}
            value={index}
            disabled={busy}
            onChange={(e) => {
              setIndex(Number(e.target.value));
              setSlot(undefined);
              setSecret('');
            }}
          />
        </Field>
        <button
          type="button"
          disabled={busy || !Number.isInteger(index) || index < 0 || index >= max}
          onClick={() =>
            run(async () => {
              setSlot(undefined);
              const v = await api<CoreChannel>('meshcore/channel?index=' + index, radio);
              setSlot(v);
              setName(v.name);
              setSecret('');
              setResult(
                `Slot ${v.index}: ${v.name || '(empty)'} · key ${v.keyConfigured ? 'configured' : 'not configured'}`,
              );
            })
          }
        >
          Read slot
        </button>
        <Field label="Name">
          <input value={name} maxLength={32} disabled={busy || !valid} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="New 16-byte key (hex)">
          <input
            type="password"
            autoComplete="off"
            maxLength={32}
            value={secret}
            disabled={busy || !valid}
            onChange={(e) => setSecret(e.target.value)}
          />
        </Field>
        <button disabled={busy || !valid}>Write and verify</button>
        <button type="button" disabled={busy || !valid || index === 0} onClick={() => apply(true)}>
          Delete slot
        </button>
      </form>
      <Status>{result}</Status>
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
