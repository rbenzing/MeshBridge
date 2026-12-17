// Field catalog types (docs/ux/05-modes-onboarding-config.md §1.5): presentation metadata only. Bounds, allowed
// options, access, secrecy and reboot behaviour stay authoritative in the backend metadata and plan.

/** Configuration tabs (docs/ux/03-information-architecture.md §4.6), in display order. */
export const meshtasticTabs = [
  'general',
  'radio',
  'channels',
  'position',
  'connectivity',
  'security',
  'modules',
] as const;
export type MeshtasticTab = (typeof meshtasticTabs)[number];
export const meshcoreTabs = ['general', 'radio', 'channels', 'privacy', 'advanced'] as const;
export type MeshcoreTab = (typeof meshcoreTabs)[number];
export type ConfigTab = MeshtasticTab | MeshcoreTab;

export type Dependency = {
  /** Full catalog path of the controlling field, e.g. 'config.position.position_broadcast_smart_enabled'. */
  path: string;
  /** True when the dependent control is usable for the controlling field's current value. */
  when: (value: unknown) => boolean;
  /** Shown under the label while disabled, e.g. "Available when smart position updates are on." */
  reason: string;
};

export type FieldEntry = {
  /**
   * Section + field path as the backend names them: 'config.lora.hop_limit', 'owner.long_name'. Channel slots share
   * one entry per field under the section 'channel.*': 'channel.*.settings.name'. An entry ending in '.*' describes
   * every field of a section whose fields only the radio knows ('vars.*').
   */
  path: string;
  /** Plain label, sentence case: "Hop limit". */
  label: string;
  /** One or two plain sentences: what the setting does, for whom it matters. Shown in the info button. */
  help: string;
  /** Extended help after `help` in the info button: consequences, "Affects: …", firmware notes. */
  more?: string;
  level: 'standard' | 'advanced';
  tab: ConfigTab;
  /** The write unit: the backend section id ('config.lora'), or 'channel.*' for channel slots. */
  panel: string;
  /** Position within the panel, ascending. */
  order: number;
  /** Enum name -> plain label, e.g. LONG_FAST -> "Long Fast". Only for names in the backend options. */
  optionLabels?: Record<string, string>;
  /** Display unit: "s", "dBm", "m". */
  unit?: string;
  /** UI enable/disable only; the server still validates cross-field rules. */
  dependsOn?: Dependency[];
  /** Extra search terms. */
  aliases?: string[];
  editor?: 'bitflags' | 'seconds' | 'coordinate' | 'base64-key' | 'hex-key';
  /** Bit labels for the bitflags editor. */
  flags?: { bit: number; label: string }[];
};

/** The catalog section key for a backend section id: channel.0…channel.7 share 'channel.*'. */
export const catalogSection = (section: string) => (/^channel\.\d+$/.test(section) ? 'channel.*' : section);
/** The catalog path for a field of a backend section. */
export const catalogPath = (section: string, field: string) => `${catalogSection(section)}.${field}`;
