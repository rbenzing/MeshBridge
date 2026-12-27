import React, { useEffect, useRef, useState } from 'react';
import { clearIfUnchanged } from '../../app/composer';
import { api } from '../../bridge/api';
import { save } from '../../bridge/native';
import type { Log } from '../../bridge/types';
import { Check, Field, Status, type Run } from '../../ui';

/** Everything the session sent and received, and an input that only a raw session accepts. */
export function Console({
  radio,
  logs,
  clear,
  enabled,
  run,
  busy,
}: {
  radio: string;
  logs: Log[];
  clear: () => void;
  enabled: boolean;
  run: Run;
  busy: boolean;
}) {
  const [hex, setHex] = useState(false),
    [hexSend, setHexSend] = useState(false),
    [newline, setNewline] = useState(false),
    [text, setText] = useState(''),
    [status, setStatus] = useState('');
  const ref = useRef<HTMLPreElement>(null);
  const output = logs.map((l) => `${l.time} [${l.kind.toUpperCase()}] ${hex && l.hex ? l.hex : l.text}`).join('\n');
  useEffect(() => {
    if (ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [output]);
  return (
    <section aria-labelledby="console-title">
      <h2 id="console-title">Raw console</h2>
      <div className="toolbar">
        <Check label="Hex view" value={hex} onChange={setHex} />
        <button onClick={clear}>Clear view</button>
        <button
          disabled={busy}
          onClick={() =>
            run(async () => {
              setStatus('');
              setStatus((await save('console', output)) ? 'Console log exported' : 'Export cancelled');
            })
          }
        >
          Export log
        </button>
      </div>
      <Status>{status}</Status>
      <pre ref={ref} tabIndex={0} role="log" aria-label="Radio console">
        {output}
      </pre>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const sent = text;
          run(async () => {
            await api('send', radio, { text: sent + (newline ? (hexSend ? ' 0a' : '\n') : ''), hex: hexSend });
            setText(clearIfUnchanged(sent));
          });
        }}
      >
        <Field label="Input">
          <textarea rows={3} maxLength={4096} value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <Check label="Hex input" value={hexSend} onChange={setHexSend} />
        <Check label="Append LF" value={newline} onChange={setNewline} />
        <button disabled={busy || !enabled}>Send</button>
      </form>
    </section>
  );
}
