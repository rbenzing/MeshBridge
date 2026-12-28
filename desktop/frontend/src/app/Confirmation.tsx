import React from 'react';
import { confirmationStore } from '../state/confirmation';
import { useStore } from '../state/store';
import { ConfirmDialog } from '../ui/ConfirmDialog';
import { TypedConfirmDialog } from '../ui/TypedConfirmDialog';

/** Shows the question that is open, if there is one (state/confirmation.ts). It is rendered once, beside the pages. */
export function Confirmation() {
  const open = useStore(confirmationStore, (o) => o);
  if (!open) return null;
  const { title, text, facts = [], confirm, destructive, typed } = open.question,
    answers = { onConfirm: () => open.answer(true), onCancel: () => open.answer(false) };
  // The key gives every question a dialog of its own, so nothing typed or focused is left from the one before.
  return typed ? (
    <TypedConfirmDialog
      key={title}
      title={title}
      warning={typed.warning}
      irreversible={text}
      consequences={typed.consequences}
      target={facts}
      identifier={typed.identifier}
      confirmLabel={confirm}
      {...answers}
    />
  ) : (
    <ConfirmDialog
      key={title}
      title={title}
      consequence={text}
      facts={facts}
      confirmLabel={confirm}
      destructive={destructive}
      {...answers}
    />
  );
}
