import React from 'react';
import { jobOutcome, jobStore, type Jobs } from '../../state/jobs';
import { useStore } from '../../state/store';
import { Button } from '../../ui/Button';
import { Panel } from '../../ui/Panel';

const all = (j: Jobs) => j;
/** Few enough that the whole page fits the window; the Activity page has them all. */
const shownRecent = 3;

/** What MeshBridge is doing with this radio and did last; nothing at all until there is something to tell. */
export function RecentActivity({ radio, onAll }: { radio: string; onAll: () => void }) {
  const { running, recent } = useStore(jobStore, all);
  const jobs = [
    ...running.filter((j) => j.radio === radio),
    ...recent.filter((j) => j.radio === radio).slice(0, shownRecent),
  ];
  if (!jobs.length) return null;
  return (
    <Panel
      title="Recent activity"
      actions={
        <Button size="sm" onClick={onAll}>
          All activity
        </Button>
      }
    >
      <ul className="overview__jobs" aria-label="Recent activity">
        {jobs.map((j) => (
          <li key={j.id} data-state={j.state}>
            <span>
              {j.label}: {jobOutcome[j.state]}
            </span>
            <time>
              {new Date(j.finishedAt ?? j.startedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
            </time>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
