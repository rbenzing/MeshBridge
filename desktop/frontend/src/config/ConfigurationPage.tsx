import React, { useRef } from 'react';
import type { Core, Protocol, State } from '../bridge/types';
import { EmptyState } from '../ui/EmptyState';
import { Configuration } from './Configuration';
import { MeshcoreConfiguration } from './MeshcoreConfiguration';
import { meshtasticModel } from './model';

/**
 * Picks the settings page for the radio's protocol. Once shown, it stays when the connection ends: a write that
 * restarts the radio, or was cut off, can then still say what happened. `core` is in that case the last state read.
 */
export function ConfigurationPage({
  radio,
  state,
  protocol,
  searchSlot,
}: {
  radio: string;
  state?: State;
  protocol: Protocol;
  searchSlot: HTMLElement | null;
}) {
  const lastCore = useRef<Core>(),
    meshtasticSeen = useRef(false);
  if (protocol !== 'meshcore') lastCore.current = undefined;
  else if (state?.ready && state.meshcore) lastCore.current = state.meshcore;
  if (protocol !== 'meshtastic') meshtasticSeen.current = false;
  else if (state?.ready) meshtasticSeen.current = true;
  if (state && protocol === 'meshtastic' && (state.connected || meshtasticSeen.current))
    return <Configuration key={'mt' + radio} radio={radio} model={meshtasticModel} searchSlot={searchSlot} />;
  const core = lastCore.current;
  if (core)
    return (
      <MeshcoreConfiguration key={'mc' + radio + core.self.key} radio={radio} core={core} searchSlot={searchSlot} />
    );
  return (
    <EmptyState icon="sliders-horizontal" title="No settings to show yet">
      Connect a Meshtastic or MeshCore radio to read and change its settings.
    </EmptyState>
  );
}
