// Apply (docs/ux/05-modes-onboarding-config.md §3.5–3.6): the reviewed units are written one after another, each
// its own verified write. After a failure the later units are not sent. Only a verified readback is success.
import type { MtPlan, MtResult } from '../bridge/types.ts';
import { writeOutcome, type WriteOutcome } from '../bridge/errors.ts';
import type { Draft } from '../state/drafts.ts';
import type { SettingsSection } from './section.ts';
import { setBody } from './units/meshtastic.ts';

export type ApplyStep = { id: string; apply: () => Promise<void> };
export type StepState = 'applying' | 'verified' | 'unverified' | 'failed' | 'not-sent';
export type StepResult = {
  id: string;
  state: Exclude<StepState, 'applying'>;
  outcome?: WriteOutcome;
  message?: string;
  /** Labels of the settings of this unit that were verified before the failure. */
  applied?: string[];
};

const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** A unit that needs one request per setting failed after some were verified. The message is the failure's own. */
export class PartlyApplied extends Error {
  applied: string[];
  constructor(applied: string[], cause: unknown) {
    super(errorText(cause));
    this.applied = applied;
  }
}

export async function applySequence(
  steps: ApplyStep[],
  onState?: (id: string, state: StepState, failure?: Pick<StepResult, 'message' | 'outcome' | 'applied'>) => void,
  /** The protocol's reading of its error texts. */
  outcomeOf: (message: string) => WriteOutcome = writeOutcome,
): Promise<StepResult[]> {
  const results: StepResult[] = [];
  let stopped = false;
  for (const step of steps) {
    if (stopped) {
      results.push({ id: step.id, state: 'not-sent' });
      onState?.(step.id, 'not-sent');
      continue;
    }
    onState?.(step.id, 'applying');
    try {
      await step.apply();
      results.push({ id: step.id, state: 'verified' });
      onState?.(step.id, 'verified');
    } catch (e) {
      const message = errorText(e),
        outcome = outcomeOf(message),
        state = outcome === 'unverified' ? 'unverified' : 'failed',
        failure = { outcome, message, ...(e instanceof PartlyApplied ? { applied: e.applied } : {}) };
      results.push({ id: step.id, state, ...failure });
      onState?.(step.id, state, failure);
      stopped = true;
    }
  }
  return results;
}

/** One bridge request to the radio on screen; without a body it only reads. */
export type Request = <T>(route: string, body?: unknown) => Promise<T>;

/** Writes one reviewed Meshtastic section; resolves only with a verified readback. */
export async function applyMeshtastic(
  request: Request,
  section: SettingsSection,
  draft: Draft,
  plan: MtPlan,
): Promise<MtResult> {
  const r = await request<MtResult>('meshtastic/section/set', setBody(section, draft, plan));
  if (r.status !== 'verified')
    throw Error(
      `written, unverified: the radio answered "${r.status}" instead of a verified readback; read the settings again before any further change`,
    );
  return r;
}
