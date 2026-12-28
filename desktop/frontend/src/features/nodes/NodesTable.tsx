import React, { useState } from 'react';
import type { ObservedNode } from '../../observe/contract';
import { EmptyState } from '../../ui/EmptyState';
import { Table } from '../../ui/Table';
import { Tag } from '../../ui/Tag';
import {
  agoText,
  batteryText,
  isPlaced,
  nextSort,
  nodeName,
  shortNode,
  sortNodes,
  type NodeSort,
  type SortKey,
} from './observations';

const orDash = (value: string | number | undefined) => value ?? '–';

/** Every node the radio has heard; the name opens its details. */
export function NodesTable({
  nodes,
  self,
  filtered,
  open,
  onOpen,
}: {
  nodes: ObservedNode[];
  self?: string;
  /** Some nodes are left out by the search or the filter. */
  filtered: boolean;
  open?: string;
  onOpen: (node: string) => void;
}) {
  const [sort, setSort] = useState<NodeSort>({ key: 'heard', direction: 'descending' });
  return (
    <Table
      caption="Nodes"
      captionHidden
      rows={sortNodes(nodes, sort)}
      rowKey={(n) => n.node}
      selectedKey={open}
      sort={sort}
      onSort={(key) => setSort(nextSort(sort, key as SortKey))}
      empty={
        filtered ? (
          <EmptyState icon="search" title="No node matches">
            Change the search or the filter to see other nodes.
          </EmptyState>
        ) : (
          <EmptyState icon="radio-tower" title="No nodes heard yet">
            Nodes appear here as soon as this radio hears them. That can take a while in a quiet mesh.
          </EmptyState>
        )
      }
      columns={[
        {
          key: 'name',
          header: 'Name',
          sortable: true,
          rowHeader: true,
          render: (n) => (
            <>
              <button type="button" className="feature-link" onClick={() => onOpen(n.node)}>
                {nodeName(n)}
              </button>{' '}
              {n.node === self && <Tag>This radio</Tag>}
            </>
          ),
        },
        {
          key: 'id',
          header: 'ID',
          sortable: true,
          render: (n) => <span className="feature-key">{shortNode(n.node)}</span>,
        },
        { key: 'heard', header: 'Last heard', sortable: true, render: (n) => agoText(n.lastHeard) },
        { key: 'hops', header: 'Hops', align: 'end', sortable: true, render: (n) => orDash(n.hops) },
        { key: 'snr', header: 'SNR (dB)', align: 'end', sortable: true, render: (n) => orDash(n.snr) },
        { key: 'rssi', header: 'RSSI (dBm)', align: 'end', sortable: true, render: (n) => orDash(n.rssi) },
        {
          key: 'battery',
          header: 'Battery',
          align: 'end',
          sortable: true,
          render: (n) => orDash(n.battery === undefined ? undefined : batteryText(n.battery)),
        },
        { key: 'location', header: 'Location', render: (n) => (isPlaced(n) ? 'Known' : '–') },
      ]}
    />
  );
}
