import { useCallback, useState } from 'react';
import { useLongOp } from '../../ui';
import { waitReason } from '../ActionStatus';

/**
 * What a page does, one action after another: traceroutes, exports, deletions and the map files. Without a `radio` the
 * actions are about this computer.
 */
export function useNodeActions(radio?: string) {
  const op = useLongOp({ radio }),
    { start, setError } = op;
  const [result, setResult] = useState(''),
    [limit, setLimit] = useState(0);
  /** Keeps the text a finished task returns. `question` is asked first; `seconds` is the longest it can take. */
  const run = useCallback(
    (
      label: string,
      task: () => Promise<string>,
      { question, seconds = 30 }: { question?: string; seconds?: number } = {},
    ) => {
      setResult('');
      setLimit(seconds);
      void start(label, async () => setResult(await task()), ...(question ? [question] : []));
    },
    [start],
  );
  /** Forgets how the last action ended, when something else is looked at. */
  const clear = useCallback(() => {
    setResult('');
    setError('');
  }, [setError]);
  return { op, run, result, clear, limit, wait: waitReason(op) };
}
export type NodeActions = ReturnType<typeof useNodeActions>;
