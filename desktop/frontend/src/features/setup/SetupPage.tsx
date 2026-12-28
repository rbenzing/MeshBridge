import React, { useCallback, useState } from 'react';
import type { PageId } from '../../app/shell';
import type { Profile, Radio } from '../../bridge/types';
import { Button } from '../../ui/Button';
import { Icon } from '../../ui/Icon';
import { Stepper } from '../../ui/Stepper';
import { waitReason } from '../ActionStatus';
import '../features.css';
import { newConnection, suggestName, withKind, type Connection } from '../radios/connection';
import { ConnectionProblem } from '../radios/ConnectionProblem';
import { RadioProgress } from '../radios/RadioProgress';
import type { RadioActions } from '../radios/useRadioActions';
import { DoneStep } from './DoneStep';
import { FindStep } from './FindStep';
import { SettingsStep } from './SettingsStep';
import { StepHeading } from './StepHeading';
import { connectionChoices, stepsAt, type SetupTarget, type StepId } from './setup';
import './setup.css';

/**
 * The guided setup (docs/ux/05 §2): the way to a first radio, another radio, or the first settings of a connected one.
 * It takes the place of the page and never blocks the app: the sidebar leads away from it at any time. Render it with a
 * new `key` for every start.
 */
export function SetupPage({
  target,
  radios,
  saved,
  actions,
  onCompleted,
  onLeave,
  onPage,
}: {
  target: SetupTarget;
  radios: Radio[];
  saved: Profile[];
  actions: RadioActions;
  /** The last step was reached. */
  onCompleted: () => void;
  /** Skipped or cancelled; what was already done stays. */
  onLeave: () => void;
  onPage: (p: PageId) => void;
}) {
  const { op } = actions;
  const [radio, setRadio] = useState(() => target.radio ?? suggestName(radios.map((r) => r.id))),
    // A radio added here stays in the list when its connection fails; the setup then goes on with it.
    [inList, setInList] = useState(!!target.radio);
  const current = inList ? radios.find((r) => r.id === radio) : undefined;
  const [step, setStep] = useState<'welcome' | StepId>(() =>
    target.welcome ? 'welcome' : current?.connected || current?.retrying ? 'settings' : 'connection',
  );
  const [value, setValue] = useState<Connection>(() =>
      current?.spec.kind ? actions.connectionOfRadio(current) : newConnection(),
    ),
    [keep, setKeep] = useState(true);
  const change = useCallback((update: (c: Connection) => Connection) => setValue(update), []);
  const go = (next: StepId) => {
    op.setError('');
    setStep(next);
    if (next === 'done') onCompleted();
  };
  const connect = (c: Connection, save: boolean, next: StepId) =>
    actions.connect(radio, c, {
      add: !inList,
      save,
      select: true,
      onAdded: () => setInList(true),
      onConnected: () => go(next),
    });
  const leave = (
    <span className="setup__leave">
      <Button variant="ghost" onClick={onLeave}>
        {target.welcome ? 'Skip setup' : 'Cancel'}
      </Button>
    </span>
  );
  const wait = waitReason(op);
  const status = (
    <>
      <RadioProgress actions={actions} />
      {op.error && !op.pending && <ConnectionProblem error={op.error} />}
    </>
  );

  if (step === 'welcome')
    return (
      <div className="setup setup--welcome">
        <StepHeading title="Connect your first radio">
          MeshBridge shows what your Meshtastic or MeshCore radio hears, sends messages through it and changes its
          settings. Everything stays on this computer.
        </StepHeading>
        <div className="feature-actions">
          <Button variant="primary" onClick={() => go('connection')} disabledReason={wait}>
            Connect a radio
          </Button>
          <Button
            busy={!!op.pending}
            onClick={() => connect({ ...withKind(newConnection(), 'simulator'), address: 'demo' }, false, 'done')}
          >
            Try the simulator
          </Button>
          {leave}
        </div>
        {status}
      </div>
    );
  return (
    <div className="setup">
      <Stepper steps={stepsAt(step)} onSelect={op.pending ? undefined : (id) => go(id as StepId)} />
      {step === 'connection' && (
        <div className="setup__step">
          <StepHeading title="How is the radio connected?" />
          <ul className="setup__choices">
            {connectionChoices.map(({ kind, icon, title, text }) => (
              <li key={kind}>
                <button
                  type="button"
                  onClick={() => {
                    setValue((c) => withKind(c, kind));
                    go('find');
                  }}
                >
                  <Icon name={icon} size={20} />
                  <span>
                    <strong>{title}</strong>
                    <span className="feature-note">{text}</span>
                  </span>
                  <Icon name="chevron-right" />
                </button>
              </li>
            ))}
          </ul>
          <div className="setup__footer">{leave}</div>
        </div>
      )}
      {step === 'find' && (
        <FindStep
          name={radio}
          onName={inList ? undefined : setRadio}
          taken={radios.map((r) => r.id)}
          value={value}
          onChange={change}
          keep={keep}
          onKeep={setKeep}
          replaces={saved.some((p) => p.name === radio)}
          status={status}
          busy={!!op.pending}
          leave={leave}
          onBack={() => go('connection')}
          onConnect={() => connect(value, keep, value.protocol === 'raw' ? 'done' : 'settings')}
        />
      )}
      {step === 'settings' && (
        <SettingsStep
          radio={radio}
          current={current}
          // Saving the connection ends after the step opened; its error belongs here too.
          status={status}
          onBack={() => go('find')}
          onNext={() => go('done')}
        />
      )}
      {step === 'done' && (
        <DoneStep current={current} saved={saved} status={status} onSettings={() => go('settings')} onPage={onPage} />
      )}
    </div>
  );
}
