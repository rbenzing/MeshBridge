import React, { useRef } from 'react';
import { Dialog } from './Dialog';
import { Button } from './Button';

/**
 * Confirmation (04 §5.13, tier 2: transmit, delete local data, remove radio, remote setting change, include secrets).
 * The title states the action, one sentence gives the consequence, the facts name radio, recipient or channel.
 * Focus starts on Cancel, so Enter cancels; the action is the danger button when it destroys data.
 */
export function ConfirmDialog({
  title,
  consequence,
  facts = [],
  confirmLabel,
  destructive = false,
  busy = false,
  onConfirm,
  onCancel,
}: {
  title: string;
  consequence: string;
  facts?: [string, string][];
  confirmLabel: string;
  destructive?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const cancel = useRef<HTMLButtonElement>(null);
  return (
    <Dialog
      title={title}
      description={<p>{consequence}</p>}
      onCancel={onCancel}
      busy={busy}
      initialFocus={cancel}
      footer={
        <>
          <Button ref={cancel} onClick={onCancel} disabledReason={busy ? 'The action is running.' : undefined}>
            Cancel
          </Button>
          <Button variant={destructive ? 'danger' : 'primary'} busy={busy} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      {facts.length > 0 && (
        <dl className="mb-facts">
          {facts.map(([k, v]) => (
            <React.Fragment key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </React.Fragment>
          ))}
        </dl>
      )}
    </Dialog>
  );
}
