import { useCallback, useEffect, useRef, useState } from 'react';
import { message } from '../bridge/api';
import { ask, withdraw, type Question } from './confirmation';
import { runJob } from './jobs';
import { useMounted } from './useMounted';

const unchanged = (error: string) => error;

/**
 * An action that can take a while (a remote node or a restart takes up to 160 s), kept local to its panel, so the rest
 * of the app stays usable. Errors pass through `format` and are shown in the panel, never as success. Each action is
 * also a job (jobs.ts) for `radio`, so the status bar shows it from any page. One that is about another radio than the
 * panel names it. A `question` is asked first; a No ends the action without a trace, and so does leaving the panel.
 */
export function useLongOp({ format = unchanged, radio }: { format?: (error: string) => string; radio?: string } = {}) {
  const mounted = useMounted(),
    asked = useRef<Question>();
  const [pending, setPending] = useState<{ label: string; started: number }>(),
    [now, setNow] = useState(0),
    [error, setError] = useState('');
  useEffect(() => {
    if (!pending) return;
    const t = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(t);
  }, [pending]);
  useEffect(
    () => () => {
      if (asked.current) withdraw(asked.current);
    },
    [],
  );
  const start = useCallback(
    async (what: string | { label: string; radio?: string }, task: () => Promise<void>, question?: Question) => {
      const job = typeof what === 'string' ? { label: what, radio } : what;
      setError('');
      if (question) {
        asked.current = question;
        if (!(await ask(question))) return;
      }
      setPending({ label: job.label, started: Date.now() });
      setNow(Date.now());
      try {
        await runJob(job.label, job.radio, task);
      } catch (e) {
        if (mounted.current) setError(format(message(e)));
      } finally {
        if (mounted.current) setPending(undefined);
      }
    },
    [mounted, format, radio],
  );
  const elapsed = pending ? Math.max(0, Math.round((now - pending.started) / 1000)) : 0;
  return { pending, elapsed, error, setError, start };
}
export type LongOp = ReturnType<typeof useLongOp>;
