import React, { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { api } from '../../bridge/api';
import type { Core, Radio, State } from '../../bridge/types';
import { ClockPanel } from '../../config/ClockPanel';
import { meshcoreModel, meshtasticModel, type ConfigModel } from '../../config/model';
import { SettingsPanel } from '../../config/SettingsPanel';
import type { Companion } from '../../config/units/meshcore';
import { useReview } from '../../config/useReview';
import '../../config/configuration.css';
import { clearNotice } from '../../state/writes';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { Progress } from '../../ui/Progress';
import { ConnectionProblem } from '../radios/ConnectionProblem';
import { TechnicalDetails } from '../TechnicalDetails';
import { useReading } from '../useReading';
import { setupSettings, syncSeconds, syncState } from './setup';
import { StepHeading } from './StepHeading';

type StepProps = { radio: string; status: ReactNode; onBack: () => void; onNext: () => void };

/** The few settings a new radio needs. They wait until the radio has sent what it has. */
export function SettingsStep({ current, ...props }: StepProps & { current?: Radio }) {
  const protocol = current?.spec.protocol,
    [seen, setSeen] = useState(!!current?.ready);
  // A write can restart the radio; what was entered and the review stay on screen meanwhile.
  useEffect(() => {
    if (current?.ready) setSeen(true);
  }, [current?.ready]);
  if (!seen) return <WaitForRadio {...props} current={current} />;
  return protocol === 'meshcore' ? <CoreSettings {...props} /> : <Settings {...props} model={meshtasticModel} />;
}

function WaitForRadio({ current, status, onBack, onNext }: StepProps & { current?: Radio }) {
  const [started] = useState(Date.now),
    [now, setNow] = useState(started);
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(t);
  }, []);
  const seconds = Math.max(0, Math.round((now - started) / 1000)),
    state = syncState(current, seconds);
  return (
    <div className="setup__step">
      <StepHeading title="Getting to know your radio" />
      {status}
      {state === 'waiting' && (
        <Progress label="Reading the settings of the radio" elapsedSeconds={seconds} boundSeconds={syncSeconds} />
      )}
      {state === 'late' && (
        <Banner variant="warning" raised title="The radio is connected but has not sent its settings">
          Go back and check the firmware you chose, or go on without the settings.
        </Banner>
      )}
      {state === 'lost' &&
        (current?.lastError ? (
          <ConnectionProblem error={current.lastError} />
        ) : (
          <Banner variant="error" raised title="The radio is no longer connected">
            Go back and connect it again.
          </Banner>
        ))}
      <Footer onBack={onBack}>
        <Button onClick={onNext}>Go on without</Button>
      </Footer>
    </div>
  );
}

/** A companion is addressed by its key, which its state tells. */
function CoreSettings(props: StepProps) {
  const { radio } = props;
  const read = useReading(
    useCallback(async () => {
      const { meshcore } = await api<State>('state?after=0', radio);
      if (!meshcore) throw Error('the radio did not say which MeshCore device it is');
      return meshcore;
    }, [radio]),
  );
  if (read.value) return <CompanionSettings {...props} core={read.value} />;
  return (
    <div className="setup__step">
      <StepHeading title="Getting to know your radio" />
      {read.error && (
        <Banner
          variant="error"
          raised
          title="The settings could not be read"
          actions={
            <Button size="sm" onClick={() => void read.refresh()}>
              Try again
            </Button>
          }
        >
          <TechnicalDetails>{read.error}</TechnicalDetails>
        </Banner>
      )}
      <Footer onBack={props.onBack}>
        <Button onClick={props.onNext}>Go on without</Button>
      </Footer>
    </div>
  );
}

function CompanionSettings({ core, ...props }: StepProps & { core: Core }) {
  const { model, companion } = useMemo(() => {
    const companion: Companion = { identity: core.self.key, version: core.device.version };
    return { companion, model: meshcoreModel(companion, core.device.maxChannels) };
  }, [core]);
  return (
    <Settings {...props} model={model}>
      {(reloadKey) => <ClockPanel radio={props.radio} companion={companion} reloadKey={reloadKey} embedded />}
    </Settings>
  );
}

const offered = {
  'mt:': setupSettings.meshtastic.map(({ section, title, paths }) => ({
    section,
    title,
    filter: new Set<string>(paths),
  })),
  'mc:': setupSettings.meshcore.map(({ section, title, paths }) => ({
    section,
    title,
    filter: new Set<string>(paths),
  })),
};
const sections = {
  'mt:': offered['mt:'].map((s) => s.section),
  'mc:': offered['mc:'].map((s) => s.section),
};

/** Settings panels of the Configuration page, with only the rows a new radio needs, and the same review. */
function Settings({
  radio,
  model,
  status,
  onBack,
  onNext,
  children,
}: StepProps & { model: ConfigModel; children?: (reloadKey: number) => ReactNode }) {
  const { count, preparing, problem, applying, finished, notices, openReview, dialog } = useReview(
    radio,
    model,
    sections[model.unitPrefix],
  );
  return (
    <div className="setup__step">
      <StepHeading title="Set up your radio">
        Everyone in your mesh sees the name. All other settings are on the Configuration page.
      </StepHeading>
      {status}
      {offered[model.unitPrefix].map(({ section, title, filter }) => (
        <SettingsPanel
          key={section}
          model={model}
          radio={radio}
          section={section}
          title={title}
          filter={filter}
          reloadKey={finished}
          notice={notices[model.unitPrefix + section]}
          onClearNotice={() => clearNotice(radio, model.unitPrefix + section)}
          embedded
        />
      ))}
      {children?.(finished)}
      {problem && (
        <Banner variant="error" inline title="Nothing to review yet">
          {problem}
        </Banner>
      )}
      <Footer onBack={onBack} wait={applying ? 'Changes are being applied.' : undefined}>
        {count > 0 ? (
          <>
            <Button onClick={onNext} disabledReason={applying ? 'Changes are being applied.' : undefined}>
              Change later
            </Button>
            <Button
              variant="primary"
              busy={preparing}
              disabledReason={applying ? 'Changes are being applied.' : undefined}
              onClick={() => void openReview()}
            >
              Review and apply…
            </Button>
          </>
        ) : (
          <Button
            variant="primary"
            disabledReason={applying ? 'Changes are being applied.' : undefined}
            onClick={onNext}
          >
            Continue
          </Button>
        )}
      </Footer>
      {dialog}
    </div>
  );
}

function Footer({ onBack, wait, children }: { onBack: () => void; wait?: string; children: ReactNode }) {
  return (
    <div className="setup__footer">
      <Button onClick={onBack} disabledReason={wait}>
        Back
      </Button>
      {children}
    </div>
  );
}
