import React, { useEffect, useMemo, useState, type ReactNode } from 'react';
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
  updateDraft,
  type Draft,
} from '../state/drafts';
import { runJob } from '../state/jobs';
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
import { ReviewDialog, orderUnits, type ReviewUnit } from '../ui/ReviewDialog';
import { applySequence, type ApplyStep } from './apply';
import { describeField } from './catalog/present';
import { sectionTitle } from './catalog/layout';
import type { ConfigModel } from './model';
import { baselineOf, type SettingsSection } from './section';
import { appliedText } from './SettingsPanel';

const rebootWaitSeconds = 160;
/** What was reviewed: exactly this is written, whatever is edited while the write runs. */
type Context = { view: SettingsSection; draft: Draft; plan?: MtPlan };
type Review = { units: ReviewUnit[]; context: Record<string, Context>; applying: boolean; hidden: boolean };

/**
 * Reviewing and applying the unsent changes of a radio (docs/ux/05 §3.5): the drafts are listed with what each change
 * does, then written one section at a time. Only a verified read-back counts as success. Render `dialog` anywhere.
 * `only` leaves the changes of other sections alone; it must be stable.
 */
export function useReview(radio: string, model: ConfigModel, only?: readonly string[]) {
  const sectionOfUnit = (unit: string) => unit.slice(model.unitPrefix.length);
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
  const drafts = useMemo(() => {
    const found = draftsFor(radio, all, model.unitPrefix);
    return only
      ? Object.fromEntries(Object.entries(found).filter(([unit]) => only.includes(sectionOfUnit(unit))))
      : found;
  }, [radio, all, model, only]);
  const count = Object.values(drafts).reduce((n, d) => n + dirtyPaths(d).length, 0);
  const unsent = useMemo(
    () =>
      new Set(
        Object.entries(drafts)
          .filter(([, d]) => dirtyPaths(d).length > 0)
          .map(([unit]) => sectionOfUnit(unit)),
      ),
    [drafts],
  );
  useEffect(() => {
    if (!review?.applying) return;
    const t = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(t);
  }, [review?.applying]);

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
            title: sectionTitle(model.layout, section),
            section: view,
            draft,
            plan,
            describe: describeField(model.layout, section, view.fields),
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
    let restarted = false;
    const steps: ApplyStep[] = orderUnits(review.units).map((u) => ({
      id: u.id,
      apply: async () => {
        const { view, draft, plan } = review.context[u.id];
        const after = await runJob(
          `Writing ${u.title}`,
          radio,
          async () =>
            model.apply(radio, view, restarted && model.renew ? await model.renew(radio, view, draft) : draft, plan),
          (error) => model.outcome(error) === 'unverified',
        );
        restarted ||= !!plan?.reboot;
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

  const blockedBy = applying ? 'Changes are being applied.' : count ? undefined : 'Nothing has been changed.';
  const dialog: ReactNode = shown && (
    <ReviewDialog
      radio={radio}
      units={shown.units}
      applying={shown.applying}
      onApply={() => void apply()}
      onCancel={() => setReview(undefined)}
      onBackground={() => setReview((r) => r && { ...r, hidden: true })}
    />
  );
  return { count, unsent, preparing, problem, blockedBy, applying, finished, notices, discard, openReview, dialog };
}
