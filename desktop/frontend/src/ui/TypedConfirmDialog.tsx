import React, { useId, useRef, useState } from 'react';
import { Dialog } from './Dialog';
import { Button } from './Button';
import { Banner } from './Banner';
import { TextField } from './TextField';
import { FieldError } from './Field';
import './TypedConfirmDialog.css';

/** Whether the typed text confirms the identifier: exact, or case-insensitive for hexadecimal identifiers. */
export function typedMatches(typed: string, identifier: string, hex: boolean) {
  return hex ? typed.trim().toLowerCase() === identifier.toLowerCase() : typed.trim() === identifier;
}

/**
 * Typed acknowledgement (04 §5.13, tier 3: factory reset, node database reset, shut down, firmware flash, strand-risk
 * remote settings). A critical banner states the consequences and what cannot be undone, the exact target is
 * identified, and the danger button is enabled only when the identifier (shown as visible text, not a placeholder,
 * and not selectable for copying) has been typed. A mismatch is explained after the field loses focus.
 */
export function TypedConfirmDialog({
  title,
  consequences,
  irreversible,
  target,
  identifier,
  hex = true,
  confirmLabel,
  busy = false,
  onConfirm,
  onCancel,
}: {
  title: string;
  consequences: string[];
  irreversible: string;
  target: [string, string][];
  identifier: string;
  hex?: boolean;
  confirmLabel: string;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const id = useId(),
    [typed, setTyped] = useState(''),
    [touched, setTouched] = useState(false),
    cancel = useRef<HTMLButtonElement>(null),
    field = useRef<HTMLInputElement>(null);
  const ok = typedMatches(typed, identifier, hex),
    mismatch = touched && typed !== '' && !ok;
  return (
    <Dialog
      title={title}
      onCancel={onCancel}
      busy={busy}
      initialFocus={field}
      footer={
        <>
          <Button ref={cancel} onClick={onCancel} disabledReason={busy ? 'The action is running.' : undefined}>
            Cancel
          </Button>
          <Button
            variant="danger"
            busy={busy}
            disabledReason={ok ? undefined : `Type ${identifier} to enable this action.`}
            onClick={onConfirm}
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      <Banner variant="critical" title="This cannot be undone">
        <p>{irreversible}</p>
        <ul>
          {consequences.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
      </Banner>
      <dl className="mb-facts">
        {target.map(([k, v]) => (
          <React.Fragment key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </React.Fragment>
        ))}
      </dl>
      {/* Enter never confirms: the destructive action needs the button (04 §5.13 default is Cancel). */}
      <form className="mb-typed-confirm" onSubmit={(e) => e.preventDefault()}>
        <label htmlFor={`${id}-input`} className="mb-typed-confirm__label">
          Type <span className="mb-typed-confirm__identifier">{identifier}</span> to confirm
        </label>
        <TextField
          ref={field}
          id={`${id}-input`}
          value={typed}
          onChange={(v) => {
            setTyped(v);
            if (touched && typedMatches(v, identifier, hex)) setTouched(false);
          }}
          onBlur={() => setTouched(true)}
          monospace
          autoComplete="off"
          spellCheck={false}
          invalid={mismatch}
          describedBy={mismatch ? `${id}-error` : undefined}
        />
        {mismatch && (
          <FieldError
            id={`${id}-error`}
          >{`The text does not match ${identifier}. Type it exactly as shown.`}</FieldError>
        )}
      </form>
    </Dialog>
  );
}
