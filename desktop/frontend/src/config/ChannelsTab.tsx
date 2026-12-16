import React, { useCallback, useEffect, useState } from 'react';
import { api, message } from '../bridge/api';
import type { MtSection } from '../bridge/types';
import { useMounted } from '../ui';
import { useStore } from '../state/store';
import { draftsFor, draftStore, dirtyPaths } from '../state/drafts';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { EmptyState } from '../ui/EmptyState';
import { SlideOut } from '../ui/SlideOut';
import { Tag } from '../ui/Tag';
import { catalogEntry } from './catalog/present';
import { mtUnit } from './units/meshtastic';
import type { PanelNotice } from '../state/writes';
import { MtPanel, type Arrival } from './MtPanel';

const slotCount = 8;
const value = (slot: MtSection, path: string) => slot.fields.find((f) => f.path === path);

/**
 * The channel slots as a list, each opening its settings in a slide-out (docs/ux/03 §4.6). The slide-out is the same
 * panel as every other tab, so a slot's edits are drafts like any other and are reviewed and applied from the page.
 */
export function ChannelsTab({
  radio,
  reloadKey,
  notices,
  onClearNotice,
  open,
  onOpen,
  filter,
  arrival,
}: {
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
  const [slots, setSlots] = useState<MtSection[]>(),
    [error, setError] = useState('');
  const mounted = useMounted();
  const drafts = useStore(draftStore, (s) => s);
  const unsaved = draftsFor(radio, drafts);
  const load = useCallback(async () => {
    setError('');
    try {
      const read = await api<MtSection[]>('meshtastic/channels', radio);
      if (mounted.current) setSlots(read);
    } catch (e) {
      if (mounted.current) setError(message(e));
    }
  }, [radio, mounted]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);
  const roleLabel = (slot: MtSection) => {
    const role = String(value(slot, 'role')?.value ?? '');
    return catalogEntry('channel.0', 'role')?.optionLabels?.[role] ?? role;
  };
  return (
    <>
      {error && (
        <Banner
          variant="error"
          inline
          title="The channels could not be read"
          actions={
            <Button size="sm" onClick={() => void load()}>
              Try again
            </Button>
          }
        >
          {error}
        </Banner>
      )}
      {!slots && !error && <p className="muted">Reading the channels…</p>}
      {slots && slots.length === 0 && (
        <EmptyState icon="info" title="No channels">
          The radio reported no channel slots.
        </EmptyState>
      )}
      {slots && slots.length > 0 && (
        <ul className="cfg-channels" aria-label="Channel slots">
          {slots.slice(0, slotCount).map((slot, n) => {
            const draft = unsaved[mtUnit(`channel.${n}`)],
              name = String(value(slot, 'settings.name')?.value ?? '');
            return (
              <li key={n} className="cfg-channels__row">
                <span className="cfg-channels__slot">Slot {n}</span>
                <span className="cfg-channels__role">{roleLabel(slot)}</span>
                <span className="cfg-channels__name">{name || '(no name)'}</span>
                <span className="cfg-channels__key">Key {value(slot, 'settings.psk')?.set ? 'set' : 'not set'}</span>
                {draft && dirtyPaths(draft).length > 0 && <Tag tone="warning">Unsaved</Tag>}
                <Button size="sm" onClick={() => onOpen(n)} aria-label={`Edit channel ${n}`}>
                  Edit
                </Button>
              </li>
            );
          })}
        </ul>
      )}
      {open !== undefined && (
        <SlideOut
          title={`Channel ${open}`}
          key={open}
          onClose={() => onOpen(undefined)}
          footer={<Button onClick={() => onOpen(undefined)}>Close</Button>}
        >
          <MtPanel
            radio={radio}
            section={`channel.${open}`}
            title="Settings"
            filter={filter}
            arrival={arrival}
            reloadKey={reloadKey}
            notice={notices[mtUnit(`channel.${open}`)]}
            onClearNotice={() => onClearNotice(mtUnit(`channel.${open}`))}
          />
        </SlideOut>
      )}
    </>
  );
}
