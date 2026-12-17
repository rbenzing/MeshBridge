import React, { useEffect, useState } from 'react';
import { message } from '../bridge/api';
import { useStore } from '../state/store';
import { draftsFor, draftStore, dirtyPaths } from '../state/drafts';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { EmptyState } from '../ui/EmptyState';
import { SlideOut } from '../ui/SlideOut';
import { Tag } from '../ui/Tag';
import type { PanelNotice } from '../state/writes';
import type { ChannelSlot, ConfigModel } from './model';
import { SettingsPanel, type Arrival } from './SettingsPanel';

/**
 * The channel slots as a list, each opening its settings in a slide-out (docs/ux/03 §4.6). The slide-out is the same
 * panel as every other tab, so a slot's edits are drafts like any other and are reviewed and applied from the page.
 * Empty slots are not listed, unless they hold an unsent channel; "Add channel" opens the first free one.
 */
export function ChannelsTab({
  model,
  radio,
  reloadKey,
  notices,
  onClearNotice,
  open,
  onOpen,
  filter,
  arrival,
}: {
  model: ConfigModel;
  radio: string;
  reloadKey: number;
  notices: Record<string, PanelNotice>;
  onClearNotice: (unit: string) => void;
  /** The slot shown in the slide-out. */
  open?: number;
  onOpen: (slot: number | undefined) => void;
  filter?: ReadonlySet<string>;
  arrival?: Arrival;
}) {
  const [slots, setSlots] = useState<ChannelSlot[]>(),
    [reading, setReading] = useState(''),
    [error, setError] = useState(''),
    [attempt, setAttempt] = useState(0);
  const drafts = useStore(draftStore, (s) => s);
  const unsaved = draftsFor(radio, drafts);
  const unit = (slot: number) => `${model.unitPrefix}channel.${slot}`;
  const hasUnsent = (slot: number) => !!unsaved[unit(slot)] && dirtyPaths(unsaved[unit(slot)]).length > 0;
  useEffect(() => {
    const stop = new AbortController();
    setError('');
    setReading('Reading the channels…');
    model
      .readChannels(radio, stop.signal, (slot, of) => {
        if (!stop.signal.aborted) setReading(`Reading the channels… slot ${slot + 1} of ${of}`);
      })
      .then(
        (read) => {
          if (stop.signal.aborted) return;
          setSlots(read);
          setReading('');
        },
        (e) => {
          if (stop.signal.aborted) return;
          setError(message(e));
          setReading('');
        },
      );
    return () => stop.abort();
  }, [model, radio, reloadKey, attempt]);
  const listed = slots?.filter((s) => !s.empty || hasUnsent(s.slot)),
    free = slots?.find((s) => s.empty && !hasUnsent(s.slot)),
    // Meshtastic slots are never empty: an unused one is a channel with the role "Disabled".
    canAdd = slots?.some((s) => s.empty !== undefined),
    withRoles = slots?.some((s) => s.role !== undefined);
  return (
    <>
      {error && (
        <Banner
          variant="error"
          inline
          title="The channels could not be read"
          actions={
            <Button size="sm" onClick={() => setAttempt((n) => n + 1)}>
              Try again
            </Button>
          }
        >
          {error}
        </Banner>
      )}
      {!slots && reading && <p className="muted">{reading}</p>}
      {slots && slots.length === 0 && (
        <EmptyState icon="info" title="No channels">
          The radio reported no channel slots.
        </EmptyState>
      )}
      {listed && listed.length > 0 && (
        <ul className="cfg-channels" aria-label="Channel slots" data-roles={withRoles || undefined}>
          {listed.map(({ slot: n, role, name, keySet, empty }) => (
            <li key={n} className="cfg-channels__row">
              <span className="cfg-channels__slot">Slot {n}</span>
              {withRoles && <span className="cfg-channels__role">{role}</span>}
              <span className="cfg-channels__name">{name || (empty ? 'New channel' : '(no name)')}</span>
              <span className="cfg-channels__key">Key {keySet ? 'set' : 'not set'}</span>
              {hasUnsent(n) && <Tag tone="warning">Unsaved</Tag>}
              <Button size="sm" onClick={() => onOpen(n)} aria-label={`Edit channel ${n}`}>
                Edit
              </Button>
            </li>
          ))}
        </ul>
      )}
      {canAdd && (
        <div>
          <Button
            icon="plus"
            onClick={() => free && onOpen(free.slot)}
            disabledReason={free ? undefined : `All ${slots?.length} channel slots are used.`}
          >
            Add channel
          </Button>
        </div>
      )}
      {open !== undefined && (
        <SlideOut
          title={`Channel ${open}`}
          key={open}
          onClose={() => onOpen(undefined)}
          footer={<Button onClick={() => onOpen(undefined)}>Close</Button>}
        >
          <SettingsPanel
            model={model}
            radio={radio}
            section={`channel.${open}`}
            title="Settings"
            filter={filter}
            arrival={arrival}
            reloadKey={reloadKey}
            notice={notices[unit(open)]}
            onClearNotice={() => onClearNotice(unit(open))}
          />
        </SlideOut>
      )}
    </>
  );
}
