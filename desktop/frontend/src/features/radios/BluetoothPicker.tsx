import React, { useCallback, useEffect, useState } from 'react';
import { api, message } from '../../bridge/api';
import type { BleScanResult, BleScanStatus } from '../../bridge/types';
import { useMounted } from '../../state/useMounted';
import { Button } from '../../ui/Button';
import { InfoButton } from '../../ui/InfoButton';
import { Progress } from '../../ui/Progress';
import { RadioGroup } from '../../ui/RadioGroup';
import { ConnectionProblem } from './ConnectionProblem';
import { signalText } from './connection';

const scanSeconds = 10;

/**
 * Finds radios with the Bluetooth adapter of this computer. One scanner serves the whole app, so what it last found is
 * shown at once. A result also tells the firmware; its address only identifies the radio and proves nothing.
 */
export function BluetoothPicker({
  selected,
  onSelect,
  onSearching,
}: {
  selected: string;
  onSelect: (r: BleScanResult) => void;
  onSearching: (searching: boolean) => void;
}) {
  const mounted = useMounted();
  const [status, setStatus] = useState<BleScanStatus>(),
    [started, setStarted] = useState(0),
    [now, setNow] = useState(0),
    [error, setError] = useState('');
  const request = useCallback(
    async (route: 'ble/scan' | 'ble/scan/start' | 'ble/scan/cancel', body?: unknown) => {
      try {
        const s = await api<BleScanStatus>(route, 'default', body);
        if (!mounted.current) return;
        setStatus(s);
        setError('');
      } catch (e) {
        if (mounted.current) setError(message(e));
      }
    },
    [mounted],
  );
  useEffect(() => {
    void request('ble/scan');
  }, [request]);
  const searching = !!status?.running;
  useEffect(() => {
    onSearching(searching);
    return () => onSearching(false);
  }, [searching, onSearching]);
  useEffect(() => {
    if (!searching) return;
    const t = setInterval(() => {
      setNow(Date.now());
      void request('ble/scan');
    }, 500);
    return () => clearInterval(t);
  }, [searching, request]);
  const search = () => {
    setStarted(Date.now());
    setNow(Date.now());
    void request('ble/scan/start', { seconds: scanSeconds });
  };
  const results = status?.results ?? [],
    found = `${results.length} radio${results.length === 1 ? '' : 's'} found`,
    failed = error || (started && !searching && status?.error) || '';
  return (
    <div className="feature-body" role="group" aria-label="Find your radio">
      <div className="feature-actions">
        {searching ? (
          <Button onClick={() => void request('ble/scan/cancel', {})}>Stop searching</Button>
        ) : (
          <Button icon="search" onClick={search}>
            Search for radios
          </Button>
        )}
        <InfoButton label="Bluetooth">
          Does your radio ask for a PIN? Pair it first in Windows Settings › Bluetooth &amp; devices. The Bluetooth
          address only identifies a radio; it does not prove whose it is.
        </InfoButton>
      </div>
      {searching && (
        <Progress
          label="Searching for radios"
          elapsedSeconds={started ? Math.min(scanSeconds, Math.max(0, Math.round((now - started) / 1000))) : 0}
          boundSeconds={scanSeconds}
        />
      )}
      {failed && <ConnectionProblem error={failed} />}
      <p role="status" className="feature-result">
        {searching
          ? found
          : started > 0 && !failed
            ? status?.cancelled
              ? `Search stopped. ${found}.`
              : results.length
                ? `${found}.`
                : 'No Meshtastic or MeshCore radio found. Check that it is switched on, in reach and has Bluetooth switched on.'
            : ''}
      </p>
      {results.length > 0 && (
        <RadioGroup
          legend="Radios found"
          value={selected}
          options={results.map((r) => ({
            value: r.address,
            label: r.name || 'Radio without a name',
            description: `${r.protocol === 'meshcore' ? 'MeshCore' : 'Meshtastic'} · ${signalText(r.rssi)} · ${r.address}`,
          }))}
          onChange={(address) => onSelect(results.find((r) => r.address === address)!)}
        />
      )}
      {status?.truncated && (
        <p className="feature-note">Only the 32 strongest radios are shown. Move closer to yours to find it.</p>
      )}
    </div>
  );
}
