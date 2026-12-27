import React from 'react';
import type { RemoteTelemetry } from '../bridge/types';
import { FactList } from '../ui/FactList';
import { telemetryReadings, undecodedNote } from './format';

/** Sensor readings of a radio or a remote node. */
export function TelemetryFacts({ telemetry }: { telemetry: RemoteTelemetry }) {
  const facts = telemetryReadings(telemetry);
  return (
    <>
      {facts.length ? <FactList facts={facts} /> : <p className="feature-note">No sensor readings were reported.</p>}
      {telemetry.undecoded > 0 && <p className="feature-note">{undecodedNote(telemetry.undecoded)}</p>}
    </>
  );
}
