// What the Overview says about a radio and what it asks the person to look at. Pure functions; every entry names the
// page that owns the matter, because the Overview itself changes nothing.
import type { ConversationSummary, Core, DeviceSettings, Protocol, State } from '../../bridge/types.ts';
import { describeField } from '../../config/catalog/present.ts';
import { meshcoreLayout, meshtasticLayout, sectionTitle, type ConfigLayout } from '../../config/catalog/layout.ts';
import type { SettingsSection } from '../../config/section.ts';
import { clockDifference, clockOff, deviceSection, type ClockReading } from '../../config/units/meshcore.ts';
import { freshnessOf, type ObservedNode } from '../../observe/contract.ts';
import type { PanelNotice } from '../../state/writes.ts';
import { volts } from '../format.ts';
import { meshtasticReadings } from '../diagnostics/health.ts';
import type { SettingsTab } from '../settings/tabs.ts';

/** Where a click leads. */
export type Destination =
  | {
      page: 'configuration';
      /** Catalog path of a setting; without one the page opens as it was left. */
      path?: string;
      /** Only its tab, e.g. the list of channels instead of one of them. */
      tabOnly?: boolean;
    }
  | {
      page: 'messages';
      /** Writes to a conversation, or starts a new message without one. */
      write?: { conversation?: string };
    }
  | { page: 'nodes'; tab: 'nodes' | 'contacts' }
  | { page: 'settings'; tab: SettingsTab }
  | { page: 'radios' | 'diagnostics' | 'activity' };

export type Attention = {
  id: string;
  variant: 'warning' | 'info';
  title: string;
  text?: string;
  /** Original error text, for those who need it. */
  detail?: string;
  action?: { label: string; to: Destination };
};

/** The settings read when the page opened. */
export type Readout =
  | { protocol: 'meshtastic'; lora: SettingsSection }
  | { protocol: 'meshcore'; device: DeviceSettings; clock: ClockReading };

export type AttentionInput = {
  protocol: Protocol;
  core?: Core;
  readout?: Readout;
  /** Unit id -> what the last write left behind (state/writes.ts). */
  notices: Record<string, PanelNotice>;
  conversations: ConversationSummary[];
  /** MeshCore radios that wait for approval. */
  newContacts: number;
  mapProblems: string[];
  notificationError?: string;
};

const valueOf = (s: SettingsSection, path: string) => s.fields.find((f) => f.path === path)?.value;
const plural = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n} ${many}`);
/** Seconds a radio's clock may be off before it is worth a mention. */
const clockTolerance = 60;

function unverified(protocol: Protocol, notices: Record<string, PanelNotice>): Attention[] {
  const prefix = protocol === 'meshcore' ? 'mc:' : 'mt:',
    layout: ConfigLayout = protocol === 'meshcore' ? meshcoreLayout : meshtasticLayout;
  return Object.entries(notices)
    .filter(([unit, notice]) => unit.startsWith(prefix) && notice.state === 'unverified')
    .map(([unit]) => {
      const section = unit.slice(prefix.length);
      return {
        id: `unverified ${unit}`,
        variant: 'warning',
        title: `${sectionTitle(layout, section)}: written, unverified`,
        text: 'The radio may or may not have applied the change. Read these settings again to see.',
        action: {
          label: 'Check the settings',
          to: {
            page: 'configuration',
            path: layout.entries(section)[0]?.path,
            tabOnly: section.startsWith('channel.'),
          },
        },
      };
    });
}

/** What needs a look, the most serious first. A failed connection is not in here; the page shows it on its own. */
export function attention(x: AttentionInput): Attention[] {
  const { readout } = x,
    all: Attention[] = [];
  if (readout?.protocol === 'meshtastic' && valueOf(readout.lora, 'region') === 'UNSET')
    all.push({
      id: 'region',
      variant: 'warning',
      title: 'No region is set',
      text: 'The radio does not send anything until you choose the region where you use it.',
      action: { label: 'Set the region', to: { page: 'configuration', path: 'config.lora.region' } },
    });
  all.push(...unverified(x.protocol, x.notices));
  if (x.core?.error)
    all.push({ id: 'radio', variant: 'warning', title: 'The radio reported a problem', detail: x.core.error });
  if (readout?.protocol === 'meshcore' && clockOff(readout.clock) > clockTolerance)
    all.push({
      id: 'clock',
      variant: 'warning',
      title: 'The clock of the radio is wrong',
      text: `It is ${clockDifference(readout.clock)}. Others see that time on your messages.`,
      action: { label: 'Set the clock', to: { page: 'configuration', path: 'clock.clock' } },
    });
  if (x.mapProblems.length)
    all.push({
      id: 'maps',
      variant: 'warning',
      title: x.mapProblems.length === 1 ? 'An offline map cannot be used' : 'Some offline maps cannot be used',
      detail: x.mapProblems.join('\n'),
      action: { label: 'Look at the maps', to: { page: 'settings', tab: 'data' } },
    });
  if (x.notificationError)
    all.push({
      id: 'notifications',
      variant: 'warning',
      title: 'Windows did not show a notification',
      detail: x.notificationError,
      action: { label: 'Notification settings', to: { page: 'settings', tab: 'general' } },
    });
  if (x.newContacts)
    all.push({
      id: 'contacts',
      variant: 'info',
      title: `${plural(x.newContacts, 'new contact waits', 'new contacts wait')} for your decision`,
      action: { label: 'Review contacts', to: { page: 'nodes', tab: 'contacts' } },
    });
  const waiting = x.conversations.filter((c) => c.queued > 0),
    queued = total(waiting, 'queued');
  if (queued)
    all.push({
      id: 'outbox',
      variant: 'info',
      title: `${plural(queued, 'message waits', 'messages wait')} in the outbox`,
      text: `${queued === 1 ? 'It is' : 'They are'} only sent when you release ${queued === 1 ? 'it' : 'them'}.`,
      action: {
        label: 'Open the conversation',
        to: { page: 'messages', write: { conversation: waiting[0].conversation } },
      },
    });
  return all;
}
export const total = (conversations: ConversationSummary[], what: 'unread' | 'queued') =>
  conversations.reduce((n, c) => n + c[what], 0);

export type SummaryRow = { label: string; value: string; to: Destination };
const setting = (path: string): Destination => ({ page: 'configuration', path });
const channelRow = (layout: ConfigLayout, names: string[] | undefined): SummaryRow => ({
  label: 'Channels',
  value: names ? names.join(', ') || 'None' : 'Not read yet',
  to: { page: 'configuration', path: layout.entries('channel.*')[0]?.path, tabOnly: true },
});

/**
 * One line per setting people ask about first, in the words of the Configuration page. `channels` are the names of the
 * channels in use; a MeshCore radio is asked for them one by one, so they can come later than the rest.
 */
export function summaryRows(
  readout: Readout,
  ownName: string | undefined,
  channels: string[] | undefined,
): SummaryRow[] {
  if (readout.protocol === 'meshtastic') {
    const { lora } = readout;
    const row = (path: string): SummaryRow => {
      const { label, format } = describeField(meshtasticLayout, 'config.lora', lora.fields)(path);
      return { label, value: format(valueOf(lora, path)), to: setting(`config.lora.${path}`) };
    };
    const preset = row('modem_preset');
    return [
      { label: 'Name', value: ownName || 'Not set', to: setting('owner.long_name') },
      row('region'),
      valueOf(lora, 'use_preset') === false
        ? { ...preset, value: 'Off, own values', to: setting('config.lora.use_preset') }
        : preset,
      row('hop_limit'),
      channelRow(meshtasticLayout, channels),
    ];
  }
  const { device } = readout;
  const value = (section: string, path: string) => {
    const { fields } = deviceSection(section, device, 0);
    return describeField(meshcoreLayout, section, fields)(path).format(fields.find((f) => f.path === path)?.value);
  };
  return [
    { label: 'Name', value: device.self.name || 'Not set', to: setting('name.name') },
    {
      label: 'Radio channel',
      value: `${value('modem', 'frequency')}, ${value('modem', 'bandwidth')} wide, spreading factor ${value('modem', 'sf')}`,
      to: setting('modem.frequency'),
    },
    { label: 'Transmit power', value: value('power', 'power'), to: setting('power.power') },
    {
      label: 'Location',
      value: device.self.policy.location === 1 ? 'Shared when it announces itself' : 'Not shared',
      to: setting('policy.location'),
    },
    channelRow(meshcoreLayout, channels),
  ];
}

/** "87 %", "4.02 V", "External power"; undefined while the radio has not said. */
export function batteryLevel(state: State): string | undefined {
  if (state.meshcore) return state.meshcore.batteryMV > 0 ? volts(state.meshcore.batteryMV) : undefined;
  const readings = meshtasticReadings(state.nodes?.find((n) => n.id === state.local)?.metrics ?? {});
  return readings.find((r) => r.label === 'Battery')?.value;
}

/** How many others the radio has heard; it lists itself too. */
export function heard(nodes: ObservedNode[], self: string | undefined) {
  const others = nodes.filter((n) => n.node !== self);
  return { total: others.length, recent: others.filter((n) => freshnessOf(n) === 'recent').length };
}
