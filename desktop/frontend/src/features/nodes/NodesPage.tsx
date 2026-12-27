import React from 'react';
import type { State } from '../../bridge/types';
import { ObserveTab } from '../../observe-tab';
import { EmptyState } from '../../ui/EmptyState';
import { Tabs, tabPanelProps } from '../../ui/Tabs';
import { ContactsTab } from './ContactsTab';
import '../features.css';

export type NodesTab = 'heard' | 'contacts';
const tabs: { id: NodesTab; label: string }[] = [
  { id: 'heard', label: 'Heard nodes' },
  { id: 'contacts', label: 'Contacts' },
];

/**
 * Nodes & map (docs/ux/03 §4.5): what the radio has heard, and for MeshCore its contact list. Meshtastic keeps no
 * such list, so there the page has no tabs. The heard nodes keep their own inner tabs until WP-3 splits them.
 */
export function NodesPage({
  radio,
  state,
  tab,
  onTab,
  onAdminister,
}: {
  radio: string;
  state?: State;
  tab: NodesTab;
  onTab: (t: NodesTab) => void;
  /** Opens a contact on the Remote nodes page. */
  onAdminister: (key: string) => void;
}) {
  const core = state?.meshcore;
  const heard = (
    <ObserveTab radio={radio} local={state?.local} coreKey={core?.self?.key} protocol={state?.spec?.protocol} />
  );
  if (state?.spec?.protocol !== 'meshcore') return heard;
  return (
    <div className="feature-page">
      <Tabs label="Nodes" prefix="nodes" tabs={tabs} selected={tab} onSelect={(id) => onTab(id as NodesTab)} />
      <div {...tabPanelProps('nodes', tab)}>
        {tab === 'heard' ? (
          heard
        ) : state.ready && core ? (
          <ContactsTab key={core.self.key} radio={radio} core={core} onAdminister={onAdminister} />
        ) : (
          <EmptyState icon="inbox" title="Contacts are on the radio">
            Connect this radio to see and change its contacts.
          </EmptyState>
        )}
      </div>
    </div>
  );
}
