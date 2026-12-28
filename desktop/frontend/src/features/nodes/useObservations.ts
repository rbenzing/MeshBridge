import { useCallback, useRef, useState } from 'react';
import { api, message } from '../../bridge/api';
import type { Link, MapPackage, ObservedNode } from '../../observe/contract';
import { usePoll } from '../../state/usePoll';

/** Reads again and again while the page is open, and at once after a change; an older answer never replaces a newer one. */
function useRepeated<T>(read: () => Promise<T>, ms: number) {
  const [value, setValue] = useState<T>(),
    [error, setError] = useState('');
  const latest = useRef(0);
  const refresh = useCallback(async () => {
    const id = ++latest.current;
    try {
      const v = await read();
      if (id !== latest.current) return;
      setValue(v);
      setError('');
    } catch (e) {
      if (id === latest.current) setError(message(e));
    }
  }, [read]);
  usePoll(refresh, ms);
  return { value, error, refresh };
}

/** Everything the radio has heard. The observations are stored, so they are there without a connection too. */
export const useObservations = (radio: string) =>
  useRepeated(
    useCallback(async () => {
      const [nodes, links] = await Promise.all([
        api<ObservedNode[] | null>('observe/nodes?limit=4096', radio),
        api<Link[] | null>('observe/links?limit=5000', radio),
      ]);
      return { nodes: nodes ?? [], links: links ?? [] };
    }, [radio]),
    5000,
  );

/** The offline maps on this computer; every radio uses the same ones. */
export const useMaps = (radio: string) =>
  useRepeated(
    useCallback(async () => {
      const [packages, problems] = await Promise.all([
        api<MapPackage[] | null>('maps/packages', radio),
        api<string[] | null>('maps/problems', radio),
      ]);
      return { packages: packages ?? [], problems: problems ?? [] };
    }, [radio]),
    30000,
  );
export type Maps = ReturnType<typeof useMaps>;

/** One reading that depends on a choice (a node, a measurement, a time range), kept up to date. */
export const useObserved = useRepeated;
