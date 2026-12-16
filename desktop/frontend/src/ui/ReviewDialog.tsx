import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Dialog } from './Dialog';
import { Button } from './Button';
import { Banner } from './Banner';
import { Checkbox } from './Checkbox';
import { Icon, type IconName } from './Icon';
import { Spinner } from './Spinner';
import { Progress } from './Progress';
import './ReviewDialog.css';

export type ReviewChange = {
  setting: string;
  /** For a secret, its read state ("Set" / "Not set"), never the value. */
  current: string;
  next: string;
  /** Secret values are never shown: "Changed (not shown)". */
  secret?: boolean;
};
export type ReviewImpact = { variant: 'info' | 'warning' | 'critical'; title: string; body?: string };
export type UnitState = 'pending' | 'applying' | 'verified' | 'unverified' | 'failed' | 'not-sent';
export type ReviewUnit = {
  id: string;
  title: string;
  changes: ReviewChange[];
  impacts?: ReviewImpact[];
  /** The server plan restarts the radio: an acknowledgement is required. */
  restarts?: boolean;
  /** Today's RF prompt: an authorisation acknowledgement is required. */
  rfAuthorisation?: boolean;
  invalid?: { setting: string; message: string }[];
  /** Settings the radio changed after they were edited (05 §3.3): listed, and replacing them must be acknowledged. */
  conflicts?: { setting: string; radio: string }[];
  state?: UnitState;
  message?: string;
  /** While applying a route without progress reports: the bounded wait ("34 s (up to 160 s)"). */
  wait?: { label: string; elapsedSeconds: number; boundSeconds: number };
};

/** Invalid units first, then units that do not restart the radio, then restarting units (05 §3.5). */
export function orderUnits(units: ReviewUnit[]) {
  const rank = (u: ReviewUnit) => (u.invalid?.length ? 0 : u.restarts ? 2 : 1);
  return [...units].sort((a, b) => rank(a) - rank(b));
}

const stateText: Record<UnitState, [string, IconName | undefined]> = {
  pending: ['Not yet applied', undefined],
  applying: ['Applying…', undefined],
  verified: ['Verified', 'circle-check'],
  unverified: ['Written, unverified', 'triangle-alert'],
  failed: ['Failed', 'circle-x'],
  'not-sent': ['Not sent', 'circle-x'],
};

/**
 * Review changes (04 §5.13, 05 §3.5): per write unit a Setting · Current · New table and the impact callouts from the
 * plan; one acknowledgement per restarting unit and per RF authorisation; "Apply N changes" stays unavailable until
 * they are checked or while a setting is invalid ("Fix 1 setting before applying"). While applying, each unit shows its
 * progress and result and the dialog can be moved to the background.
 */
export function ReviewDialog({
  radio,
  units,
  applying = false,
  onApply,
  onCancel,
  onBackground,
  elsewhere,
}: {
  radio: string;
  units: ReviewUnit[];
  applying?: boolean;
  onApply: () => void;
  onCancel: () => void;
  onBackground?: () => void;
  /** Dirty units on other pages, offered as a link ("2 more changes in Maintenance"). */
  elsewhere?: { text: string; onOpen: () => void };
}) {
  const ordered = useMemo(() => orderUnits(units), [units]);
  const [acks, setAcks] = useState<Record<string, boolean>>({});
  const cancel = useRef<HTMLButtonElement>(null),
    uid = useId();
  const changes = units.reduce((n, u) => n + u.changes.length, 0),
    restarts = units.filter((u) => u.restarts).length;
  const invalid = units.reduce((n, u) => n + (u.invalid?.length ?? 0), 0);
  const needed = units.flatMap((u) => [
    ...(u.restarts ? [`${u.id}:restart`] : []),
    ...(u.rfAuthorisation ? [`${u.id}:rf`] : []),
    ...(u.conflicts?.length ? [`${u.id}:conflict`] : []),
  ]);
  const missing = needed.filter((k) => !acks[k]).length;
  const reason = invalid
    ? `Fix ${invalid} setting${invalid === 1 ? '' : 's'} before applying.`
    : missing
      ? `Check the ${missing === 1 ? 'acknowledgement' : `${missing} acknowledgements`} above first.`
      : undefined;
  const finished = units.length > 0 && units.every((u) => u.state && u.state !== 'pending' && u.state !== 'applying');
  // When the last unit finishes, Apply disappears: focus moves to Close instead of falling to the page.
  useEffect(() => {
    if (finished) cancel.current?.focus();
  }, [finished]);
  const ack = (key: string, label: string) => (
    <Checkbox
      label={label}
      checked={!!acks[key]}
      onChange={(v) => setAcks((a) => ({ ...a, [key]: v }))}
      disabledReason={applying || finished ? 'The changes have been sent.' : undefined}
    />
  );
  return (
    <Dialog
      title={`Review ${changes} change${changes === 1 ? '' : 's'} to ${radio}`}
      wide
      onCancel={onCancel}
      busy={applying && !finished}
      initialFocus={invalid || applying ? cancel : undefined}
      busyNote="Changes are being applied and cannot be cancelled. Continue in background to keep working; the result is shown when the radio answers."
      description={
        <p>
          {restarts ? `The radio will restart ${restarts === 1 ? 'once' : `${restarts} times`}. ` : ''}Each change is
          written and then read back to verify it.
        </p>
      }
      footer={
        <>
          {elsewhere && (
            <Button variant="ghost" className="mb-dialog__footer-start" onClick={elsewhere.onOpen}>
              {elsewhere.text}
            </Button>
          )}
          {applying && !finished ? (
            <Button ref={cancel} onClick={onBackground ?? onCancel}>
              Continue in background
            </Button>
          ) : (
            <Button ref={cancel} onClick={onCancel}>
              {finished ? 'Close' : 'Cancel'}
            </Button>
          )}
          {!finished && (
            <Button
              variant="primary"
              busy={applying}
              disabledReason={applying ? undefined : reason}
              onClick={onApply}
            >{`Apply ${changes} change${changes === 1 ? '' : 's'}`}</Button>
          )}
        </>
      }
    >
      {invalid > 0 && (
        <Banner variant="error" title={`${invalid} setting${invalid === 1 ? ' needs' : 's need'} attention`}>
          <p>The highlighted values are not valid. Close the review to fix them.</p>
        </Banner>
      )}
      {ordered.map((u) => {
        const [text, icon] = stateText[u.state ?? 'pending'];
        return (
          <section key={u.id} className="mb-review__unit" aria-labelledby={`${uid}-${u.id}`}>
            <header className="mb-review__head">
              <h3 id={`${uid}-${u.id}`} className="mb-review__title">
                {u.title}
              </h3>
              {u.state && (
                <span className="mb-review__state" data-state={u.state}>
                  {u.state === 'applying' ? <Spinner /> : icon && <Icon name={icon} />}
                  {text}
                </span>
              )}
            </header>
            {u.invalid?.map((i) => (
              <p key={i.setting} className="mb-review__invalid">
                <Icon name="circle-x" />
                {i.setting}: {i.message}
              </p>
            ))}
            <table className="mb-review__table">
              <caption className="mb-visually-hidden">{`Changes in ${u.title}`}</caption>
              <thead>
                <tr>
                  <th scope="col">Setting</th>
                  <th scope="col">Current</th>
                  <th scope="col">New</th>
                </tr>
              </thead>
              <tbody>
                {u.changes.map((c) => (
                  <tr key={c.setting}>
                    <th scope="row">{c.setting}</th>
                    <td>{c.current}</td>
                    <td>{c.secret ? 'Changed (not shown)' : c.next}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {u.changes.some((c) => c.secret) && <Banner inline variant="info" title="This change includes a secret" />}
            {u.conflicts?.length ? (
              <Banner inline variant="warning" title="Changed on the radio since you edited it">
                <ul className="mb-review__conflicts">
                  {u.conflicts.map((c) => (
                    <li key={c.setting}>
                      {c.setting}: now {c.radio}
                    </li>
                  ))}
                </ul>
              </Banner>
            ) : null}
            {u.impacts?.map((i) => (
              <Banner key={i.title} inline variant={i.variant} title={i.title}>
                {i.body && <p>{i.body}</p>}
              </Banner>
            ))}
            {u.state === 'applying' && u.wait && (
              <Progress
                label={u.wait.label}
                elapsedSeconds={u.wait.elapsedSeconds}
                boundSeconds={u.wait.boundSeconds}
              />
            )}
            {u.message && <p className="mb-review__message">{u.message}</p>}
            {u.restarts && ack(`${u.id}:restart`, 'I understand the radio will restart and reconnect')}
            {u.rfAuthorisation && ack(`${u.id}:rf`, 'These settings are authorised for my location, board and antenna')}
            {u.conflicts?.length ? ack(`${u.id}:conflict`, 'Replace the values changed on the radio with mine') : null}
          </section>
        );
      })}
    </Dialog>
  );
}
