import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../../bridge/api';
import { RANGES, type ObservedNode, type Position } from '../../observe/contract';
import { trailSegments } from '../../observe/geo';
import { mapRequest } from '../../observe/host';
import { MapView } from '../../observe/map';
import { mapChoices, type MapChoice } from '../../observe/maps';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { InfoButton } from '../../ui/InfoButton';
import { Select } from '../../ui/Select';
import { TechnicalDetails } from '../TechnicalDetails';
import { distanceText, isPlaced, nodeName, toggleSelected, type PlacedNode } from './observations';
import type { NodeActions } from './useNodeActions';
import { useObserved, type Maps } from './useObservations';

/** Tiles and styles come from the map handler on the Wails asset server at /maps/ (same origin, no token). */
const mapHost = {
  styleUrl: (id: string) => new URL(`/maps/style/${encodeURIComponent(id)}`, location.href).href,
  resource: (url: string) => mapRequest(url, location.href, '/maps/'),
  workerUrl: 'maplibre-gl-worker.js',
};
type Track = { node: string; seconds: number };
export type Centre = { node: string };

/** The offline map beside the nodes on it and the ones that cannot be. The list does everything the markers do. */
export function MapTab({
  radio,
  nodes,
  all,
  maps,
  onImport,
  actions,
  selected,
  onSelect,
  centre,
  onCentre,
  onDetails,
}: {
  radio: string;
  /** After the search and the filter; the selection and its track stay when they leave a node out. */
  nodes: ObservedNode[];
  all: ObservedNode[];
  maps: Maps;
  onImport: () => void;
  actions: NodeActions;
  selected: string[];
  onSelect: (nodes: string[]) => void;
  /** The node to move into the middle; every request is a new object. */
  centre?: Centre;
  onCentre: (c: Centre) => void;
  onDetails: (node: string) => void;
}) {
  const [packageID, setPackageID] = useState(''),
    [track, setTrack] = useState<Track>(),
    [problem, setProblem] = useState<{ error: string; usable: boolean }>();
  const choices = mapChoices(maps.value?.packages ?? []),
    shown = choices.find((p) => p.id === packageID) ?? choices[0];
  const placed = nodes.filter(isPlaced),
    unplaced = nodes.filter((n) => !isPlaced(n));
  const chosen = selected
    .map((id) => all.find((n) => n.node === id))
    .filter((n): n is PlacedNode => !!n && isPlaced(n));
  const tracked = track && chosen.find((n) => n.node === track.node) ? track : undefined;
  const points = useObserved(
    useCallback(async () => {
      if (!tracked) return undefined;
      const to = Date.now(),
        from = to - tracked.seconds * 1000;
      const found = await api<Position[] | null>(
        `observe/positions?node=${encodeURIComponent(tracked.node)}&from=${from}&to=${to}&limit=10000`,
        radio,
      );
      return { of: tracked, positions: found ?? [] };
      // The track object changes with every choice; its content decides what is read.
    }, [radio, tracked?.node, tracked?.seconds]),
    15000,
  );
  const positions = tracked && points.value?.of.node === tracked.node ? points.value.positions : undefined;
  return (
    <div className="nodes__split">
      <div className="nodes__main">
        {choices.length > 1 && (
          <Select
            aria-label="Map"
            value={shown.id}
            onChange={setPackageID}
            options={choices.map((p) => ({ value: p.id, label: p.name }))}
          />
        )}
        {maps.error && (
          <Banner variant="error" inline title="The offline maps could not be read">
            <TechnicalDetails>{maps.error}</TechnicalDetails>
          </Banner>
        )}
        {problem && (
          <Banner
            variant="warning"
            inline
            title={problem.usable ? 'A part of the map could not be drawn' : 'The map cannot be drawn on this computer'}
          >
            {!problem.usable && 'The list beside it has the same nodes.'}
            <TechnicalDetails>{problem.error}</TechnicalDetails>
          </Banner>
        )}
        {shown ? (
          <>
            <MapCanvas
              pkg={shown}
              nodes={placed}
              selected={selected}
              positions={positions}
              centre={centre}
              onSelect={(id) => onSelect(toggleSelected(selected, id))}
              onProblem={setProblem}
            />
            <p className="nodes__attribution">Map data: {shown.attribution || 'the file does not say who made it'}</p>
          </>
        ) : (
          maps.value && (
            <EmptyState
              icon="map"
              title="No offline map yet"
              action={
                <Button variant="primary" icon="upload" disabledReason={actions.wait} onClick={onImport}>
                  Import a map…
                </Button>
              }
            >
              MeshBridge draws maps only from files on this computer and never loads one from the internet. Import a
              PMTiles file (.pmtiles) of your area to see the nodes on it.
            </EmptyState>
          )
        )}
      </div>
      <aside className="nodes__side" aria-label="Nodes of the map">
        <Selection
          chosen={chosen}
          track={tracked}
          onTrack={setTrack}
          found={positions?.length}
          error={points.error}
          onDetails={onDetails}
        />
        <h3>With a location ({placed.length})</h3>
        <ul className="nodes__list">
          {placed.map((n) => (
            <li key={n.node}>
              <button
                type="button"
                className="nodes__pick"
                aria-pressed={selected.includes(n.node)}
                onClick={() => {
                  onSelect(toggleSelected(selected, n.node));
                  if (!selected.includes(n.node)) onCentre({ node: n.node });
                }}
              >
                {nodeName(n)}
              </button>
            </li>
          ))}
        </ul>
        <h3>
          Without a location ({unplaced.length}){' '}
          <InfoButton label="nodes without a location">
            These nodes have not sent where they are. MeshBridge never guesses a place, so they are not on the map.
          </InfoButton>
        </h3>
        <ul className="nodes__list" aria-label="Without a location">
          {unplaced.map((n) => (
            <li key={n.node}>
              <button type="button" className="nodes__pick" onClick={() => onDetails(n.node)}>
                {nodeName(n)}
              </button>
            </li>
          ))}
        </ul>
      </aside>
    </div>
  );
}

/** The one or two selected nodes: the distance between them and where one of them has been. */
function Selection({
  chosen,
  track,
  onTrack,
  found,
  error,
  onDetails,
}: {
  chosen: PlacedNode[];
  track?: Track;
  onTrack: (t?: Track) => void;
  found?: number;
  error: string;
  onDetails: (node: string) => void;
}) {
  if (!chosen.length)
    return <p className="feature-note">Select a node to see where it has been, or two to measure the distance.</p>;
  return (
    <section className="nodes__selection mb-surface" aria-label="Selected">
      {chosen.map((n) => (
        <div key={n.node} className="nodes__chosen">
          <strong>{nodeName(n)}</strong>
          <Button size="sm" variant="ghost" aria-label={`Details of ${nodeName(n)}`} onClick={() => onDetails(n.node)}>
            Details
          </Button>
          <Button
            size="sm"
            aria-pressed={track?.node === n.node}
            aria-label={`Track of ${nodeName(n)}`}
            onClick={() => onTrack(track?.node === n.node ? undefined : { node: n.node, seconds: 86400 })}
          >
            Track
          </Button>
        </div>
      ))}
      {chosen.length === 2 && (
        <p>
          Distance: <strong>{distanceText(chosen[0], chosen[1])}</strong>
        </p>
      )}
      {track && (
        <>
          <Select
            aria-label="Time of the track"
            value={String(track.seconds)}
            onChange={(v) => onTrack({ ...track, seconds: Number(v) })}
            options={RANGES.map(([label, seconds]) => ({ value: String(seconds), label }))}
          />
          <p role="status">
            {found === undefined ? 'Reading the track…' : found === 1 ? '1 place reported' : `${found} places reported`}
          </p>
        </>
      )}
      {error && (
        <Banner variant="error" inline title="The track could not be read">
          <TechnicalDetails>{error}</TechnicalDetails>
        </Banner>
      )}
    </section>
  );
}

/** Keeps one MapView (observe/map.ts) in step with what the page shows. */
function MapCanvas({
  pkg,
  nodes,
  selected,
  positions,
  centre,
  onSelect,
  onProblem,
}: {
  pkg: MapChoice;
  nodes: PlacedNode[];
  selected: string[];
  positions?: Position[];
  centre?: Centre;
  onSelect: (node: string) => void;
  onProblem: (p?: { error: string; usable: boolean }) => void;
}) {
  const canvas = useRef<HTMLDivElement>(null),
    view = useRef<MapView>(),
    select = useRef(onSelect);
  select.current = onSelect;
  useEffect(() => {
    onProblem(undefined);
    const v = new MapView(
      mapHost,
      canvas.current!,
      (id) => select.current(id),
      (error, usable) => onProblem({ error, usable }),
    );
    view.current = v;
    v.show(pkg);
    return () => {
      view.current = undefined;
      v.destroy();
    };
    // The list is read again and again; only another file needs another map.
  }, [pkg.id, onProblem]);
  useEffect(() => view.current?.setNodes(nodes, new Set(selected)));
  useEffect(() => void view.current?.setTrail(trailSegments(positions ?? [])), [positions, pkg.id]);
  const latest = useRef(nodes);
  latest.current = nodes;
  useEffect(() => {
    const place = latest.current.find((n) => n.node === centre?.node)?.position;
    if (place) view.current?.centreOn(place.lat, place.lon);
  }, [centre, pkg.id]);
  return <div ref={canvas} className="obs-map-canvas" />;
}
