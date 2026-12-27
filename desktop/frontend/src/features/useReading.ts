import { useCallback, useEffect, useRef, useState } from 'react';
import { message } from '../bridge/api';

export type ReadingState<T> = { value?: T; at?: Date; error?: string; loading: boolean };

/**
 * One reading from a radio: made when the component appears and when asked for, never on a timer. `read` must be
 * stable (useCallback); a new one reads again. `put` takes a newer value that a write returned. A failed refresh keeps
 * the last value, so both it and the error can be shown.
 */
export function useReading<T>(read: () => Promise<T>) {
  const [state, setState] = useState<ReadingState<T>>({ loading: true });
  const latest = useRef(0);
  const refresh = useCallback(async () => {
    const id = ++latest.current;
    setState((s) => ({ ...s, loading: true }));
    try {
      const value = await read();
      if (id === latest.current) setState({ value, at: new Date(), loading: false });
    } catch (e) {
      if (id === latest.current) setState((s) => ({ ...s, error: message(e), loading: false }));
    }
  }, [read]);
  const put = useCallback((value: T) => {
    latest.current++;
    setState({ value, at: new Date(), loading: false });
  }, []);
  useEffect(() => {
    setState({ loading: true });
    void refresh();
    return () => {
      latest.current++;
    };
  }, [refresh]);
  return { ...state, refresh, put };
}
