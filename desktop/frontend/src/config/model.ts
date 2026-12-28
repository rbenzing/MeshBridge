// What the Configuration page needs to know about a protocol. The page, its panels, the search and the review are
// shared; everything that differs between Meshtastic and MeshCore sits behind this type.
import { api } from '../bridge/api.ts';
import { coreOutcome, plainCoreRefusal, plainRefusal, writeOutcome, type WriteOutcome } from '../bridge/errors.ts';
import type { CoreChannel, MtPlan, MtSection } from '../bridge/types.ts';
import type { Draft } from '../state/drafts.ts';
import type { ReviewUnit } from '../ui/ReviewDialog.tsx';
import { applyMeshtastic, type Request } from './apply.ts';
import { meshcoreLayout, meshtasticLayout, type ConfigLayout } from './catalog/layout.ts';
import { catalogEntry, describeField } from './catalog/present.ts';
import { coreReviewUnit, mtReviewUnit, type ReviewInput } from './review.ts';
import { meshcoreSearch, meshtasticSearch, type SettingsSearch } from './search.ts';
import { clientErrors, type SettingsSection } from './section.ts';
import { applyCore, channelUsed, coreErrors, coreOrder, readSection, type Companion } from './units/meshcore.ts';
import { planBody, renewed, sectionRoute } from './units/meshtastic.ts';

/** One row of the channel list. */
export type ChannelSlot = {
  slot: number;
  name: string;
  keySet: boolean;
  /** Meshtastic only: the slot's role in plain words. */
  role?: string;
  /** Nothing is stored in the slot; it is offered by "Add channel" instead of being listed. */
  empty?: boolean;
};

export type ConfigModel = {
  /** Draft unit ids are this plus the section: "mt:config.lora". */
  unitPrefix: 'mt:' | 'mc:';
  title: string;
  layout: ConfigLayout;
  search: SettingsSearch;
  read: (radio: string, section: string) => Promise<SettingsSection>;
  /** Reads the channel slots; `progress` is called before each request when there is more than one. */
  readChannels: (
    radio: string,
    signal: AbortSignal,
    progress: (slot: number, of: number) => void,
  ) => Promise<ChannelSlot[]>;
  /** Field path -> message for every edit that cannot be sent as it is. */
  errors: (view: SettingsSection, draft: Draft) => Record<string, string>;
  /** Asks the server what a write would do, where the protocol has such a plan. */
  plan?: (radio: string, view: SettingsSection, draft: Draft) => Promise<MtPlan>;
  review: (input: ReviewInput) => ReviewUnit;
  /** Writes one reviewed unit; resolves only with the section as the radio has it after a verified read-back. */
  apply: (radio: string, view: SettingsSection, draft: Draft, plan?: MtPlan) => Promise<SettingsSection>;
  /** Prepares a reviewed draft for a write after an earlier one restarted the radio, where that ends its read. */
  renew?: (radio: string, view: SettingsSection, draft: Draft) => Promise<Draft>;
  /** The order in which changed sections are written. */
  order: (sections: string[], draftOf: (section: string) => Draft) => string[];
  /** How a failed write ended, from the server's error text. */
  outcome: (message: string) => WriteOutcome;
  /** A refusal in words for the person using the app. */
  plain: (message: string) => string;
};

const requestTo =
  (radio: string): Request =>
  (route, body) =>
    api(route, radio, body);

export const meshtasticModel: ConfigModel = {
  unitPrefix: 'mt:',
  title: 'Meshtastic settings',
  layout: meshtasticLayout,
  search: meshtasticSearch,
  read: (radio, section) => api<MtSection>(sectionRoute(section), radio),
  readChannels: async (radio) => {
    const value = (s: MtSection, path: string) => s.fields.find((f) => f.path === path),
      roles = catalogEntry(meshtasticLayout, 'channel.0', 'role')?.optionLabels;
    return (await api<MtSection[]>('meshtastic/channels', radio)).map((s, slot) => {
      const role = String(value(s, 'role')?.value ?? '');
      return {
        slot,
        role: roles?.[role] ?? role,
        name: String(value(s, 'settings.name')?.value ?? ''),
        keySet: !!value(s, 'settings.psk')?.set,
      };
    });
  },
  errors: clientErrors,
  plan: (radio, view, draft) => api<MtPlan>('meshtastic/section/plan', radio, planBody(view, draft)),
  review: mtReviewUnit,
  apply: async (radio, view, draft, plan) => {
    if (!plan) throw Error('This section was not reviewed; nothing was sent');
    return (await applyMeshtastic(requestTo(radio), view, draft, plan)).after;
  },
  renew: async (radio, view, draft) => renewed(view, draft, await meshtasticModel.read(radio, view.section)),
  order: (sections) => sections,
  outcome: writeOutcome,
  plain: plainRefusal,
};

// A companion answers one request at a time and refuses others as "busy" after two seconds. Panels that open together
// would run into that on a slow link, so this page's requests wait for each other.
const queues = new Map<string, Promise<unknown>>();
export function inTurn<T>(radio: string, task: () => Promise<T>): Promise<T> {
  const next = (queues.get(radio) ?? Promise.resolve()).then(task);
  queues.set(
    radio,
    next.catch(() => undefined),
  );
  return next;
}
export const coreRequest =
  (radio: string): Request =>
  (route, body) =>
    inTurn(radio, () => api(route, radio, body));

export function meshcoreModel(companion: Companion, maxChannels: number): ConfigModel {
  return {
    unitPrefix: 'mc:',
    title: 'MeshCore settings',
    layout: meshcoreLayout,
    search: meshcoreSearch,
    read: (radio, section) => readSection(coreRequest(radio), companion, section),
    // There is no route for the whole list, and boards have up to 40 slots.
    readChannels: async (radio, signal, progress) => {
      const slots: ChannelSlot[] = [];
      for (let slot = 0; slot < maxChannels; slot++) {
        signal.throwIfAborted();
        progress(slot, maxChannels);
        const v = await coreRequest(radio)<CoreChannel>(`meshcore/channel?index=${slot}`);
        slots.push({ slot, name: v.name, keySet: v.keyConfigured, empty: !channelUsed(v) });
      }
      return slots;
    },
    errors: coreErrors,
    review: coreReviewUnit,
    apply: (radio, view, draft) =>
      applyCore(
        coreRequest(radio),
        companion,
        view,
        draft,
        (path) => describeField(meshcoreLayout, view.section, view.fields)(path).label,
      ),
    order: coreOrder,
    outcome: coreOutcome,
    plain: plainCoreRefusal,
  };
}
