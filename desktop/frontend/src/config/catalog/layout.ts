// How a protocol's catalog is laid out on the Configuration page (docs/ux/03-information-architecture.md §4.6): the
// tabs, the order of panels inside a tab, and panel titles. Which panel a field belongs to comes from the catalog
// itself, so a new catalog entry appears on the page without a change here.
import { meshtasticCatalog } from './meshtastic.ts';
import { meshcoreCatalog } from './meshcore.ts';
import { catalogSection, meshcoreTabs, meshtasticTabs, type ConfigTab, type FieldEntry } from './types.ts';

export const tabLabels: Record<ConfigTab, string> = {
  general: 'General',
  radio: 'Radio',
  channels: 'Channels',
  position: 'Position',
  connectivity: 'Connectivity',
  security: 'Security',
  modules: 'Modules',
  privacy: 'Privacy & contacts',
  advanced: 'Advanced',
};

/** One protocol's settings as the page shows them. Sections are backend ids; channel slots share 'channel.*'. */
export type ConfigLayout = {
  tabs: readonly ConfigTab[];
  catalog: readonly FieldEntry[];
  /** The panels of a tab, in display order. */
  tabPanels: (tab: ConfigTab) => string[];
  panelTitle: (section: string) => string;
  /** The settings of one section, in display order. */
  entries: (section: string) => FieldEntry[];
  /** The tab a section is shown on. */
  tabOf: (section: string) => ConfigTab | undefined;
};

/** `titles` also sets the panel order; the Modules tab lists its modules alphabetically instead. */
export function createLayout(
  tabs: readonly ConfigTab[],
  catalog: readonly FieldEntry[],
  titles: Record<string, string>,
): ConfigLayout {
  const order = Object.keys(titles),
    panelTitle = (section: string) => titles[catalogSection(section)] ?? section;
  return {
    tabs,
    catalog,
    panelTitle,
    tabPanels: (tab) =>
      [...new Set(catalog.filter((e) => e.tab === tab).map((e) => e.panel))].sort((a, b) =>
        tab === 'modules' ? panelTitle(a).localeCompare(panelTitle(b)) : order.indexOf(a) - order.indexOf(b),
      ),
    entries: (section) => catalog.filter((e) => e.panel === catalogSection(section)).sort((a, b) => a.order - b.order),
    tabOf: (section) => catalog.find((e) => e.panel === catalogSection(section))?.tab,
  };
}

/** Meshtastic panels. */
export const panelTitles: Record<string, string> = {
  owner: 'Owner',
  'config.device': 'Device',
  'config.display': 'Display',
  'config.power': 'Power',
  'config.lora': 'LoRa radio',
  'config.position': 'Position',
  'config.bluetooth': 'Bluetooth',
  'config.network': 'Network',
  'module.mqtt': 'MQTT',
  'config.security': 'Security',
  'channel.*': 'Channel',
  'module.ambient_lighting': 'Ambient lighting',
  'module.audio': 'Audio',
  'module.canned_message': 'Canned messages',
  'module.detection_sensor': 'Detection sensor',
  'module.external_notification': 'External notification',
  'module.neighbor_info': 'Neighbor info',
  'module.paxcounter': 'Paxcounter',
  'module.range_test': 'Range test',
  'module.serial': 'Serial',
  'module.statusmessage': 'Status message',
  'module.store_forward': 'Store and forward',
  'module.telemetry': 'Telemetry',
};

export const meshtasticLayout = createLayout(meshtasticTabs, meshtasticCatalog, panelTitles);

export const meshcoreLayout = createLayout(meshcoreTabs, meshcoreCatalog, {
  name: 'Name',
  clock: 'Clock',
  position: 'Advertised position',
  modem: 'Modem',
  power: 'Transmit power',
  repeat: 'Repeat options',
  'channel.*': 'Channel',
  policy: 'Sharing policy',
  autoadd: 'Automatic contact add',
  tuning: 'Tuning',
  vars: 'Custom variables',
});

/** The heading of one section; a channel slot is named by its number. */
export const sectionTitle = (layout: ConfigLayout, section: string) =>
  /^channel\.\d+$/.test(section) ? `Channel ${section.slice(8)}` : layout.panelTitle(section);

/** Modules the radio has but MeshBridge does not edit, with the reason in plain words (backend: metadata.go notes). */
export const notEditable: readonly { section: string; title: string; reason: string }[] = [
  {
    section: 'module.remote_hardware',
    title: 'Remote hardware',
    reason:
      'These settings let other nodes switch pins on this radio’s board. MeshBridge leaves them alone for safety.',
  },
  {
    section: 'module.tak',
    title: 'TAK',
    reason: 'This firmware version does not report these settings, so a change could not be checked.',
  },
  {
    section: 'config.device_ui',
    title: 'Touchscreen interface',
    reason:
      'These settings are for boards with a colour touchscreen, and the radio cannot confirm a change before it restarts.',
  },
  {
    section: 'module.traffic_management',
    title: 'Traffic management',
    reason: 'This firmware version does not report these settings, so a change could not be checked.',
  },
];
