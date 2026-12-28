import { useEffect, useMemo, useState } from 'react';
import { api, message } from '../../bridge/api';
import type { CoreChannel, State } from '../../bridge/types';
import { coreRequest } from '../../config/model';
import { channelUsed } from '../../config/units/meshcore';
import type { ObservedNode } from '../../observe/contract';
import { peopleOf, type Channel, type Names } from './conversations';

// The channels of a MeshCore radio have to be read one by one. The last reading is kept by public key, so that the names
// are there at once when the page opens again and while the radio is not connected.
const coreChannels = new Map<string, Channel[]>();

/**
 * Names for the numbers and keys in messages: people heard before, the contacts and the channels of the radio.
 * `identity` is the radio the messages belong to. Without a name its identifier is shown, so a failed reading is worth
 * a note (`problem`) but stops nothing. `channelsRead` tells a radio without channels from one that was not read yet.
 */
export function useNames(radio: string, state: State | undefined, identity?: string) {
  const [observed, setObserved] = useState<ObservedNode[]>([]),
    [read, setRead] = useState<{ identity: string; channels: Channel[] }>(),
    [peopleProblem, setPeopleProblem] = useState(''),
    [channelProblem, setChannelProblem] = useState('');
  const core = state?.meshcore?.ready ? state.meshcore : undefined,
    connected = !!state?.connected;
  useEffect(() => {
    let current = true;
    api<ObservedNode[] | null>('observe/nodes?limit=4096', radio).then(
      (nodes) => {
        if (!current) return;
        setObserved(nodes ?? []);
        setPeopleProblem('');
      },
      (e) => {
        if (current) setPeopleProblem(message(e));
      },
    );
    return () => {
      current = false;
    };
  }, [radio, connected]);

  const coreKey = core?.self.key,
    slots = core?.device.maxChannels ?? 0;
  useEffect(() => {
    if (!coreKey) return;
    let current = true;
    void (async () => {
      const channels: Channel[] = [];
      try {
        for (let index = 0; index < slots && current; index++) {
          const c = await coreRequest(radio)<CoreChannel>(`meshcore/channel?index=${index}`);
          if (channelUsed(c)) channels.push({ index, name: c.name });
        }
      } catch (e) {
        if (current) setChannelProblem(message(e));
        return;
      }
      if (!current) return;
      coreChannels.set(coreKey, channels);
      setRead({ identity: coreKey, channels });
      setChannelProblem('');
    })();
    return () => {
      current = false;
    };
  }, [radio, coreKey, slots]);

  const nodes = state?.nodes,
    meshChannels = state?.channels,
    contacts = state?.meshcore?.contacts,
    own = coreKey ?? identity;
  const known = read && read.identity === own ? read.channels : coreChannels.get(own ?? '');
  const names = useMemo<Names>(() => {
    return {
      people: peopleOf(state, observed),
      channels: known ?? (meshChannels ?? []).filter((c) => c.role !== 0).map(({ index, name }) => ({ index, name })),
    };
    // `state` is a new object with every poll; only these parts of it matter here.
  }, [observed, known, JSON.stringify([nodes, meshChannels, contacts, state?.local, core?.ready])]);
  return { names, problem: peopleProblem || channelProblem, channelsRead: !coreKey || !!known };
}
