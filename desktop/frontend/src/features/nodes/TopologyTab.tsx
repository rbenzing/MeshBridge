import React, { useCallback, useState } from 'react';
import { api } from '../../bridge/api';
import type { Protocol } from '../../bridge/types';
import {
  traceable,
  type Link,
  type ObservedNode,
  type RouteRecord,
  type TracerouteResult,
} from '../../observe/contract';
import { topologySvg } from '../../observe/draw';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { Combobox } from '../../ui/Combobox';
import { EmptyState } from '../../ui/EmptyState';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { Segmented } from '../../ui/Segmented';
import { Table } from '../../ui/Table';
import { TechnicalDetails } from '../TechnicalDetails';
import { Drawing } from './Drawing';
import { agoText, linkText, nodeName, shortNode } from './observations';
import { Routes } from './Routes';
import type { NodeActions } from './useNodeActions';
import { useObserved } from './useObservations';

const drawn = {
  title: (nodes: number, confirmed: number, others: number) =>
    `${nodes} nodes, ${confirmed} direct radio links and ${others} routes or possible hops. The list has the same links.`,
  // What a line without a number means is said once, below the graph.
  link: (l: Link) => (l.confirmed && l.snr !== undefined ? `${l.snr} dB` : ''),
};
const orDash = (value: number | undefined) => value ?? '–';

/** Which nodes hear each other, as far as this radio knows, and the traceroute that finds out more. */
export function TopologyTab({
  radio,
  protocol,
  ready,
  self,
  nodes,
  links,
  name,
  target,
  onTarget,
  actions,
  onTraced,
}: {
  radio: string;
  protocol?: Protocol;
  ready: boolean;
  self?: string;
  nodes: ObservedNode[];
  links: Link[];
  name: (id: string) => string;
  /** The node a traceroute goes to. */
  target: string;
  onTarget: (node: string) => void;
  actions: NodeActions;
  onTraced: () => Promise<void>;
}) {
  const [view, setView] = useState<'graph' | 'list'>('graph');
  const meshcore = protocol === 'meshcore';
  const make = useCallback(() => topologySvg(nodes, links, name, drawn), [nodes, links, name]);
  const targets = nodes.filter((n) => n.node !== self && (!meshcore || traceable(n, links)));
  const chosen = targets.some((n) => n.node === target) ? target : '';
  const routes = useObserved(
    useCallback(async () => {
      if (!chosen) return undefined;
      const found = await api<RouteRecord[] | null>(
        `observe/routes?node=${encodeURIComponent(chosen)}&limit=20`,
        radio,
      );
      return { to: chosen, found: found ?? [] };
    }, [radio, chosen]),
    5000,
  );
  const trace = () =>
    actions.run(
      `Traceroute to ${name(chosen)}`,
      async () => {
        const r = await api<TracerouteResult>('observe/traceroute', radio, {
          identity: self,
          node: chosen,
          confirm: true,
        });
        await Promise.all([onTraced(), routes.refresh()]);
        return `${name(chosen)} answered after ${(r.durationMs / 1000).toFixed(1)} s.`;
      },
      {
        question: {
          title: `Send a traceroute to ${name(chosen)}?`,
          text: 'It is sent by radio, and every node that passes it on reports back.',
          facts: [['Radio', radio]],
          confirm: 'Send',
        },
        seconds: 60,
      },
    );
  const blocked = !ready || !self ? 'Connect this radio to send a traceroute.' : actions.wait;
  return (
    <div className="nodes__split">
      <div className="nodes__main">
        <div className="feature-actions">
          <Segmented
            legend="Show the links as"
            hideLegend
            value={view}
            onChange={setView}
            options={[
              { value: 'graph', label: 'Graph' },
              { value: 'list', label: 'List' },
            ]}
          />
          <InfoButton label="the links">
            Only links this radio has evidence for, not the whole mesh. The number on a line is the signal to noise
            ratio the receiving node measured, one for each direction. Two nodes joined by a dashed line may not hear
            each other.
          </InfoButton>
        </div>
        {!links.length ? (
          <EmptyState icon="route" title="No links known yet">
            Links appear when nodes report their neighbours or answer a traceroute.
          </EmptyState>
        ) : view === 'graph' ? (
          <>
            <Drawing make={make} className="nodes__graph" />
            <p className="nodes__legend">
              <span className="nodes__line">Direct radio link</span>
              <span className="nodes__line nodes__line--path">Known route or possible hop, not a direct link</span>
            </p>
          </>
        ) : (
          <Table
            caption="Links"
            captionHidden
            rows={links}
            rowKey={(l) => `${l.a} ${l.b} ${l.kind}`}
            columns={[
              { key: 'a', header: 'From', rowHeader: true, render: (l) => name(l.a) },
              { key: 'b', header: 'To, where it was measured', render: (l) => name(l.b) },
              { key: 'kind', header: 'What is known', render: linkText },
              { key: 'snr', header: 'SNR (dB)', align: 'end', render: (l) => orDash(l.snr) },
              { key: 'rssi', header: 'RSSI (dBm)', align: 'end', render: (l) => orDash(l.rssi) },
              { key: 'seen', header: 'Seen', render: (l) => agoText(l.observedAt) },
            ]}
          />
        )}
      </div>
      <section className="nodes__side nodes__side--boxed mb-surface" aria-labelledby="traceroute-title">
        <h2 id="traceroute-title">
          Traceroute{' '}
          <InfoButton label="traceroutes">
            {meshcore
              ? 'Asks every repeater on the way to report how well it heard the packet. MeshCore can trace saved repeaters the radio knows a route to. Repeaters on the way are named by the start of their key, which more than one can share.'
              : 'Asks every node on the way to report how well it heard the packet. A node that does not report leaves a possible hop.'}{' '}
            It transmits, and a radio may send one every 30 seconds.
          </InfoButton>
        </h2>
        {targets.length ? (
          <>
            <Field label="To">
              {(link) => (
                <Combobox
                  {...link}
                  label="Nodes to trace"
                  placeholder="Name or ID"
                  value={chosen}
                  onChange={onTarget}
                  options={targets.map((n) => ({
                    value: n.node,
                    label: nodeName(n),
                    description: shortNode(n.node),
                  }))}
                />
              )}
            </Field>
            <Button
              variant="primary"
              icon="route"
              disabledReason={blocked ?? (chosen ? undefined : 'Choose a node first.')}
              onClick={trace}
            >
              Send traceroute
            </Button>
          </>
        ) : (
          <p className="feature-note">
            {meshcore
              ? 'There is nothing to trace yet: this needs a saved repeater the radio knows a route to.'
              : 'There is nobody to trace yet.'}
          </p>
        )}
        {routes.error && (
          <Banner variant="error" inline title="Earlier traceroutes could not be read">
            <TechnicalDetails>{routes.error}</TechnicalDetails>
          </Banner>
        )}
        {chosen &&
          routes.value?.to === chosen &&
          (routes.value.found.length ? (
            <Routes routes={routes.value.found} name={name} />
          ) : (
            <p className="feature-note">No traceroute to {name(chosen)} yet.</p>
          ))}
      </section>
    </div>
  );
}
