import React, { useEffect, useRef, useState } from 'react';
import { clearIfUnchanged } from '../../app/composer';
import { api } from '../../bridge/api';
import { save } from '../../bridge/native';
import type { Log } from '../../bridge/types';
import { useLongOp } from '../../state/useLongOp';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { Checkbox } from '../../ui/Checkbox';
import { Field } from '../../ui/Field';
import { Panel } from '../../ui/Panel';
import { TextArea } from '../../ui/TextArea';
import { waitReason } from '../ActionStatus';
import './diagnostics.css';

/** Everything the session sent and received, and an input that only a raw session accepts. */
export function Console({
  radio,
  logs,
  clear,
  readOnly,
}: {
  radio: string;
  logs: Log[];
  clear: () => void;
  /** Why nothing can be sent, when that is so. */
  readOnly?: string;
}) {
  const op = useLongOp({ radio }),
    wait = waitReason(op);
  const [hex, setHex] = useState(false),
    [hexSend, setHexSend] = useState(false),
    [newline, setNewline] = useState(false),
    [text, setText] = useState(''),
    [result, setResult] = useState('');
  const view = useRef<HTMLPreElement>(null);
  const output = logs.map((l) => `${l.time} [${l.kind.toUpperCase()}] ${hex && l.hex ? l.hex : l.text}`).join('\n');
  useEffect(() => {
    if (view.current) view.current.scrollTop = view.current.scrollHeight;
  }, [output]);
  const exportLog = () => {
    setResult('');
    void op.start('Exporting the console log', async () =>
      setResult((await save('console', output)) ? 'The console log was exported.' : 'Nothing was exported.'),
    );
  };
  const send = () => {
    setResult('');
    void op.start('Sending from the console', async () => {
      await api('send', radio, { text: text + (newline ? (hexSend ? ' 0a' : '\n') : ''), hex: hexSend });
      setText(clearIfUnchanged(text));
    });
  };
  return (
    <Panel
      title="Raw console"
      actions={
        <>
          <Checkbox label="Hex view" checked={hex} onChange={setHex} />
          <Button size="sm" onClick={clear}>
            Clear view
          </Button>
          <Button size="sm" disabledReason={wait} onClick={exportLog}>
            Export log…
          </Button>
        </>
      }
    >
      <div className="feature-body">
        <pre ref={view} tabIndex={0} role="log" aria-label="Radio console" className="console__log">
          {output}
        </pre>
        {op.error && (
          <Banner variant="error" raised inline title="That did not work">
            {op.error}
          </Banner>
        )}
        <p role="status" className="feature-result">
          {result}
        </p>
        <form
          className="feature-form"
          onSubmit={(e) => {
            e.preventDefault();
            send();
          }}
        >
          <Field label="Input">
            {(link) => (
              <TextArea id={link.id} describedBy={link.describedBy} maxLength={4096} value={text} onChange={setText} />
            )}
          </Field>
          <div className="feature-actions">
            <Button type="submit" variant="primary" disabledReason={readOnly ?? wait}>
              Send
            </Button>
            <Checkbox label="Hex input" checked={hexSend} onChange={setHexSend} />
            <Checkbox label="Append LF" checked={newline} onChange={setNewline} />
          </div>
          {readOnly && <p className="feature-note">{readOnly}</p>}
        </form>
      </div>
    </Panel>
  );
}
