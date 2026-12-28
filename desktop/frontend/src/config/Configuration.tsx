import React, { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { message } from '../bridge/api';
import type { MtPlan } from '../bridge/types';
import { useStore } from '../state/store';
import {
  afterApply,
  dirtyPaths,
  draftStore,
  draftsFor,
  newDraft,
  setDraft,
  unsavedCount,
  updateDraft,
  type Draft,
} from '../state/drafts';
import { recalledSection, rememberSection } from '../state/sections';
import {
  addNotices,
  beginApply,
  clearNotice,
  clearNotices,
  endApply,
  writesOf,
  writeStore,
  type PanelNotice,
} from '../state/writes';
import { runJob } from '../state/jobs';
import { settingTarget } from '../state/settingTarget';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { ReviewDialog, orderUnits, type ReviewUnit } from '../ui/ReviewDialog';
import { EmptyState } from '../ui/EmptyState';
import { SearchField } from '../ui/SearchField';
import { Tabs, tabPanelProps } from '../ui/Tabs';
import { describeField } from './catalog/present';
import { sectionTitle, tabLabels } from './catalog/layout';
import type { ConfigTab, FieldEntry } from './catalog/types';
import { applySequence, type ApplyStep } from './apply';
import type { ConfigModel } from './model';
import { baselineOf, type SettingsSection } from './section';
import { defaultSlot, matchesPerTab } from './search';
import { SettingsPanel, appliedText, type Arrival, type SettingsPanelProps } from './SettingsPanel';
import { ChannelsTab } from './ChannelsTab';
import { ModulesTab } from './ModulesTab';
import './configuration.css';

const rebootWaitSeconds = 160;
/** What was reviewed: exactly this is written, whatever is edited while the write runs. */
type Context = { view: SettingsSection; draft: Draft; plan?: MtPlan };
type Review = { units: ReviewUnit[]; context: Record<string, Context>; applying: boolean; hidden: boolean };

/** What a panel with its own component gets from the page. */
export type SectionPanelProps = Pick<SettingsPanelProps, 'reloadKey' | 'filter' | 'arrival'>;

/**
 * The Configuration page (docs/ux/03 §4.6): tabs of settings panels, one footer for everything unsent. A panel reads
 * its section and keeps edits as drafts; "Review and apply…" lists the drafts with what each change does, and applies
 * them one section at a time. Only a verified read-back counts as success. `model` is the radio's protocol.
 * The search (Ctrl+F) filters the rows of every tab; the command palette opens a single row (`settingTarget`).
 */
export function Configuration({
  radio,
  model,
  panels = {},
  searchSlot,
}: {
  radio: string;
  model: ConfigModel;
  /** Sections that are not a list of settings, such as an action. */
  panels?: Record<string, (p: SectionPanelProps) => ReactNode>;
  /** The page header belongs to the shell; the search is shown there, level with the title. */
  searchSlot: HTMLElement | null;
}) {
  const { layout, search: index } = model;
  const sectionOfUnit = (unit: string) => unit.slice(model.unitPrefix.length);
  const [tab, setTab] = useState<ConfigTab>('general'),
    [module, setModule] = useState(() => layout.tabPanels('modules')[0] ?? '');
  const [query, setQuery] = useState(''),
    [searchKey, setSearchKey] = useState(0),
    [announcement, setAnnouncement] = useState('');
  const [slot, setSlot] = useState<number>(),
    [arrival, setArrival] = useState<Arrival>();
  const root = useRef<HTMLElement>(null),
    searchField = useRef<HTMLInputElement>(null),
    lastStop = useRef(-1);
  const [review, setReview] = useState<Review>(),
    [preparing, setPreparing] = useState(false),
    [problem, setProblem] = useState('');
  const [applyStarted, setApplyStarted] = useState(0),
    [now, setNow] = useState(0);
  const all = useStore(draftStore, (s) => s);
  const { applying, finished, notices } = writesOf(
    radio,
    useStore(writeStore, (s) => s),
  );
  const drafts = useMemo(() => draftsFor(radio, all, model.unitPrefix), [radio, all, model]);
  const count = unsavedCount(radio, all, model.unitPrefix);
  const unsent = useMemo(
    () =>
      new Set(
        Object.entries(drafts)
          .filter(([, d]) => dirtyPaths(d).length > 0)
          .map(([unit]) => sectionOfUnit(unit)),
      ),
    [drafts],
  );
  const dirtyTabs = useMemo(() => new Set([...unsent].map(layout.tabOf)), [unsent, layout]);
  useEffect(() => {
    if (!review?.applying) return;
    const t = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(t);
  }, [review?.applying]);

  const matches = useMemo(() => index.match(query), [index, query]);
  const searching = query.trim() !== '';
  const filter = useMemo(() => (searching ? new Set(matches.map((e) => e.path)) : undefined), [searching, matches]);
  const counts = useMemo(() => matchesPerTab(matches), [matches]);
  const modules = useMemo(
    () => layout.tabPanels('modules').filter((m) => !searching || matches.some((e) => e.panel === m)),
    [layout, searching, matches],
  );
  // Enter moves through the rows found, best match first. Channel rows are behind a slot, so the Channels tab is one stop.
  const stops = useMemo(() => {
    const best = index.bestFirst(matches, query);
    return best.filter((e, i) => e.tab !== 'channels' || best.findIndex((x) => x.tab === 'channels') === i);
  }, [index, matches, query]);

  const selectTab = (id: ConfigTab) => {
    setTab(id);
    setArrival(undefined);
  };
  const show = (entry: FieldEntry, focus: boolean) => {
    setTab(entry.tab);
    if (entry.tab === 'modules') setModule(entry.panel);
    if (entry.tab === 'channels' && focus) setSlot((s) => s ?? defaultSlot);
    setArrival({ path: entry.path, focus, onDone: () => setArrival(undefined) });
  };
  const search = (text: string) => {
    const found = index.match(text);
    setQuery(text);
    setArrival(undefined);
    lastStop.current = -1;
    setAnnouncement(
      text.trim()
        ? found.length
          ? `${found.length} setting${found.length === 1 ? ' matches' : 's match'}`
          : 'No settings match'
        : '',
    );
    if (!found.length) return;
    // Go to the tab (and module) of the best match, unless the one on screen has a match as good.
    const best = index.bestFirst(found, text),
      top = best.filter((e) => index.level(e, text) === index.level(best[0], text));
    const shown = top.some((e) => e.tab === tab) ? tab : best[0].tab;
    setTab(shown);
    const inModules = best.filter((e) => e.tab === 'modules');
    if (inModules.length && !inModules.some((e) => e.panel === module)) setModule(inModules[0].panel);
  };
  const nextMatch = () => {
    if (!stops.length) return;
    const at = (lastStop.current = (lastStop.current + 1) % stops.length),
      entry = stops[at];
    if (entry.tab === 'channels') setTab('channels');
    else show(entry, false);
    setAnnouncement(
      `${at + 1} of ${stops.length}: ${entry.tab === 'channels' ? 'Channels' : `${entry.label}, ${layout.panelTitle(entry.panel)}`}`,
    );
  };
  const target = useStore(settingTarget, (s) => s);
  useEffect(() => {
    if (target?.radio !== radio) return;
    settingTarget.set(() => undefined);
    const entry = layout.catalog.find((e) => e.path === target.path);
    if (!entry) return;
    // A search could hide the row that was asked for; a new key empties the field.
    setQuery('');
    setSearchKey((k) => k + 1);
    if (target.tabOnly) selectTab(entry.tab);
    else show(entry, true);
  }, [target, radio]);

  const discard = () => {
    for (const [unit, d] of Object.entries(drafts)) setDraft(radio, unit, newDraft(d.baseline));
    clearNotices(radio);
    setProblem('');
  };

  const openReview = async () => {
    setPreparing(true);
    setProblem('');
    try {
      const units: ReviewUnit[] = [],
        context: Record<string, Context> = {},
        refused: Record<string, PanelNotice> = {};
      const draftOf = (section: string) => drafts[model.unitPrefix + section];
      for (const section of model.order([...unsent], draftOf)) {
        const unit = model.unitPrefix + section,
          draft = draftOf(section),
          view = recalledSection(radio, unit);
        if (!view) continue;
        let plan: MtPlan | undefined;
        if (model.plan && !Object.keys(model.errors(view, draft)).length) {
          try {
            plan = await model.plan(radio, view, draft);
          } catch (e) {
            refused[unit] = { state: 'failed', message: message(e), outcome: model.outcome(message(e)) };
            continue;
          }
        }
        units.push(
          model.review({
            unit,
            title: sectionTitle(layout, section),
            section: view,
            draft,
            plan,
            describe: describeField(layout, section, view.fields),
          }),
        );
        context[unit] = { view, draft, plan };
      }
      addNotices(radio, refused);
      const blocked = Object.keys(refused).length;
      if (blocked)
        setProblem(
          `${blocked === 1 ? 'One section was' : `${blocked} sections were`} refused before anything was sent. The reason is shown on ${blocked === 1 ? 'its panel' : 'their panels'}.`,
        );
      else if (units.length) setReview({ units, context, applying: false, hidden: false });
    } catch (e) {
      setProblem(message(e));
    } finally {
      setPreparing(false);
    }
  };

  const apply = async () => {
    if (!review || applying) return;
    setReview({ ...review, applying: true });
    beginApply(radio);
    const steps: ApplyStep[] = orderUnits(review.units).map((u) => ({
      id: u.id,
      apply: async () => {
        const { view, draft, plan } = review.context[u.id];
        const after = await runJob(
          `Writing ${u.title}`,
          radio,
          () => model.apply(radio, view, draft, plan),
          (error) => model.outcome(error) === 'unverified',
        );
        rememberSection(radio, u.id, after);
        updateDraft(radio, u.id, (d) => afterApply(d, draft, baselineOf(after)));
        clearNotice(radio, u.id);
      },
    }));
    const report: Parameters<typeof applySequence>[1] = (id, state, failure) => {
      if (state === 'applying') {
        setApplyStarted(Date.now());
        setNow(Date.now());
      }
      if (state === 'unverified' || state === 'failed')
        addNotices(radio, { [id]: { state, ...failure, message: failure?.message ?? '' } });
      const text = failure?.message && appliedText(failure.applied) + model.plain(failure.message);
      setReview(
        (r) =>
          r && {
            ...r,
            units: r.units.map((u) => (u.id === id ? { ...u, state, message: text } : u)),
          },
      );
    };
    await applySequence(steps, report, model.outcome);
    setReview((r) => r && { ...r, applying: false });
    endApply(radio);
  };

  const shown =
    review && !review.hidden
      ? {
          ...review,
          units: review.units.map((u) => {
            const waiting = u.state === 'applying' && review.context[u.id]?.plan?.reboot;
            return waiting
              ? {
                  ...u,
                  wait: {
                    label: 'Waiting for the radio to restart and reconnect',
                    elapsedSeconds: Math.max(0, Math.round((now - applyStarted) / 1000)),
                    boundSeconds: rebootWaitSeconds,
                  },
                }
              : u;
          }),
        }
      : undefined;

  const panel = (section: string) => {
    const shared = { reloadKey: finished, filter, arrival },
      unit = model.unitPrefix + section;
    return (
      panels[section]?.(shared) ?? (
        <SettingsPanel
          key={section}
          model={model}
          radio={radio}
          section={section}
          notice={notices[unit]}
          onClearNotice={() => clearNotice(radio, unit)}
          {...shared}
        />
      )
    );
  };
  const blockedBy = applying ? 'Changes are being applied.' : count ? undefined : 'Nothing has been changed.';
  // Page shortcuts work wherever focus is, but only while this page is on screen and no dialog is open. The WebView's
  // own find bar and "save page" never open here.
  const shortcuts = useRef<(e: KeyboardEvent) => void>(() => {});
  shortcuts.current = (e) => {
    if (
      !e.ctrlKey ||
      e.altKey ||
      e.shiftKey ||
      !root.current?.getClientRects().length ||
      document.querySelector('dialog[open]')
    )
      return;
    const key = e.key.toLowerCase();
    if (key === 'f') {
      e.preventDefault();
      searchField.current?.focus();
      searchField.current?.select();
    } else if (key === 's') {
      e.preventDefault();
      if (!blockedBy && !preparing) void openReview();
    }
  };
  useEffect(() => {
    const on = (e: KeyboardEvent) => shortcuts.current(e);
    document.addEventListener('keydown', on);
    return () => document.removeEventListener('keydown', on);
  }, []);
  const found = `${matches.length} setting${matches.length === 1 ? ' matches' : 's match'}`;
  return (
    <section ref={root} aria-labelledby="cfg-title" className="cfg">
      <h2 id="cfg-title" className="mb-visually-hidden">
        {model.title}
      </h2>
      {searchSlot &&
        createPortal(
          <SearchField
            key={searchKey}
            ref={searchField}
            label="Search settings"
            placeholder="Search settings"
            shortcut="Ctrl+F"
            resultText={searching ? found : ''}
            onSearch={search}
            onNext={nextMatch}
          />,
          searchSlot,
        )}
      <p className="mb-visually-hidden" role="status">
        {announcement}
      </p>
      <Tabs
        label="Configuration sections"
        prefix="cfg"
        selected={tab}
        onSelect={(id) => selectTab(id as ConfigTab)}
        tabs={layout.tabs.map((id) => ({ id, label: tabLabels[id], dirty: dirtyTabs.has(id), count: counts[id] }))}
      />
      <div className="cfg-body" {...tabPanelProps('cfg', tab)}>
        {searching && !counts[tab] && (
          <EmptyState icon="search" title={matches.length ? 'No matches on this tab' : 'No settings match'}>
            {matches.length ? 'The tabs with a number have matches.' : 'Try another word, or part of the name.'}
          </EmptyState>
        )}
        {tab === 'channels' ? (
          <>
            {!!counts.channels && (
              <p className="muted">
                {counts.channels === 1 ? '1 channel setting matches' : `${counts.channels} channel settings match`}.
                Edit a channel to see {counts.channels === 1 ? 'it' : 'them'}.
              </p>
            )}
            <ChannelsTab
              model={model}
              radio={radio}
              reloadKey={finished}
              notices={notices}
              onClearNotice={(unit) => clearNotice(radio, unit)}
              open={slot}
              onOpen={setSlot}
              filter={filter}
              arrival={arrival}
            />
          </>
        ) : tab === 'modules' ? (
          modules.length > 0 && (
            <ModulesTab
              modules={modules}
              selected={module}
              onSelect={(m) => {
                setModule(m);
                setArrival(undefined);
              }}
              unsent={unsent}
              matches={
                searching ? new Map(modules.map((m) => [m, matches.filter((e) => e.panel === m).length])) : undefined
              }
            >
              {panel(module)}
            </ModulesTab>
          )
        ) : (
          layout.tabPanels(tab).map(panel)
        )}
      </div>
      {problem && (
        <Banner variant="error" inline title="Nothing to review yet">
          {problem}
        </Banner>
      )}
      <div className="cfg-footer" role="group" aria-label="Unsaved changes">
        <span className="cfg-footer__summary" role="status">
          {count ? `${count} unsaved change${count === 1 ? '' : 's'}` : 'No unsaved changes'}
        </span>
        <Button variant="ghost" onClick={discard} disabledReason={blockedBy}>
          Discard
        </Button>
        <Button variant="primary" busy={preparing} onClick={() => void openReview()} disabledReason={blockedBy}>
          Review and apply…
        </Button>
      </div>
      {shown && (
        <ReviewDialog
          radio={radio}
          units={shown.units}
          applying={shown.applying}
          onApply={() => void apply()}
          onCancel={() => setReview(undefined)}
          onBackground={() => setReview((r) => r && { ...r, hidden: true })}
        />
      )}
    </section>
  );
}
