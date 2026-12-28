import React, { useCallback, useEffect, useState } from 'react';
import { message } from '../bridge/api';
import { useMounted } from '../state/useMounted';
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
import { describeField } from './catalog/present';
import { catalogSection } from './catalog/types';
import type { ConfigModel } from './model';
import { disabledReason, effectiveValue, fieldName, sectionRows, type Row } from './rows';
import { baselineOf, type SettingsSection } from './section';
import { sentence, withoutPath } from './validate';
import { FieldControl } from './FieldControl';
import type { PanelNotice } from '../state/writes';

export type SettingsPanelProps = {
  model: ConfigModel;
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
  /** Shown outside the Configuration page: `filter` picks the rows instead of marking what a search found. */
  embedded?: boolean;
};
/** A row the page was sent to, by catalog path. */
export type Arrival = { path: string; focus: boolean; onDone: () => void };

const randomBytes = (count: number) => [...crypto.getRandomValues(new Uint8Array(count))];
/** The keys a person can type or have generated, as each firmware wants them. */
const keyEditors = {
  'base64-key': {
    placeholder: 'New key (base64)',
    random: () => btoa(String.fromCharCode(...randomBytes(32))),
  },
  'hex-key': {
    placeholder: 'New key (32 characters, 0–9 and a–f)',
    random: () =>
      randomBytes(16)
        .map((b) => b.toString(16).padStart(2, '0'))
        .join(''),
  },
};

/** "Client repeat and Path ID size were applied and verified." */
export const appliedText = (applied: readonly string[] | undefined) =>
  applied?.length ? `${applied.join(' and ')} ${applied.length === 1 ? 'was' : 'were'} applied and verified. ` : '';

/**
 * One write unit of the Configuration page (docs/ux/03 §4.6): reads a section, shows its catalog rows and keeps the
 * unsent edits in the page's draft store. Nothing is written here; the page reviews and applies drafts.
 */
export function SettingsPanel({
  model,
  radio,
  section,
  title,
  reloadKey = 0,
  notice,
  onClearNotice,
  filter,
  arrival,
  embedded = false,
}: SettingsPanelProps) {
  const unit = model.unitPrefix + section,
    mounted = useMounted();
  const [view, setView] = useState<SettingsSection>(),
    [error, setError] = useState(''),
    [advanced, setAdvanced] = useState(false),
    [changingSecret, setChangingSecret] = useState<Record<string, boolean>>({});
  const draft = useStore(draftStore, (s) => s[draftKey(radio, unit)]);

  const load = useCallback(async () => {
    setError('');
    try {
      const read = await model.read(radio, section);
      if (!mounted.current) return false;
      const baseline = baselineOf(read),
        previous = draftStore.get()[draftKey(radio, unit)];
      setDraft(radio, unit, previous ? rebase(previous, baseline) : newDraft(baseline));
      rememberSection(radio, unit, read);
      setView(read);
      setChangingSecret({});
      return true;
    } catch (e) {
      if (mounted.current) setError(message(e));
      return false;
    }
  }, [model, radio, section, unit, mounted]);
  useEffect(() => {
    void load();
  }, [load, reloadKey]);

  // A notice is only cleared by a read that worked: until then the radio's state is still unknown.
  const readAgain = async () => {
    if (await load()) onClearNotice?.();
  };

  const settings = model.layout.entries(section),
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

  const heading = title ?? model.layout.panelTitle(section);
  // What the last write left behind and a failed read are both shown above whatever was read before: a radio that has
  // not come back after a restart must not hide "Written, unverified" behind its read error.
  const notes = (
    <>
      {notice && <PanelBanner notice={notice} plain={model.plain} onReadAgain={() => void readAgain()} />}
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

  if (view.unavailable)
    return (
      <Panel title={heading}>
        {notes}
        <p className="muted">{view.unavailable}</p>
      </Panel>
    );

  const describe = describeField(model.layout, section, view.fields),
    errors = model.errors(view, draft);
  const entries = sectionRows(
    view,
    settings.filter((e) => !filter || filter.has(e.path)),
  );
  const restarts = new Set(view.firmware?.rebootFields ?? []),
    alwaysRestarts = view.firmware?.rebootWithoutTransaction === 'always';
  const row = ({ entry, field }: Row) => {
    const name = field.path,
      changed = name in draft.edits,
      secretText = draft.secretEdits[name] ?? '';
    const reason = field.unavailable ?? disabledReason(section, entry, draft);
    const value = effectiveValue(draft, name);
    const error = name in errors && sentence(withoutPath(errors[name], name));
    const tags = (
      <>
        {restarts.has(name) && <Tag tone="warning">Restarts radio</Tag>}
        {filter && !embedded && entry.level === 'advanced' && <Tag>Advanced</Tag>}
      </>
    );
    const common = {
      label: entry.label,
      description: entry.help,
      more: entry.more,
      tags,
      error: error || undefined,
      disabledReason: reason,
      highlighted: !!filter && !embedded,
      // Several rows can share an entry (the custom variables); the first one is the place to arrive at.
      arrival:
        entry.path === target?.path && field === entries.find((e) => e.entry.path === entry.path)?.field
          ? arrival
          : undefined,
    };
    if (field.access === 'read-only')
      return <SettingsRow {...common} readOnlyValue={describe(name).format(draft.baseline.values[name])} />;
    if (field.secret) {
      const key = entry.editor === 'base64-key' || entry.editor === 'hex-key' ? keyEditors[entry.editor] : undefined;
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
                placeholder={key?.placeholder ?? 'New value'}
                onChange={(v) => updateDraft(radio, unit, (d) => withSecret(d, name, v))}
              />
              {key && (
                <Button size="sm" onClick={() => updateDraft(radio, unit, (d) => withSecret(d, name, key.random()))}>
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
      id={embedded ? undefined : `cfg-${catalogSection(section)}`}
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

function PanelBanner({
  notice,
  plain,
  onReadAgain,
}: {
  notice: PanelNotice;
  plain: (message: string) => string;
  onReadAgain: () => void;
}) {
  const applied = appliedText(notice.applied),
    unsent = applied ? `${applied}The rest was not sent. ` : 'Nothing was sent. ';
  const again = (
    <Button size="sm" onClick={onReadAgain}>
      Read again
    </Button>
  );
  if (notice.state === 'unverified')
    return (
      <Banner variant="warning" raised title="Written, unverified" actions={again}>
        <p>
          {applied}
          {notice.message}
        </p>
        <p>
          The radio may or may not have applied the change. Nothing was retried. Read the settings again before any
          further change.
        </p>
      </Banner>
    );
  if (notice.outcome === 'stale')
    return (
      <Banner variant="error" raised title="Changed on the radio" actions={again}>
        {unsent}
        {plain(notice.message)}
      </Banner>
    );
  if (notice.outcome === 'needs-key')
    return (
      <Banner variant="error" raised title="A key is needed" actions={again}>
        {unsent}
        {plain(notice.message)}
      </Banner>
    );
  return (
    <Banner variant="error" raised title={applied ? 'Not everything was applied' : 'Not applied'} actions={again}>
      {applied}
      {plain(notice.message)}
    </Banner>
  );
}
