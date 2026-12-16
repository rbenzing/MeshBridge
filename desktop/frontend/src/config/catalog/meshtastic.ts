// Meshtastic field catalog (docs/ux/05-modes-onboarding-config.md §1.4–§1.6): labels, help, placement and
// dependencies for the fields of meshtastic.Sections(). Help is based on the pinned protobuf comments and the backend
// field notes. Bounds, options, access, secrecy and reboot behaviour stay in the backend metadata.
import { catalogPath, catalogSection, type Dependency, type FieldEntry, type MeshtasticTab } from './types.ts';

/** A catalog entry as written below: placement, level and order are filled in by `panel`. */
type Field = Omit<FieldEntry, 'path' | 'level' | 'tab' | 'panel' | 'order'> & {
  /** Field path within the section, e.g. 'hop_limit', 'settings.psk'. */
  field: string;
  standard?: true;
};

const isOn = (v: unknown) => v === true;
const whenOn = (path: string, reason: string): Dependency => ({ path, when: isOn, reason });

/**
 * The entries of one panel, in display order (Standard fields first in §1.6 order, then the rest in backend order).
 * `gate` names the field that enables every other field of the panel, e.g. a module's `enabled`.
 */
const panel = (
  section: string,
  tab: MeshtasticTab,
  fields: Field[],
  gate?: { field: string; reason: string },
): FieldEntry[] =>
  fields.map(({ field, standard, aliases, dependsOn, ...rest }, i) => {
    const deps = [
      ...(dependsOn ?? []),
      ...(gate && field !== gate.field ? [whenOn(catalogPath(section, gate.field), gate.reason)] : []),
    ];
    return {
      ...rest,
      path: catalogPath(section, field),
      level: standard ? 'standard' : 'advanced',
      tab,
      panel: catalogSection(section),
      order: i + 1,
      aliases: [...new Set([field.split('.').pop()!, ...(aliases ?? [])])],
      ...(deps.length ? { dependsOn: deps } : {}),
    };
  });

const zeroDefault = '0 uses the firmware default.';
const networkChange =
  'Changing it changes the radio network: radios with different settings can no longer hear this one.';
const noSchemaMeaning = 'The Meshtastic settings schema does not describe what this option does.';

const owner = panel('owner', 'general', [
  {
    field: 'long_name',
    standard: true,
    label: 'Long name',
    help: 'The full name shown for this radio on the mesh.',
    aliases: ['name', 'owner'],
  },
  {
    field: 'short_name',
    standard: true,
    label: 'Short name',
    help: 'A very short name, ideally two characters, shown where space is tight, such as on small screens.',
    aliases: ['name', 'owner'],
  },
  {
    field: 'id',
    standard: true,
    label: 'Node ID',
    help: 'The unique ID of this radio on the mesh, set by the firmware.',
    more: 'It starts with ! followed by the node number.',
    aliases: ['node id', 'identity'],
  },
  {
    field: 'hw_model',
    standard: true,
    label: 'Hardware',
    help: 'The hardware model this radio reports.',
    aliases: ['model', 'board'],
  },
  {
    field: 'is_unmessagable',
    label: "Doesn't accept messages",
    help: 'Tells other radios that this radio does not accept messages.',
    aliases: ['unmessageable'],
  },
]);

const device = panel('config.device', 'general', [
  {
    field: 'role',
    standard: true,
    label: 'Device role',
    help: 'How this radio behaves on the mesh. Most radios should be Client; router roles affect the whole mesh.',
    more:
      'Client: a normal messaging device. Client mute: does not relay packets from other radios. Client hidden: only broadcasts when needed. ' +
      'Client base: treats packets to or from favourite nodes like Router late and all others like Client. ' +
      'Router: infrastructure that relays messages to extend coverage. Router late: always relays, but after other radios. ' +
      'Tracker and Sensor: prioritise position or telemetry broadcasts. TAK and TAK tracker: for ATAK use, with fewer routine broadcasts. ' +
      "Lost and found: regularly sends its location as a message to help recover it. Changing the role makes the firmware apply that role's defaults.",
    optionLabels: {
      CLIENT: 'Client',
      CLIENT_MUTE: 'Client mute',
      ROUTER: 'Router',
      ROUTER_CLIENT: 'Router client',
      REPEATER: 'Repeater',
      TRACKER: 'Tracker',
      SENSOR: 'Sensor',
      TAK: 'TAK',
      CLIENT_HIDDEN: 'Client hidden',
      LOST_AND_FOUND: 'Lost and found',
      TAK_TRACKER: 'TAK tracker',
      ROUTER_LATE: 'Router late',
      CLIENT_BASE: 'Client base',
    },
    aliases: ['router', 'client'],
  },
  {
    field: 'tzdef',
    standard: true,
    label: 'Time zone',
    help: 'The time zone the radio uses to show local time.',
    more: 'Enter a POSIX time zone string, for example EST5EDT,M3.2.0,M11.1.0. The radio does not check the format.',
    aliases: ['timezone', 'tz', 'clock'],
  },
  {
    field: 'rebroadcast_mode',
    label: 'Rebroadcast mode',
    help: 'Which received messages this radio relays to the rest of the mesh.',
    more:
      'All: relays any message on its own channels or from meshes with the same radio settings. ' +
      'Local only: ignores messages from other meshes that are open or that it cannot decrypt. Known only: like Local only, and also ignores radios it does not know. ' +
      'Core message types only: relays only node info, text, position, telemetry and routing. ' +
      'None: no relaying; only for the Sensor, Tracker and TAK tracker roles. The firmware uses All when None is combined with a router role. ' +
      'All, skip decoding: only applies to the Repeater role and otherwise behaves like All.',
    optionLabels: {
      ALL: 'All',
      ALL_SKIP_DECODING: 'All, skip decoding',
      LOCAL_ONLY: 'Local only',
      KNOWN_ONLY: 'Known only',
      NONE: 'None',
      CORE_PORTNUMS_ONLY: 'Core message types only',
    },
    aliases: ['relay', 'repeat'],
  },
  {
    field: 'node_info_broadcast_secs',
    label: 'Share node info every',
    help: 'How often the radio broadcasts its node information to the mesh.',
    more: `${zeroDefault} The firmware raises values below one hour to one hour.`,
    unit: 's',
    aliases: ['nodeinfo', 'interval'],
  },
  {
    field: 'double_tap_as_button_press',
    label: 'Double tap as button press',
    help: 'Treats a double tap on the radio as a button press.',
    more: 'Needs a supported accelerometer.',
    aliases: ['tap'],
  },
  {
    field: 'disable_triple_click',
    label: 'Disable triple press',
    help: 'Turns off the triple press of the user button that switches GPS on or off.',
    aliases: ['triple click', 'button'],
  },
  {
    field: 'led_heartbeat_disabled',
    label: 'Disable heartbeat LED',
    help: 'Stops the default blinking LED on the radio.',
    aliases: ['led', 'blink'],
  },
  {
    field: 'buzzer_mode',
    label: 'Buzzer',
    help: 'Which sounds the buzzer plays.',
    more:
      'All sounds includes button presses and alerts. System sounds are tones such as button presses, startup and shutdown. ' +
      'For notification sounds, the external notification settings decide the details. Needs a buzzer.',
    optionLabels: {
      ALL_ENABLED: 'All sounds',
      DISABLED: 'Off',
      NOTIFICATIONS_ONLY: 'Notifications only',
      SYSTEM_ONLY: 'System sounds only',
      DIRECT_MSG_ONLY: 'Direct messages only',
    },
    aliases: ['sound', 'beep'],
  },
]);

const display = panel('config.display', 'general', [
  {
    field: 'screen_on_secs',
    standard: true,
    label: 'Screen timeout',
    help: 'How long the screen stays on after a button press or a new message.',
    more: `${zeroDefault} Choose Always on to keep the screen on.`,
    unit: 's',
    aliases: ['screen', 'display', 'timeout'],
  },
  {
    field: 'units',
    standard: true,
    label: 'Units',
    help: 'Whether the radio shows measurements in metric or imperial units.',
    optionLabels: { METRIC: 'Metric', IMPERIAL: 'Imperial' },
    aliases: ['metric', 'imperial'],
  },
  {
    field: 'use_12h_clock',
    standard: true,
    label: '12-hour clock',
    help: 'Shows the time in 12-hour format instead of 24-hour format.',
    aliases: ['clock', 'time', 'am pm'],
  },
  {
    field: 'flip_screen',
    standard: true,
    label: 'Flip screen',
    help: 'Flips the screen vertically, for radios mounted upside down.',
    aliases: ['rotate', 'screen'],
  },
  {
    field: 'auto_screen_carousel_secs',
    label: 'Screen carousel',
    help: 'Moves to the next screen page automatically at this interval. Useful on radios without buttons.',
    more: '0 turns the carousel off.',
    unit: 's',
    aliases: ['carousel', 'pages'],
  },
  {
    field: 'heading_bold',
    label: 'Bold heading',
    help: 'Shows the first line of the screen in bold.',
    aliases: ['bold'],
  },
  {
    field: 'wake_on_tap_or_motion',
    label: 'Wake on tap or motion',
    help: 'Turns the screen on when the radio detects a tap or movement.',
    more: 'Needs an accelerometer.',
    aliases: ['wake', 'motion'],
  },
  {
    field: 'compass_orientation',
    label: 'Compass orientation',
    help: 'Rotates or inverts the compass reading so it matches how the screen is mounted.',
    more: 'Needs a compass.',
    optionLabels: {
      DEGREES_0: '0°',
      DEGREES_90: '90°',
      DEGREES_180: '180°',
      DEGREES_270: '270°',
      DEGREES_0_INVERTED: '0°, inverted',
      DEGREES_90_INVERTED: '90°, inverted',
      DEGREES_180_INVERTED: '180°, inverted',
      DEGREES_270_INVERTED: '270°, inverted',
    },
    aliases: ['compass', 'rotate'],
  },
  {
    field: 'use_long_node_name',
    label: 'Long node names',
    help: 'Shows long node names on the screen instead of short names.',
    aliases: ['names'],
  },
  {
    field: 'enable_message_bubbles',
    label: 'Message bubbles',
    help: 'Shows messages as bubbles on the screen.',
    aliases: ['bubbles', 'chat'],
  },
]);

const power = panel('config.power', 'general', [
  {
    field: 'on_battery_shutdown_after_secs',
    label: 'Shut down on battery after',
    help: 'Turns the radio off this long after external power is removed.',
    more: '0 never shuts down automatically. The firmware raises values below 30 seconds to 30 seconds.',
    unit: 's',
    aliases: ['shutdown', 'battery'],
  },
  {
    field: 'wait_bluetooth_secs',
    label: 'Bluetooth off after',
    help: 'With power saving, how long the radio waits before turning Bluetooth off.',
    more: 'Only used with power saving on ESP32 radios. 0 uses the firmware default of one minute.',
    unit: 's',
    aliases: ['bluetooth', 'sleep', 'ble'],
  },
  {
    field: 'min_wake_secs',
    label: 'Minimum wake time',
    help: 'With power saving, how long the radio stays awake after waking to handle a received packet.',
    more: 'ESP32 only. 0 uses the firmware default of 10 seconds.',
    unit: 's',
    aliases: ['sleep', 'wake'],
  },
]);

const lora = panel('config.lora', 'radio', [
  {
    field: 'region',
    standard: true,
    label: 'Region',
    help: 'The region where you use this radio. It decides which frequencies and power limits the firmware applies.',
    more:
      'Affects: Transmit power and Frequency slot are checked against the new region. ' +
      "Setting a region for the first time turns transmitting on and creates the radio's encryption keys; in regions with a duty-cycle limit it also turns on Ignore MQTT. " +
      "MeshBridge checks only the firmware's own limits. Whether a setting is legal depends on your region, licence, antenna and hardware.",
    optionLabels: {
      UNSET: 'Not set',
      US: 'United States',
      EU_433: 'European Union 433 MHz',
      EU_868: 'European Union 868 MHz',
      CN: 'China',
      JP: 'Japan',
      ANZ: 'Australia / New Zealand',
      KR: 'Korea',
      TW: 'Taiwan',
      RU: 'Russia',
      IN: 'India',
      NZ_865: 'New Zealand 865 MHz',
      TH: 'Thailand',
      LORA_24: 'WLAN band (2.4 GHz)',
      UA_433: 'Ukraine 433 MHz',
      UA_868: 'Ukraine 868 MHz',
      MY_433: 'Malaysia 433 MHz',
      MY_919: 'Malaysia 919 MHz',
      SG_923: 'Singapore 923 MHz',
      PH_433: 'Philippines 433 MHz',
      PH_868: 'Philippines 868 MHz',
      PH_915: 'Philippines 915 MHz',
      ANZ_433: 'Australia / New Zealand 433 MHz',
      KZ_433: 'Kazakhstan 433 MHz',
      KZ_863: 'Kazakhstan 863 MHz',
      NP_865: 'Nepal 865 MHz',
      BR_902: 'Brazil 902 MHz',
      ITU1_2M: 'ITU Region 1 amateur 2 m band (144–146 MHz)',
      ITU2_2M: 'ITU Region 2 amateur 2 m band (144–148 MHz)',
      EU_866: 'EU 866 MHz short-range band',
      EU_874: 'EU 874 MHz short-range band',
      EU_917: 'EU 917 MHz short-range band',
      EU_N_868: 'EU 868 MHz, narrow presets',
      ITU3_2M: 'ITU Region 3 amateur 2 m band (144–148 MHz)',
    },
    aliases: ['country', 'band', 'frequency'],
  },
  {
    field: 'modem_preset',
    standard: true,
    label: 'Modem preset',
    help: 'A predefined set of radio settings that trades range against speed. Radios need the same preset to hear each other.',
    more: `Used when Use modem preset is on. ${networkChange} A preset wider than the region allows is refused.`,
    optionLabels: {
      LONG_FAST: 'Long Fast',
      LONG_SLOW: 'Long Slow',
      VERY_LONG_SLOW: 'Very Long Slow',
      MEDIUM_SLOW: 'Medium Slow',
      MEDIUM_FAST: 'Medium Fast',
      SHORT_SLOW: 'Short Slow',
      SHORT_FAST: 'Short Fast',
      LONG_MODERATE: 'Long Moderate',
      SHORT_TURBO: 'Short Turbo',
      LONG_TURBO: 'Long Turbo',
      LITE_FAST: 'Lite Fast',
      LITE_SLOW: 'Lite Slow',
      NARROW_FAST: 'Narrow Fast',
      NARROW_SLOW: 'Narrow Slow',
    },
    aliases: ['preset', 'modem', 'speed', 'range'],
  },
  {
    field: 'hop_limit',
    standard: true,
    label: 'Hop limit',
    help: 'The most times other radios can relay a message before it stops travelling.',
    aliases: ['hops', 'relay'],
  },
  {
    field: 'tx_enabled',
    standard: true,
    label: 'Transmit',
    help: 'Lets the radio transmit. When off, the radio only receives.',
    more: 'Turning it off can be useful while swapping antennas or testing.',
    aliases: ['tx', 'receive only'],
  },
  {
    field: 'tx_power',
    standard: true,
    label: 'Transmit power',
    help: 'How strongly the radio transmits.',
    more:
      '0 uses the maximum for the region, which is the right choice in most cases. Values above the firmware limit for the region are lowered to that limit. ' +
      'The limit is not a certified rating: antenna gain and local law still apply.',
    unit: 'dBm',
    aliases: ['tx power', 'power', 'dbm'],
  },
  {
    field: 'use_preset',
    label: 'Use modem preset',
    help: 'Uses the selected modem preset. When off, the radio uses the custom bandwidth, spreading factor and coding rate.',
    more: `Affects: Modem preset, Bandwidth, Spreading factor and Coding rate. ${networkChange}`,
    aliases: ['preset', 'custom modem'],
  },
  {
    field: 'bandwidth',
    label: 'Bandwidth',
    help: 'The custom channel width, used when Use modem preset is off.',
    more: `31 means 31.25 kHz and 62 means 62.5 kHz. It must fit the region. ${networkChange}`,
    unit: 'kHz',
    aliases: ['bw'],
  },
  {
    field: 'spread_factor',
    label: 'Spreading factor',
    help: 'The custom spreading factor, used when Use modem preset is off.',
    more: networkChange,
    aliases: ['sf', 'spreading'],
  },
  {
    field: 'coding_rate',
    label: 'Coding rate',
    help: 'The custom coding rate, used when Use modem preset is off.',
    more: `Enter the second number of the ratio: 5 means 4/5 and 8 means 4/8. ${networkChange}`,
    aliases: ['cr'],
  },
  {
    field: 'channel_num',
    label: 'Frequency slot',
    help: 'Which frequency slot within the region the radio uses.',
    more: `0 works out the slot from the primary channel name; most users should leave it at 0. ${networkChange}`,
    aliases: ['channel number', 'frequency', 'slot'],
  },
  {
    field: 'sx126x_rx_boosted_gain',
    label: 'Boosted receive gain',
    help: 'Turns on boosted receive gain mode.',
    more: 'Only for radios with an SX126x chip.',
    aliases: ['gain', 'rx', 'sx126x'],
  },
  {
    field: 'ignore_incoming',
    label: 'Ignored nodes',
    help: 'Node numbers whose packets this radio drops when it receives them.',
    more: 'Mainly useful for testing, for example to act as if a radio were out of range. The whole list is replaced when applied.',
    aliases: ['ignore', 'block'],
  },
  {
    field: 'ignore_mqtt',
    label: 'Ignore MQTT',
    help: 'Ignores packets received over LoRa that passed through MQTT on their way here.',
    aliases: ['mqtt'],
  },
  {
    field: 'config_ok_to_mqtt',
    label: 'OK to MQTT',
    help: 'Marks the packets this radio sends as OK to forward to MQTT.',
    aliases: ['mqtt', 'ok to mqtt'],
  },
]);

const channel = panel('channel.*', 'channels', [
  {
    field: 'settings.name',
    standard: true,
    label: 'Name',
    help: 'A short name for this channel that people see.',
    more: 'Leave it empty to use the name of the modem preset.',
    aliases: ['channel name'],
  },
  {
    field: 'role',
    standard: true,
    label: 'Role',
    help: 'Whether this channel slot is in use. The primary channel sets the radio frequency; secondary channels only add their own key.',
    more: 'Slot 0 is always the primary channel. Other slots can be Disabled or Secondary. To turn on a slot whose stored key is a 1-byte default key or none, set a key first.',
    optionLabels: { DISABLED: 'Disabled', PRIMARY: 'Primary', SECONDARY: 'Secondary' },
    aliases: ['primary', 'secondary', 'enable channel'],
  },
  {
    field: 'settings.psk',
    standard: true,
    label: 'Key',
    help: 'The encryption key for this channel. Radios need the same key to read its messages.',
    more:
      'A 16-byte key uses AES-128 and a 32-byte key uses AES-256. A 1-byte key selects no encryption or one of the public default keys, which are only minimally secure. ' +
      'An empty key means no encryption, except on a secondary channel, where it uses the primary channel key.',
    editor: 'base64-key',
    aliases: ['psk', 'encryption', 'password'],
  },
  {
    field: 'settings.module_settings.position_precision',
    standard: true,
    label: 'Location precision',
    help: 'How precisely your location is shared on this channel.',
    more: 'Measured in bits: 0 shares no location and 32 shares the full position.',
    unit: 'bits',
    aliases: ['precision', 'location', 'privacy'],
  },
  {
    field: 'settings.module_settings.is_muted',
    standard: true,
    label: 'Mute',
    help: 'Mutes this channel. Useful for busy public channels you do not want to turn off.',
    aliases: ['muted', 'silence'],
  },
  {
    field: 'settings.uplink_enabled',
    label: 'Uplink to MQTT',
    help: 'Lets gateway radios send messages from this channel to the internet over MQTT.',
    more: 'Messages on this channel can then be seen outside the mesh.',
    aliases: ['uplink', 'mqtt'],
  },
  {
    field: 'settings.downlink_enabled',
    label: 'Downlink from MQTT',
    help: 'Forwards messages from MQTT on the internet into the mesh on this channel.',
    aliases: ['downlink', 'mqtt'],
  },
]);

const smart = whenOn(
  'config.position.position_broadcast_smart_enabled',
  'Available when smart position updates are on.',
);
const position = panel('config.position', 'position', [
  {
    field: 'gps_mode',
    standard: true,
    label: 'GPS',
    help: 'Whether the GPS of this radio is on, off, or not fitted.',
    more: 'Not present also stops the radio from looking for a GPS.',
    optionLabels: { DISABLED: 'Off', ENABLED: 'On', NOT_PRESENT: 'Not present' },
    aliases: ['gps'],
  },
  {
    field: 'position_broadcast_secs',
    standard: true,
    label: 'Share position every',
    help: 'How often the radio shares its position with the mesh.',
    more: zeroDefault,
    unit: 's',
    aliases: ['position interval', 'location'],
  },
  {
    field: 'position_broadcast_smart_enabled',
    standard: true,
    label: 'Smart position updates',
    help: 'Shares position adaptively, based on how far the radio has moved.',
    more: 'Affects: Smart minimum distance and Smart minimum interval.',
    aliases: ['smart', 'adaptive'],
  },
  {
    field: 'gps_update_interval',
    label: 'GPS update interval',
    help: 'How often the radio tries to get a position from its GPS.',
    more: '0 uses the firmware default of every 30 seconds.',
    unit: 's',
    aliases: ['gps interval'],
  },
  {
    field: 'position_flags',
    label: 'Position fields',
    help: 'Optional details to include when the radio shares its position.',
    more: 'More fields make each position message larger, so it takes longer to send and is more likely to be lost. Heading and speed are meant for vehicles; at walking speed they are often inaccurate.',
    editor: 'bitflags',
    flags: [
      { bit: 1, label: 'Altitude' },
      { bit: 2, label: 'Altitude above mean sea level' },
      { bit: 4, label: 'Geoidal separation' },
      { bit: 8, label: 'Dilution of precision (DOP)' },
      { bit: 16, label: 'Separate horizontal and vertical DOP' },
      { bit: 32, label: 'Satellites in view' },
      { bit: 64, label: 'Sequence number' },
      { bit: 128, label: 'Timestamp' },
      { bit: 256, label: 'Heading' },
      { bit: 512, label: 'Speed' },
    ],
    aliases: ['flags', 'altitude', 'speed'],
  },
  {
    field: 'broadcast_smart_minimum_distance',
    label: 'Smart minimum distance',
    help: 'With smart updates, how far the radio must move since the last share before it shares again.',
    more: zeroDefault,
    unit: 'm',
    dependsOn: [smart],
    aliases: ['distance'],
  },
  {
    field: 'broadcast_smart_minimum_interval_secs',
    label: 'Smart minimum interval',
    help: 'With smart updates, the shortest time between two position shares.',
    more: zeroDefault,
    unit: 's',
    dependsOn: [smart],
    aliases: ['interval'],
  },
]);

const bluetooth = panel('config.bluetooth', 'connectivity', [
  {
    field: 'mode',
    standard: true,
    label: 'Pairing',
    help: 'How other devices pair with this radio over Bluetooth.',
    more: 'Random PIN shows a PIN on the screen of the radio. Fixed PIN uses the PIN you set. No PIN needs no PIN. Changing it affects every device that pairs. Affects: PIN.',
    optionLabels: { RANDOM_PIN: 'Random PIN', FIXED_PIN: 'Fixed PIN', NO_PIN: 'No PIN' },
    aliases: ['bluetooth', 'ble', 'pairing mode'],
  },
  {
    field: 'fixed_pin',
    standard: true,
    label: 'PIN',
    help: 'The six-digit PIN used for pairing when Pairing is Fixed PIN.',
    dependsOn: [
      { path: 'config.bluetooth.mode', when: (v) => v === 'FIXED_PIN', reason: 'Available when Pairing is Fixed PIN.' },
    ],
    aliases: ['bluetooth', 'ble', 'pin code'],
  },
]);

const wifi = whenOn('config.network.wifi_enabled', 'Available when Wi-Fi is on.');
const network = panel('config.network', 'connectivity', [
  {
    field: 'wifi_enabled',
    standard: true,
    label: 'Wi-Fi',
    help: 'Connects the radio to a Wi-Fi network.',
    more: 'On ESP32 radios Wi-Fi and Bluetooth cannot be on together, so turning Wi-Fi on over a Bluetooth connection ends that connection. Affects: Network name and Password.',
    aliases: ['wifi', 'wireless'],
  },
  {
    field: 'wifi_ssid',
    standard: true,
    label: 'Network name',
    help: 'The name (SSID) of the Wi-Fi network to join.',
    dependsOn: [wifi],
    aliases: ['ssid', 'wifi'],
  },
  {
    field: 'wifi_psk',
    standard: true,
    label: 'Password',
    help: 'The password of the Wi-Fi network. Leave it empty for an open network.',
    dependsOn: [wifi],
    aliases: ['psk', 'wifi password'],
  },
  {
    field: 'ntp_server',
    label: 'Time server',
    help: 'The NTP server the radio uses to set its clock when it is connected to Wi-Fi.',
    more: 'If empty, meshtastic.pool.ntp.org is used.',
    aliases: ['ntp', 'clock'],
  },
  {
    field: 'eth_enabled',
    label: 'Ethernet',
    help: 'Connects the radio over Ethernet.',
    more: 'Needs Ethernet hardware.',
    aliases: ['ethernet', 'wired'],
  },
  {
    field: 'address_mode',
    label: 'IP address mode',
    help: 'Whether the radio gets its IP address automatically (DHCP) or uses a static address.',
    more: 'Static addresses cannot be edited in MeshBridge.',
    optionLabels: { DHCP: 'Automatic (DHCP)', STATIC: 'Static' },
    aliases: ['dhcp', 'static ip'],
  },
  {
    field: 'rsyslog_server',
    label: 'Syslog server',
    help: 'The syslog server and port for the radio, as host:port.',
    aliases: ['syslog', 'logging'],
  },
  {
    field: 'enabled_protocols',
    label: 'Network protocols',
    help: 'Extra network protocols the radio uses.',
    more: 'UDP broadcast sends packets over the local network using UDP.',
    editor: 'bitflags',
    flags: [{ bit: 1, label: 'UDP broadcast' }],
    aliases: ['udp', 'protocols'],
  },
  { field: 'ipv6_enabled', label: 'IPv6', help: 'Turns on IPv6 support.', aliases: ['ipv6'] },
]);

const mqtt = panel(
  'module.mqtt',
  'connectivity',
  [
    {
      field: 'enabled',
      standard: true,
      label: 'MQTT',
      help: 'Connects the radio to an MQTT server, so channels with uplink or downlink can exchange messages with the internet.',
      more: 'Affects: all other MQTT settings. The radio checks the MQTT settings and refuses an invalid combination.',
      aliases: ['mqtt', 'internet', 'gateway'],
    },
    {
      field: 'address',
      standard: true,
      label: 'Server',
      help: 'The MQTT server to connect to. If empty, the default server is used.',
      more: 'Enter host or host:port.',
      aliases: ['broker', 'host'],
    },
    {
      field: 'username',
      standard: true,
      label: 'Username',
      help: 'The username for the MQTT server.',
      more: 'Mainly needed for your own server. With the default server, an empty username uses the default one.',
      aliases: ['user', 'login'],
    },
    {
      field: 'password',
      standard: true,
      label: 'Password',
      help: 'The password for the MQTT server.',
      more: 'Mainly needed for your own server. With the default server, an empty password uses the default one.',
      aliases: ['login'],
    },
    {
      field: 'encryption_enabled',
      standard: true,
      label: 'Send encrypted',
      help: 'Sends packets to MQTT encrypted. When off, packets are sent decrypted, which some external systems need.',
      more: 'Only applies when a server is set; the default server can handle encrypted packets.',
      aliases: ['encryption', 'decrypted'],
    },
    {
      field: 'tls_enabled',
      standard: true,
      label: 'TLS',
      help: 'Uses a secure TLS connection to the MQTT server.',
      aliases: ['tls', 'ssl', 'secure'],
    },
    {
      field: 'map_reporting_enabled',
      standard: true,
      label: 'Map reporting',
      help: 'Regularly reports unencrypted information about this radio to a map over MQTT.',
      more: 'Affects: Map report interval, Map location precision and Share location on map.',
      aliases: ['map'],
    },
    {
      field: 'root',
      label: 'Topic root',
      help: 'The root topic for MQTT messages. Useful to keep several meshes apart on one server.',
      more: 'If empty, msh is used.',
      aliases: ['topic'],
    },
    {
      field: 'proxy_to_client_enabled',
      label: 'Proxy through app',
      help: 'Sends MQTT traffic through the connected app instead of a direct connection from the radio.',
      aliases: ['proxy', 'client proxy'],
    },
    {
      field: 'map_report_settings.publish_interval_secs',
      label: 'Map report interval',
      help: 'How often the radio reports its information to the map.',
      more: zeroDefault,
      unit: 's',
      aliases: ['map interval'],
    },
    {
      field: 'map_report_settings.position_precision',
      label: 'Map location precision',
      help: 'How precisely your location is shared on the map.',
      more: 'Measured in bits: 32 is full precision.',
      unit: 'bits',
      aliases: ['map precision', 'privacy'],
    },
    {
      field: 'map_report_settings.should_report_location',
      label: 'Share location on map',
      help: 'Your consent to include the location of this radio in map reports.',
      aliases: ['map location', 'consent'],
    },
  ],
  { field: 'enabled', reason: 'Available when MQTT is on.' },
);

const security = panel('config.security', 'security', [
  {
    field: 'public_key',
    standard: true,
    label: 'Public key',
    help: 'The public key of this radio. Other radios use it to set up encrypted messages with it.',
    aliases: ['pki', 'key'],
  },
  {
    field: 'debug_log_api_enabled',
    label: 'Debug log over API',
    help: 'Streams the live debug log of the radio to the connected app.',
    more: 'Normally the radio stops logging when an app connects, to keep the connection quiet.',
    aliases: ['debug', 'logs'],
  },
]);

const moduleGate = (name: string) => ({ field: 'enabled', reason: `Available when ${name} is on.` });

const serial = panel(
  'module.serial',
  'modules',
  [
    {
      field: 'enabled',
      label: 'Serial module',
      help: 'Turns on the serial module, which uses the serial pins of the radio in the chosen mode.',
      more: 'If the module uses the same serial port as the app connection, that connection can stop working.',
      aliases: ['serial', 'uart'],
    },
    { field: 'echo', label: 'Echo', help: 'The echo option of the serial module.', more: noSchemaMeaning },
    {
      field: 'baud',
      label: 'Baud rate',
      help: 'The speed of the serial connection.',
      optionLabels: {
        BAUD_DEFAULT: 'Default',
        BAUD_110: '110',
        BAUD_300: '300',
        BAUD_600: '600',
        BAUD_1200: '1200',
        BAUD_2400: '2400',
        BAUD_4800: '4800',
        BAUD_9600: '9600',
        BAUD_19200: '19200',
        BAUD_38400: '38400',
        BAUD_57600: '57600',
        BAUD_115200: '115200',
        BAUD_230400: '230400',
        BAUD_460800: '460800',
        BAUD_576000: '576000',
        BAUD_921600: '921600',
      },
      aliases: ['speed'],
    },
    {
      field: 'mode',
      label: 'Mode',
      help: 'How the serial module operates.',
      more:
        'CalTopo: NMEA messages tailored for CalTopo. Ecowitt WS85: an Ecowitt WS85 weather station. VE.Direct: Victron Energy devices. ' +
        'MeshSolar config: configures and shows some MeshSolar settings. Log: logs mesh traffic to the serial pins; Log text only logs only channel and direct text messages.',
      optionLabels: {
        DEFAULT: 'Default',
        SIMPLE: 'Simple',
        PROTO: 'Proto',
        TEXTMSG: 'Text message',
        NMEA: 'NMEA',
        CALTOPO: 'CalTopo',
        WS85: 'Ecowitt WS85',
        VE_DIRECT: 'VE.Direct',
        MS_CONFIG: 'MeshSolar config',
        LOG: 'Log',
        LOGTEXT: 'Log text only',
      },
      aliases: ['nmea', 'serial mode'],
    },
  ],
  moduleGate('the serial module'),
);

const externalNotification = panel(
  'module.external_notification',
  'modules',
  [
    {
      field: 'enabled',
      label: 'External notification',
      help: 'Turns on alerts through an LED, vibration motor or buzzer attached to the radio.',
      more: 'Needs an output device.',
      aliases: ['notification', 'alert'],
    },
    {
      field: 'output_ms',
      label: 'Output duration',
      help: 'How long the output stays on for each alert.',
      more: '0 uses the firmware default of 1 second.',
      unit: 'ms',
      aliases: ['duration'],
    },
    {
      field: 'alert_message',
      label: 'Message alert',
      help: 'Alerts on the main output when a text message arrives.',
      aliases: ['message'],
    },
    {
      field: 'alert_message_vibra',
      label: 'Message alert vibration',
      help: 'Alerts with the vibration motor when a text message arrives.',
      aliases: ['vibrate', 'vibra'],
    },
    {
      field: 'alert_message_buzzer',
      label: 'Message alert buzzer',
      help: 'Alerts with the buzzer when a text message arrives.',
      aliases: ['buzzer'],
    },
    {
      field: 'alert_bell',
      label: 'Bell alert',
      help: 'Alerts on the main output when a message with a bell character arrives.',
      more: 'Senders such as the detection sensor and canned messages can add a bell character.',
      aliases: ['bell'],
    },
    {
      field: 'alert_bell_vibra',
      label: 'Bell alert vibration',
      help: 'Alerts with the vibration motor when a message with a bell character arrives.',
      aliases: ['bell', 'vibrate', 'vibra'],
    },
    {
      field: 'alert_bell_buzzer',
      label: 'Bell alert buzzer',
      help: 'Alerts with the buzzer when a message with a bell character arrives.',
      aliases: ['bell', 'buzzer'],
    },
    {
      field: 'use_pwm',
      label: 'Use PWM buzzer',
      help: 'Drives a PWM buzzer instead of a simple on/off output.',
      more: 'The buzzer must support PWM. This ignores Output duration and uses the buzzer pin of the device.',
      aliases: ['pwm', 'buzzer'],
    },
    {
      field: 'nag_timeout',
      label: 'Repeat alert for',
      help: 'How long the alert keeps repeating.',
      more: '0 does not repeat.',
      unit: 's',
      aliases: ['nag', 'repeat'],
    },
  ],
  moduleGate('external notification'),
);

const storeForward = panel(
  'module.store_forward',
  'modules',
  [
    {
      field: 'enabled',
      label: 'Store and forward',
      help: 'Turns on store and forward, which lets a server radio keep messages and resend them on request.',
      more: 'The server role needs PSRAM.',
      aliases: ['store forward', 'history'],
    },
    {
      field: 'heartbeat',
      label: 'Heartbeat',
      help: 'The heartbeat option of store and forward.',
      more: noSchemaMeaning,
    },
    {
      field: 'is_server',
      label: 'Act as server',
      help: 'Lets this radio store received messages and resend them when asked.',
      more: 'Needs PSRAM hardware.',
      aliases: ['server'],
    },
  ],
  moduleGate('store and forward'),
);

const rangeTest = panel(
  'module.range_test',
  'modules',
  [
    { field: 'enabled', label: 'Range test', help: 'Turns on the range test module.', aliases: ['range'] },
    {
      field: 'save',
      label: 'Save results',
      help: 'Saves a RangeTest.csv file on the radio.',
      more: 'ESP32 only.',
      aliases: ['csv'],
    },
    {
      field: 'clear_on_reboot',
      label: 'Clear on restart',
      help: 'Deletes the RangeTest.csv file when the radio restarts.',
      more: 'ESP32 only.',
      aliases: ['csv', 'reboot'],
    },
  ],
  moduleGate('range test'),
);

const interval = (what: string) => `How often the radio sends ${what} to the mesh.`;
const telemetry = panel('module.telemetry', 'modules', [
  {
    field: 'device_update_interval',
    label: 'Device metrics interval',
    help: interval('device metrics'),
    more: zeroDefault,
    unit: 's',
    aliases: ['telemetry', 'battery'],
  },
  {
    field: 'environment_update_interval',
    label: 'Environment interval',
    help: interval('environment measurements'),
    more: zeroDefault,
    unit: 's',
    aliases: ['telemetry'],
  },
  {
    field: 'environment_measurement_enabled',
    label: 'Environment sensors',
    help: 'Collects environment measurements.',
    more: 'Needs a supported sensor.',
    aliases: ['temperature', 'humidity'],
  },
  {
    field: 'environment_screen_enabled',
    label: 'Show environment on screen',
    help: 'Shows environment measurements on the screen of the radio.',
    aliases: ['screen'],
  },
  {
    field: 'environment_display_fahrenheit',
    label: 'Show Fahrenheit',
    help: 'Shows environment readings in Fahrenheit. Sensors are always read in Celsius.',
    aliases: ['fahrenheit', 'celsius'],
  },
  {
    field: 'air_quality_enabled',
    label: 'Air quality',
    help: 'Collects air quality metrics.',
    more: 'Needs a supported sensor.',
    aliases: ['aqi'],
  },
  {
    field: 'air_quality_interval',
    label: 'Air quality interval',
    help: interval('air quality metrics'),
    more: zeroDefault,
    unit: 's',
    aliases: ['aqi'],
  },
  {
    field: 'power_measurement_enabled',
    label: 'Power metrics',
    help: 'Collects power metrics.',
    more: 'Needs a supported sensor.',
    aliases: ['voltage', 'current'],
  },
  {
    field: 'power_update_interval',
    label: 'Power interval',
    help: interval('power metrics'),
    more: zeroDefault,
    unit: 's',
    aliases: ['voltage'],
  },
  {
    field: 'power_screen_enabled',
    label: 'Show power on screen',
    help: 'Shows power metrics on the screen of the radio.',
    aliases: ['screen'],
  },
  {
    field: 'health_measurement_enabled',
    label: 'Health metrics',
    help: 'Collects health metrics.',
    more: 'Needs a supported sensor.',
    aliases: ['health'],
  },
  {
    field: 'health_update_interval',
    label: 'Health interval',
    help: interval('health metrics'),
    more: zeroDefault,
    unit: 's',
    aliases: ['health'],
  },
  {
    field: 'health_screen_enabled',
    label: 'Show health on screen',
    help: 'Shows health metrics on the screen of the radio.',
    aliases: ['screen'],
  },
  {
    field: 'device_telemetry_enabled',
    label: 'Send device metrics',
    help: 'Sends device metrics to the mesh.',
    more: 'The connected app still receives device metrics every minute.',
    aliases: ['telemetry', 'battery'],
  },
  {
    field: 'air_quality_screen_enabled',
    label: 'Show air quality on screen',
    help: 'Shows air quality metrics on the screen of the radio.',
    aliases: ['screen', 'aqi'],
  },
]);

const cannedMessage = panel('module.canned_message', 'modules', [
  {
    field: 'send_bell',
    label: 'Send bell',
    help: 'Adds a bell character to canned messages, which can trigger an external notification.',
    aliases: ['bell', 'canned'],
  },
]);

const audio = panel('module.audio', 'modules', [
  {
    field: 'codec2_enabled',
    label: 'Audio',
    help: 'Turns on Codec2 voice audio.',
    more: 'ESP32 radios with audio hardware only.',
    aliases: ['codec2', 'voice'],
  },
  {
    field: 'bitrate',
    label: 'Codec2 rate',
    help: 'The Codec2 rate used for voice.',
    optionLabels: {
      CODEC2_DEFAULT: 'Default',
      CODEC2_3200: '3200',
      CODEC2_2400: '2400',
      CODEC2_1600: '1600',
      CODEC2_1400: '1400',
      CODEC2_1300: '1300',
      CODEC2_1200: '1200',
      CODEC2_700: '700',
      CODEC2_700B: '700B',
    },
    aliases: ['codec2', 'baud'],
  },
]);

const neighborInfo = panel(
  'module.neighbor_info',
  'modules',
  [
    {
      field: 'enabled',
      label: 'Neighbour info',
      help: 'Turns on the neighbour info module, which regularly sends information about the neighbours of this radio.',
      aliases: ['neighbor', 'neighbours'],
    },
    {
      field: 'update_interval',
      label: 'Send every',
      help: 'How often the radio sends its neighbour information.',
      more: `${zeroDefault} The firmware replaces values below 4 hours with 6 hours.`,
      unit: 's',
      aliases: ['neighbor interval'],
    },
    {
      field: 'transmit_over_lora',
      label: 'Send over LoRa',
      help: 'Also sends neighbour information over LoRa, not only to MQTT and the connected app.',
      more: 'Not available on a channel with the default key and name.',
      aliases: ['lora', 'neighbor'],
    },
  ],
  moduleGate('neighbour info'),
);

const ambientLighting = panel('module.ambient_lighting', 'modules', [
  {
    field: 'led_state',
    label: 'LED',
    help: 'Turns the ambient LED on or off.',
    more: 'Needs an ambient LED, such as the RAK14001 RGB LED module.',
    aliases: ['led', 'light'],
  },
  {
    field: 'current',
    label: 'LED current',
    help: 'The current for the LED output.',
    more: 'The firmware default is 10.',
    aliases: ['brightness'],
  },
  { field: 'red', label: 'Red', help: 'The red LED level.', aliases: ['colour', 'color'] },
  { field: 'green', label: 'Green', help: 'The green LED level.', aliases: ['colour', 'color'] },
  { field: 'blue', label: 'Blue', help: 'The blue LED level.', aliases: ['colour', 'color'] },
]);

const detectionSensor = panel(
  'module.detection_sensor',
  'modules',
  [
    {
      field: 'enabled',
      label: 'Detection sensor',
      help: 'Sends a message to the mesh when a sensor connected to the radio detects an event.',
      more: 'Needs a sensor on the monitored pin.',
      aliases: ['sensor', 'motion'],
    },
    {
      field: 'minimum_broadcast_secs',
      label: 'Minimum time between alerts',
      help: 'The shortest time between two messages when events are detected.',
      more: zeroDefault,
      unit: 's',
      aliases: ['interval'],
    },
    {
      field: 'state_broadcast_secs',
      label: 'Send state every',
      help: 'How often the radio sends the current sensor state, even without an event.',
      more: '0 sends only on events.',
      unit: 's',
      aliases: ['heartbeat', 'interval'],
    },
    {
      field: 'send_bell',
      label: 'Send bell',
      help: 'Adds a bell character to the alert message, which can trigger an external notification.',
      aliases: ['bell'],
    },
    {
      field: 'name',
      label: 'Sensor name',
      help: 'A friendly name used in the message: the name Motion gives the message Motion detected.',
      aliases: ['label'],
    },
    {
      field: 'detection_trigger_type',
      label: 'Trigger',
      help: 'Which change on the sensor pin counts as an event.',
      optionLabels: {
        LOGIC_LOW: 'Pin low',
        LOGIC_HIGH: 'Pin high',
        FALLING_EDGE: 'Falling edge (high to low)',
        RISING_EDGE: 'Rising edge (low to high)',
        EITHER_EDGE_ACTIVE_LOW: 'Any change, active low',
        EITHER_EDGE_ACTIVE_HIGH: 'Any change, active high',
      },
      aliases: ['trigger', 'edge'],
    },
  ],
  moduleGate('the detection sensor'),
);

const paxcounter = panel(
  'module.paxcounter',
  'modules',
  [
    {
      field: 'enabled',
      label: 'Paxcounter',
      help: 'Scans for nearby Wi-Fi and Bluetooth devices and sends the counts to the mesh.',
      more: 'ESP32 only.',
      aliases: ['pax', 'people counter'],
    },
    {
      field: 'paxcounter_update_interval',
      label: 'Send every',
      help: 'How often the radio sends its counts to the mesh.',
      more: zeroDefault,
      unit: 's',
      aliases: ['pax interval'],
    },
    {
      field: 'wifi_threshold',
      label: 'Wi-Fi signal threshold',
      help: 'The Wi-Fi signal strength (RSSI) threshold for counting devices.',
      more: 'The schema default is -80 dBm.',
      unit: 'dBm',
      aliases: ['rssi', 'wifi'],
    },
    {
      field: 'ble_threshold',
      label: 'Bluetooth signal threshold',
      help: 'The Bluetooth signal strength (RSSI) threshold for counting devices.',
      more: 'The schema default is -80 dBm.',
      unit: 'dBm',
      aliases: ['rssi', 'ble'],
    },
  ],
  moduleGate('the paxcounter'),
);

const statusMessage = panel('module.statusmessage', 'modules', [
  {
    field: 'node_status',
    label: 'Status message',
    help: 'A short status message that the radio rebroadcasts regularly.',
    aliases: ['status'],
  },
]);

export const meshtasticCatalog: readonly FieldEntry[] = [
  ...owner,
  ...device,
  ...display,
  ...power,
  ...lora,
  ...channel,
  ...position,
  ...bluetooth,
  ...network,
  ...mqtt,
  ...security,
  ...serial,
  ...externalNotification,
  ...storeForward,
  ...rangeTest,
  ...telemetry,
  ...cannedMessage,
  ...audio,
  ...neighborInfo,
  ...ambientLighting,
  ...detectionSensor,
  ...paxcounter,
  ...statusMessage,
];
