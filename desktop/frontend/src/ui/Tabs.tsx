import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Badge } from './Badge';
import { Menu } from './Menu';
import { visibleTabs } from './tabsLayout';
import './Tabs.css';

export type TabItem = {
  id: string;
  label: string;
  dirty?: boolean;
  /** Search matches in this tab. */
  count?: number;
  /** "Advanced" tag (search results only). */
  advanced?: boolean;
};

export const tabId = (prefix: string, id: string) => `${prefix}-tab-${id}`;
export const panelId = (prefix: string, id: string) => `${prefix}-panel-${id}`;
/** Props for the caller's tab panel; inactive panels are not rendered (04 §5.6). */
export const tabPanelProps = (prefix: string, id: string) => ({
  role: 'tabpanel',
  id: panelId(prefix, id),
  'aria-labelledby': tabId(prefix, id),
  tabIndex: 0,
});

/**
 * Tabs (04 §5.6, ARIA APG tabs with automatic activation): Tab enters on the selected tab; Left/Right move and
 * select; Home/End; with `pageShortcuts`, Ctrl+Tab / Ctrl+Shift+Tab from anywhere on the page. Tabs that do not
 * fit move into a "More" menu at the end of the row. A dirty dot adds ", unsaved changes" to the name.
 */
export function Tabs({
  label,
  tabs,
  selected,
  onSelect,
  prefix,
  pageShortcuts = false,
}: {
  label: string;
  tabs: TabItem[];
  selected: string;
  onSelect: (id: string) => void;
  prefix: string;
  pageShortcuts?: boolean;
}) {
  const row = useRef<HTMLDivElement>(null),
    measure = useRef<HTMLDivElement>(null);
  const [shown, setShown] = useState<number[]>(() => tabs.map((_, i) => i));
  const selectedIndex = Math.max(
    0,
    tabs.findIndex((t) => t.id === selected),
  );
  const focusAfterSelect = useRef(false);
  useLayoutEffect(() => {
    const fit = () => {
      const m = measure.current,
        r = row.current;
      if (!m || !r) return;
      const widths = [...m.querySelectorAll<HTMLElement>('[data-measure=tab]')].map((e) => e.offsetWidth + 4);
      const more = m.querySelector<HTMLElement>('[data-measure=more]')?.offsetWidth ?? 40;
      const next = visibleTabs(widths, r.clientWidth, more + 8, selectedIndex);
      setShown((s) => (s.length === next.length && s.every((v, i) => v === next[i]) ? s : next));
    };
    fit();
    const ro = new ResizeObserver(fit);
    if (row.current) ro.observe(row.current);
    return () => ro.disconnect();
  }, [tabs, selectedIndex]);
  // The tab may be rendered only after the overflow refit (chosen from More): keep the request until it exists.
  useLayoutEffect(() => {
    if (!focusAfterSelect.current) return;
    const el = document.getElementById(tabId(prefix, selected));
    if (el) {
      focusAfterSelect.current = false;
      el.focus();
    }
  }, [selected, prefix, shown]);
  const select = (id: string, focus: boolean) => {
    focusAfterSelect.current = focus;
    onSelect(id);
  };
  useEffect(() => {
    if (!pageShortcuts) return;
    const onKey = (e: KeyboardEvent) => {
      if (!e.ctrlKey || e.key !== 'Tab' || !tabs.length || document.querySelector('dialog[open]')) return;
      e.preventDefault();
      const n = tabs.length;
      select(
        tabs[(selectedIndex + (e.shiftKey ? n - 1 : 1)) % n].id,
        row.current?.contains(document.activeElement) ?? false,
      );
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  });
  const visible = shown.map((i) => tabs[i]).filter(Boolean),
    hidden = tabs.filter((_, i) => !shown.includes(i));
  const onKeyDown = (e: React.KeyboardEvent) => {
    const at = visible.findIndex((t) => t.id === selected),
      n = visible.length;
    let next = -1;
    if (e.key === 'ArrowRight') next = (at + 1) % n;
    else if (e.key === 'ArrowLeft') next = (at - 1 + n) % n;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = n - 1;
    else return;
    e.preventDefault();
    select(visible[next].id, true);
  };
  // Accessible name: the visible text in order, then words for the visuals ("Position 3 matches", "Radio, unsaved
  // changes"), so the visible label is part of the name (WCAG 2.5.3).
  const name = (t: TabItem) =>
    `${t.label}${t.advanced ? ' Advanced' : ''}${t.count !== undefined ? ` ${t.count} ${t.count === 1 ? 'match' : 'matches'}` : ''}${t.dirty ? ', unsaved changes' : ''}`;
  const face = (t: TabItem) => (
    <>
      <span className="mb-tabs__label">{t.label}</span>
      {/* Spaces keep the visible words separate for label-in-name checks; flex layout ignores them. */}
      {t.advanced && (
        <>
          {' '}
          <span className="mb-tabs__tag" aria-hidden="true">
            Advanced
          </span>
        </>
      )}
      {t.count !== undefined && (
        <>
          {' '}
          <span aria-hidden="true">
            <Badge count={t.count} />
          </span>
        </>
      )}
      {t.dirty && <span className="mb-tabs__dot" aria-hidden="true" />}
    </>
  );
  return (
    <div className="mb-tabs">
      <div ref={row} className="mb-tabs__row">
        <div role="tablist" aria-label={label} className="mb-tabs__list" onKeyDown={onKeyDown}>
          {visible.map((t) => (
            <button
              key={t.id}
              type="button"
              role="tab"
              id={tabId(prefix, t.id)}
              aria-selected={t.id === selected}
              aria-controls={t.id === selected ? panelId(prefix, t.id) : undefined}
              tabIndex={t.id === selected ? 0 : -1}
              className="mb-tabs__tab"
              aria-label={name(t)}
              onClick={() => select(t.id, true)}
            >
              {face(t)}
            </button>
          ))}
        </div>
        {hidden.length > 0 && (
          <Menu
            label={`More ${label}`}
            text="More"
            variant="ghost"
            items={hidden.map((t) => ({
              id: t.id,
              label: t.dirty ? `${t.label} (unsaved changes)` : t.label,
              onSelect: () => select(t.id, true),
            }))}
            align="end"
          />
        )}
      </div>
      <div ref={measure} className="mb-tabs__measure" aria-hidden="true">
        {tabs.map((t) => (
          <span key={t.id} data-measure="tab" className="mb-tabs__tab">
            {face(t)}
          </span>
        ))}
        <span data-measure="more" className="mb-button" data-variant="ghost">
          More
          <span className="mb-tabs__measure-chevron" />
        </span>
      </div>
    </div>
  );
}
