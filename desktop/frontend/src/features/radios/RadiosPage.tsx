import React, { useState, type ReactNode } from 'react';
import { firmwareLabel, radioStatus, statusText, transportLabel } from '../../app/radios';
import type { Profile, Radio, UnreadSummary } from '../../bridge/types';
import { Badge } from '../../ui/Badge';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { Menu } from '../../ui/Menu';
import { StatusDot } from '../../ui/StatusDot';
import { Table } from '../../ui/Table';
import { Tabs, tabPanelProps } from '../../ui/Tabs';
import { Tag } from '../../ui/Tag';
import { waitReason } from '../ActionStatus';
import '../features.css';
import { connectPlan } from './connection';
import { ConnectionPanel, panelKey, type PanelTarget } from './ConnectionPanel';
import { ConnectionProblem } from './ConnectionProblem';
import { RadioProgress } from './RadioProgress';
import { useRadioActions, type RadioActions } from './useRadioActions';

const tabs = [
  { id: 'radios', label: 'Radios' },
  { id: 'saved', label: 'Saved connections' },
];

/**
 * Radios (docs/ux/03 §4.10): the radios in the list with their state, and the saved connections that bring them back.
 * The page stays mounted while it is hidden, because connecting goes on when another page is opened.
 */
export function RadiosPage({
  shown,
  radios,
  saved,
  active,
  unread,
  panel,
  onPanel,
  reload,
  onSelect,
  onOpen,
  tools,
}: {
  shown: boolean;
  radios: Radio[];
  saved: Profile[];
  active: string;
  unread?: UnreadSummary;
  /** The open side panel; the switcher and the command palette open it too. */
  panel?: PanelTarget;
  onPanel: (target?: PanelTarget) => void;
  reload: () => Promise<void>;
  onSelect: (id: string) => void;
  /** Selects a radio and shows its pages. */
  onOpen: (id: string) => void;
  /** Settings that wait for a page of their own. */
  tools?: ReactNode;
}) {
  const [tab, setTab] = useState('radios');
  const actions = useRadioActions({ radios, reload, onSelect }),
    { op } = actions;
  const troubled = radios.filter((r) => r.lastError);
  // A radio or saved connection that was removed takes its panel with it.
  const open =
    panel &&
    (panel.kind === 'add' ||
      (panel.kind === 'radio' ? radios.some((r) => r.id === panel.id) : saved.some((p) => p.name === panel.name)))
      ? panel
      : undefined;
  return (
    <div className="feature-page" hidden={!shown}>
      <Tabs label="Radios" prefix="radios" tabs={tabs} selected={tab} onSelect={setTab} />
      <div className="feature-page" {...tabPanelProps('radios', tab)}>
        <div className="feature-actions">
          <Button variant="primary" icon="plus" onClick={() => onPanel({ kind: 'add' })}>
            Add radio
          </Button>
          <span className="feature-actions__end">{tools}</span>
        </div>
        {!open && <RadioProgress actions={actions} />}
        {/* A failed attempt is also the last error of its radio; it is not shown twice. */}
        {!open && op.error && !troubled.some((r) => r.lastError === op.error) && <ConnectionProblem error={op.error} />}
        {tab === 'radios' ? (
          <>
            {troubled.map((r) => (
              <ConnectionProblem
                key={r.id}
                radio={r.id}
                error={r.lastError!}
                retrying={r.retrying}
                actions={
                  <Button
                    size="sm"
                    aria-label={`Check the connection of ${r.id}`}
                    onClick={() => onPanel({ kind: 'radio', id: r.id })}
                  >
                    Check the connection
                  </Button>
                }
              />
            ))}
            <RadioTable
              radios={radios}
              active={active}
              unread={unread}
              actions={actions}
              onOpen={onOpen}
              onSettings={(id) => onPanel({ kind: 'radio', id })}
            />
          </>
        ) : (
          <SavedTable
            saved={saved}
            radios={radios}
            actions={actions}
            onEdit={(name) => onPanel({ kind: 'saved', name })}
          />
        )}
      </div>
      {open && (
        <ConnectionPanel
          key={panelKey(open)}
          target={open}
          radios={radios}
          saved={saved}
          actions={actions}
          onClose={() => {
            op.setError('');
            onPanel(undefined);
          }}
        />
      )}
    </div>
  );
}

function RadioTable({
  radios,
  active,
  unread,
  actions,
  onOpen,
  onSettings,
}: {
  radios: Radio[];
  active: string;
  unread?: UnreadSummary;
  actions: RadioActions;
  onOpen: (id: string) => void;
  onSettings: (id: string) => void;
}) {
  const wait = waitReason(actions.op);
  const known = (r: Radio) => !!r.spec.kind;
  return (
    <Table
      caption="Radios"
      captionHidden
      rows={radios}
      rowKey={(r) => r.id}
      selectedKey={active}
      columns={[
        {
          key: 'name',
          header: 'Name',
          rowHeader: true,
          render: (r) => (
            <>
              {r.id} {r.id === active && <Tag>Selected</Tag>}
            </>
          ),
        },
        {
          key: 'status',
          header: 'Status',
          render: (r) => <StatusDot state={radioStatus(r)} label={statusText(r)} showLabel />,
        },
        { key: 'firmware', header: 'Firmware', render: (r) => (known(r) ? firmwareLabel(r.spec.protocol) : '–') },
        { key: 'connection', header: 'Connection', render: (r) => (known(r) ? transportLabel(r.spec) : '–') },
        {
          key: 'unread',
          header: 'Unread',
          align: 'end',
          render: (r) => (unread?.byRadio[r.id] ? <Badge count={unread.byRadio[r.id]} tone="accent" /> : '0'),
        },
        {
          key: 'actions',
          header: 'Actions',
          align: 'end',
          render: (r) => (
            <span className="feature-row-actions">
              {r.connected || r.retrying ? (
                <Button
                  size="sm"
                  disabledReason={wait}
                  aria-label={`Disconnect ${r.id}`}
                  onClick={() => actions.disconnect(r)}
                >
                  Disconnect
                </Button>
              ) : (
                <Button
                  size="sm"
                  disabledReason={wait}
                  aria-label={`Connect ${r.id}`}
                  // A radio that was never connected has nothing to connect with yet.
                  onClick={() => (known(r) ? actions.connect(r.id, actions.connectionOfRadio(r)) : onSettings(r.id))}
                >
                  Connect
                </Button>
              )}
              <Button size="sm" aria-label={`Open ${r.id}`} onClick={() => onOpen(r.id)}>
                Open
              </Button>
              <Menu
                label={`More for ${r.id}`}
                align="end"
                items={[
                  { id: 'settings', label: 'Connection settings…', onSelect: () => onSettings(r.id) },
                  {
                    id: 'save',
                    label: 'Save connection',
                    disabledReason: wait ?? (known(r) ? undefined : 'Connect the radio once first.'),
                    onSelect: () => actions.save(r.id, actions.connectionOfRadio(r)),
                  },
                  {
                    id: 'remove',
                    label: 'Remove radio…',
                    destructive: true,
                    disabledReason: wait ?? (r.id === 'default' ? 'This radio always stays in the list.' : undefined),
                    onSelect: () => actions.remove(r),
                  },
                ]}
              />
            </span>
          ),
        },
      ]}
    />
  );
}

function SavedTable({
  saved,
  radios,
  actions,
  onEdit,
}: {
  saved: Profile[];
  radios: Radio[];
  actions: RadioActions;
  onEdit: (name: string) => void;
}) {
  const wait = waitReason(actions.op);
  if (!saved.length)
    return (
      <EmptyState icon="radio" title="No saved connections">
        Save the connection of a radio to bring it back with one click after MeshBridge was closed.
      </EmptyState>
    );
  return (
    <Table
      caption="Saved connections"
      captionHidden
      rows={saved}
      rowKey={(p) => p.name}
      columns={[
        { key: 'name', header: 'Name', rowHeader: true, render: (p) => p.name },
        { key: 'firmware', header: 'Firmware', render: (p) => firmwareLabel(p.spec.protocol) },
        { key: 'connection', header: 'Connection', render: (p) => transportLabel(p.spec) },
        { key: 'auto', header: 'Reconnects', render: (p) => (p.auto ? 'Automatically' : 'No') },
        {
          key: 'actions',
          header: 'Actions',
          align: 'end',
          render: (p) => {
            const inUse = connectPlan(p, radios) === 'select',
              label = inUse ? 'Select' : 'Connect';
            return (
              <span className="feature-row-actions">
                <Button
                  size="sm"
                  disabledReason={wait}
                  aria-label={`${label} ${p.name}`}
                  onClick={() => actions.connectSaved(p)}
                >
                  {label}
                </Button>
                <Button size="sm" aria-label={`Edit ${p.name}`} onClick={() => onEdit(p.name)}>
                  Edit
                </Button>
                <Button
                  size="sm"
                  disabledReason={wait}
                  aria-label={`Delete ${p.name}`}
                  onClick={() => actions.deleteSaved(p.name)}
                >
                  Delete
                </Button>
              </span>
            );
          },
        },
      ]}
    />
  );
}
