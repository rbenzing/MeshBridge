import React, { type ReactNode } from 'react';
import type { PageId } from '../../app/shell';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { Kbd } from '../../ui/Kbd';
import { Panel } from '../../ui/Panel';
import '../features.css';
import './help.css';

/** Every shortcut that works on any page, or on the page it names. */
const shortcuts: [keys: string, what: string][] = [
  ['Ctrl+K', 'Search pages, settings and actions'],
  ['Ctrl+1', 'Open the first page of the radio; Ctrl+2 to Ctrl+7 open the others'],
  ['Ctrl+Shift+O', 'Switch to another radio'],
  ['Ctrl+F', 'Search in Messages or Configuration'],
  ['Ctrl+S', 'Review the changes in Configuration'],
  ['Ctrl+,', 'Open Settings'],
  ['F1', 'Open Help'],
  ['Esc', 'Close a menu, a dialog or a side panel'],
];

/** Help (docs/ux/03 §4.13): first steps, what to try, the shortcuts, and what this program is. */
export function HelpPage({
  version,
  onSetup,
  onPage,
}: {
  version: string;
  /** Opens the guided setup for the selected radio. */
  onSetup: () => void;
  onPage: (p: PageId) => void;
}) {
  const go = (page: PageId, label: string) => (
    <Button size="sm" onClick={() => onPage(page)}>
      {label}
    </Button>
  );
  return (
    <div className="feature-columns">
      <div className="feature-page">
        <Panel title="First steps">
          <ol className="help__list">
            <Entry
              title="Set up your radio"
              action={
                <Button size="sm" onClick={onSetup}>
                  Run setup again
                </Button>
              }
            >
              Step by step: the connection, the region and the name. Values that are already set stay as they are.
            </Entry>
            <Entry title="Choose your region" action={go('configuration', 'Open Configuration')}>
              It is under Radio and decides which frequencies are used. Take the one for your country.
            </Entry>
            <Entry title="Say hello" action={go('messages', 'Open Messages')}>
              Everyone who uses the same channel and key can read a message to a channel.
            </Entry>
          </ol>
        </Panel>
        <Panel title="If something does not work">
          <ul className="help__list">
            <Entry title="The radio does not connect" action={go('radios', 'Open Radios')}>
              Close other programs that use the radio, check the cable or the distance, then connect again.
            </Entry>
            <Entry title="Nobody answers" action={go('nodes', 'Open Nodes & map')}>
              Look whether the radio hears others. They need the same region, modem preset and channel key.
            </Entry>
            <Entry title="Something failed" action={go('activity', 'Open Activity')}>
              Each entry says how it ended and keeps the technical details.
            </Entry>
          </ul>
        </Panel>
      </div>
      <div className="feature-page">
        <Panel title="Keyboard shortcuts">
          <dl className="help__shortcuts">
            {shortcuts.map(([keys, what]) => (
              <div key={keys}>
                <dt>
                  <Kbd keys={keys} />
                </dt>
                <dd>{what}</dd>
              </div>
            ))}
          </dl>
        </Panel>
        <Panel title="About MeshBridge">
          <div className="feature-body">
            <FactList
              facts={[
                { label: 'Version', value: version || '…' },
                {
                  label: 'Licence',
                  value:
                    'GPL-3.0-only. You may use, share and change MeshBridge. Whoever passes it on must include the source code under the same licence.',
                },
                { label: 'Parts by others', value: 'Listed in THIRD-PARTY-NOTICES.txt, next to the program.' },
                {
                  label: 'Your data',
                  value: 'Stays on this computer. MeshBridge needs no account and loads nothing from the internet.',
                },
              ]}
            />
          </div>
        </Panel>
      </div>
    </div>
  );
}

function Entry({ title, action, children }: { title: string; action: ReactNode; children: string }) {
  return (
    <li>
      <div>
        <h3>{title}</h3>
        <p className="feature-note">{children}</p>
      </div>
      {action}
    </li>
  );
}
