import React, { useCallback, useState } from 'react';
import { api } from '../../bridge/api';
import type { Radio } from '../../bridge/types';
import type { MapPackage, Retention, Stats } from '../../observe/contract';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { NumberField } from '../../ui/NumberField';
import { Panel } from '../../ui/Panel';
import { Select } from '../../ui/Select';
import { count } from '../format';
import { importMap } from '../nodes/importMap';
import type { NodeActions } from '../nodes/useNodeActions';
import { useMaps, useObserved } from '../nodes/useObservations';
import { TechnicalDetails } from '../TechnicalDetails';

/**
 * Maps & data (docs/ux/03 §4.12): the offline maps, how long observations are kept, and deleting what a radio heard.
 * What is stored about a single node is deleted from its details on Nodes & map.
 */
export function DataTab({ radios, active, actions }: { radios: Radio[]; active: string; actions: NodeActions }) {
  return (
    <div className="feature-columns">
      <MapsPanel radio={active} actions={actions} />
      <div className="feature-page">
        <RetentionPanel radio={active} actions={actions} />
        <HeardPanel radios={radios} active={active} actions={actions} />
      </div>
    </div>
  );
}

/** Deletes everything one radio heard, and says when some of it could not be kept. */
function HeardPanel({ radios, active, actions }: { radios: Radio[]; active: string; actions: NodeActions }) {
  const [chosen, setChosen] = useState(active);
  const radio = radios.some((r) => r.id === chosen) ? chosen : active;
  const stats = useObserved(
    useCallback(() => api<Stats>('observe/stats', radio), [radio]),
    10000,
  ).value;
  const remove = () =>
    actions.run(
      `Deleting what ${radio} heard`,
      async () => {
        const { deleted } = await api<{ deleted: number }>('observe/delete', radio, { all: true, confirm: true });
        return deleted === 1 ? 'One stored entry was deleted.' : `${count(deleted)} stored entries were deleted.`;
      },
      {
        question: {
          title: `Delete everything ${radio} has heard?`,
          text: 'This cannot be undone. Messages and contacts stay.',
          confirm: 'Delete',
          destructive: true,
        },
      },
    );
  return (
    <Panel
      title="Delete what was heard"
      actions={
        <InfoButton label="deleting what was heard">
          This deletes the nodes, locations, readings and links that one radio heard. Messages and contacts stay. To
          delete a single node, open it on Nodes &amp; map.
        </InfoButton>
      }
    >
      <div className="feature-body">
        <div className="feature-actions">
          <Select
            aria-label="Radio"
            value={radio}
            onChange={setChosen}
            options={radios.map((r) => ({ value: r.id, label: r.id }))}
          />
          <Button variant="danger-secondary" disabledReason={actions.wait} onClick={remove}>
            Delete everything it heard…
          </Button>
        </div>
        {!!stats && stats.dropped + stats.failed > 0 && (
          <Banner variant="warning" inline title="Some observations were not stored">
            {stats.lastError && <TechnicalDetails>{stats.lastError}</TechnicalDetails>}
          </Banner>
        )}
        {!!stats?.rejected && (
          <p className="feature-note">
            {count(stats.rejected)} {stats.rejected === 1 ? 'value was' : 'values were'} left out since MeshBridge
            started, because they cannot be right, for example a location outside the world.
          </p>
        )}
      </div>
    </Panel>
  );
}

/** The offline maps on this computer. Any radio can ask for them; they belong to none. */
function MapsPanel({ radio, actions }: { radio: string; actions: NodeActions }) {
  const maps = useMaps(radio);
  const remove = (p: MapPackage) =>
    actions.run(
      `Deleting the map ${p.name}`,
      async () => {
        await api('maps/delete', radio, { id: p.id, confirm: true });
        await maps.refresh();
        return `${p.name} was deleted.`;
      },
      {
        question: {
          title: 'Delete this offline map?',
          text: 'MeshBridge deletes its copy. The file you imported it from stays.',
          facts: [['Map', p.name]],
          confirm: 'Delete',
          destructive: true,
        },
      },
    );
  const { packages = [], problems = [] } = maps.value ?? {};
  return (
    <Panel
      title="Offline maps"
      actions={
        <>
          <InfoButton label="offline maps">
            MeshBridge draws maps only from PMTiles files on this computer and never loads one from the internet. Every
            radio uses the same maps. Check the licence of a map before you share a picture of it.
          </InfoButton>
          <Button size="sm" icon="upload" disabledReason={actions.wait} onClick={() => importMap(actions, maps)}>
            Import a map…
          </Button>
        </>
      }
    >
      <div className="feature-body">
        {maps.error && (
          <Banner variant="error" inline title="The offline maps could not be read">
            <TechnicalDetails>{maps.error}</TechnicalDetails>
          </Banner>
        )}
        {problems.length > 0 && (
          <Banner
            variant="warning"
            inline
            title={problems.length === 1 ? 'One map file is not used' : `${problems.length} map files are not used`}
          >
            Import the map again if you miss it.
            <TechnicalDetails>{problems.join('\n')}</TechnicalDetails>
          </Banner>
        )}
        {packages.length ? (
          <ul className="feature-list" aria-label="Offline maps">
            {packages.map((p) => (
              <li key={p.id}>
                <div className="feature-list__head">
                  <h3>{p.name}</h3>
                  <span className="feature-note">{megabytes(p.sizeBytes)}</span>
                  <Button
                    size="sm"
                    variant="danger-secondary"
                    disabledReason={actions.wait}
                    aria-label={`Delete ${p.name}`}
                    onClick={() => remove(p)}
                  >
                    Delete…
                  </Button>
                </div>
                <span className="feature-note">
                  Imported {new Date(p.importedAt).toLocaleDateString()}. Map data:{' '}
                  {p.attribution || 'the file does not say who made it'}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          maps.value && <p className="feature-note">No map is installed yet.</p>
        )}
      </div>
    </Panel>
  );
}
const megabytes = (bytes: number) => {
  const mb = bytes / 1048576;
  return mb < 0.1 ? 'Less than 0.1 MB' : `${mb < 10 ? mb.toFixed(1) : count(Math.round(mb))} MB`;
};

const limits: { key: keyof Retention; label: string; unit?: string; min: number; max: number }[] = [
  { key: 'positionDays', label: 'Locations', unit: 'days', min: 1, max: 3650 },
  { key: 'telemetryDays', label: 'Readings', unit: 'days', min: 1, max: 3650 },
  { key: 'linkDays', label: 'Links', unit: 'days', min: 1, max: 3650 },
  { key: 'maxRowsPerRadio', label: 'At most, of each kind', unit: 'entries', min: 1000, max: 2000000 },
];

/** How long observations are kept, for every radio. */
function RetentionPanel({ radio, actions }: { radio: string; actions: NodeActions }) {
  const [draft, setDraft] = useState<Partial<Record<keyof Retention, string>>>({});
  const stored = useObserved(
    useCallback(() => api<Retention>('observe/retention', radio), [radio]),
    30000,
  );
  const value = (key: keyof Retention) => draft[key] ?? (stored.value ? String(stored.value[key]) : '');
  const wrong = ({ key, min, max }: (typeof limits)[number]) => {
    const text = value(key),
      n = Number(text);
    return text && Number.isInteger(n) && n >= min && n <= max
      ? undefined
      : `Enter a whole number from ${count(min)} to ${count(max)}.`;
  };
  const changed = limits.some(({ key }) => stored.value && value(key) !== String(stored.value[key]));
  const blocked = !changed
    ? 'Nothing was changed.'
    : limits.some(wrong)
      ? 'Correct the marked values first.'
      : actions.wait;
  const apply = () =>
    actions.run(
      'Changing how long observations are kept',
      async () => {
        const body = Object.fromEntries(limits.map(({ key }) => [key, Number(value(key))]));
        await api('observe/retention/set', radio, body);
        await stored.refresh();
        setDraft({});
        return 'The new limits are in use.';
      },
      {
        question: {
          title: 'Use these limits for all radios?',
          text: 'Observations beyond them are deleted now and cannot be brought back.',
          confirm: 'Use these limits',
          destructive: true,
        },
      },
    );
  return (
    <Panel
      title="Keep observations for"
      actions={
        <InfoButton label="how long observations are kept">
          MeshBridge deletes older observations by itself. The limits are the same for every radio; messages are not
          affected.
        </InfoButton>
      }
    >
      <div className="feature-body">
        {stored.error && (
          <Banner variant="error" inline title="The limits could not be read">
            <TechnicalDetails>{stored.error}</TechnicalDetails>
          </Banner>
        )}
        {stored.value && (
          <>
            <div className="settings__limits">
              {limits.map((l) => (
                <Field key={l.key} label={l.label} error={wrong(l)}>
                  {(link) => (
                    <NumberField
                      {...link}
                      integer
                      min={l.min}
                      max={l.max}
                      unit={l.unit}
                      value={value(l.key)}
                      onChange={(v) => setDraft((d) => ({ ...d, [l.key]: v }))}
                    />
                  )}
                </Field>
              ))}
            </div>
            <div className="feature-actions">
              <Button variant="primary" disabledReason={blocked} onClick={apply}>
                Save…
              </Button>
            </div>
          </>
        )}
      </div>
    </Panel>
  );
}
