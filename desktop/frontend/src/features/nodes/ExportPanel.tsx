import React, { useState } from 'react';
import { api } from '../../bridge/api';
import { save } from '../../bridge/native';
import { RANGES, type ExportFile, type ExportFormat, type ExportKind } from '../../observe/contract';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';
import { Select } from '../../ui/Select';
import { SlideOut } from '../../ui/SlideOut';
import { Switch } from '../../ui/Switch';
import { Outcome } from './Outcome';
import type { NodeActions } from './useNodeActions';

const kinds: { value: ExportKind; label: string }[] = [
  { value: 'nodes', label: 'Nodes' },
  { value: 'positions', label: 'Where the nodes were' },
  { value: 'links', label: 'Links between nodes' },
  { value: 'telemetry', label: 'Readings' },
];
const formats: { value: ExportFormat; label: string }[] = [
  { value: 'geojson', label: 'GeoJSON, for map programs' },
  { value: 'kml', label: 'KML, for Google Earth' },
  { value: 'csv', label: 'CSV, for spreadsheets' },
];

/** Saves what the radio has heard as a file. Locations are left out unless somebody asks for them. */
export function ExportPanel({ radio, actions, onClose }: { radio: string; actions: NodeActions; onClose: () => void }) {
  const [kind, setKind] = useState<ExportKind>('nodes'),
    [chosenFormat, setFormat] = useState<ExportFormat>('geojson'),
    [range, setRange] = useState(7 * 86400),
    [includeLocation, setIncludeLocation] = useState(false);
  // Readings have no place in a KML file.
  const offered = formats.filter((f) => kind !== 'telemetry' || f.value !== 'kml'),
    format = offered.some((f) => f.value === chosenFormat) ? chosenFormat : 'geojson';
  const blocked =
    kind === 'positions' && !includeLocation
      ? 'This is a list of locations. Turn on “Include locations” first.'
      : actions.wait;
  const start = () =>
    actions.run(
      'Exporting',
      async () => {
        const to = Date.now();
        const file = await api<ExportFile>('observe/export', radio, {
          format,
          kind,
          includeLocation,
          from: new Date(to - range * 1000).toISOString(),
          to: new Date(to).toISOString(),
        });
        return (await save(`observe-${format}`, file.content)) ? 'The file was saved.' : 'Nothing was exported.';
      },
      {
        question: includeLocation
          ? {
              title: 'Include locations in the export?',
              text: 'Anyone with the file can see where these radios were.',
              confirm: 'Export with locations',
            }
          : undefined,
      },
    );
  return (
    <SlideOut
      title="Export"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button variant="primary" disabledReason={blocked} onClick={start}>
            Export…
          </Button>
        </>
      }
    >
      <Field label="What">
        {(link) => <Select {...link} value={kind} onChange={(v) => setKind(v as ExportKind)} options={kinds} />}
      </Field>
      <Field label="Format">
        {(link) => <Select {...link} value={format} onChange={(v) => setFormat(v as ExportFormat)} options={offered} />}
      </Field>
      <Field label="Time">
        {(link) => (
          <Select
            {...link}
            value={String(range)}
            onChange={(v) => setRange(Number(v))}
            options={RANGES.map(([label, value]) => ({ value: String(value), label }))}
          />
        )}
      </Field>
      <Switch checked={includeLocation} onChange={setIncludeLocation} label="Include locations" />
      <p className="feature-note">
        The file has only what this radio heard. It does not say which radio that was, and MeshCore keys are shortened.
      </p>
      {kind === 'positions' && !includeLocation && <p className="feature-note">{blocked}</p>}
      <Outcome actions={actions} />
    </SlideOut>
  );
}
