import React, { useState, useEffect, useCallback } from 'react';
import {
  api,
  save,
  ask,
  message,
  strandRiskWarning,
  contactRoles,
  remoteRoles,
  maxRemotePasswordBytes,
  utf8Bytes,
  remoteTimeoutSeconds,
  remoteError,
  advertWarning,
  repeatOrderWarning,
  Core,
  CoreCapabilities,
  CoreTuning,
  AutoAdd,
  CustomVar,
  RadioOptions,
  Diagnostics,
  ContactDetail,
  RemoteCapabilities,
  RemoteSession,
  RemoteSetting,
  RemoteValue,
  RemoteTelemetry,
  PasswordKind,
} from './api';
import { Run, Field, Check, Records, Item, Status, useMounted, useLongOp } from './ui';

type Props = { radio: string; core: Core; run: Run; busy: boolean };
type Gate = { ok: boolean; reason: string };

/** Why a capability-gated panel is disabled, from the companion's reported protocol version. */
function gate(caps: CoreCapabilities, ok: boolean, min: number): Gate {
  if (!caps.known)
    return {
      ok: false,
      reason: `Companion protocol v${caps.version} is not validated by MeshBridge; administration is disabled.`,
    };
  return {
    ok,
    reason: ok ? '' : `Requires companion protocol v${min} or newer (this radio reports v${caps.version}).`,
  };
}
function Disabled({ g }: { g: Gate }) {
  return g.ok ? null : (
    <p className="muted" role="note">
      {g.reason}
    </p>
  );
}

/** Capability-gated local MeshCore administration. Every write sends identity, the previously read value and confirm. */
export function CoreAdmin({ radio, core, run, busy }: Props) {
  const [caps, setCaps] = useState<CoreCapabilities>(),
    [error, setError] = useState('');
  const mounted = useMounted();
  useEffect(() => {
    api<CoreCapabilities>('meshcore/capabilities', radio).then(
      (v) => {
        if (mounted.current) setCaps(v);
      },
      (e) => {
        if (mounted.current) setError(message(e));
      },
    );
  }, [radio, core.self.key, mounted]);
  if (!caps)
    return (
      <section aria-labelledby="mc-admin-title">
        <h2 id="mc-admin-title">MeshCore local administration</h2>
        <p>Reading capabilities…</p>
        <p className="error" role="alert">
          {error}
        </p>
      </section>
    );
  const p = { radio, core, run, busy, caps };
  return (
    <>
      <section aria-labelledby="mc-admin-title">
        <h2 id="mc-admin-title">MeshCore local administration</h2>
        <p>
          Companion protocol v{caps.version}
          {caps.known ? '' : ' (not validated: administration disabled)'}. Each change rereads the radio, checks the
          value you read, asks for confirmation and verifies by readback.
        </p>
      </section>
      <TuningPanel {...p} />
      <AutoAddPanel {...p} />
      <CustomVarsPanel {...p} />
      <RadioOptionsPanel {...p} />
      <DiagnosticsPanel {...p} />
      <SelfTelemetryPanel {...p} />
      <AdvertPanel {...p} />
      <ContactPanel {...p} />
    </>
  );
}
type AdminProps = Props & { caps: CoreCapabilities };

function TuningPanel({ radio, core, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.tuning, 7);
  const [read, setRead] = useState<CoreTuning>(),
    [edit, setEdit] = useState<CoreTuning>(),
    [status, setStatus] = useState('');
  const load = (v: CoreTuning, s: string) => {
    setRead(v);
    setEdit(v);
    setStatus(s);
  };
  return (
    <section aria-labelledby="tuning-title">
      <h3 id="tuning-title">Tuning</h3>
      <Disabled g={g} />
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const expected = read,
            tuning = edit;
          if (!expected || !tuning) return;
          run(async () => {
            if (
              !(await ask(
                `Change tuning to rx delay base ${tuning.rxDelayBaseMilli} and airtime factor ${tuning.airtimeFactorMilli} (milli-units)?`,
              ))
            )
              return;
            setStatus('');
            load(
              await api<CoreTuning>('meshcore/tuning/set', radio, {
                identity: core.self.key,
                expected,
                tuning,
                confirm: true,
              }),
              'Verified tuning',
            );
          });
        }}
      >
        <button
          type="button"
          disabled={busy || !g.ok}
          onClick={() =>
            run(async () => {
              load(await api<CoreTuning>('meshcore/tuning', radio), 'Tuning read');
            })
          }
        >
          Read tuning
        </button>
        <Field label="Rx delay base (milli-units; 0–20000)">
          <input
            type="number"
            min={0}
            max={20000}
            step={1}
            required
            disabled={busy || !edit}
            value={edit?.rxDelayBaseMilli ?? ''}
            onChange={(e) => edit && setEdit({ ...edit, rxDelayBaseMilli: Number(e.target.value) })}
          />
        </Field>
        <Field label="Airtime factor (milli-units; 0–9000)">
          <input
            type="number"
            min={0}
            max={9000}
            step={1}
            required
            disabled={busy || !edit}
            value={edit?.airtimeFactorMilli ?? ''}
            onChange={(e) => edit && setEdit({ ...edit, airtimeFactorMilli: Number(e.target.value) })}
          />
        </Field>
        <button disabled={busy || !edit}>Apply tuning and verify</button>
      </form>
      <Status>{status}</Status>
    </section>
  );
}

const autoAddBits: [number, string][] = [
  [1, 'Overwrite oldest non-favourite when full'],
  [2, 'Auto-add chat nodes'],
  [4, 'Auto-add repeaters'],
  [8, 'Auto-add room servers'],
  [16, 'Auto-add sensors'],
];
function AutoAddPanel({ radio, core, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.autoAdd, 9);
  const [read, setRead] = useState<AutoAdd>(),
    [edit, setEdit] = useState<AutoAdd>(),
    [status, setStatus] = useState('');
  const load = (v: AutoAdd, s: string) => {
    setRead(v);
    setEdit(v);
    setStatus(s);
  };
  return (
    <section aria-labelledby="autoadd-title">
      <h3 id="autoadd-title">Automatic contact add</h3>
      <Disabled g={g} />
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const expected = read,
            config = edit;
          if (!expected || !config) return;
          run(async () => {
            if (!(await ask('Change the automatic contact-add policy?'))) return;
            setStatus('');
            load(
              await api<AutoAdd>('meshcore/autoadd/set', radio, {
                identity: core.self.key,
                expected,
                config,
                confirm: true,
              }),
              'Verified auto-add configuration',
            );
          });
        }}
      >
        <button
          type="button"
          disabled={busy || !g.ok}
          onClick={() =>
            run(async () => {
              load(await api<AutoAdd>('meshcore/autoadd', radio), 'Auto-add configuration read');
            })
          }
        >
          Read auto-add
        </button>
        {autoAddBits.map(([bit, label]) => (
          <Check
            key={bit}
            label={label}
            value={!!edit && (edit.flags & bit) !== 0}
            disabled={busy || !edit}
            onChange={(v) => edit && setEdit({ ...edit, flags: v ? edit.flags | bit : edit.flags & ~bit })}
          />
        ))}
        {caps.autoAddMaxHops && (
          <Field label="Max hops (0–64; v10+)">
            <input
              type="number"
              min={0}
              max={64}
              step={1}
              required
              disabled={busy || !edit}
              value={edit?.maxHops ?? ''}
              onChange={(e) => edit && setEdit({ ...edit, maxHops: Number(e.target.value) })}
            />
          </Field>
        )}
        <button disabled={busy || !edit}>Apply auto-add and verify</button>
      </form>
      <Status>{status}</Status>
    </section>
  );
}

function CustomVarsPanel({ radio, core, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.customVars, 5);
  const [read, setRead] = useState<CustomVar[]>(),
    [edit, setEdit] = useState<Record<string, string>>({}),
    [status, setStatus] = useState('');
  const load = (v: CustomVar[] | null, s: string) => {
    const list = v ?? [];
    setRead(list);
    setEdit(Object.fromEntries(list.map((x) => [x.name, x.value])));
    setStatus(s);
  };
  return (
    <section aria-labelledby="vars-title">
      <h3 id="vars-title">Custom sensor variables</h3>
      <Disabled g={g} />
      <button
        disabled={busy || !g.ok}
        onClick={() =>
          run(async () => {
            load(await api<CustomVar[]>('meshcore/customvars', radio), 'Custom variables read');
          })
        }
      >
        Read custom variables
      </button>
      {read && !read.length && <p>The firmware reports no custom variables.</p>}
      {read?.map((v) => (
        <form
          key={v.name}
          onSubmit={(e) => {
            e.preventDefault();
            const value = edit[v.name] ?? '';
            run(async () => {
              if (!(await ask(`Change custom variable ${v.name} from "${v.value}" to "${value}"?`))) return;
              setStatus('');
              load(
                await api<CustomVar[]>('meshcore/customvars/set', radio, {
                  identity: core.self.key,
                  name: v.name,
                  expected: v.value,
                  value,
                  confirm: true,
                }),
                `Verified ${v.name}`,
              );
            });
          }}
        >
          <Field label={`Variable ${v.name}`}>
            <input
              maxLength={64}
              required
              disabled={busy}
              value={edit[v.name] ?? ''}
              onChange={(e) => setEdit({ ...edit, [v.name]: e.target.value })}
            />
          </Field>
          <button disabled={busy || edit[v.name] === v.value}>{`Set ${v.name} and verify`}</button>
        </form>
      ))}
      <Status>{status}</Status>
    </section>
  );
}

function RadioOptionsPanel({ radio, core, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.clientRepeat || caps.pathHashMode, 9);
  const [read, setRead] = useState<RadioOptions>(),
    [repeat, setRepeat] = useState(false),
    [hash, setHash] = useState(0),
    [status, setStatus] = useState('');
  const load = (v: RadioOptions, s: string) => {
    setRead(v);
    setRepeat(!!v.clientRepeat);
    setHash(v.pathHashMode ?? 0);
    setStatus(s);
  };
  const change = (body: object, prompt: string) =>
    run(async () => {
      if (!(await ask(prompt))) return;
      setStatus('');
      load(
        await api<RadioOptions>('meshcore/radio-options/set', radio, {
          identity: core.self.key,
          ...body,
          confirm: true,
        }),
        'Verified radio option',
      );
    });
  return (
    <section aria-labelledby="radio-options-title">
      <h3 id="radio-options-title">Radio options</h3>
      <Disabled g={g} />
      <p className="muted">{repeatOrderWarning} One option changes per request.</p>
      <button
        disabled={busy || !g.ok}
        onClick={() =>
          run(async () => {
            load(await api<RadioOptions>('meshcore/radio-options', radio), 'Radio options read');
          })
        }
      >
        Read radio options
      </button>
      {read && (
        <>
          {read.clientRepeat !== undefined && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                change(
                  { clientRepeat: repeat, expectedClientRepeat: read.clientRepeat },
                  `${repeat ? 'Enable' : 'Disable'} client repeat? ${repeatOrderWarning}`,
                );
              }}
            >
              <Check label="Client repeat (v9+)" value={repeat} disabled={busy} onChange={setRepeat} />
              <button disabled={busy || repeat === read.clientRepeat}>Apply client repeat and verify</button>
            </form>
          )}
          {read.pathHashMode !== undefined && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                change(
                  { pathHashMode: hash, expectedPathHashMode: read.pathHashMode },
                  `Change path hash mode from ${read.pathHashMode} to ${hash}?`,
                );
              }}
            >
              <Field label="Path hash mode (v10+)">
                <select value={hash} disabled={busy} onChange={(e) => setHash(Number(e.target.value))}>
                  {[0, 1, 2].map((v) => (
                    <option key={v} value={v}>
                      {v}
                    </option>
                  ))}
                </select>
              </Field>
              <button disabled={busy || hash === read.pathHashMode}>Apply path hash mode and verify</button>
            </form>
          )}
          <p>
            Allowed client-repeat frequencies (read-only firmware constants):{' '}
            {(read.repeatFrequencies ?? [])
              .map((f) => (f.lowerKHz === f.upperKHz ? `${f.lowerKHz} kHz` : `${f.lowerKHz}–${f.upperKHz} kHz`))
              .join(', ') || 'none reported'}
          </p>
        </>
      )}
      <Status>{status}</Status>
    </section>
  );
}

function DiagnosticsPanel({ radio, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.known, 3);
  const [d, setD] = useState<Diagnostics>();
  return (
    <section aria-labelledby="diag-title">
      <h3 id="diag-title">Diagnostics (read only)</h3>
      <Disabled g={g} />
      <button
        disabled={busy || !g.ok}
        onClick={() =>
          run(async () => {
            setD(await api<Diagnostics>('meshcore/diagnostics', radio));
          })
        }
      >
        Read diagnostics
      </button>
      {d && (
        <Records label="Diagnostics">
          <Item>
            Battery {d.batteryMV} mV
            {d.storageUsedKB != null && ` · storage ${d.storageUsedKB} of ${d.storageTotalKB} KB`}
          </Item>
          {d.core && (
            <Item>
              Uptime {d.core.uptimeSecs} s · error flags {d.core.errFlags} · queue {d.core.queueLen}
            </Item>
          )}
          {d.radio && (
            <Item>
              Noise floor {d.radio.noiseFloor} dBm · last RSSI {d.radio.lastRssi} dBm · last SNR {d.radio.lastSnr} dB ·
              air time TX {d.radio.txAirSecs} s / RX {d.radio.rxAirSecs} s
            </Item>
          )}
          {d.packets && (
            <Item>
              Packets:{' '}
              {Object.entries(d.packets)
                .map(([k, v]) => `${k} ${v}`)
                .join(' · ')}
            </Item>
          )}
          {!d.core && !d.radio && !d.packets && <Item>Statistics need protocol v9+; not reported.</Item>}
        </Records>
      )}
    </section>
  );
}

function AdvertPanel({ radio, core, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.advert, 3);
  const [status, setStatus] = useState('');
  const send = (flood: boolean) =>
    run(async () => {
      if (
        !(await ask(
          `Transmit this radio’s advertisement ${flood ? 'as a flood (relayed across the mesh)' : 'zero-hop (direct neighbours only)'}? ${advertWarning}`,
        ))
      )
        return;
      setStatus('');
      await api('meshcore/advert', radio, { identity: core.self.key, flood, confirm: true });
      setStatus(`Advert sent (${flood ? 'flood' : 'zero-hop'}); a transmission cannot be read back`);
    });
  return (
    <section aria-labelledby="advert-title">
      <h3 id="advert-title">Send advertisement</h3>
      <Disabled g={g} />
      <p className="muted">{advertWarning}</p>
      <div className="toolbar">
        <button disabled={busy || !g.ok} onClick={() => send(false)}>
          Send advert (zero-hop)
        </button>
        <button disabled={busy || !g.ok} onClick={() => send(true)}>
          Send advert (flood)
        </button>
        <button
          disabled={busy || !g.ok}
          onClick={() =>
            run(async () => {
              const v = await api<{ advert: string }>(
                `meshcore/contact/export?identity=${encodeURIComponent(core.self.key)}&key=`,
                radio,
              );
              setStatus(
                (await save('meshcore-advert', v.advert + '\n'))
                  ? 'This radio’s advert card exported'
                  : 'Export cancelled',
              );
            })
          }
        >
          Export this radio’s advert card
        </button>
      </div>
      <Status>{status}</Status>
    </section>
  );
}

function ContactPanel({ radio, core, run, busy, caps }: AdminProps) {
  const g = gate(caps, caps.contacts, 3);
  const contacts = core.contacts ?? [];
  const [key, setKey] = useState(''),
    [detail, setDetail] = useState<ContactDetail>(),
    [status, setStatus] = useState('');
  const selected = contacts.some((c) => c.key === key) ? key : contacts[0]?.key || '';
  const op = (action: 'reset-path' | 'share', prompt: string) =>
    run(async () => {
      if (!(await ask(prompt))) return;
      setStatus('');
      setDetail(
        await api<ContactDetail>('meshcore/contact/operation', radio, {
          identity: core.self.key,
          key: selected,
          action,
          confirm: true,
        }),
      );
      setStatus(action === 'share' ? 'Contact advert re-sent zero-hop' : 'Path reset verified (path unknown)');
    });
  const c = detail?.contact.key === selected ? detail : undefined;
  return (
    <section aria-labelledby="contact-detail-title">
      <h3 id="contact-detail-title">Contact detail</h3>
      <Disabled g={g} />
      <div className="toolbar">
        <Field label="Saved contact">
          <select
            value={selected}
            disabled={busy}
            onChange={(e) => {
              setKey(e.target.value);
              setDetail(undefined);
              setStatus('');
            }}
          >
            {contacts.map((x) => (
              <option key={x.key} value={x.key}>
                {x.name || 'Unnamed'} · {contactRoles[x.role] ?? `role ${x.role}`} · {x.key.slice(0, 12)}
              </option>
            ))}
          </select>
        </Field>
        <button
          disabled={busy || !g.ok || !selected}
          onClick={() =>
            run(async () => {
              setStatus('');
              setDetail(await api<ContactDetail>('meshcore/contact?key=' + encodeURIComponent(selected), radio));
              setStatus('Contact read');
            })
          }
        >
          Read contact
        </button>
      </div>
      {c && (
        <>
          <p>
            {c.contact.name || 'Unnamed'} · {contactRoles[c.contact.role] ?? `role ${c.contact.role}`} · {c.contact.key}
          </p>
          <p>
            {c.advertPath
              ? `Last advert path: ${c.advertPath.pathLen} hop(s) ${c.advertPath.path} · received ${new Date(c.advertPath.receivedAt * 1000).toISOString()}`
              : 'No advert path recorded.'}
          </p>
          <div className="toolbar">
            <button
              disabled={busy}
              onClick={() =>
                op(
                  'reset-path',
                  `Reset the stored route to ${c.contact.name || 'this contact'}? The next message floods until a new path is learned.`,
                )
              }
            >
              Reset path
            </button>
            <button
              disabled={busy}
              onClick={() =>
                op('share', `Re-send ${c.contact.name || 'this contact'}’s stored advertisement zero-hop?`)
              }
            >
              Share contact
            </button>
            <button
              disabled={busy}
              onClick={() =>
                run(async () => {
                  const v = await api<{ advert: string }>(
                    `meshcore/contact/export?identity=${encodeURIComponent(core.self.key)}&key=${encodeURIComponent(c.contact.key)}`,
                    radio,
                  );
                  setStatus(
                    (await save('meshcore-advert', v.advert + '\n'))
                      ? 'Contact advert card exported'
                      : 'Export cancelled',
                  );
                })
              }
            >
              Export advert card
            </button>
          </div>
        </>
      )}
      <Status>{status}</Status>
    </section>
  );
}

/** Remote administration of saved repeaters, room servers and sensors. Passwords are never stored or shown. */
export function RemoteAdmin({ radio, core }: { radio: string; core: Core }) {
  const targets = (core.contacts ?? []).filter((c) => remoteRoles.includes(c.role));
  const [key, setKey] = useState(''),
    [caps, setCaps] = useState<RemoteCapabilities>(),
    [sessions, setSessions] = useState<RemoteSession[]>(),
    [password, setPassword] = useState(''),
    [result, setResult] = useState('');
  const [statusData, setStatusData] = useState<Record<string, unknown>>(),
    [telemetry, setTelemetry] = useState<RemoteTelemetry>(),
    [specs, setSpecs] = useState<RemoteSetting[]>(),
    [setting, setSetting] = useState(''),
    [got, setGot] = useState<RemoteValue>(),
    [value, setValue] = useState('');
  const op = useLongOp({ format: remoteError, radio });
  const setError = op.setError;
  const mounted = useMounted();
  const selected = targets.some((t) => t.key === key) ? key : targets[0]?.key || '';
  const target = targets.find((t) => t.key === selected);
  const identity = core.self.key;
  const refresh = useCallback(async () => {
    if (!selected) return;
    const [c, s] = await Promise.all([
      api<RemoteCapabilities>('meshcore/remote/capabilities?key=' + encodeURIComponent(selected), radio),
      api<RemoteSession[]>('meshcore/remote/sessions', radio),
    ]);
    if (mounted.current) {
      setCaps(c);
      setSessions(s ?? []);
    }
  }, [selected, radio, mounted]);
  useEffect(() => {
    setCaps(undefined);
    setStatusData(undefined);
    setTelemetry(undefined);
    setGot(undefined);
    setResult('');
    setError('');
    void refresh().catch((e) => setError(message(e)));
  }, [refresh, setError]);
  useEffect(() => {
    void api<RemoteSetting[]>('meshcore/remote/settings', radio)
      .then((v) => {
        if (mounted.current) setSpecs(v ?? []);
      })
      .catch((e) => setError(message(e)));
  }, [radio, mounted, setError]);
  const roleSpecs = (specs ?? []).filter((s) => caps && s.roles.includes(caps.role));
  const spec = roleSpecs.find((s) => s.name === setting) ?? roleSpecs[0];
  const busy = !!op.pending;
  const passwordBytes = utf8Bytes(password);
  // The input is cleared before the request is sent; the password is never persisted, logged or echoed.
  const login = () => {
    const body = { identity, key: selected, password, confirm: true };
    setPassword('');
    void op.start('Logging in', async () => {
      const s = await api<RemoteSession>('meshcore/remote/login', radio, body);
      if (mounted.current)
        setResult(
          `Logged in to ${s.name || 'node'} as ${s.accessLevel}${s.admin ? ' (admin)' : ''}${s.legacy ? ' · legacy reply' : ''}`,
        );
      await refresh();
    });
  };
  if (!targets.length)
    return (
      <section aria-labelledby="remote-title">
        <h2 id="remote-title">Remote administration</h2>
        <p>No saved repeater, room server or sensor contacts on this radio.</p>
      </section>
    );
  return (
    <section aria-labelledby="remote-title">
      <h2 id="remote-title">Remote administration</h2>
      <p className="muted">
        Acts on another node over the mesh. Replies can take up to {remoteTimeoutSeconds} s; other panels stay usable
        meanwhile. Passwords are sent once and never stored.
      </p>
      <div className="toolbar">
        <Field label="Remote node">
          <select value={selected} disabled={busy} onChange={(e) => setKey(e.target.value)}>
            {targets.map((t) => (
              <option key={t.key} value={t.key}>
                {t.name || 'Unnamed'} · {contactRoles[t.role]} · {t.key.slice(0, 12)}
              </option>
            ))}
          </select>
        </Field>
        <button
          disabled={busy}
          onClick={() => {
            op.setError('');
            void refresh().catch((e) => op.setError(message(e)));
          }}
        >
          Refresh capabilities
        </button>
      </div>
      {caps && (
        <p>
          {target?.name || 'Node'} ({caps.role}): login {caps.login ? 'available' : 'unavailable'} · status{' '}
          {caps.status ? 'available' : 'unavailable'} · telemetry {caps.telemetry ? 'available' : 'unavailable'} ·
          settings {caps.cli ? 'available' : 'unavailable'}
          {caps.session ? ` · logged in as ${caps.session.accessLevel}` : ''}
        </p>
      )}
      {caps?.reason && (
        <p className="remote-reason" role="note">
          Disabled: {caps.reason}
        </p>
      )}
      {op.pending && (
        <>
          <progress
            max={remoteTimeoutSeconds}
            value={Math.min(op.elapsed, remoteTimeoutSeconds)}
            aria-label="Remote operation progress"
          />
          <Status>{`${op.pending.label}… ${op.elapsed} s (waiting for the remote node; up to ${remoteTimeoutSeconds} s)`}</Status>
        </>
      )}
      {!op.pending && <Status>{result}</Status>}
      <p className="error" role="alert">
        {op.error}
      </p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          login();
        }}
      >
        <Field label="Remote password (max 15 UTF-8 bytes)">
          <input
            type="password"
            autoComplete="off"
            value={password}
            disabled={busy || !caps?.login}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <button disabled={busy || !caps?.login || passwordBytes > maxRemotePasswordBytes}>Log in</button>
        <button
          type="button"
          disabled={busy || !caps?.logout}
          onClick={() =>
            void op.start('Logging out', async () => {
              await api('meshcore/remote/logout', radio, { identity, key: selected });
              setStatusData(undefined);
              setTelemetry(undefined);
              setGot(undefined);
              if (mounted.current) setResult('Logged out');
              await refresh();
            })
          }
        >
          Log out
        </button>
        {passwordBytes > maxRemotePasswordBytes && <span className="error">Password exceeds 15 UTF-8 bytes</span>}
      </form>
      <div className="toolbar">
        <button
          disabled={busy || !caps?.status}
          onClick={() =>
            void op.start('Requesting status', async () => {
              const v = await api<Record<string, unknown>>('meshcore/remote/status', radio, {
                identity,
                key: selected,
              });
              if (mounted.current) {
                setStatusData(v);
                setResult('Status received');
              }
            })
          }
        >
          Request status
        </button>
        <button
          disabled={busy || !caps?.telemetry}
          onClick={() =>
            void op.start('Requesting telemetry', async () => {
              const v = await api<RemoteTelemetry>('meshcore/remote/telemetry', radio, { identity, key: selected });
              if (mounted.current) {
                setTelemetry(v);
                setResult('Telemetry received');
              }
            })
          }
        >
          Request telemetry
        </button>
      </div>
      {statusData && (
        <Records label="Remote status">
          {Object.entries(statusData).map(([k, v]) => (
            <Item key={k}>
              {k}: {String(v)}
            </Item>
          ))}
        </Records>
      )}
      {telemetry && (
        <Records label="Remote telemetry">
          {(telemetry.records ?? []).map((r, i) => (
            <Item key={i}>
              Channel {r.channel} · {r.name}: {r.values.join(', ')}
            </Item>
          ))}
          {!(telemetry.records ?? []).length && <Item>No decodable telemetry records.</Item>}
          {telemetry.undecoded > 0 && (
            <Item>{telemetry.undecoded} record(s) used an unsupported encoding and are not shown.</Item>
          )}
        </Records>
      )}
      <h3>Remote settings (allowlisted)</h3>
      {!caps?.cli && (
        <p className="muted">
          Remote settings need an admin login to a supported repeater or room server
          {caps?.reason ? ` (${caps.reason})` : ''}.
        </p>
      )}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (!got || !spec) return;
          const expected = got.value,
            name = got.name,
            next = value;
          void op.start('Setting ' + name, async () => {
            if (
              !(await ask(
                `Change ${name} on remote node ${target?.name || selected.slice(0, 12)} from "${expected}" to "${next}"?`,
              ))
            )
              return;
            const strand = !!spec.strandRisk;
            if (strand && !(await ask(strandRiskWarning(name, target?.name || selected.slice(0, 12))))) return;
            const v = await api<RemoteValue>('meshcore/remote/set', radio, {
              identity,
              key: selected,
              name,
              expected,
              value: next,
              confirm: true,
              ...(strand ? { acceptStrandRisk: true } : {}),
            });
            if (mounted.current) {
              setGot(v);
              setValue(v.value);
              setResult(`Verified ${v.name} = ${v.value}${v.pending ? ` · Pending: ${v.pending}` : ''}`);
            }
          });
        }}
      >
        <Field label="Setting">
          <select
            value={spec?.name ?? ''}
            disabled={busy || !caps?.cli}
            onChange={(e) => {
              setSetting(e.target.value);
              setGot(undefined);
            }}
          >
            {roleSpecs.map((s) => (
              <option key={s.name} value={s.name}>
                {s.name}
                {s.writable ? '' : ' (read only)'}
              </option>
            ))}
          </select>
        </Field>
        <button
          type="button"
          disabled={busy || !caps?.cli || !spec}
          onClick={() => {
            const name = spec!.name;
            void op.start('Reading ' + name, async () => {
              const v = await api<RemoteValue>('meshcore/remote/get', radio, { identity, key: selected, name });
              if (mounted.current) {
                setGot(v);
                setValue(v.value);
                setResult(`${v.name} = ${v.value}`);
              }
            });
          }}
        >
          Get value
        </button>
        {got && spec && got.name === spec.name && spec.writable && (
          <>
            <RemoteValueInput spec={spec} value={value} disabled={busy} onChange={setValue} />
            <button disabled={busy || value === got.value}>Set and verify</button>
          </>
        )}
      </form>
      {spec?.strandRisk && (
        <p className="warning" role="note">
          {spec.name} carries a strand risk: the node is reachable only over RF. A native confirmation is required.
        </p>
      )}
      {spec?.pending && (
        <p className="muted">
          {spec.name}: {spec.pending}
        </p>
      )}
      <RemotePassword
        radio={radio}
        identity={identity}
        nodeKey={selected}
        role={caps?.role}
        admin={!!caps?.session?.admin}
        op={op}
        onDone={setResult}
        mounted={mounted}
      />
      {sessions && (
        <>
          <h3>Sessions on this connection</h3>
          <Records label="Remote sessions">
            {sessions.length ? (
              sessions.map((s) => (
                <Item key={s.key}>
                  {s.name || s.key.slice(0, 12)} · {s.role} · {s.accessLevel}
                  {s.admin ? ' · admin' : ''}
                  {s.legacy ? ' · legacy' : ''} · since {new Date(s.loggedInAt * 1000).toLocaleTimeString()}
                </Item>
              ))
            ) : (
              <Item>No remote sessions.</Item>
            )}
          </Records>
        </>
      )}
    </section>
  );
}

function RemoteValueInput({
  spec,
  value,
  disabled,
  onChange,
}: {
  spec: RemoteSetting;
  value: string;
  disabled: boolean;
  onChange: (v: string) => void;
}) {
  const label = `New value for ${spec.name}`;
  if (spec.kind === 'coordinate')
    return (
      <Field label={label}>
        <input
          type="number"
          min={-(spec.max ?? 180)}
          max={spec.max ?? 180}
          step="any"
          required
          disabled={disabled}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </Field>
    );
  if (spec.kind === 'radio')
    return (
      <Field label={`${label} (freq MHz,bw kHz,sf,cr)`}>
        <input
          pattern="^[0-9.]+,[0-9.]+,[0-9]+,[0-9]+$"
          required
          disabled={disabled}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </Field>
    );
  if (spec.kind === 'enum' || spec.kind === 'onoff')
    return (
      <Field label={label}>
        <select value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
          {(spec.kind === 'onoff' ? ['on', 'off'] : (spec.options ?? [])).map((o) => (
            <option key={o} value={o}>
              {o}
            </option>
          ))}
        </select>
      </Field>
    );
  if (spec.kind === 'int' || spec.kind === 'decimal')
    return (
      <Field label={label}>
        <input
          type="number"
          min={spec.zeroAllowed ? 0 : spec.min}
          max={spec.max}
          step={spec.step || (spec.kind === 'int' ? 1 : 'any')}
          required
          disabled={disabled}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </Field>
    );
  return (
    <Field label={label}>
      <input maxLength={spec.max || 64} disabled={disabled} value={value} onChange={(e) => onChange(e.target.value)} />
    </Field>
  );
}

/** The companion's own sensors (GET meshcore/telemetry; v6+, may include GPS). */
function SelfTelemetryPanel({ radio, run, busy, caps }: AdminProps) {
  const g = gate(caps, !!caps.selfTelemetry, 6);
  const [t, setT] = useState<RemoteTelemetry>();
  return (
    <section aria-labelledby="self-telemetry-title">
      <h3 id="self-telemetry-title">Self telemetry</h3>
      <Disabled g={g} />
      <button
        disabled={busy || !g.ok}
        onClick={() =>
          run(async () => {
            setT(await api<RemoteTelemetry>('meshcore/telemetry', radio));
          })
        }
      >
        Read self telemetry
      </button>
      {t && (
        <Records label="Self telemetry">
          {(t.records ?? []).map((r, i) => (
            <Item key={i}>
              Channel {r.channel} · {r.name}: {r.values.join(', ')}
            </Item>
          ))}
          {!(t.records ?? []).length && <Item>No decodable telemetry records.</Item>}
          {t.undecoded > 0 && <Item>{t.undecoded} record(s) used an unsupported encoding and are not shown.</Item>}
        </Records>
      )}
    </section>
  );
}

/** Sets a remote node password (admin session required). The password is cleared on submit and never shown. */
function RemotePassword({
  radio,
  identity,
  nodeKey,
  role,
  admin,
  op,
  onDone,
  mounted,
}: {
  radio: string;
  identity: string;
  nodeKey: string;
  role?: string;
  admin: boolean;
  op: ReturnType<typeof useLongOp>;
  onDone: (s: string) => void;
  mounted: { current: boolean };
}) {
  const [kind, setKind] = useState<PasswordKind>('guest'),
    [password, setPassword] = useState('');
  const kinds: PasswordKind[] = role === 'room' ? ['admin', 'guest'] : ['admin', 'guest', 'read-only'];
  const busy = !!op.pending;
  const submit = () => {
    const body = { identity, key: nodeKey, kind, password, confirm: true };
    setPassword('');
    void op.start('Setting the ' + kind + ' password', async () => {
      if (
        !(await ask(
          `Set the ${kind} password on this remote node? The new password is sent once over RF and is not stored or shown by MeshBridge.`,
        ))
      )
        return;
      await api('meshcore/remote/password', radio, body);
      if (mounted.current) onDone(`The ${kind} password was set (not shown).`);
    });
  };
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <h3>Remote passwords</h3>
      {!admin && <p className="muted">Requires an admin login to this node.</p>}
      <Field label="Password to set">
        <select
          value={kinds.includes(kind) ? kind : 'guest'}
          disabled={busy || !admin}
          onChange={(e) => setKind(e.target.value as PasswordKind)}
        >
          {kinds.map((k) => (
            <option key={k} value={k}>
              {k}
            </option>
          ))}
        </select>
      </Field>
      <Field label="New remote password">
        <input
          type="password"
          autoComplete="new-password"
          value={password}
          disabled={busy || !admin}
          onChange={(e) => setPassword(e.target.value)}
        />
      </Field>
      <button disabled={busy || !admin}>Set remote password</button>
    </form>
  );
}
