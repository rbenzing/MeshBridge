import React, { useState, useEffect, useRef, useCallback } from 'react';
import { api, message, bleProblem, BleScanStatus, BleScanResult } from './api';
import { Run, Field, Records, Item, Status } from './ui';

/** Guidance for a classified native Bluetooth failure; renders nothing for other errors. */
export function BleProblemNote({ error }: { error?: string }) {
  const p = bleProblem(error);
  return p ? (
    <div className="ble-problem" role="alert">
      <strong>{p.title}</strong>
      <p>{p.help}</p>
    </div>
  ) : null;
}

/**
 * OS Bluetooth discovery (process-wide scanner in the Go core). Results carry name, RSSI and the firmware
 * whose GATT service was advertised; the address is only an identifier used to connect.
 */
export function BleScan({
  selected,
  onSelect,
  onRunning,
  run,
  busy,
  disabled,
}: {
  selected: string;
  onSelect: (r: BleScanResult) => void;
  onRunning: (running: boolean) => void;
  run: Run;
  busy: boolean;
  disabled: boolean;
}) {
  const [seconds, setSeconds] = useState(10),
    [status, setStatus] = useState<BleScanStatus>(),
    [started, setStarted] = useState(0),
    [now, setNow] = useState(0),
    [pollError, setPollError] = useState('');
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const refresh = useCallback(async () => {
    try {
      const s = await api<BleScanStatus>('ble/scan');
      if (mounted.current) {
        setStatus(s);
        setPollError('');
      }
    } catch (e) {
      if (mounted.current) setPollError(message(e));
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const running = !!status?.running;
  useEffect(() => {
    onRunning(running);
  }, [running, onRunning]);
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => {
      setNow(Date.now());
      void refresh();
    }, 500);
    return () => clearInterval(t);
  }, [running, refresh]);
  const results = status?.results ?? [];
  const elapsed = started && now > started ? Math.min(seconds, (now - started) / 1000) : 0;
  let outcome = '';
  if (status && !running) {
    if (status.error) outcome = 'Scan failed: ' + status.error;
    else if (status.cancelled)
      outcome = `Scan cancelled · ${results.length} radio${results.length === 1 ? '' : 's'} found`;
    else if (started || results.length)
      outcome = `Scan complete · ${results.length} radio${results.length === 1 ? '' : 's'} found`;
  }
  return (
    <div className="ble-scan" role="group" aria-labelledby="ble-scan-title">
      <h3 id="ble-scan-title">Bluetooth discovery</h3>
      <div className="toolbar">
        <Field label="Scan duration (seconds)">
          <input
            type="number"
            min={1}
            max={30}
            step={1}
            required
            value={seconds}
            disabled={busy || disabled || running}
            onChange={(e) => setSeconds(Number(e.target.value))}
          />
        </Field>
        <button
          type="button"
          disabled={busy || disabled || running || !Number.isInteger(seconds) || seconds < 1 || seconds > 30}
          onClick={() =>
            run(async () => {
              const s = await api<BleScanStatus>('ble/scan/start', 'default', { seconds });
              setStarted(Date.now());
              setNow(Date.now());
              setStatus(s);
            })
          }
        >
          Scan for radios
        </button>
        <button
          type="button"
          disabled={busy || !running}
          onClick={() =>
            run(async () => {
              setStatus(await api<BleScanStatus>('ble/scan/cancel', 'default', {}));
            })
          }
        >
          Cancel scan
        </button>
      </div>
      {running && (
        <>
          <progress max={seconds} value={elapsed} aria-label="Scan progress" />
          <Status>{`Scanning… ${results.length} radio${results.length === 1 ? '' : 's'} found`}</Status>
        </>
      )}
      {!running && <Status>{outcome}</Status>}
      <BleProblemNote error={status?.error} />
      {status?.truncated && (
        <p className="muted">
          Showing the 32 strongest radios; move closer or power off other radios to narrow the list.
        </p>
      )}
      {status && !running && !status.error && (started > 0 || status.cancelled) && !results.length && (
        <p className="muted">
          No Meshtastic or MeshCore radios found. Check that the radio is powered, in range and has Bluetooth enabled.
        </p>
      )}
      <p className="error" role="alert">
        {pollError}
      </p>
      {results.length > 0 && (
        <Records label="Bluetooth scan results">
          {results.map((r) => (
            <Item key={r.address}>
              <span className="ble-name">{r.name || 'Unnamed radio'}</span> · {r.rssi} dBm ·{' '}
              {r.protocol === 'meshcore' ? 'MeshCore' : 'Meshtastic'} <small>(identifier {r.address})</small>
              <button
                type="button"
                aria-pressed={selected === r.address}
                disabled={busy || disabled}
                onClick={() => onSelect(r)}
              >
                {selected === r.address ? 'Selected' : 'Select'}
              </button>
            </Item>
          ))}
        </Records>
      )}
    </div>
  );
}
