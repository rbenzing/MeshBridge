// Questions before an action that sends by radio, deletes something or cannot be taken back (docs/ux/04 §5.13).
// `ask` can be called from anywhere; app/Confirmation.tsx shows the open question.
import { createStore } from './store.ts';

export type Question = {
  /** What is about to happen, as a question. */
  title: string;
  /** What it leads to. */
  text: string;
  /** Whom or what it is about: the radio, the recipient, the key. */
  facts?: [label: string, value: string][];
  /** The label of the button that goes on; "Cancel" is the other one. */
  confirm: string;
  /** It deletes something. */
  destructive?: boolean;
  /** For changes that can cut a node off: this text has to be typed before the button works. */
  typed?: { identifier: string; warning: string; consequences: string[] };
};
type Open = { question: Question; answer: (yes: boolean) => void };

export const confirmationStore = createStore<Open | undefined>(undefined);

/** Resolves true only when the person confirms. There is one question at a time: a newer one ends the older with No. */
export function ask(question: Question): Promise<boolean> {
  confirmationStore.get()?.answer(false);
  return new Promise((resolve) => {
    const open: Open = {
      question,
      answer: (yes) => {
        confirmationStore.set((now) => (now === open ? undefined : now));
        resolve(yes);
      },
    };
    confirmationStore.set(() => open);
  });
}

/** Ends `question` with No if it is still open, for example because the page that asked is gone. */
export function withdraw(question: Question) {
  const open = confirmationStore.get();
  if (open?.question === question) open.answer(false);
}
