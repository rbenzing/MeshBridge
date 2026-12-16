import React, { useId, type ReactNode } from 'react';
import { Icon } from './Icon';
import './Field.css';

/** What a control needs to be named and described by its surrounding label (stacked field or settings row). */
export type ControlLink = { id: string; describedBy?: string; invalid: boolean };

/**
 * Stacked label / description / control / message layout for controls outside settings rows (04 §5.11), in DOM
 * order (06 §1.3.2). The control is rendered by `children` with the ids that bind it.
 */
export function Field({
  label,
  description,
  error,
  disabledReason,
  children,
}: {
  label: string;
  description?: string;
  error?: string;
  disabledReason?: string;
  children: (link: ControlLink) => ReactNode;
}) {
  const id = useId(),
    descId = `${id}-d`,
    errId = `${id}-e`;
  const describe =
    [description || disabledReason ? descId : '', error ? errId : ''].filter(Boolean).join(' ') || undefined;
  return (
    <div className="mb-field">
      <label className="mb-field__label" htmlFor={id}>
        {label}
      </label>
      {(description || disabledReason) && (
        <p className="mb-field__description" id={descId}>
          {[description, disabledReason].filter(Boolean).join(' ')}
        </p>
      )}
      {children({ id, describedBy: describe, invalid: !!error })}
      {error && <FieldError id={errId}>{error}</FieldError>}
    </div>
  );
}

/** Validation message under a control: icon and text, never colour alone (06 §1.4.1). */
export function FieldError({ id, children }: { id: string; children: ReactNode }) {
  return (
    <p className="mb-field__error" id={id}>
      <Icon name="circle-x" />
      <span>{children}</span>
    </p>
  );
}
