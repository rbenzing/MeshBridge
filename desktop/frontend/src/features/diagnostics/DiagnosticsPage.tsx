import React, { useState, type ReactNode } from 'react';
import type { Protocol, State } from '../../bridge/types';
import { EmptyState } from '../../ui/EmptyState';
import { Tabs, tabPanelProps } from '../../ui/Tabs';
import { HealthTab } from './HealthTab';
import '../features.css';

type TabId = 'health' | 'console';
const tabs: { id: TabId; label: string }[] = [
  { id: 'health', label: 'Device health' },
  { id: 'console', label: 'Console' },
];

/**
 * Diagnostics (docs/ux/03 §4.9). Until the person picks a tab, a raw session opens its console and every other radio
 * its health. The console stays mounted, so its input and view options survive; health is read when it is opened.
 */
export function DiagnosticsPage({
  radio,
  protocol,
  state,
  shown,
  console,
}: {
  radio: string;
  protocol: Protocol;
  state?: State;
  /** Whether the page is the open one; hidden pages do not read from the radio. */
  shown: boolean;
  console: ReactNode;
}) {
  const [chosen, setChosen] = useState<TabId>();
  const tab = chosen ?? (protocol === 'raw' ? 'console' : 'health');
  return (
    <div className="feature-page" hidden={!shown}>
      <Tabs label="Diagnostics" prefix="diag" tabs={tabs} selected={tab} onSelect={(id) => setChosen(id as TabId)} />
      {tab === 'health' && shown && (
        <div {...tabPanelProps('diag', 'health')}>
          {state?.ready && protocol !== 'raw' ? (
            <HealthTab radio={radio} state={state} />
          ) : (
            <EmptyState icon="activity" title="No radio to check">
              Connect a Meshtastic or MeshCore radio to see its battery, signal and traffic.
            </EmptyState>
          )}
        </div>
      )}
      <div {...tabPanelProps('diag', 'console')} hidden={tab !== 'console'}>
        {console}
      </div>
    </div>
  );
}
