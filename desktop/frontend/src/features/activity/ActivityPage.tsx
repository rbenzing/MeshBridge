import React, { useEffect, useState } from 'react';
import { jobStore, type Job, type Jobs, type JobState } from '../../state/jobs';
import { useStore } from '../../state/store';
import { EmptyState } from '../../ui/EmptyState';
import { Icon, type IconName } from '../../ui/Icon';
import { Select } from '../../ui/Select';
import { Spinner } from '../../ui/Spinner';
import { Table } from '../../ui/Table';
import '../features.css';
import { TechnicalDetails } from '../TechnicalDetails';
import { listJobs, radiosOf, resultFilters, startedAt, took, type ResultFilter } from './activity';
import './activity.css';

const all = (j: Jobs) => j;
const results: Record<Exclude<JobState, 'running'>, [IconName, string]> = {
  succeeded: ['circle-check', 'Done'],
  unverified: ['triangle-alert', 'Not confirmed'],
  failed: ['circle-x', 'Failed'],
};

/**
 * Activity (docs/ux/03 §4.11): what MeshBridge did since it was started and what it is doing now, on every radio. The
 * list is kept in memory only; it is not a record of what was changed on a radio.
 */
export function ActivityPage() {
  const jobs = useStore(jobStore, all);
  const [wanted, setWanted] = useState(''),
    [result, setResult] = useState<ResultFilter>('all'),
    [now, setNow] = useState(() => Date.now());
  const busy = jobs.running.length > 0;
  useEffect(() => {
    if (!busy) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [busy]);
  const radios = radiosOf(jobs),
    radio = radios.includes(wanted) ? wanted : '';
  const rows = listJobs(jobs, radio, result),
    total = jobs.running.length + jobs.recent.length;
  if (!total)
    return (
      <EmptyState icon="history" title="Nothing has been done yet">
        Connections, changed settings, backups and everything else you start are listed here until MeshBridge closes.
      </EmptyState>
    );
  return (
    <div className="feature-page">
      <div className="feature-actions">
        <Select
          aria-label="Radio"
          value={radio}
          onChange={setWanted}
          options={[{ value: '', label: 'Every radio' }, ...radios.map((r) => ({ value: r, label: r }))]}
        />
        <Select
          aria-label="Result"
          value={result}
          onChange={(v) => setResult(v as ResultFilter)}
          options={resultFilters}
        />
        <span role="status" className="feature-note">
          {rows.length === total
            ? `${total} ${total === 1 ? 'entry' : 'entries'}`
            : `${rows.length} of ${total} entries`}
        </span>
      </div>
      <Table
        caption="Activity"
        captionHidden
        rows={rows}
        rowKey={(j) => String(j.id)}
        columns={[
          { key: 'started', header: 'Started', render: (j) => startedAt(j.startedAt, Math.max(now, j.startedAt)) },
          { key: 'what', header: 'What', rowHeader: true, render: (j) => j.label },
          { key: 'radio', header: 'Radio', render: (j) => j.radio ?? '–' },
          { key: 'result', header: 'Result', render: (j) => <Result job={j} /> },
          { key: 'took', header: 'Took', align: 'end', render: (j) => took(j, now) },
        ]}
        empty="Nothing matches these filters."
      />
    </div>
  );
}

function Result({ job: { state, message } }: { job: Job }) {
  if (state === 'running')
    return (
      <span className="activity__result">
        <Spinner /> Running
      </span>
    );
  const [icon, text] = results[state];
  return (
    <>
      <span className="activity__result" data-state={state}>
        <Icon name={icon} /> {text}
      </span>
      {state === 'unverified' && <p className="feature-note">The radio may or may not have done it.</p>}
      {message && <TechnicalDetails>{message}</TechnicalDetails>}
    </>
  );
}
