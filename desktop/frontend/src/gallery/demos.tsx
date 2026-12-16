// Gallery demos: every design-system component in every state, with fixed simulator-style data (no radio access).
import React, { useState, type ReactNode } from 'react';
import { Icon } from '../ui/Icon';
import { icons, type IconName } from '../ui/icons';
import { Button } from '../ui/Button';
import { IconButton } from '../ui/IconButton';
import { SplitButton } from '../ui/SplitButton';
import { Menu, type MenuEntry } from '../ui/Menu';
import { ContextMenu } from '../ui/ContextMenu';
import { Field } from '../ui/Field';
import { TextField } from '../ui/TextField';
import { NumberField } from '../ui/NumberField';
import { SecretField } from '../ui/SecretField';
import { TextArea } from '../ui/TextArea';
import { Checkbox } from '../ui/Checkbox';
import { RadioGroup } from '../ui/RadioGroup';
import { Segmented } from '../ui/Segmented';
import { Select } from '../ui/Select';
import { Switch } from '../ui/Switch';
import { Combobox } from '../ui/Combobox';
import { SearchField } from '../ui/SearchField';
import { SettingsRow } from '../ui/SettingsRow';
import { Panel } from '../ui/Panel';
import { PageHeader } from '../ui/PageHeader';
import { Tabs, tabPanelProps, type TabItem } from '../ui/Tabs';
import { Breadcrumb } from '../ui/Breadcrumb';
import { Banner } from '../ui/Banner';
import { Badge } from '../ui/Badge';
import { StatusDot } from '../ui/StatusDot';
import { Tag } from '../ui/Tag';
import { Table, type Sort } from '../ui/Table';
import { Listbox } from '../ui/Listbox';
import { Dialog } from '../ui/Dialog';
import { ConfirmDialog } from '../ui/ConfirmDialog';
import { TypedConfirmDialog } from '../ui/TypedConfirmDialog';
import { ReviewDialog, type ReviewUnit } from '../ui/ReviewDialog';
import { SlideOut } from '../ui/SlideOut';
import { ToastRegion, type ToastItem } from '../ui/Toast';
import { Progress } from '../ui/Progress';
import { Spinner } from '../ui/Spinner';
import { EmptyState } from '../ui/EmptyState';
import { Skeleton } from '../ui/Skeleton';
import { CommandPalette, type Command } from '../ui/CommandPalette';
import { Tooltip } from '../ui/Tooltip';
import { Disclosure } from '../ui/Disclosure';
import { Stepper } from '../ui/Stepper';
import { Kbd } from '../ui/Kbd';
import { DeliveryState } from '../ui/DeliveryState';

/** One gallery section: data-component names it for the tests and screenshots. */
function Demo({ name, title, children }: { name: string; title: string; children: ReactNode }) {
  return (
    <section className="gallery-section" data-component={name} aria-labelledby={`g-${name}`}>
      <h2 id={`g-${name}`} className="gallery-section__title">
        {title}
      </h2>
      <div className="gallery-section__body">{children}</div>
    </section>
  );
}
/** A labelled state inside a section. */
const State = ({ label, children, wide }: { label: string; children: ReactNode; wide?: boolean }) => (
  <div className="gallery-state" data-wide={wide || undefined}>
    <p className="gallery-state__label">{label}</p>
    <div className="gallery-state__demo">{children}</div>
  </div>
);

const presets = [
  { value: 'LONG_FAST', label: 'Long Fast' },
  { value: 'LONG_SLOW', label: 'Long Slow' },
  { value: 'MEDIUM_FAST', label: 'Medium Fast' },
  { value: 'SHORT_FAST', label: 'Short Fast' },
];
const nodes = [
  { id: '!87654321', name: 'Demo peer', snr: 6.5, hops: 0, heard: '14:02' },
  { id: '!13572468', name: 'Chatty peer', snr: 2.25, hops: 1, heard: '13:58' },
  { id: '!0d15ea5e', name: 'Distant node', snr: -7.5, hops: 3, heard: '12:41' },
  { id: '!0badc0de', name: 'Offline node', snr: -12, hops: 2, heard: '09:15' },
];
type GalleryNode = (typeof nodes)[number];
const overflow: MenuEntry[] = [
  { id: 'refresh', label: 'Read again', icon: 'refresh-cw', shortcut: 'F5', onSelect: () => {} },
  { id: 'copy', label: 'Copy node ID', icon: 'copy', onSelect: () => {} },
  {
    id: 'trace',
    label: 'Traceroute…',
    icon: 'route',
    disabledReason: 'Connect the radio to send a traceroute.',
    onSelect: () => {},
  },
  { id: 'sep', separator: true },
  { id: 'delete', label: 'Delete stored observations…', icon: 'trash-2', destructive: true, onSelect: () => {} },
];

export function IconsDemo() {
  return (
    <Demo name="icons" title="Icons">
      <ul className="gallery-icons">
        {(Object.keys(icons) as IconName[]).map((n) => (
          <li key={n}>
            <Icon name={n} />
            <Icon name={n} size={20} />
            <code>{n}</code>
          </li>
        ))}
      </ul>
    </Demo>
  );
}

export function ButtonsDemo() {
  const variants = ['primary', 'secondary', 'ghost', 'danger', 'danger-secondary'] as const;
  return (
    <Demo name="button" title="Button">
      {variants.map((v) => (
        <State key={v} label={v}>
          <Button variant={v}>
            {v === 'danger'
              ? 'Delete record'
              : v === 'danger-secondary'
                ? 'Factory reset…'
                : v === 'primary'
                  ? 'Review and apply…'
                  : v === 'ghost'
                    ? 'Discard'
                    : 'Read again'}
          </Button>
          <Button variant={v} icon="refresh-cw">
            With icon
          </Button>
          <Button variant={v} busy>
            Applying
          </Button>
          <Button variant={v} disabledReason="Connect the radio first.">
            Unavailable
          </Button>
        </State>
      ))}
      <State label="small (table rows)">
        <Button size="sm">Open</Button>
        <Button size="sm" variant="primary">
          Release
        </Button>
        <Button size="sm" disabledReason="No changes to apply.">
          Apply
        </Button>
      </State>
    </Demo>
  );
}

export function IconButtonsDemo() {
  return (
    <Demo name="icon-button" title="Icon button">
      <State label="32 px">
        <IconButton icon="refresh-cw" label="Read again" />
        <IconButton icon="x" label="Close" />
        <IconButton icon="ellipsis" label="More actions" />
        <IconButton icon="copy" label="Copy node ID" />
      </State>
      <State label="24 px (dense rows)">
        <IconButton size="sm" icon="trash-2" label="Delete Demo peer" />
        <IconButton size="sm" icon="map-pin" label="Show Demo peer on the map" />
      </State>
      <State label="busy and unavailable">
        <IconButton icon="refresh-cw" label="Reading" busy />
        <IconButton icon="route" label="Traceroute" disabledReason="Connect the radio first." />
      </State>
    </Demo>
  );
}

export function SplitButtonDemo() {
  const [last, setLast] = useState('');
  return (
    <Demo name="split-button" title="Split button">
      <State label="primary">
        <SplitButton
          label="Send"
          menuLabel="More send options"
          onClick={() => setLast('Send')}
          items={[
            {
              id: 'outbox',
              label: 'Save to outbox instead',
              icon: 'inbox',
              onSelect: () => setLast('Save to outbox instead'),
            },
          ]}
        />
      </State>
      <State label="secondary">
        <SplitButton
          variant="secondary"
          label="Announce"
          menuLabel="Announce options"
          onClick={() => setLast('Announce: nearby only')}
          items={[
            { id: 'near', label: 'Nearby only (zero hop)', onSelect: () => setLast('Nearby only') },
            { id: 'mesh', label: 'Whole mesh (flood)', onSelect: () => setLast('Whole mesh') },
          ]}
        />
      </State>
      <State label="unavailable">
        <SplitButton
          label="Send"
          menuLabel="More send options"
          disabledReason="The radio is not connected."
          onClick={() => {}}
          items={[{ id: 'outbox', label: 'Save to outbox instead', onSelect: () => {} }]}
        />
      </State>
      <p className="gallery-note" data-testid="split-result">
        {last ? `Chosen: ${last}` : 'Nothing chosen yet.'}
      </p>
    </Demo>
  );
}

export function MenuDemo() {
  const [last, setLast] = useState('');
  const items = overflow.map((e) => ('separator' in e ? e : { ...e, onSelect: () => setLast(e.label) }));
  return (
    <Demo name="menu" title="Menu">
      <State label="overflow menu">
        <Menu label="Actions for Demo peer" items={items} />
      </State>
      <State label="text trigger">
        <Menu
          label="Export"
          text="Export"
          icon="download"
          items={[
            { id: 'geojson', label: 'GeoJSON', onSelect: () => setLast('GeoJSON') },
            { id: 'kml', label: 'KML', onSelect: () => setLast('KML') },
            { id: 'csv', label: 'CSV', onSelect: () => setLast('CSV') },
          ]}
        />
      </State>
      <p className="gallery-note" data-testid="menu-result">
        {last ? `Chosen: ${last}` : 'Nothing chosen yet.'}
      </p>
    </Demo>
  );
}

export function ContextMenuDemo() {
  const [last, setLast] = useState('');
  return (
    <Demo name="context-menu" title="Context menu">
      <p className="gallery-note">
        Right-click the row, or focus it and press Shift+F10 or the Menu key. Every item is also a visible button.
      </p>
      <ContextMenu
        label="Actions for Demo peer"
        items={[
          { id: 'open', label: 'Open details', onSelect: () => setLast('Open details') },
          { id: 'msg', label: 'Send a message', icon: 'send', onSelect: () => setLast('Send a message') },
          { id: 'copy', label: 'Copy node ID', icon: 'copy', onSelect: () => setLast('Copy node ID') },
        ]}
      >
        <div className="gallery-row" tabIndex={0} data-testid="context-target">
          <StatusDot state="connected" />
          <span>Demo peer</span>
          <code>!87654321</code>
          <span className="gallery-row__actions">
            <Button size="sm">Open details</Button>
            <IconButton size="sm" icon="send" label="Send a message to Demo peer" />
          </span>
        </div>
      </ContextMenu>
      <p className="gallery-note" data-testid="context-result">
        {last ? `Chosen: ${last}` : 'Nothing chosen yet.'}
      </p>
    </Demo>
  );
}

export function TextFieldDemo() {
  const [name, setName] = useState('Base station'),
    [long, setLong] = useState('Basestation Hilltop 12345678901234567890'),
    [host, setHost] = useState(''),
    [bad, setBad] = useState('radio 2');
  return (
    <Demo name="text-field" title="Text field">
      <State label="default">
        <Field label="Long name" description="Shown to other nodes. 1–39 bytes.">
          {(l) => <TextField {...l} value={name} onChange={setName} maxBytes={39} />}
        </Field>
      </State>
      <State label="over the byte limit">
        <Field label="Long name" description="Shown to other nodes. 1–39 bytes.">
          {(l) => <TextField {...l} value={long} onChange={setLong} maxBytes={39} />}
        </Field>
      </State>
      <State label="placeholder and icon">
        <Field label="Host">
          {(l) => (
            <TextField {...l} value={host} onChange={setHost} placeholder="meshtastic.local" leadingIcon="network" />
          )}
        </Field>
      </State>
      <State label="invalid">
        <Field label="Radio session ID" error="Use letters, digits, underscores or hyphens (1–40).">
          {(l) => <TextField {...l} value={bad} onChange={setBad} />}
        </Field>
      </State>
      <State label="unavailable">
        <Field label="Short name" disabledReason="Available when the radio is connected.">
          {(l) => (
            <TextField
              {...l}
              value="BASE"
              onChange={() => {}}
              disabledReason="Available when the radio is connected."
            />
          )}
        </Field>
      </State>
      <State label="monospace">
        <Field label="Contact key">
          {(l) => (
            <TextField
              {...l}
              value="2222222222222222222222222222222222222222222222222222222222222222"
              onChange={() => {}}
              monospace
            />
          )}
        </Field>
      </State>
    </Demo>
  );
}

export function NumberFieldDemo() {
  const [hop, setHop] = useState('3'),
    [power, setPower] = useState('14'),
    [secs, setSecs] = useState('9000');
  return (
    <Demo name="number-field" title="Number field">
      <State label="bounds in help">
        <Field label="Hop limit" description="1–7. Each hop repeats the message once more.">
          {(l) => <NumberField {...l} value={hop} onChange={setHop} min={1} max={7} />}
        </Field>
      </State>
      <State label="with unit">
        <Field label="Transmit power" description="0–22 dBm.">
          {(l) => <NumberField {...l} value={power} onChange={setPower} min={0} max={22} unit="dBm" />}
        </Field>
      </State>
      <State label="invalid">
        <Field
          label="Position broadcast interval"
          description="60–86400 s; 0 = firmware default."
          error="Must be 60–86400 s or 0."
        >
          {(l) => (
            <NumberField {...l} value={secs === '9000' ? '30' : secs} onChange={setSecs} min={0} max={86400} unit="s" />
          )}
        </Field>
      </State>
      <State label="unavailable">
        <Field label="Channel" disabledReason="Choose a direct recipient to send without a channel.">
          {(l) => <NumberField {...l} value="0" onChange={() => {}} disabledReason="locked" />}
        </Field>
      </State>
    </Demo>
  );
}

export function SecretFieldDemo() {
  const [a, setA] = useState(''),
    [b, setB] = useState('correct horse battery');
  return (
    <Demo name="secret-field" title="Secret field">
      <State label="empty">
        <Field label="Remote password" description="At most 15 UTF-8 bytes. Sent once, never stored.">
          {(l) => <SecretField {...l} value={a} onChange={setA} />}
        </Field>
      </State>
      <State label="typed (new passphrase)">
        <Field label="Backup passphrase" description="16–1024 bytes.">
          {(l) => <SecretField {...l} value={b} onChange={setB} autoComplete="new-password" />}
        </Field>
      </State>
    </Demo>
  );
}

export function TextAreaDemo() {
  const [v, setV] = useState('help\nversion');
  return (
    <Demo name="text-area" title="Text area">
      <State label="console composer" wide>
        <Field label="Input">{(l) => <TextArea {...l} value={v} onChange={setV} maxLength={4096} />}</Field>
      </State>
    </Demo>
  );
}

export function CheckboxDemo() {
  const [a, setA] = useState(false),
    [b, setB] = useState(true);
  return (
    <Demo name="checkbox" title="Checkbox">
      <State label="states">
        <div className="gallery-stack">
          <Checkbox label="Reconnect automatically" checked={a} onChange={setA} />
          <Checkbox
            label="Include location"
            description="Positions are only exported when this is on."
            checked={b}
            onChange={setB}
          />
          <Checkbox
            label="Share location in adverts"
            checked={false}
            onChange={() => {}}
            disabledReason="Requires companion protocol v5 or newer (this radio reports v3)."
          />
          <Checkbox
            label="Manually approve contacts"
            checked
            onChange={() => {}}
            disabledReason="Read the device settings first."
          />
        </div>
      </State>
    </Demo>
  );
}

export function RadioGroupDemo() {
  const [v, setV] = useState<'usb' | 'ble' | 'tcp'>('usb');
  return (
    <Demo name="radio-group" title="Radio group">
      <State label="with descriptions">
        <RadioGroup
          legend="Connection type"
          value={v}
          onChange={setV}
          options={[
            { value: 'usb', label: 'USB', description: 'A cable to the radio’s USB port.' },
            { value: 'ble', label: 'Bluetooth', description: 'Pair PIN-protected radios in Windows first.' },
            { value: 'tcp', label: 'Network (TCP)', description: 'A radio with Wi-Fi or Ethernet.' },
          ]}
        />
      </State>
      <State label="unavailable">
        <RadioGroup
          legend="Firmware"
          value="meshtastic"
          onChange={() => {}}
          disabledReason="Detected from the Bluetooth scan result."
          options={[
            { value: 'meshtastic', label: 'Meshtastic' },
            { value: 'meshcore', label: 'MeshCore' },
          ]}
        />
      </State>
    </Demo>
  );
}

export function SegmentedDemo() {
  const [v, setV] = useState<'system' | 'light' | 'dark'>('system'),
    [l, setL] = useState<'standard' | 'advanced'>('standard');
  return (
    <Demo name="segmented" title="Segmented control">
      <State label="theme">
        <Segmented
          legend="Theme"
          value={v}
          onChange={setV}
          options={[
            { value: 'system', label: 'System', icon: 'monitor' },
            { value: 'light', label: 'Light', icon: 'sun' },
            { value: 'dark', label: 'Dark', icon: 'moon' },
          ]}
        />
      </State>
      <State label="two options">
        <Segmented
          legend="Experience level"
          value={l}
          onChange={setL}
          options={[
            { value: 'standard', label: 'Standard' },
            { value: 'advanced', label: 'Advanced' },
          ]}
        />
      </State>
    </Demo>
  );
}

export function SelectDemo() {
  const [v, setV] = useState('LONG_FAST');
  return (
    <Demo name="select" title="Select">
      <State label="default">
        <Field label="Modem preset">{(l) => <Select {...l} value={v} onChange={setV} options={presets} />}</Field>
      </State>
      <State label="current value not allowed">
        <Field label="Modem preset">
          {(l) => (
            <Select
              {...l}
              value="LITE_FAST"
              onChange={setV}
              options={[{ value: 'LITE_FAST', label: 'Lite Fast (current; not allowed by MeshBridge)' }, ...presets]}
            />
          )}
        </Field>
      </State>
      <State label="invalid">
        <Field label="Region" error="Choose the region where the radio is used.">
          {(l) => (
            <Select
              {...l}
              value="UNSET"
              onChange={() => {}}
              options={[
                { value: 'UNSET', label: 'Not set' },
                { value: 'EU_868', label: 'EU 868 MHz' },
                { value: 'US', label: 'US 915 MHz' },
              ]}
            />
          )}
        </Field>
      </State>
      <State label="unavailable">
        <Field label="Baud" disabledReason="Only used for USB connections.">
          {(l) => (
            <Select
              {...l}
              value="115200"
              onChange={() => {}}
              disabledReason="locked"
              options={[{ value: '115200', label: '115200' }]}
            />
          )}
        </Field>
      </State>
    </Demo>
  );
}

export function SwitchDemo() {
  const [a, setA] = useState(true),
    [b, setB] = useState(false);
  return (
    <Demo name="switch" title="Switch">
      <State label="standalone">
        <div className="gallery-stack">
          <Switch label="Native notifications" checked={a} onChange={setA} />
          <Switch label="Advanced options" checked={b} onChange={setB} />
          <Switch
            label="Client repeat"
            checked={false}
            onChange={() => {}}
            disabledReason="Requires companion protocol v9 or newer."
          />
        </div>
      </State>
    </Demo>
  );
}

export function ComboboxDemo() {
  const [v, setV] = useState('');
  const options = [
    { value: 'ch0', label: 'Primary channel (0)', description: 'Everyone on this channel' },
    ...nodes.map((n) => ({ value: n.id, label: n.name, description: n.id })),
  ];
  return (
    <Demo name="combobox" title="Combobox">
      <State label="recipient picker">
        <Field label="To">
          {(l) => (
            <Combobox
              {...l}
              label="Recipients"
              value={v}
              onChange={setV}
              options={options}
              placeholder="Channel or node"
            />
          )}
        </Field>
      </State>
      <p className="gallery-note" data-testid="combobox-result">
        {v ? `Selected: ${v}` : 'Nothing selected.'}
      </p>
    </Demo>
  );
}

export function SearchFieldDemo() {
  const [q, setQ] = useState(''),
    [next, setNext] = useState(0);
  const all = ['Hop limit', 'Modem preset', 'Region', 'Transmit power', 'Long name', 'Short name'];
  const matches = q ? all.filter((s) => s.toLowerCase().includes(q.toLowerCase())).length : all.length;
  return (
    <Demo name="search-field" title="Search field">
      <State label="filters as you type" wide>
        <SearchField
          label="Search settings"
          placeholder="Search settings"
          shortcut="Ctrl+F"
          resultText={q ? `${matches} setting${matches === 1 ? '' : 's'} match` : ''}
          onSearch={setQ}
          onNext={() => setNext((n) => n + 1)}
        />
      </State>
      <p
        className="gallery-note"
        data-testid="search-result"
      >{`Query: “${q}” · Enter pressed ${next} time${next === 1 ? '' : 's'}`}</p>
    </Demo>
  );
}

export function SettingsDemo() {
  const [preset, setPreset] = useState('MEDIUM_FAST'),
    [hop, setHop] = useState('9'),
    [gps, setGps] = useState(false),
    [advanced, setAdvanced] = useState(false),
    [broadcast, setBroadcast] = useState('900');
  return (
    <Demo name="settings-row" title="Settings row, panel and disclosure">
      <Panel
        title="LoRa"
        meta={
          <>
            <Icon name="circle-check" />
            Read 14:02 · verified
          </>
        }
        actions={
          <>
            <IconButton icon="refresh-cw" label="Read LoRa again" />
            <Menu
              label="LoRa panel actions"
              items={[{ id: 'backup', label: 'Back up settings…', onSelect: () => {} }]}
            />
          </>
        }
        footer={
          <Disclosure count={2} customised={1} expanded={advanced} onToggle={setAdvanced}>
            <SettingsRow
              label="Override duty cycle"
              description="Ignores the regional duty-cycle limit."
              tags={<Tag>Advanced</Tag>}
              rawPath="config.lora.override_duty_cycle"
              control={(l) => <Switch id={l.id} describedBy={l.describedBy} checked={false} onChange={() => {}} />}
            />
            <SettingsRow
              label="Channel number"
              description="0 = derived from the channel name."
              tags={
                <>
                  <Tag>Advanced</Tag>
                  <Tag>Customised</Tag>
                </>
              }
              rawPath="config.lora.channel_num"
              control={(l) => (
                <NumberField id={l.id} describedBy={l.describedBy} value="20" onChange={() => {}} min={0} />
              )}
            />
          </Disclosure>
        }
      >
        <SettingsRow
          label="Modem preset"
          description="Speed and range of the radio link. All nodes must match."
          tags={<Tag tone="warning">Restarts radio</Tag>}
          was="Long Fast"
          more="Affects: Bandwidth, Spreading factor, Coding rate. Slower presets reach further but carry fewer messages."
          control={(l) => (
            <Select id={l.id} describedBy={l.describedBy} value={preset} onChange={setPreset} options={presets} />
          )}
        />
        <SettingsRow
          label="Hop limit"
          description="1–7. Each hop repeats the message once more."
          error={Number(hop) >= 1 && Number(hop) <= 7 ? undefined : 'Hop limit must be 1–7.'}
          control={(l) => (
            <NumberField
              id={l.id}
              describedBy={l.describedBy}
              invalid={l.invalid}
              value={hop}
              onChange={setHop}
              min={1}
              max={7}
            />
          )}
        />
        <SettingsRow
          label="GPS"
          description="Use the radio’s GPS for its position."
          control={(l) => <Switch id={l.id} describedBy={l.describedBy} checked={gps} onChange={setGps} />}
        />
        <SettingsRow
          label="Smart position interval"
          description="Minimum time between smart broadcasts."
          disabledReason="Available when GPS is on."
          control={(l) => (
            <NumberField
              id={l.id}
              describedBy={l.describedBy}
              value={broadcast}
              onChange={setBroadcast}
              unit="s"
              disabledReason={gps ? undefined : l.disabledReason}
            />
          )}
        />
        <SettingsRow label="Region" description="Set by the firmware for this board." readOnlyValue="EU 868 MHz" />
        <SettingsRow
          label="Channel key"
          description="Encrypts messages on this channel."
          secret={{ set: true, onChange: () => {} }}
        />
        <SettingsRow
          label="Transmit power"
          description="0–22 dBm; 0 = the board’s maximum legal power."
          highlighted
          control={(l) => (
            <NumberField id={l.id} describedBy={l.describedBy} value="14" onChange={() => {}} unit="dBm" />
          )}
        />
      </Panel>
      <div className="gallery-grid">
        <Panel
          title="Position"
          meta={
            <>
              <Spinner />
              Reading…
            </>
          }
          loading
        />
        <Panel title="Telemetry">
          <EmptyState icon="info" title="Not available on this radio">
            Requires companion protocol v9 or newer (this radio reports v7).
          </EmptyState>
        </Panel>
        <Panel title="Device" meta="1 unsaved">
          <Banner variant="warning" raised title="Written, unverified" actions={<Button size="sm">Read again</Button>}>
            <p>
              The radio may or may not have applied the change. Nothing was retried. Read the settings again before any
              further change.
            </p>
          </Banner>
          <SettingsRow
            label="Role"
            description="Client is right for most radios."
            control={(l) => (
              <Select
                id={l.id}
                describedBy={l.describedBy}
                value="CLIENT"
                onChange={() => {}}
                options={[
                  { value: 'CLIENT', label: 'Client' },
                  { value: 'ROUTER', label: 'Router' },
                ]}
              />
            )}
          />
        </Panel>
      </div>
      <div className="gallery-forced">
        <Panel
          title="Advanced shown because of a draft"
          footer={
            <Disclosure count={1} expanded={false} forced onToggle={() => {}}>
              <SettingsRow
                label="Frequency offset"
                description="Correction for this board’s crystal, in Hz."
                was="0"
                tags={<Tag>Advanced</Tag>}
                control={(l) => (
                  <NumberField
                    id={l.id}
                    describedBy={l.describedBy}
                    value="120"
                    onChange={() => {}}
                    unit="Hz"
                    integer={false}
                  />
                )}
              />
            </Disclosure>
          }
        >
          <SettingsRow label="Bandwidth" readOnlyValue="250 kHz" description="Follows the modem preset." />
        </Panel>
      </div>
    </Demo>
  );
}

export function PageHeaderDemo() {
  return (
    <Demo name="page-header" title="Page header">
      <PageHeader
        title="Configuration"
        description="Settings stored on Base station. Changes are reviewed, written and verified."
        actions={
          <>
            <SearchField label="Search settings" placeholder="Search settings" shortcut="Ctrl+F" onSearch={() => {}} />
            <Button variant="primary">Review and apply…</Button>
          </>
        }
      />
    </Demo>
  );
}

export function TabsDemo() {
  const tabs: TabItem[] = [
    { id: 'general', label: 'General' },
    { id: 'radio', label: 'Radio', dirty: true },
    { id: 'channels', label: 'Channels' },
    { id: 'position', label: 'Position', count: 3 },
    { id: 'connectivity', label: 'Connectivity' },
    { id: 'security', label: 'Security' },
    { id: 'modules', label: 'Modules', advanced: true },
  ];
  const [a, setA] = useState('radio'),
    [b, setB] = useState('general');
  return (
    <Demo name="tabs" title="Tabs">
      <State label="full width (Ctrl+Tab cycles)" wide>
        <Tabs label="Configuration sections" prefix="g-tabs-a" tabs={tabs} selected={a} onSelect={setA} pageShortcuts />
        <div {...tabPanelProps('g-tabs-a', a)} className="gallery-tabpanel">
          {tabs.find((t) => t.id === a)?.label} settings.
        </div>
      </State>
      <State label="narrow: overflow into More" wide>
        <div className="gallery-narrow">
          <Tabs label="Narrow sections" prefix="g-tabs-b" tabs={tabs} selected={b} onSelect={setB} />
          <div {...tabPanelProps('g-tabs-b', b)} className="gallery-tabpanel">
            {tabs.find((t) => t.id === b)?.label} settings.
          </div>
        </div>
      </State>
    </Demo>
  );
}

export function BreadcrumbDemo() {
  return (
    <Demo name="breadcrumb" title="Breadcrumb">
      <State label="page and tab" wide>
        <Breadcrumb
          items={[
            { label: 'Base station', onSelect: () => {} },
            { label: 'Configuration', onSelect: () => {} },
            { label: 'Radio' },
          ]}
        />
      </State>
      <State label="long radio name (truncated, tooltip)" wide>
        <Breadcrumb
          items={[{ label: 'Hilltop repeater at the north ridge station', onSelect: () => {} }, { label: 'Nodes' }]}
        />
      </State>
    </Demo>
  );
}

export function BannerDemo() {
  const [shown, setShown] = useState(true);
  return (
    <Demo name="banner" title="Banner and callout">
      {shown ? (
        <Banner
          variant="info"
          title="Not connected"
          onDismiss={() => setShown(false)}
          actions={
            <Button size="sm" variant="primary">
              Connect
            </Button>
          }
        >
          <p>Connect Base station to read and change its settings.</p>
        </Banner>
      ) : (
        <p className="gallery-note">Info banner dismissed.</p>
      )}
      <Banner variant="success" title="Everything looks fine">
        <p>All 7 checks passed at 14:02.</p>
      </Banner>
      <Banner variant="warning" title="Restarts the radio">
        <p>Applying this change restarts Base station; Bluetooth drops and reconnects.</p>
      </Banner>
      <Banner variant="error" title="The radio did not answer" actions={<Button size="sm">Try again</Button>}>
        <p>No reply within 160 s. The change may or may not be applied. Read the settings again before retrying.</p>
      </Banner>
      <Banner variant="critical" title="Factory reset erases this radio">
        <p>Every setting, key and stored message on Base station is deleted. This cannot be undone.</p>
      </Banner>
      <Banner inline variant="warning" title="Inline callout">
        <p>Used inside panels and dialogs: same colours, no border.</p>
      </Banner>
    </Demo>
  );
}

export function IndicatorsDemo() {
  return (
    <Demo name="indicators" title="Badge, status dot and tag">
      <State label="badges">
        <Badge count={3} />
        <Badge count={42} />
        <Badge count={120} />
        <Badge count={1} tone="accent" />
      </State>
      <State label="status dots">
        <StatusDot state="connected" showLabel />
        <StatusDot state="synchronizing" showLabel />
        <StatusDot state="reconnecting" showLabel />
        <StatusDot state="disconnected" showLabel />
        <StatusDot state="error" showLabel label="Connection failed" />
      </State>
      <State label="tags">
        <Tag tone="warning">Restarts radio</Tag>
        <Tag icon="lock">Secret</Tag>
        <Tag>Advanced</Tag>
        <Tag>Customised</Tag>
        <Tag>Read-only</Tag>
      </State>
      <State label="keys">
        <Kbd keys="Ctrl+K" />
        <Kbd keys="Ctrl+Shift+O" />
        <Kbd keys="F1" />
      </State>
    </Demo>
  );
}

export function TableDemo() {
  const [sort, setSort] = useState<Sort>({ key: 'snr', direction: 'descending' }),
    [selected, setSelected] = useState('!13572468');
  const sorted = [...nodes].sort((a, b) => {
    const k = sort.key as 'name' | 'snr' | 'hops';
    const d = a[k] < b[k] ? -1 : a[k] > b[k] ? 1 : 0;
    return sort.direction === 'ascending' ? d : -d;
  });
  return (
    <Demo name="table" title="Table">
      <Table<GalleryNode>
        caption="Nodes heard by Base station"
        columns={[
          {
            key: 'name',
            header: 'Name',
            sortable: true,
            rowHeader: true,
            render: (n) => (
              <>
                {n.name}
                {n.id === selected && <span className="mb-visually-hidden"> (selected)</span>}
              </>
            ),
          },
          { key: 'id', header: 'Node ID', render: (n) => <code>{n.id}</code> },
          { key: 'snr', header: 'SNR (dB)', align: 'end', sortable: true, render: (n) => n.snr.toFixed(2) },
          { key: 'hops', header: 'Hops', align: 'end', sortable: true, render: (n) => n.hops },
          { key: 'heard', header: 'Last heard', render: (n) => n.heard },
          {
            key: 'actions',
            header: 'Actions',
            render: (n) => (
              <span className="gallery-row__actions">
                <Button size="sm" onClick={() => setSelected(n.id)}>{`Open ${n.name}`}</Button>
                <Menu label={`Actions for ${n.name}`} items={overflow} />
              </span>
            ),
          },
        ]}
        rows={sorted}
        rowKey={(n) => n.id}
        sort={sort}
        selectedKey={selected}
        onSort={(key) =>
          setSort((s) => ({
            key,
            direction: s.key === key && s.direction === 'ascending' ? 'descending' : 'ascending',
          }))
        }
      />
      <Table<GalleryNode>
        caption="Nodes heard by Spare radio"
        columns={[
          { key: 'name', header: 'Name', render: (n) => n.name },
          { key: 'snr', header: 'SNR (dB)', align: 'end', render: (n) => n.snr },
        ]}
        rows={[]}
        rowKey={(n) => n.id}
        empty={
          <EmptyState
            icon="radio"
            title="No nodes heard yet"
            action={<Button variant="primary">Send an advert…</Button>}
          >
            Nodes appear here when this radio hears them. Sending an advert asks nearby nodes to answer.
          </EmptyState>
        }
      />
    </Demo>
  );
}

export function ListboxDemo() {
  const [v, setV] = useState('ch0');
  return (
    <Demo name="listbox" title="List (conversations)">
      <State label="roving focus, type-ahead">
        <div className="gallery-list">
          <Listbox
            label="Conversations"
            value={v}
            onChange={setV}
            options={[
              { value: 'ch0', label: 'Primary channel', secondary: 'Chatty peer: heard you loud and clear', unread: 3 },
              { value: '!87654321', label: 'Demo peer', secondary: 'Echo: hello' },
              {
                value: '!0d15ea5e',
                label: 'Distant node',
                secondary: 'relayed (implicit acknowledgment; delivery unconfirmed)',
                unread: 1,
              },
              { value: '!0badc0de', label: 'Offline node', secondary: 'routing failed: MAX_RETRANSMIT' },
            ]}
          />
        </div>
      </State>
    </Demo>
  );
}

const units: ReviewUnit[] = [
  {
    id: 'lora',
    title: 'LoRa',
    restarts: true,
    changes: [
      { setting: 'Modem preset', current: 'Long Fast', next: 'Medium Fast' },
      { setting: 'Hop limit', current: '3', next: '4' },
    ],
    impacts: [
      {
        variant: 'warning',
        title: 'Restarts the radio',
        body: 'The firmware saves LoRa changes with a restart; Bluetooth drops and the change is verified after the automatic reconnect.',
      },
      {
        variant: 'info',
        title: 'Network fingerprint changes',
        body: 'Queued messages recorded for the old network will not be released.',
      },
    ],
  },
  {
    id: 'channel0',
    title: 'Channel 0',
    changes: [
      { setting: 'Name', current: 'Valley', next: 'Ridge' },
      { setting: 'Key', current: 'Not set', next: '', secret: true },
    ],
    conflicts: [{ setting: 'Name', radio: 'Valley' }],
  },
];
export function DialogsDemo() {
  const [open, setOpen] = useState<
    '' | 'basic' | 'confirm' | 'typed' | 'review' | 'review-invalid' | 'review-applying' | 'review-done' | 'palette'
  >('');
  const [last, setLast] = useState('');
  const done = (text: string) => {
    setOpen('');
    setLast(text);
  };
  const commands: Command[] = [
    {
      id: 'go-overview',
      label: 'Overview',
      group: 'Go to',
      icon: 'layout-grid',
      shortcut: 'Ctrl+1',
      run: () => setLast('Overview'),
    },
    {
      id: 'go-messages',
      label: 'Messages',
      group: 'Go to',
      icon: 'message-square',
      shortcut: 'Ctrl+2',
      run: () => setLast('Messages'),
    },
    {
      id: 'go-radio',
      label: 'Configuration › Radio',
      group: 'Go to',
      icon: 'sliders-horizontal',
      shortcut: 'Ctrl+4',
      run: () => setLast('Configuration › Radio'),
    },
    {
      id: 'radio-base',
      label: 'Base station',
      group: 'Radios',
      icon: 'radio',
      location: 'Meshtastic · connected',
      run: () => setLast('Base station'),
    },
    {
      id: 'act-advert',
      label: 'Send advert…',
      group: 'Actions',
      icon: 'send',
      disabledReason: 'Connect the radio first.',
      run: () => setLast('Send advert'),
    },
    {
      id: 'act-level',
      label: 'Switch to Advanced experience',
      group: 'Actions',
      icon: 'settings',
      run: () => setLast('Advanced'),
    },
    {
      id: 'set-hop',
      label: 'Hop limit',
      group: 'Settings',
      location: 'Configuration › Radio',
      aliases: ['hop_limit', 'config.lora.hop_limit'],
      run: () => setLast('Hop limit'),
    },
    {
      id: 'set-ignore',
      label: 'Ignore MQTT',
      group: 'Settings',
      location: 'Configuration › Modules',
      advanced: true,
      aliases: ['ignore_mqtt'],
      run: () => setLast('Ignore MQTT'),
    },
  ];
  return (
    <Demo name="dialogs" title="Dialogs and command palette">
      <State label="open a dialog" wide>
        <Button onClick={() => setOpen('basic')}>Dialog…</Button>
        <Button onClick={() => setOpen('confirm')}>Release message…</Button>
        <Button variant="danger-secondary" onClick={() => setOpen('typed')}>
          Factory reset…
        </Button>
        <Button variant="primary" onClick={() => setOpen('review')}>
          Review and apply…
        </Button>
        <Button onClick={() => setOpen('review-invalid')}>Review with an invalid value…</Button>
        <Button onClick={() => setOpen('review-applying')}>Review while applying…</Button>
        <Button onClick={() => setOpen('review-done')}>Review results…</Button>
        <Button icon="command" onClick={() => setOpen('palette')}>
          Command palette…
        </Button>
      </State>
      <p className="gallery-note" data-testid="dialog-result">
        {last ? `Result: ${last}` : 'No dialog result yet.'}
      </p>
      {open === 'basic' && (
        <Dialog
          title="Rename radio session"
          onCancel={() => done('cancelled')}
          footer={
            <>
              <Button onClick={() => done('cancelled')}>Cancel</Button>
              <Button variant="primary" onClick={() => done('renamed')}>
                Rename
              </Button>
            </>
          }
        >
          <Field label="Session name">{(l) => <TextField {...l} value="Base station" onChange={() => {}} />}</Field>
        </Dialog>
      )}
      {open === 'confirm' && (
        <ConfirmDialog
          title="Release this message to the radio?"
          consequence="The message is transmitted now and cannot be recalled."
          facts={[
            ['Radio', 'Base station'],
            ['To', 'Primary channel (0)'],
            ['Text', 'Meeting at the ridge at 10'],
          ]}
          confirmLabel="Release"
          onConfirm={() => done('released')}
          onCancel={() => done('cancelled')}
        />
      )}
      {open === 'typed' && (
        <TypedConfirmDialog
          title="Factory reset Base station?"
          irreversible="Every setting, channel key and stored node on the radio is erased."
          consequences={[
            'The radio restarts with default settings and no region.',
            'Other nodes will not recognise it until it is set up again.',
          ]}
          target={[
            ['Radio', 'Base station'],
            ['Session', 'default'],
            ['Node', '!a1b2c3d4'],
          ]}
          identifier="!a1b2c3d4"
          confirmLabel="Factory reset"
          onConfirm={() => done('reset')}
          onCancel={() => done('cancelled')}
        />
      )}
      {open === 'review' && (
        <ReviewDialog
          radio="Base station"
          units={units}
          onApply={() => done('applied')}
          onCancel={() => done('cancelled')}
          elsewhere={{ text: '1 more change in Maintenance', onOpen: () => done('elsewhere') }}
        />
      )}
      {open === 'review-invalid' && (
        <ReviewDialog
          radio="Base station"
          units={[
            {
              ...units[0],
              invalid: [{ setting: 'Hop limit', message: 'Hop limit must be 1–7.' }],
              changes: [{ setting: 'Hop limit', current: '3', next: '9' }],
            },
            units[1],
          ]}
          onApply={() => done('applied')}
          onCancel={() => done('cancelled')}
        />
      )}
      {open === 'review-applying' && (
        <ReviewDialog
          radio="Base station"
          applying
          units={[
            { ...units[1], state: 'verified' },
            {
              ...units[0],
              state: 'applying',
              wait: { label: 'Waiting for the radio to restart and reconnect', elapsedSeconds: 34, boundSeconds: 160 },
            },
          ]}
          onApply={() => {}}
          onCancel={() => done('cancelled')}
          onBackground={() => done('background')}
        />
      )}
      {open === 'review-done' && (
        <ReviewDialog
          radio="Base station"
          units={[
            { ...units[1], state: 'verified', message: 'Verified 14:06.' },
            {
              ...units[0],
              state: 'unverified',
              message: 'The radio did not reconnect within 160 s. Read the settings again before any further change.',
            },
          ]}
          onApply={() => {}}
          onCancel={() => done('closed')}
        />
      )}
      {open === 'palette' && (
        <CommandPalette commands={commands} recent={['go-radio', 'set-hop']} onClose={() => setOpen('')} />
      )}
    </Demo>
  );
}

export function SlideOutDemo() {
  const [open, setOpen] = useState(false);
  return (
    <Demo name="slide-out" title="Slide-out panel">
      <State label="non-modal">
        <Button onClick={() => setOpen(true)}>Connection settings…</Button>
      </State>
      {open && (
        <SlideOut
          title="Connection"
          onClose={() => setOpen(false)}
          footer={
            <>
              <Button onClick={() => setOpen(false)}>Cancel</Button>
              <Button variant="primary" onClick={() => setOpen(false)}>
                Connect
              </Button>
            </>
          }
        >
          <Field label="Transport">
            {(l) => (
              <Select
                {...l}
                value="serial"
                onChange={() => {}}
                options={[
                  { value: 'serial', label: 'USB' },
                  { value: 'ble-native', label: 'Bluetooth' },
                  { value: 'tcp', label: 'Network (TCP)' },
                ]}
              />
            )}
          </Field>
          <Field label="Port" description="COM ports found on this computer.">
            {(l) => (
              <Select
                {...l}
                value="COM7"
                onChange={() => {}}
                options={[{ value: 'COM7', label: 'COM7 · CP2102 USB to UART' }]}
              />
            )}
          </Field>
          <Checkbox label="Reconnect automatically" checked onChange={() => {}} />
        </SlideOut>
      )}
    </Demo>
  );
}

export function ToastDemo() {
  const [toasts, setToasts] = useState<ToastItem[]>([
    { id: '1', tone: 'success', text: 'Verified LoRa on Base station.' },
    {
      id: '2',
      tone: 'warning',
      text: '1 change unverified on Base station.',
      action: { label: 'View', onSelect: () => {} },
    },
    { id: '3', tone: 'error', text: 'Export failed: choose a new export file.' },
  ]);
  return (
    <Demo name="toast" title="Toast">
      <div className="gallery-toasts">
        <ToastRegion toasts={toasts} onDismiss={(id) => setToasts((t) => t.filter((x) => x.id !== id))} />
      </div>
      <Button
        size="sm"
        onClick={() =>
          setToasts((t) => [...t, { id: String(Date.now()), tone: 'info', text: 'Map package imported.' }])
        }
      >
        Add an info toast
      </Button>
    </Demo>
  );
}

export function ProgressDemo() {
  return (
    <Demo name="progress" title="Progress, spinner, skeleton and empty state">
      <State label="determinate" wide>
        <Progress label="Flashing" value={412} max={1024} valueText="412 / 1 024 KB" />
      </State>
      <State label="bounded wait (no progress reported)" wide>
        <Progress label="Waiting for the radio to restart and reconnect" elapsedSeconds={34} boundSeconds={160} />
      </State>
      <State label="spinner">
        <span className="gallery-inline">
          <Spinner />
          Reading…
        </span>
        <span className="gallery-inline">
          <Spinner size={20} />2 tasks running
        </span>
      </State>
      <State label="skeleton" wide>
        <div className="gallery-skeleton">
          <Skeleton rows={2} delayMs={0} />
        </div>
      </State>
      <State label="empty state" wide>
        <EmptyState
          icon="map"
          title="No offline map installed"
          action={
            <Button variant="primary" icon="upload">
              Import map package…
            </Button>
          }
        >
          Import a PMTiles package to see nodes on a map.
        </EmptyState>
      </State>
    </Demo>
  );
}

export function TooltipDemo() {
  return (
    <Demo name="tooltip" title="Tooltip">
      <State label="hover 500 ms or keyboard focus; Esc dismisses">
        <Tooltip content="Last heard 14:02 · fresh">
          <Button>Demo peer</Button>
        </Tooltip>
        <IconButton icon="refresh-cw" label="Read again" />
      </State>
    </Demo>
  );
}

export function StepperDemo() {
  const [at, setAt] = useState(2);
  const titles = ['Welcome', 'Connection type', 'Find your radio', 'Firmware', 'Connect'];
  return (
    <Demo name="stepper" title="Stepper">
      <Stepper
        steps={titles.map((t, i) => ({
          id: String(i),
          title: t,
          state: i < at ? 'done' : i === at ? 'current' : i === 4 ? 'blocked' : 'upcoming',
        }))}
        onSelect={(id) => setAt(Number(id))}
      />
    </Demo>
  );
}

export function DeliveryDemo() {
  const labels: [string, boolean][] = [
    ['acknowledged by destination', true],
    ['mesh acknowledged', true],
    ['relayed (implicit acknowledgment; delivery unconfirmed)', true],
    ['ACK timeout; delivery unconfirmed', true],
    ['routing failed: MAX_RETRANSMIT', true],
    ['submitted to transport', true],
    ['queued', true],
    ['received', false],
  ];
  return (
    <Demo name="delivery-state" title="Delivery state">
      <ul className="gallery-delivery">
        {labels.map(([s, o]) => (
          <li key={s}>
            <DeliveryState status={s} outgoing={o} />
          </li>
        ))}
      </ul>
    </Demo>
  );
}
