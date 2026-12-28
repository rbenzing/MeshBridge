import { useRef, useState } from 'react';
import { api } from '../../bridge/api';
import type { Profile, Radio } from '../../bridge/types';
import { dropDrafts, unsavedCount } from '../../state/drafts';
import { clearNotices } from '../../state/writes';
import { useLongOp } from '../../ui';
import { connectionOf, connectPlan, toSpec, type Connection } from './connection';

/**
 * Everything the Radios page does, one action at a time. `reload` reads the radios and saved connections again;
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
    [done, setDone] = useState('');
  // The backend forgets the automatic reconnect of a radio when it is disconnected; "Connect" must not lose it.
  const lastAuto = useRef<Record<string, boolean>>({});
  const run = (label: string, task: () => Promise<string>, ...questions: string[]) =>
    void op.start(
      label,
      async () => {
        setDone('');
        try {
          setDone(await task());
        } finally {
          await reload();
        }
      },
      ...questions,
    );
  const saveAs = (name: string, c: Connection) =>
    api('profiles/save', 'default', { name, spec: toSpec(c), auto: c.auto });
  const connectionOfRadio = (r: Radio) => connectionOf(r.spec, r.auto || !!lastAuto.current[r.id]);

  /** Connects `id`, adding it first when it is new; `onAdded` and `onConnected` report how far that came. */
  const connect = (
    id: string,
    c: Connection,
    options: { add?: boolean; save?: boolean; select?: boolean; onAdded?: () => void; onConnected?: () => void } = {},
  ) =>
    run(`Connecting ${id}`, async () => {
      if (options.add) {
        await api('radios/add', 'default', { id });
        options.onAdded?.();
      } else if (radios.find((r) => r.id === id)?.retrying) await api('disconnect', id, {}); // ends the old attempts
      lastAuto.current[id] = c.auto;
      await api('connect', id, { ...toSpec(c), auto: c.auto });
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
    connectionOfRadio,
    connect,
    connectSaved: (saved: Profile) => {
      const plan = connectPlan(saved, radios);
      if (plan === 'select') onSelect(saved.name);
      else connect(saved.name, connectionOf(saved.spec, saved.auto), { add: plan === 'add', select: true });
    },
    disconnect: (r: Radio) =>
      run(`Disconnecting ${r.id}`, async () => {
        lastAuto.current[r.id] = r.auto;
        await api('disconnect', r.id, {});
        return `${r.id} is disconnected.`;
      }),
    remove: (r: Radio) => {
      const unsaved = unsavedCount(r.id);
      run(
        `Removing ${r.id}`,
        async () => {
          await api('radios/remove', r.id, {});
          dropDrafts(r.id);
          clearNotices(r.id);
          delete lastAuto.current[r.id];
          return `${r.id} was removed.`;
        },
        `Remove the radio “${r.id}” from the list? Its message history is kept.` +
          (unsaved ? ` ${unsaved === 1 ? '1 unsaved change is' : `${unsaved} unsaved changes are`} lost.` : ''),
      );
    },
    save: (name: string, c: Connection, onSaved?: () => void) =>
      run(`Saving the connection ${name}`, async () => {
        await saveAs(name, c);
        onSaved?.();
        return `The connection ${name} is saved.`;
      }),
    deleteSaved: (name: string) =>
      run(
        `Deleting the connection ${name}`,
        async () => {
          await api('profiles/delete', 'default', { name });
          return `The saved connection ${name} was deleted.`;
        },
        `Delete the saved connection “${name}”? The radio itself stays in the list.`,
      ),
  };
}
export type RadioActions = ReturnType<typeof useRadioActions>;
