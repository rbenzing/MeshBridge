import React, { useCallback, useEffect, useState } from 'react';
import { api, message } from '../bridge/api';
import type { MtField, MtSection } from '../bridge/types';
import { useMounted } from '../ui';
import { useStore } from '../state/store';
import {
  draftKey,
  draftStore,
  newDraft,
  rebase,
  setDraft,
  updateDraft,
  withEdit,
  withSecret,
  type Draft,
} from '../state/drafts';
import { rememberSection } from '../state/sections';
import { Panel } from '../ui/Panel';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { Disclosure } from '../ui/Disclosure';
import { SecretField } from '../ui/SecretField';
import { SettingsRow } from '../ui/SettingsRow';
import { Tag } from '../ui/Tag';
import { baselineOf, mtUnit, sectionRoute } from './units/meshtastic';
import { describeField } from './catalog/present';
import { catalogSection, type FieldEntry } from './catalog/types';
import { panelTitle } from './catalog/layout';
import { disabledReason, effectiveValue, fieldName, panelEntries } from './rows';
import { sentence, validateField, withoutPath } from './validate';
import { FieldControl } from './FieldControl';
import { plainRefusal } from '../bridge/errors';
import type { PanelNotice } from '../state/writes';

export type MtPanelProps = {
  radio: string;
  section: string;
  /** Heading; defaults to the catalog's title for the section. */
  title?: string;
  /** Bumped by the page after a write so every open panel reads its section again. */
  reloadKey?: number;
  notice?: PanelNotice;
  onClearNotice?: () => void;
  /** Catalog paths found by the settings search: only these rows show, and a panel without one is not drawn. */
  filter?: ReadonlySet<string>;
  arrival?: Arrival;
};
/** A row the page was sent to, by catalog path. */
export type Arrival = { path: string; focus: boolean; onDone: () => void };

const randomKey = () => {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  return btoa(String.fromCharCode(...bytes));
};

/**
 * One write unit of the Configuration page (docs/ux/03 §4.6): reads a Meshtastic section, shows its catalog rows and
 * keeps the unsent edits in the page's draft store. Nothing is written here; the page reviews and applies drafts.
 */
export function MtPanel({
  radio,
  section,
  title,
  reloadKey = 0,
  notice,
  onClearNotice,
  filter,
  arrival,
}: MtPanelProps) {
  const unit = mtUnit(section),
    mounted = useMounted();
  const [view, setView] = useState<MtSection>(),
    [error, setError] = useState(''),
    [advanced, setAdvanced] = useState(false),
    [changingSecret, setChangingSecret] = useState<Record<string, boolean>>({});
  const draft = useStore(draftStore, (s) => s[draftKey(radio, unit)]);

  const load = useCallback(async () => {
    setError('');
    try {
      const read = await api<MtSection>(sectionRoute(section), radio);
      if (!mounted.current) return false;
      const baseline = baselineOf(read),
        previous = draftStore.get()[draftKey(radio, unit)];
      setDraft(radio, unit, previous ? rebase(previous, baseline) : newDraft(baseline));
      rememberSection(radio, read);
      setView(read);
      setChangingSecret({});
      return true;
    } catch (e) {
      if (mounted.current) setError(message(e));
      return false;
    }
  }, [radio, section, unit, mounted]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);

  // A notice is only cleared by a read that worked: until then the radio's state is still unknown.
  const readAgain = async () => {
    if (await load()) onClearNotice?.();
  };

  const settings = panelEntries(section),
    target = arrival && settings.find((e) => e.path === arrival.path);
  // An unsent change is never hidden (05 §1.3): it holds the advanced group open.
  const unsent =
    !!draft &&
    settings.some((e) => {
      const name = fieldName(section, e);
      return e.level === 'advanced' && (name in draft.edits || !!draft.secretEdits[name]);
    });
  // Opened for an unsent change or by being sent to an advanced row, the group stays open: undoing the edit must not
  // take the row away from under the cursor.
  useEffect(() => {
    if (unsent || target?.level === 'advanced') setAdvanced(true);
  }, [unsent, target]);
  if (filter && !notice && !settings.some((e) => filter.has(e.path))) return null;

  const heading = title ?? panelTitle(section);
  // What the last write left behind and a failed read are both shown above whatever was read before: a radio that has
  // not come back after a restart must not hide "Written, unverified" behind its read error.
  const notes = (
    <>
      {notice && <PanelBanner notice={notice} onReadAgain={() => void readAgain()} />}
      {error && (
        <Banner
          variant="error"
          inline
          title="This section could not be read"
          actions={
            <Button size="sm" onClick={() => void load()}>
              Try again
            </Button>
          }
        >
          {error}
        </Banner>
      )}
    </>
  );
  if (!view || !draft)
    return error || notice ? <Panel title={heading}>{notes}</Panel> : <Panel title={heading} loading />;

  const describe = describeField(section, view.fields);
  const entries = settings
    .filter((e) => !filter || filter.has(e.path))
    .map((entry) => ({ entry, field: view.fields.find((f) => f.path === fieldName(section, entry)) }))
    .filter((e): e is { entry: FieldEntry; field: MtField } => !!e.field && e.field.access !== 'unsupported');
  const restarts = new Set(view.firmware?.rebootFields ?? []),
    alwaysRestarts = view.firmware?.rebootWithoutTransaction === 'always';
  const row = ({ entry, field }: { entry: FieldEntry; field: MtField }) => {
    const name = field.path,
      changed = name in draft.edits,
      secretText = draft.secretEdits[name] ?? '';
    const reason = disabledReason(section, entry, draft);
    const value = effectiveValue(draft, name);
    const problem = field.secret
      ? secretText
        ? validateField(field, secretText)
        : ''
      : changed
        ? validateField(field, value)
        : '';
    const error = problem && sentence(withoutPath(problem, name));
    const tags = (
      <>
        {restarts.has(name) && <Tag tone="warning">Restarts radio</Tag>}
        {filter && entry.level === 'advanced' && <Tag>Advanced</Tag>}
      </>
    );
    const common = {
      label: entry.label,
      description: entry.help,
      more: entry.more,
      tags,
      error: error || undefined,
      disabledReason: reason,
      highlighted: !!filter,
      arrival: entry === target ? arrival : undefined,
    };
    if (field.access === 'read-only')
      return <SettingsRow {...common} readOnlyValue={describe(name).format(draft.baseline.values[name])} />;
    if (field.secret) {
      const editing = changingSecret[name] || secretText !== '';
      if (!editing)
        return (
          <SettingsRow
            {...common}
            secret={{ set: !!field.set, onChange: () => setChangingSecret((c) => ({ ...c, [name]: true })) }}
          />
        );
      const cancel = () => {
        updateDraft(radio, unit, (d) => withSecret(d, name, undefined));
        setChangingSecret((c) => ({ ...c, [name]: false }));
      };
      return (
        <SettingsRow
          {...common}
          was={secretText ? (field.set ? 'Set' : 'Not set') : undefined}
          control={(link) => (
            <div className="cfg-secret">
              <SecretField
                id={link.id}
                value={secretText}
                describedBy={link.describedBy}
                invalid={link.invalid}
                disabledReason={reason}
                placeholder={entry.editor === 'base64-key' ? 'New key (base64)' : 'New value'}
                onChange={(v) => updateDraft(radio, unit, (d) => withSecret(d, name, v))}
              />
              {entry.editor === 'base64-key' && (
                <Button size="sm" onClick={() => updateDraft(radio, unit, (d) => withSecret(d, name, randomKey()))}>
                  Generate key
                </Button>
              )}
              <Button size="sm" variant="ghost" onClick={cancel}>
                Cancel
              </Button>
            </div>
          )}
        />
      );
    }
    return (
      <SettingsRow
        {...common}
        was={changed ? describe(name).format(draft.baseline.values[name]) : undefined}
        control={(link) => (
          <FieldControl
            field={field}
            entry={entry}
            value={value}
            link={link}
            disabledReason={reason}
            onChange={(v) => updateDraft(radio, unit, (d: Draft) => withEdit(d, name, v))}
          />
        )}
      />
    );
  };
  const standard = entries.filter((e) => e.entry.level === 'standard'),
    extra = entries.filter((e) => e.entry.level !== 'standard');
  // One list while searching, and in a panel with nothing but advanced settings (the modules): a button that only
  // reveals the whole panel would be one click too many.
  const flat = !!filter || !standard.length;
  const rows = (list: typeof entries) => list.map((e) => <React.Fragment key={e.field.path}>{row(e)}</React.Fragment>);
  return (
    <Panel
      title={heading}
      id={`cfg-${catalogSection(section)}`}
      meta={alwaysRestarts ? 'Any change here restarts the radio' : undefined}
    >
      {notes}
      {rows(flat ? entries : standard)}
      {!flat && extra.length > 0 && (
        <Disclosure count={extra.length} forced={unsent} expanded={advanced} onToggle={setAdvanced}>
          {rows(extra)}
        </Disclosure>
      )}
    </Panel>
  );
}

function PanelBanner({ notice, onReadAgain }: { notice: PanelNotice; onReadAgain: () => void }) {
  const again = (
    <Button size="sm" onClick={onReadAgain}>
      Read again
    </Button>
  );
  if (notice.state === 'unverified')
    return (
      <Banner variant="warning" raised title="Written, unverified" actions={again}>
        <p>{notice.message}</p>
        <p>
          The radio may or may not have applied the change. Nothing was retried. Read the settings again before any
          further change.
        </p>
      </Banner>
    );
  if (notice.outcome === 'stale')
    return (
      <Banner variant="error" raised title="Changed on the radio" actions={again}>
        Nothing was sent. {plainRefusal(notice.message)}
      </Banner>
    );
  if (notice.outcome === 'needs-key')
    return (
      <Banner variant="error" raised title="A key is needed" actions={again}>
        Nothing was sent. {plainRefusal(notice.message)}
      </Banner>
    );
  return (
    <Banner variant="error" raised title="Not applied" actions={again}>
      {notice.message}
    </Banner>
  );
}
