import React, { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { Radio, UnreadSummary } from '../bridge/types';
import { Icon } from '../ui/Icon';
import { Badge } from '../ui/Badge';
import { StatusDot } from '../ui/StatusDot';
import { useFloating, useOutsidePress } from '../ui/useFloating';
import { createTypeahead, isTypeaheadKey } from '../ui/typeahead';
import { radioStatus, radioSummary } from './radios';

const statusWords = {
  connected: 'connected',
  synchronizing: 'synchronizing',
  reconnecting: 'reconnecting',
  disconnected: 'not connected',
  error: 'connection error',
} as const;

/**
 * Radio switcher (docs/ux/03 §4.1): a button with the selected radio's status, name and "<firmware> · <transport>",
 * opening a list of sessions (status, ID, summary, unread). Up/Down and type-ahead move, Enter or a click switches,
 * Esc closes and returns focus. "Add radio…" and "Manage radios" follow the list. While another action runs, the
 * list stays readable and switching waits (`blockedReason`).
 */
export function RadioSwitcher({
  radios,
  active,
  unread,
  open,
  onOpenChange,
  blockedReason,
  onSwitch,
  onAdd,
  onManage,
}: {
  radios: Radio[];
  active: string;
  unread?: UnreadSummary;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  blockedReason?: string;
  onSwitch: (id: string) => void;
  onAdd: () => void;
  onManage: () => void;
}) {
  const trigger = useRef<HTMLButtonElement>(null),
    popup = useRef<HTMLDivElement>(null),
    id = useId();
  const list = radios.length
    ? radios
    : [
        {
          id: active,
          spec: { kind: '', address: '', baud: 0, protocol: 'raw' },
          connected: false,
          ready: false,
          auto: false,
          retrying: false,
        } as Radio,
      ];
  const selected = list.find((r) => r.id === active);
  const current = Math.max(
    0,
    list.findIndex((r) => r.id === active),
  );
  const [focus, setFocus] = useState(current);
  const typeahead = useMemo(() => createTypeahead(), []);
  const close = (returnFocus: boolean) => {
    onOpenChange(false);
    if (returnFocus) trigger.current?.focus();
  };
  useFloating(open, trigger, popup, { align: 'start' });
  useOutsidePress(open, [popup, trigger], () => close(false));
  useEffect(() => {
    if (open) setFocus(current);
  }, [open]); // focus the selected radio each time the list opens
  useLayoutEffect(() => {
    if (open) popup.current?.querySelector<HTMLElement>(`[data-index="${focus}"]`)?.focus();
  }, [open, focus]);
  const choose = (r: Radio) => {
    if (blockedReason) return;
    close(true);
    if (r.id !== active) onSwitch(r.id);
  };
  const onListKey = (e: React.KeyboardEvent) => {
    const n = list.length;
    let next = -1;
    if (e.key === 'ArrowDown') next = Math.min(n - 1, focus + 1);
    else if (e.key === 'ArrowUp') next = Math.max(0, focus - 1);
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = n - 1;
    else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      choose(list[focus]);
      return;
    } else if (isTypeaheadKey(e)) {
      next = typeahead(
        e.key,
        list.map((r) => r.id),
        focus,
      );
      if (next < 0) return;
    } else return;
    e.preventDefault();
    setFocus(next);
  };
  const state = radioStatus(selected);
  return (
    <div className="shell-switcher">
      <button
        ref={trigger}
        type="button"
        className="shell-switcher-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        aria-keyshortcuts="Control+Shift+O"
        onClick={() => onOpenChange(!open)}
      >
        {/* Named by its visible text: status (hidden word), radio, summary, then what the button does. */}
        <StatusDot state={state} label={state === 'disconnected' ? '' : statusWords[state]} />
        <span className="shell-switcher-text">
          <span className="shell-switcher-name">{active}</span>
          <span className="shell-switcher-summary">
            {radioSummary(selected)}
            <span className="mb-visually-hidden">, switch radio</span>
          </span>
        </span>
        <Icon name="chevrons-up-down" />
      </button>
      {open && (
        <div
          ref={popup}
          id={id}
          role="dialog"
          aria-label="Switch radio"
          className="shell-switcher-popup mb-floating"
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault();
              e.stopPropagation();
              close(true);
            }
          }}
        >
          {blockedReason && (
            <p className="shell-switcher-note" role="note">
              {blockedReason}
            </p>
          )}
          <ul role="listbox" aria-label="Radio sessions" className="shell-switcher-list" onKeyDown={onListKey}>
            {list.map((r, i) => {
              const s = radioStatus(r),
                n = unread?.byRadio[r.id] ?? 0;
              return (
                <li
                  key={r.id}
                  role="option"
                  aria-selected={r.id === active}
                  aria-disabled={blockedReason ? true : undefined}
                  tabIndex={i === focus ? 0 : -1}
                  data-index={i}
                  data-radio={r.id}
                  className="shell-switcher-option"
                  onClick={() => {
                    setFocus(i);
                    choose(r);
                  }}
                >
                  <StatusDot state={s} label={s === 'disconnected' ? '' : statusWords[s]} />
                  <span className="shell-switcher-text">
                    <span className="shell-switcher-name">
                      {r.id}
                      {n > 0 && <span className="mb-visually-hidden">, {n} unread</span>}
                    </span>
                    <span className="shell-switcher-summary">{radioSummary(r)}</span>
                  </span>
                  {n > 0 && (
                    <span aria-hidden="true">
                      <Badge count={n} tone="accent" />
                    </span>
                  )}
                  {r.id === active && <Icon name="check" />}
                </li>
              );
            })}
          </ul>
          <div className="shell-switcher-actions">
            <button
              type="button"
              onClick={() => {
                close(false);
                onAdd();
              }}
            >
              <Icon name="plus" />
              Add radio…
            </button>
            <button
              type="button"
              onClick={() => {
                close(false);
                onManage();
              }}
            >
              <Icon name="settings" />
              Manage radios
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
