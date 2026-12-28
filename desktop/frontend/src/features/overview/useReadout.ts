import { useCallback } from 'react';
import type { ContactAdmin, DeviceSettings, State } from '../../bridge/types';
import { coreRequest, meshtasticModel } from '../../config/model';
import { clockOf } from '../../config/units/meshcore';
import { useReading } from '../useReading';
import type { Readout } from './overview';

/**
 * What the Overview asks the radio itself when it opens: the key settings, and on MeshCore the contacts that wait for
 * approval. Without a synchronized radio both readings are empty; another radio behind the same name is read anew.
 */
export function useReadout(radio: string, state: State | undefined) {
  const protocol = state?.ready ? state.spec.protocol : undefined,
    identity = state?.meshcore?.self.key ?? state?.local;
  const settings = useReading(
    useCallback(async (): Promise<Readout | undefined> => {
      if (protocol === 'meshtastic') return { protocol, lora: await meshtasticModel.read(radio, 'config.lora') };
      if (protocol !== 'meshcore') return undefined;
      const device = await coreRequest(radio)<DeviceSettings>('meshcore/device');
      return { protocol, device, clock: clockOf(device) };
    }, [radio, protocol, identity]),
  );
  const newContacts = useReading(
    useCallback(async () => {
      if (protocol !== 'meshcore') return 0;
      return (await coreRequest(radio)<ContactAdmin>('meshcore/contacts')).pending?.length ?? 0;
    }, [radio, protocol, identity]),
  );
  return { settings, newContacts };
}
