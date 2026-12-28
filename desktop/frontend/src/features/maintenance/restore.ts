// What restoring a backup would change, in the words of the Configuration page. The two firmwares answer a preview
// in different shapes; both become a list of sections that are restored one at a time.
import type { MtPlan, MtRestorePreview, MtSectionInfo, RestorePreview } from '../../bridge/types.ts';
import {
  meshcoreLayout,
  meshtasticLayout,
  notEditable,
  sectionTitle,
  type ConfigLayout,
} from '../../config/catalog/layout.ts';
import { catalogEntry, describeField } from '../../config/catalog/present.ts';
import { sectionOfSettings, type CoreSettings } from '../../config/units/meshcore.ts';
import type { Question } from '../../state/confirmation.ts';

export type RestoreChange = { label: string; current: string; next: string };
export type RestoreSection = {
  /** The id the server restores by. */
  id: string;
  title: string;
  changes: RestoreChange[];
  /** Labels of keys and passwords that differ; their values are never shown. */
  secrets: string[];
  restarts: boolean;
  /** What the person should know before agreeing. */
  warnings: string[];
};
export type RestorePlan = {
  /** The radio the backup was made on, when it says so. */
  source?: string;
  revision: string;
  sections: RestoreSection[];
  /** Settings that differ but are not restored, with the reason. */
  skipped: { label: string; reason: string }[];
};

// --- Meshtastic ---

const secretMissing = 'secret not included in the backup'; // internal/radios/meshtastic_backup.go
const mtTitle = (section: string) =>
  section === 'config.sessionkey'
    ? 'Session key'
    : (notEditable.find((n) => n.section === section)?.title ?? sectionTitle(meshtasticLayout, section));

function restartWarning(plan: MtPlan, labelOf: (path: string) => string) {
  const fields = plan.rebootFields?.map(labelOf).join(', ');
  return `The radio restarts${fields ? ` because of ${fields}` : ''}. The change is checked after it reconnects.`;
}

/** `infos` are the section descriptions of the backend; they say how values are written out. */
export function meshtasticRestore(preview: MtRestorePreview, infos: readonly MtSectionInfo[]): RestorePlan {
  const skipped: RestorePlan['skipped'] = [],
    sections: RestoreSection[] = [];
  for (const s of preview.sections ?? []) {
    const title = mtTitle(s.section),
      describe = describeField(meshtasticLayout, s.section, infos.find((i) => i.id === s.section)?.fields ?? []);
    const labelOf = (path: string) => describe(path).label;
    let locked = 0;
    for (const { path, reason } of s.skipped ?? []) {
      if (reason === secretMissing && catalogEntry(meshtasticLayout, s.section, path))
        skipped.push({
          label: `${title}: ${labelOf(path)}`,
          reason: 'The backup was made without keys and passwords.',
        });
      else locked++;
    }
    if (locked)
      skipped.push({
        label: title,
        reason: `${locked === 1 ? '1 value differs that' : `${locked} values differ that`} MeshBridge does not write.`,
      });
    const changes = (s.changes ?? []).map(({ path, current, desired }) => {
      const { label, format } = describe(path);
      return { label, current: format(current), next: format(desired) };
    });
    const secrets = (s.secretChanges ?? []).map(labelOf);
    if (!changes.length && !secrets.length) continue;
    const warnings = [
      ...(s.plan?.reboot ? [restartWarning(s.plan, labelOf)] : []),
      ...(s.plan?.bluetoothDropOnSet ? ['Bluetooth is switched off for a moment.'] : []),
      ...(s.section === 'config.lora' ? ['Make sure you are allowed to use these radio settings where you are.'] : []),
    ];
    sections.push({ id: s.section, title, changes, secrets, restarts: !!s.plan?.reboot, warnings });
  }
  return {
    source: [preview.model, preview.firmware].filter(Boolean).join(' '),
    revision: preview.revision,
    sections,
    skipped,
  };
}

// --- MeshCore ---

/** Server section id -> the Configuration page's section, and the one field it covers where it is only a part. */
function coreUnit(id: string, v: CoreSettings): { section: string; field?: string } {
  if (id === 'channel') return { section: `channel.${v.channel?.index ?? 0}` };
  const [kind, rest] = [id.split(':', 1)[0], id.slice(id.indexOf(':') + 1)];
  switch (kind) {
    case 'channel':
      return { section: `channel.${rest}` };
    case 'custom-var':
      return { section: 'vars', field: rest };
    case 'client-repeat':
      return { section: 'repeat', field: 'clientRepeat' };
    case 'path-hash-mode':
      return { section: 'repeat', field: 'pathHashMode' };
    case 'rf-modem':
      return { section: 'modem' };
    case 'rf-power':
      return { section: 'power' };
    case 'auto-add':
      return { section: 'autoadd' };
  }
  return { section: id };
}

const coreWarnings: Record<string, string> = {
  modem:
    'Make sure you are allowed to use these radio settings where you are. Radios with other settings can no longer hear this one; reconnect afterwards.',
  power: 'Make sure you are allowed to use this power with your board and antenna.',
  position: 'The position can become public while location sharing is on.',
  policy: 'This can change who receives this radio’s location sharing and readings.',
  channel: 'The channel’s name and key are replaced. Without the old key this radio cannot read the old channel.',
};

/** Repeating only works on some frequencies: it is switched off before the modem changes and switched on after. */
function coreOrder(sections: string[], desired: CoreSettings) {
  const repeat = 'client-repeat',
    others = sections.filter((s) => s !== repeat);
  if (others.length === sections.length) return sections;
  const modem = others.indexOf('rf-modem');
  if (modem < 0) return sections;
  others.splice(desired.radioOptions?.clientRepeat === false ? modem : modem + 1, 0, repeat);
  return others;
}

export function meshcoreRestore(preview: RestorePreview): RestorePlan {
  const current = preview.current as CoreSettings & { firmware?: string; model?: string },
    desired = preview.desired as typeof current,
    layout: ConfigLayout = meshcoreLayout;
  const sections = coreOrder(preview.sections, desired).map((id): RestoreSection => {
    const { section, field } = coreUnit(id, desired),
      now = sectionOfSettings(section, current),
      then = sectionOfSettings(section, desired),
      slot = section.startsWith('channel.') ? Number(section.slice(8)) : undefined;
    const title =
      section === 'repeat'
        ? layout.entries('repeat').find((e) => e.path === `repeat.${field}`)!.label
        : sectionTitle(layout, section);
    const describe = describeField(layout, section, (then ?? now)?.fields ?? []);
    const value = (s: typeof now, path: string) => s?.fields.find((f) => f.path === path)?.value;
    const paths = field
      ? [field]
      : (then?.fields.filter((f) => !f.secret && f.path !== 'delete').map((f) => f.path) ?? []);
    const cleared = slot !== undefined && !value(then, 'name');
    const changes = cleared
      ? [{ label: 'Channel', current: String(value(now, 'name') || 'No name'), next: 'Deleted' }]
      : paths
          .filter((p) => JSON.stringify(value(now, p)) !== JSON.stringify(value(then, p)))
          .map((p) => {
            const { label, format } = describe(p);
            return { label, current: format(value(now, p)), next: format(value(then, p)) };
          });
    const newKey =
      id === 'channel' ? preview.channelKeyChanged : slot !== undefined && preview.changedKeySlots?.includes(slot);
    const warning = coreWarnings[slot === undefined ? section : 'channel'];
    return {
      id,
      title,
      changes,
      secrets: newKey && !cleared ? ['Key'] : [],
      restarts: false,
      warnings: warning ? [warning] : [],
    };
  });
  return {
    source: [desired.model, desired.firmware].filter(Boolean).join(' '),
    revision: preview.revision,
    sections,
    skipped: [],
  };
}

/** The question asked before a section is restored. */
export const restoreQuestion = (s: RestoreSection, radio: string): Question => ({
  title: `Restore ${s.title}?`,
  text: ['The values of the backup replace those on the radio.', ...s.warnings].join(' '),
  facts: [
    ['Radio', radio],
    ...s.changes.map((c): [string, string] => [c.label, `${c.current} → ${c.next}`]),
    ...s.secrets.map((label): [string, string] => [label, 'Replaced (not shown)']),
  ],
  confirm: 'Restore',
});
