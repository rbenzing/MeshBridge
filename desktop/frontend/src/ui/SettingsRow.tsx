import React, { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { Icon } from './Icon';
import { Tag } from './Tag';
import { Button } from './Button';
import { InfoButton } from './InfoButton';
import { FieldError, type ControlLink } from './Field';
import './SettingsRow.css';

export type SettingsRowProps = {
  label: string;
  /** The control's description: in the info button, and the control's accessible description. */
  description?: string;
  /** Extended help after the description in the info button (e.g. "Affects: …"). */
  more?: string;
  /** Raw field path, shown as secondary text in Advanced (searchable). */
  rawPath?: string;
  /** Row tags: Restarts radio, Secret, Read-only, Advanced, Customised. */
  tags?: ReactNode;
  /** Draft value differs from the radio's: left warning bar and "Was: …" under the control. */
  was?: string;
  error?: string;
  /** Disabled by a dependency: the control is unavailable and the reason stays visible under the label. */
  disabledReason?: string;
  /** Search match: marked while the search is active. */
  highlighted?: boolean;
  /** The page was sent to this row: it scrolls into view, is highlighted for 2 s and, with `focus`, its control takes focus. */
  arrival?: { focus: boolean; onDone: () => void };
  /** The editable control, bound to the row label and descriptions. */
  control?: (link: ControlLink & { disabledReason?: string }) => ReactNode;
  /** Read-only value, rendered as text (never a disabled input). */
  readOnlyValue?: string;
  /** Stored secret: "Set"/"Not set" with a lock and "Change…" for this write only. */
  secret?: { set: boolean; onChange: () => void };
};

/**
 * Settings row (04 §5.10): label, tags and an info button (§5.25a) holding the description and extended help on the
 * left, so the row stays one line; a dependency's disabled reason stays visible under the label. The control is on
 * the right with the previous value and the validation message under it, in DOM order (06 §1.3.2). Two columns,
 * one below 720 px.
 */
export function SettingsRow({
  label,
  description,
  more,
  rawPath,
  tags,
  was,
  error,
  disabledReason,
  highlighted,
  arrival,
  control,
  readOnlyValue,
  secret,
}: SettingsRowProps) {
  const id = useId(),
    ids = { label: `${id}-l`, desc: `${id}-d`, reason: `${id}-r`, was: `${id}-w`, err: `${id}-e`, control: `${id}-c` };
  const row = useRef<HTMLDivElement>(null),
    [arrived, setArrived] = useState(false);
  useEffect(() => {
    if (!arrival) return;
    row.current?.scrollIntoView({ block: 'center' });
    // A read-only row has no control; its info button is the nearest stop.
    if (arrival.focus)
      (
        row.current?.querySelector<HTMLElement>('.mb-row__control :is(input,select,textarea,button)') ??
        row.current?.querySelector('button')
      )?.focus({ preventScroll: true });
    setArrived(true);
    arrival.onDone();
  }, [arrival]);
  useEffect(() => {
    if (!arrived) return;
    const t = setTimeout(() => setArrived(false), 2000);
    return () => clearTimeout(t);
  }, [arrived]);
  // The description and help are also the control's accessible description (a hidden copy; the bubble may be closed).
  const help = [description, more].filter(Boolean).join(' ');
  const describedBy =
    [help ? ids.desc : '', disabledReason ? ids.reason : '', was !== undefined ? ids.was : '', error ? ids.err : '']
      .filter(Boolean)
      .join(' ') || undefined;
  return (
    <div
      ref={row}
      className="mb-row"
      data-arrived={arrived || undefined}
      data-dirty={was !== undefined || undefined}
      data-invalid={error ? true : undefined}
      data-highlighted={highlighted || undefined}
    >
      <div className="mb-row__grid">
        <div className="mb-row__text">
          <div className="mb-row__head">
            {control ? (
              <label className="mb-row__label" id={ids.label} htmlFor={ids.control}>
                {label}
              </label>
            ) : (
              <span className="mb-row__label" id={ids.label}>
                {label}
              </span>
            )}
            {help && (
              <InfoButton label={label}>
                {description && <p>{description}</p>}
                {more && <p>{more}</p>}
              </InfoButton>
            )}
            {readOnlyValue !== undefined && <Tag>Read-only</Tag>}
            {secret && <Tag icon="lock">Secret</Tag>}
            {tags}
          </div>
          {help && (
            <span id={ids.desc} hidden>
              {help}
            </span>
          )}
          {rawPath && <code className="mb-row__path">{rawPath}</code>}
          {disabledReason && (
            <p className="mb-row__reason" id={ids.reason}>
              {disabledReason}
            </p>
          )}
        </div>
        <div className="mb-row__control">
          {control?.({ id: ids.control, describedBy, invalid: !!error, disabledReason })}
          {readOnlyValue !== undefined && <span className="mb-row__value">{readOnlyValue}</span>}
          {secret && (
            <span className="mb-row__secret">
              <span className="mb-row__value">
                <Icon name="lock" />
                {secret.set ? 'Set' : 'Not set'}
              </span>
              <Button size="sm" onClick={secret.onChange} aria-describedby={ids.label}>
                Change…
              </Button>
            </span>
          )}
          {was !== undefined && (
            <span className="mb-row__was">
              <span aria-hidden="true">Was: {was}</span>
              <span className="mb-visually-hidden" id={ids.was}>
                Changed from {was}
              </span>
            </span>
          )}
          {error && <FieldError id={ids.err}>{error}</FieldError>}
        </div>
      </div>
    </div>
  );
}
