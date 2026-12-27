import React, { useCallback } from 'react';
import type { Core, CoreCapabilities, Diagnostics, RemoteTelemetry, State } from '../../bridge/types';
import { coreRequest } from '../../config/model';
import { adminGate } from '../../config/units/meshcore';
import { Banner } from '../../ui/Banner';
import { FactList } from '../../ui/FactList';
import { InfoButton } from '../../ui/InfoButton';
import { Panel } from '../../ui/Panel';
import { useCoreCapabilities } from '../coreCapabilities';
import { ReadingPanel } from '../ReadingPanel';
import { TelemetryFacts } from '../TelemetryFacts';
import { useReading } from '../useReading';
import { companionReadings, meshtasticReadings } from './health';

/** What the connected radio measures about itself. */
export function HealthTab({ radio, state }: { radio: string; state: State }) {
  return state.meshcore ? <CompanionHealth radio={radio} core={state.meshcore} /> : <MeshtasticHealth state={state} />;
}

function MeshtasticHealth({ state }: { state: State }) {
  const facts = meshtasticReadings(state.nodes?.find((n) => n.id === state.local)?.metrics ?? {});
  return (
    <Panel
      title="Radio"
      actions={
        <InfoButton label="Radio">
          The radio sends these values by itself every few minutes. MeshBridge shows the latest ones.
        </InfoButton>
      }
    >
      <div className="feature-body">
        {facts.length ? (
          <FactList facts={facts} />
        ) : (
          <p className="feature-note">
            The radio has not reported its measurements yet. They appear here by themselves.
          </p>
        )}
      </div>
    </Panel>
  );
}

function CompanionHealth({ radio, core }: { radio: string; core: Core }) {
  const caps = useCoreCapabilities(radio, core.self.key);
  if (caps.error)
    return (
      <Banner variant="error" title="The radio did not say what it supports">
        {caps.error}
      </Banner>
    );
  if (!caps.value) return <Panel title="Radio" loading />;
  return <CompanionReadings key={core.self.key} radio={radio} caps={caps.value} />;
}

function CompanionReadings({ radio, caps }: { radio: string; caps: CoreCapabilities }) {
  const noHealth = adminGate(caps, caps.known, 3),
    noSensors = adminGate(caps, !!caps.selfTelemetry, 6);
  return (
    <div className="feature-columns">
      {noHealth ? <Unavailable title="Radio" reason={noHealth} /> : <RadioReadings radio={radio} />}
      {noSensors ? <Unavailable title="Sensors" reason={noSensors} /> : <SensorReadings radio={radio} />}
    </div>
  );
}

const Unavailable = ({ title, reason }: { title: string; reason: string }) => (
  <Panel title={title}>
    <div className="feature-body">
      <p className="feature-note">{reason}</p>
    </div>
  </Panel>
);

function RadioReadings({ radio }: { radio: string }) {
  const reading = useReading(useCallback(() => coreRequest(radio)<Diagnostics>('meshcore/diagnostics'), [radio]));
  return (
    <ReadingPanel title="Radio" reading={reading}>
      {(d) => (
        <>
          <FactList columns facts={companionReadings(d)} />
          {!d.core && !d.radio && !d.packets && (
            <p className="feature-note">Newer firmware also reports signal and traffic.</p>
          )}
        </>
      )}
    </ReadingPanel>
  );
}

function SensorReadings({ radio }: { radio: string }) {
  const reading = useReading(useCallback(() => coreRequest(radio)<RemoteTelemetry>('meshcore/telemetry'), [radio]));
  return (
    <ReadingPanel title="Sensors" reading={reading}>
      {(t) => <TelemetryFacts telemetry={t} />}
    </ReadingPanel>
  );
}
