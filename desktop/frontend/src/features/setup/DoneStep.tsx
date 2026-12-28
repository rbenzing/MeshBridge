import React, { type ReactNode } from 'react';
import type { PageId } from '../../app/shell';
import type { Profile, Radio } from '../../bridge/types';
import { recalledSection } from '../../state/sections';
import { useStore } from '../../state/store';
import { writesOf, writeStore } from '../../state/writes';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { FactList } from '../../ui/FactList';
import { Panel } from '../../ui/Panel';
import { outcome } from './setup';
import { StepHeading } from './StepHeading';

/** What the setup did, as last read from the radio, and where to go from here. */
export function DoneStep({
  current,
  saved,
  status,
  onSettings,
  onPage,
}: {
  current?: Radio;
  saved: Profile[];
  status: ReactNode;
  onSettings: () => void;
  onPage: (p: PageId) => void;
}) {
  const radio = current?.id ?? '',
    raw = current?.spec.protocol === 'raw',
    prefix = current?.spec.protocol === 'meshcore' ? 'mc:' : 'mt:';
  const { notices } = writesOf(
    radio,
    useStore(writeStore, (s) => s),
  );
  if (!current)
    return (
      <div className="setup__step">
        <StepHeading title="The radio is no longer in the list" />
        <div className="setup__footer">
          <Button variant="primary" onClick={() => onPage('radios')}>
            Open Radios
          </Button>
        </div>
      </div>
    );
  const { facts, noRegion } = outcome(
    current,
    saved.some((p) => p.name === radio),
    (section) => recalledSection(radio, prefix + section),
    (section) => notices[prefix + section]?.state === 'unverified',
  );
  return (
    <div className="setup__step">
      <StepHeading title={current.connected ? 'Your radio is connected' : 'Your radio is set up'} />
      {current.spec.kind === 'simulator' && (
        <Banner variant="info" title="This radio is simulated">
          Look around freely: nothing is sent over the air. Add your own radio on the Radios page.
        </Banner>
      )}
      {noRegion && (
        <Banner
          variant="warning"
          title="No region is set"
          actions={
            <Button size="sm" onClick={onSettings}>
              Set the region
            </Button>
          }
        >
          The radio does not send anything until you choose the region where you use it.
        </Banner>
      )}
      {status}
      <Panel title="Summary">
        <div className="feature-body">
          <FactList facts={facts} />
        </div>
      </Panel>
      <div className="setup__footer">
        {raw ? (
          <Button onClick={() => onPage('diagnostics')}>Open the console</Button>
        ) : (
          <>
            <Button onClick={() => onPage('messages')}>Send a message</Button>
            <Button onClick={() => onPage('maintenance')}>Back up the settings</Button>
            <Button onClick={() => onPage('nodes')}>Open the map</Button>
          </>
        )}
        <Button variant="primary" onClick={() => onPage('overview')}>
          Open Overview
        </Button>
      </div>
    </div>
  );
}
