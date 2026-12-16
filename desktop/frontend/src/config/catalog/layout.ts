// How the Meshtastic catalog is laid out on the Configuration page (docs/ux/03-information-architecture.md §4.6):
// tab names, the order of panels inside a tab, and panel titles. Which panel a field belongs to comes from the
// catalog itself, so a new catalog entry appears on the page without a change here.
import { meshtasticCatalog } from './meshtastic.ts';
import { catalogSection, type MeshtasticTab } from './types.ts';

export const tabLabels: Record<MeshtasticTab, string> = {
  general: 'General',
  radio: 'Radio',
  channels: 'Channels',
  position: 'Position',
  connectivity: 'Connectivity',
  security: 'Security',
  modules: 'Modules',
};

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

// Panels of a tab in display order; the Modules tab lists its modules alphabetically.
const panelOrder = [
  'owner',
  'config.device',
  'config.display',
  'config.power',
  'config.lora',
  'config.position',
  'config.bluetooth',
  'config.network',
  'module.mqtt',
  'config.security',
];

export const panelTitle = (section: string) => panelTitles[catalogSection(section)] ?? section;

export function tabPanels(tab: MeshtasticTab): string[] {
  const panels = [...new Set(meshtasticCatalog.filter((e) => e.tab === tab).map((e) => e.panel))];
  if (tab === 'modules') return panels.sort((a, b) => panelTitle(a).localeCompare(panelTitle(b)));
  return panels.sort((a, b) => panelOrder.indexOf(a) - panelOrder.indexOf(b));
}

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

/** The tab a backend section (config.lora, channel.3, …) is shown on. */
export function tabOfSection(section: string): MeshtasticTab | undefined {
  const panel = catalogSection(section);
  return meshtasticCatalog.find((e) => e.panel === panel)?.tab;
}
