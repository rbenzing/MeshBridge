import React, { useMemo } from 'react';
import type { Core } from '../bridge/types';
import { ClockPanel } from './ClockPanel';
import { Configuration, type SectionPanelProps } from './Configuration';
import { meshcoreModel } from './model';

/** The Configuration page of a MeshCore companion: the shared page, plus the clock, which is an action. */
export function MeshcoreConfiguration({
  radio,
  core,
  searchSlot,
}: {
  radio: string;
  core: Core;
  searchSlot: HTMLElement | null;
}) {
  const { key: identity } = core.self,
    { version, maxChannels } = core.device;
  const { model, panels } = useMemo(() => {
    const companion = { identity, version };
    return {
      model: meshcoreModel(companion, maxChannels),
      panels: {
        clock: (p: SectionPanelProps) => <ClockPanel key="clock" radio={radio} companion={companion} {...p} />,
      },
    };
  }, [radio, identity, version, maxChannels]);
  return <Configuration radio={radio} model={model} panels={panels} searchSlot={searchSlot} />;
}
