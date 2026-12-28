import { useEffect, useRef, useState } from 'react';
import { api } from '../../bridge/api';
import type { Profile, Radio } from '../../bridge/types';
import { dropDrafts, unsavedCount } from '../../state/drafts';
import { clearNotices } from '../../state/writes';
import type { Question } from '../../state/confirmation';
import { useLongOp } from '../../state/useLongOp';
import { connectionOf, connectPlan, toSpec, type Connection } from './connection';

/**
 * Everything that is done with radios and saved connections, one action at a time. `reload` reads both again;
 * `onSelect` makes a radio the selected one.
 */
export function useRadioActions({
  radios,
  reload,
  onSelect,
}: {
  radios: Radio[];
  reload: () => Promise<void>;
  onSelect: (id: string) => void;
}) {
  const op = useLongOp(),
    [done, setDone] = useState(''),
    [subject, setSubject] = useState('');
  // The backend forgets the automatic reconnect of a radio when it is disconnected; "Connect" must not lose it.
  const lastAuto = useRef<Record<string, boolean>>({});
  // A radio can connect by itself after a failed attempt; the error of that attempt is then out of date.
  const attempt = useRef(''),
    { error, setError } = op;
  const outdated = !!error && radios.some((r) => r.id === attempt.current && r.connected);
  useEffect(() => {
    if (outdated) setError('');
  }, [outdated, setError]);
  /** `about` is a radio, or a saved connection when `saved` is set. */
  const run = (
    { about, saved }: { about: string; saved?: boolean },
    label: string,
    task: () => Promise<string>,
    question?: Question,
  ) =>
    void op.start(
      { label, radio: saved ? undefined : about },
      async () => {
        setSubject(about);
        setDone('');
        try {
          setDone(await task());
        } finally {
          await reload();
        }
      },
      question,
    );
  const saveAs = (name: string, c: Connection) =>
    api('profiles/save', 'default', { name, spec: toSpec(c, name), auto: c.auto });
  const connectionOfRadio = (r: Radio) => connectionOf(r.spec, r.auto || !!lastAuto.current[r.id]);

  /** Connects `id`, adding it first when it is new; `onAdded` and `onConnected` report how far that came. */
  const connect = (
    id: string,
    c: Connection,
    options: { add?: boolean; save?: boolean; select?: boolean; onAdded?: () => void; onConnected?: () => void } = {},
  ) =>
    run({ about: id }, `Connecting ${id}`, async () => {
      if (options.add) {
        await api('radios/add', 'default', { id });
        options.onAdded?.();
      } else if (radios.some((r) => r.id === id && (r.connected || r.retrying))) await api('disconnect', id, {}); // ends the old connection or attempts
      lastAuto.current[id] = c.auto;
      attempt.current = id;
      await api('connect', id, { ...toSpec(c, id), auto: c.auto });
      attempt.current = '';
      if (options.select) {
        await reload(); // a radio can only be selected once it is in the list
        onSelect(id);
      }
      options.onConnected?.();
      if (options.save) await saveAs(id, c);
      return `${id} is connected.`;
    });

  return {
    op,
    done,
    /** The radio or saved connection the last action was about. */
    subject,
    connectionOfRadio,
    connect,
    connectSaved: (saved: Profile) => {
      const plan = connectPlan(saved, radios);
      if (plan === 'select') onSelect(saved.name);
      else connect(saved.name, connectionOf(saved.spec, saved.auto), { add: plan === 'add', select: true });
    },
    disconnect: (r: Radio) =>
      run({ about: r.id }, `Disconnecting ${r.id}`, async () => {
        lastAuto.current[r.id] = r.auto;
        await api('disconnect', r.id, {});
        return `${r.id} is disconnected.`;
      }),
    remove: (r: Radio) => {
      const unsaved = unsavedCount(r.id);
      run(
        { about: r.id },
        `Removing ${r.id}`,
        async () => {
          await api('radios/remove', r.id, {});
          dropDrafts(r.id);
          clearNotices(r.id);
          delete lastAuto.current[r.id];
          return `${r.id} was removed.`;
        },
        {
          title: `Remove ${r.id} from the list?`,
          text:
            'Its message history is kept.' +
            (unsaved ? ` ${unsaved === 1 ? '1 unsaved change is' : `${unsaved} unsaved changes are`} lost.` : ''),
          confirm: 'Remove radio',
          destructive: true,
        },
      );
    },
    save: (name: string, c: Connection, onSaved?: () => void) =>
      run({ about: name, saved: true }, `Saving the connection ${name}`, async () => {
        await saveAs(name, c);
        onSaved?.();
        return `The connection ${name} is saved.`;
      }),
    deleteSaved: (name: string) =>
      run(
        { about: name, saved: true },
        `Deleting the connection ${name}`,
        async () => {
          await api('profiles/delete', 'default', { name });
          return `The saved connection ${name} was deleted.`;
        },
        {
          title: `Delete the saved connection ${name}?`,
          text: 'The radio itself stays in the list.',
          confirm: 'Delete',
          destructive: true,
        },
      ),
  };
}
export type RadioActions = ReturnType<typeof useRadioActions>;
