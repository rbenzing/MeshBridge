import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Dialog } from './Dialog';
import { Icon, type IconName } from './Icon';
import { Kbd } from './Kbd';
import { rankCommands } from './commandRank';
import './CommandPalette.css';

export const commandGroups = ['Go to', 'Radios', 'Actions', 'Settings'] as const;
export type Command = {
  id: string;
  label: string;
  group: (typeof commandGroups)[number];
  /** Where it leads, as a breadcrumb ("Configuration › Radio"). */
  location?: string;
  icon?: IconName;
  advanced?: boolean;
  shortcut?: string;
  /** Other names and raw identifiers that find it ("hop_limit"). */
  aliases?: string[];
  /** Help text, matched after everything else. */
  text?: string;
  /** Listed with the reason and not executable. */
  disabledReason?: string;
  run: () => void;
};

/**
 * Command palette (04 §5.21): a modal dialog holding an APG combobox that controls a grouped listbox (role="group"
 * sections labelled by their headings) with aria-activedescendant. Recent items first when the query is empty, and
 * settings only once something is typed; the group with the best match comes first, so Enter runs the best match. At
 * most 50 results; disabled commands show their reason and do not run.
 */
export function CommandPalette({
  commands,
  recent = [],
  onClose,
}: {
  commands: Command[];
  recent?: string[];
  onClose: () => void;
}) {
  const id = useId(),
    input = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState(''),
    [active, setActive] = useState(0);
  const typed = query.trim() !== '';
  const results = useMemo(
    () =>
      rankCommands(
        typed ? commands : commands.filter((c) => c.group !== 'Settings' || recent.includes(c.id)),
        query,
        recent,
      ),
    [commands, query, recent, typed],
  );
  // Options are numbered in the order they are shown.
  const groups = typed ? [...new Set(results.map((c) => c.group))] : commandGroups;
  const grouped = groups
    .map((g) => ({ group: g, items: results.filter((c) => c.group === g) }))
    .filter((g) => g.items.length);
  const flat = grouped.flatMap((g) => g.items);
  useEffect(() => {
    setActive(0);
  }, [query]);
  useEffect(() => {
    document.getElementById(`${id}-o${active}`)?.scrollIntoView({ block: 'nearest' });
  }, [active, id]);
  const run = (c: Command | undefined) => {
    if (!c || c.disabledReason !== undefined) return;
    onClose();
    c.run();
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActive((a) => Math.min(flat.length - 1, a + 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((a) => Math.max(0, a - 1));
    } else if (e.key === 'Home' && e.ctrlKey) {
      e.preventDefault();
      setActive(0);
    } else if (e.key === 'End' && e.ctrlKey) {
      e.preventDefault();
      setActive(flat.length - 1);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      run(flat[active]);
    }
  };
  let n = -1;
  return (
    <Dialog title="Command palette" titleHidden className="mb-palette" onCancel={onClose} initialFocus={input}>
      <div className="mb-palette__search">
        <Icon name="command" />
        <input
          ref={input}
          className="mb-palette__input"
          role="combobox"
          aria-expanded={true}
          aria-controls={`${id}-list`}
          aria-autocomplete="list"
          aria-label="Search commands, pages and settings"
          aria-activedescendant={flat.length ? `${id}-o${active}` : undefined}
          placeholder="Search commands, pages and settings"
          value={query}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={onKeyDown}
        />
      </div>
      <div id={`${id}-list`} role="listbox" aria-label="Results" className="mb-palette__results">
        {grouped.map((g) => (
          <div key={g.group} role="group" aria-labelledby={`${id}-g-${g.group}`} className="mb-palette__group">
            <div id={`${id}-g-${g.group}`} className="mb-palette__heading" role="presentation">
              {g.group}
            </div>
            {g.items.map((c) => {
              const i = ++n;
              return (
                <div
                  key={c.id}
                  id={`${id}-o${i}`}
                  role="option"
                  aria-selected={i === active}
                  aria-disabled={c.disabledReason !== undefined || undefined}
                  className="mb-palette__option"
                  onMouseMove={() => setActive(i)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => run(c)}
                >
                  <span className="mb-palette__icon">{c.icon && <Icon name={c.icon} />}</span>
                  <span className="mb-palette__text">
                    <span className="mb-palette__label">
                      {c.label}
                      {c.advanced && <span className="mb-palette__tag">Advanced</span>}
                    </span>
                    {(c.location || c.disabledReason) && (
                      <span className="mb-palette__location">
                        {[c.location, c.disabledReason].filter(Boolean).join(' · ')}
                      </span>
                    )}
                  </span>
                  {c.shortcut && (
                    <span className="mb-palette__shortcut" aria-hidden="true">
                      <Kbd keys={c.shortcut} />
                    </span>
                  )}
                </div>
              );
            })}
          </div>
        ))}
        {!flat.length && <p className="mb-palette__empty">No command, page or setting matches “{query}”.</p>}
      </div>
      <p className="mb-palette__hints" aria-hidden="true">
        ↑↓ to move · Enter to open · Esc to close
      </p>
    </Dialog>
  );
}
