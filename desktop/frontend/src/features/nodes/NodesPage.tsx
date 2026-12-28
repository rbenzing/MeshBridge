import React, { useEffect, useMemo, useState } from 'react';
import { api } from '../../bridge/api';
import { nodeID } from '../../bridge/identity';
import { importMapPackage } from '../../bridge/native';
import type { State } from '../../bridge/types';
import type { Link, ObservedNode } from '../../observe/contract';
import '../../observe/observe.css';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { SearchField } from '../../ui/SearchField';
import { Select } from '../../ui/Select';
import { Tabs, tabPanelProps, type TabItem } from '../../ui/Tabs';
import '../features.css';
import { TechnicalDetails } from '../TechnicalDetails';
import { ContactsTab } from './ContactsTab';
import { DataTab } from './DataTab';
import { ExportPanel } from './ExportPanel';
import { MapTab, type Centre } from './MapTab';
import { NodeDetails } from './NodeDetails';
import './nodes.css';
import { NodesTable } from './NodesTable';
import { filterNodes, namer, nodeFilters, type NodeFilter } from './observations';
import { Outcome } from './Outcome';
import { TelemetryTab } from './TelemetryTab';
import { TopologyTab } from './TopologyTab';
import { useNodeActions, type NodeActions } from './useNodeActions';
import { useMaps, useObservations } from './useObservations';

const tabs = [
  { id: 'nodes', label: 'Nodes' },
  { id: 'map', label: 'Map' },
  { id: 'topology', label: 'Topology' },
  { id: 'telemetry', label: 'Readings' },
  { id: 'contacts', label: 'Contacts' },
  { id: 'data', label: 'Maps & data' },
] satisfies TabItem[];
export type NodesTab = 'nodes' | 'map' | 'topology' | 'telemetry' | 'contacts' | 'data';
export type NodesPageProps = {
  radio: string;
  state?: State;
  tab: NodesTab;
  onTab: (t: NodesTab) => void;
  /** Opens a contact on the Remote nodes page. */
  onAdminister: (key: string) => void;
  /** Opens a conversation on the Messages page. */
  onWrite: (conversation: string) => void;
};
const none: { nodes: ObservedNode[]; links: Link[] } = { nodes: [], links: [] };

/**
 * Nodes & map (docs/ux/03 §4.5): what this radio has heard, where it is, how it is connected and what it measured. This
 * part stays while another page is open, because a traceroute can take a minute; everything that reads is in NodesView.
 */
export function NodesPage({ shown, ...props }: NodesPageProps & { shown: boolean }) {
  const actions = useNodeActions(props.radio);
  return shown ? <NodesView {...props} actions={actions} /> : null;
}

function NodesView({
  radio,
  state,
  tab: wantedTab,
  onTab,
  onAdminister,
  onWrite,
  actions,
}: NodesPageProps & { actions: NodeActions }) {
  const protocol = state?.spec?.protocol,
    core = state?.meshcore;
  const observed = useObservations(radio),
    maps = useMaps(radio);
  const { nodes, links } = observed.value ?? none;
  // Traceroute names this radio: the Meshtastic node as !xxxxxxxx, or the public key of the MeshCore companion.
  const self = protocol === 'meshtastic' && state?.local ? nodeID(state.local) : core?.self?.key;
  const name = useMemo(() => namer(nodes, self), [nodes, self]);
  const [query, setQuery] = useState(''),
    [filter, setFilter] = useState<NodeFilter>('all'),
    [detailed, setDetailed] = useState<string>(),
    [exporting, setExporting] = useState(false),
    [selected, setSelected] = useState<string[]>([]),
    [centre, setCentre] = useState<Centre>(),
    [target, setTarget] = useState(''),
    [measured, setMeasured] = useState(''),
    [contact, setContact] = useState<string>();
  // Only MeshCore radios keep contacts.
  const offered = useMemo(() => tabs.filter((t) => t.id !== 'contacts' || protocol === 'meshcore'), [protocol]),
    tab = offered.some((t) => t.id === wantedTab) ? wantedTab : 'nodes';
  const matching = useMemo(() => filterNodes(nodes, query, filter), [nodes, query, filter]);
  const node = nodes.find((n) => n.node === detailed);

  const { clear } = actions;
  const close = () => {
    clear();
    setDetailed(undefined);
    setExporting(false);
  };
  const show = (next: NodesTab) => {
    close();
    setContact(undefined);
    onTab(next);
  };
  const details = (id: string) => {
    close();
    setDetailed(id);
  };
  // The readings start with this radio, or with whoever was heard last.
  useEffect(() => {
    if (!measured && nodes.length) setMeasured(nodes.find((n) => n.node === self)?.node ?? nodes[0].node);
  }, [measured, nodes, self]);

  const importMap = () =>
    actions.run(
      'Importing a map',
      async () => {
        const file = await importMapPackage();
        await maps.refresh();
        return file ? `${file} was imported.` : 'No file was chosen.';
      },
      { seconds: 120 },
    );
  const remove = (id?: string) =>
    actions.run(
      'Deleting observations',
      async () => {
        const { deleted } = await api<{ deleted: number }>(
          'observe/delete',
          radio,
          id ? { node: id, confirm: true } : { all: true, confirm: true },
        );
        if (id) setDetailed(undefined);
        await observed.refresh();
        return deleted === 1 ? 'One stored entry was deleted.' : `${deleted} stored entries were deleted.`;
      },
      {
        question: id
          ? `Delete everything that is stored about ${name(id)} on radio "${radio}"? This cannot be undone. The node appears again when it is heard.`
          : `Delete everything radio "${radio}" has heard? This cannot be undone. Messages and contacts stay.`,
      },
    );

  const panel = () => {
    if (tab === 'contacts')
      return state?.ready && core ? (
        <ContactsTab
          key={`${core.self.key} ${contact}`}
          radio={radio}
          core={core}
          initial={contact}
          onAdminister={onAdminister}
        />
      ) : (
        <EmptyState icon="inbox" title="Contacts are on the radio">
          Connect this radio to see and change its contacts.
        </EmptyState>
      );
    if (!observed.value) return observed.error ? null : <p role="status">Reading what this radio heard…</p>;
    switch (tab) {
      case 'nodes':
        return (
          <NodesTable
            nodes={matching}
            self={self}
            filtered={matching.length < nodes.length}
            open={detailed}
            onOpen={details}
          />
        );
      case 'map':
        return (
          <MapTab
            radio={radio}
            nodes={matching}
            all={nodes}
            maps={maps}
            onImport={importMap}
            actions={actions}
            selected={selected}
            onSelect={setSelected}
            centre={centre}
            onCentre={setCentre}
            onDetails={details}
          />
        );
      case 'topology':
        return (
          <TopologyTab
            radio={radio}
            protocol={protocol}
            ready={!!state?.ready}
            self={self}
            nodes={nodes}
            links={links}
            name={name}
            target={target}
            onTarget={setTarget}
            actions={actions}
            onTraced={observed.refresh}
          />
        );
      case 'telemetry':
        return <TelemetryTab radio={radio} nodes={nodes} node={measured} onNode={setMeasured} />;
      case 'data':
        return (
          <DataTab radio={radio} nodes={nodes} maps={maps} onImport={importMap} onDelete={remove} actions={actions} />
        );
    }
  };
  const searchable = tab === 'nodes' || tab === 'map';
  return (
    // Contacts and data are panels that take the height they need; the other tabs fill the window.
    <div className="nodes" data-fill={(tab !== 'contacts' && tab !== 'data') || undefined}>
      <Tabs label="Nodes" prefix="nodes" tabs={offered} selected={tab} onSelect={(id) => show(id as NodesTab)} />
      <div {...tabPanelProps('nodes', tab)} className="nodes__panel">
        {tab !== 'contacts' && tab !== 'data' && (
          <div className="nodes__tools">
            {searchable && (
              <>
                <SearchField label="Search nodes" placeholder="Name or ID" onSearch={setQuery} />
                <Select
                  aria-label="Show"
                  value={filter}
                  onChange={(v) => setFilter(v as NodeFilter)}
                  options={nodeFilters}
                />
                <span role="status" className="feature-note">
                  {matching.length === nodes.length
                    ? `${nodes.length} ${nodes.length === 1 ? 'node' : 'nodes'}`
                    : `${matching.length} of ${nodes.length} nodes`}
                </span>
              </>
            )}
            <span className="feature-actions__end">
              <Button
                icon="download"
                disabledReason={nodes.length ? undefined : 'There is nothing to export yet.'}
                onClick={() => {
                  close();
                  setExporting(true);
                }}
              >
                Export…
              </Button>
            </span>
          </div>
        )}
        {observed.error && (
          <Banner variant="error" inline title="What this radio heard could not be read">
            <TechnicalDetails>{observed.error}</TechnicalDetails>
          </Banner>
        )}
        {!node && !exporting && <Outcome actions={actions} />}
        {panel()}
      </div>
      {node && (
        <NodeDetails
          key={node.node}
          radio={radio}
          state={state}
          node={node}
          self={self}
          name={name}
          actions={actions}
          onClose={close}
          onMap={() => {
            show('map');
            setSelected([node.node]);
            setCentre({ node: node.node });
          }}
          onReadings={() => {
            show('telemetry');
            setMeasured(node.node);
          }}
          onTrace={() => {
            show('topology');
            setTarget(node.node);
          }}
          onWrite={onWrite}
          onContact={(key) => {
            show('contacts');
            setContact(key);
          }}
          onAdminister={onAdminister}
          onDelete={() => remove(node.node)}
        />
      )}
      {exporting && <ExportPanel radio={radio} actions={actions} onClose={close} />}
    </div>
  );
}
