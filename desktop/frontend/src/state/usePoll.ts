import { useEffect } from 'react';
import { poller, type PollOptions } from './poller';

/** Polls `task` through the shared scheduler (poller.ts) while the component is mounted. */
export function usePoll(task: () => Promise<void>, ms: number, { keepWhenHidden = false }: PollOptions = {}) {
  useEffect(() => poller.add(task, ms, { keepWhenHidden }), [task, ms, keepWhenHidden]);
}
