import React, { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { jobOutcome, jobStore, jobsSummary, elapsedSeconds as seconds, type Jobs } from '../state/jobs';
import { useStore } from '../state/store';
import { Button } from '../ui/Button';
import { Spinner } from '../ui/Spinner';
import { Icon } from '../ui/Icon';
import { useFloating, useOutsidePress } from '../ui/useFloating';

const all = (j: Jobs) => j;
const shownRecent = 5;

/**
 * Status bar item for the job centre (docs/ux/03 §3): the running job and its elapsed time, and a popover with every
 * running job and the last finished ones; the Activity page (`onAll`) has every one and says why something failed.
 * Hidden until the first job starts.
 */
export function JobsStatus({ onAll }: { onAll: () => void }) {
  const { running, recent } = useStore(jobStore, all),
    [open, setOpen] = useState(false),
    [now, setNow] = useState(() => Date.now());
  const trigger = useRef<HTMLButtonElement>(null),
    popup = useRef<HTMLDivElement>(null),
    id = useId();
  useEffect(() => {
    if (!running.length && !open) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [running.length, open]);
  useFloating(open, trigger, popup, { align: 'end' });
  useOutsidePress(open, [popup, trigger], () => setOpen(false));
  // Focus moves into the popover so Esc closes it (and returns focus) from the keyboard.
  useLayoutEffect(() => {
    if (open) popup.current?.focus();
  }, [open]);
  if (!running.length && !recent.length) return null;
  const text = jobsSummary(running, now);
  return (
    <>
      <button
        ref={trigger}
        type="button"
        className="shell-status-item shell-jobs"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        aria-label={`Jobs: ${text}`}
        onClick={() => setOpen((o) => !o)}
      >
        {running.length ? <Spinner /> : <Icon name="history" />}
        <span>{text}</span>
      </button>
      {open && (
        <div
          ref={popup}
          id={id}
          role="dialog"
          aria-label="Jobs"
          className="shell-jobs-popup mb-floating"
          tabIndex={-1}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
              trigger.current?.focus();
            }
          }}
        >
          <h2>Running</h2>
          {running.length ? (
            <ul>
              {running.map((j) => (
                <li key={j.id}>
                  <span>{j.label}</span>
                  <span className="muted">
                    {j.radio ? `${j.radio} · ` : ''}
                    {seconds(j.startedAt, now)} s
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">No jobs running.</p>
          )}
          <h2>Finished in this session</h2>
          {recent.length ? (
            <ul>
              {recent.slice(0, shownRecent).map((j) => (
                <li key={j.id} data-state={j.state}>
                  <span>
                    {j.label}: {jobOutcome[j.state]}
                  </span>
                  <span className="muted">
                    {j.radio ? `${j.radio} · ` : ''}
                    {new Date(j.finishedAt ?? j.startedAt).toLocaleTimeString()}
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">None yet.</p>
          )}
          <Button
            size="sm"
            onClick={() => {
              setOpen(false);
              onAll();
            }}
          >
            All activity
          </Button>
        </div>
      )}
    </>
  );
}
