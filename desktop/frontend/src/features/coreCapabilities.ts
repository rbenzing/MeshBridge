import { useCallback } from 'react';
import type { CoreCapabilities } from '../bridge/types';
import { coreRequest } from '../config/model';
import { useReading } from './useReading';

/** What the connected companion's firmware offers; `identity` makes another radio a new reading. */
export function useCoreCapabilities(radio: string, identity: string) {
  return useReading(
    useCallback(() => coreRequest(radio)<CoreCapabilities>('meshcore/capabilities'), [radio, identity]),
  );
}
