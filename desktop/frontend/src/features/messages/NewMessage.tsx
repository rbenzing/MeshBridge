import React, { useEffect, useMemo, useRef, useState } from 'react';
import { parseNode } from '../../bridge/identity';
import type { Protocol } from '../../bridge/types';
import { Button } from '../../ui/Button';
import { Combobox } from '../../ui/Combobox';
import { Field } from '../../ui/Field';
import { TextField } from '../../ui/TextField';
import { broadcast, personConversation, recipients, type Names } from './conversations';

/** Whom to write to. Choosing somebody opens the conversation with them, where the text is written. */
export function NewMessage({
  names,
  protocol,
  onChoose,
}: {
  names: Names;
  protocol?: Protocol;
  onChoose: (conversation: string) => void;
}) {
  const options = useMemo(() => recipients(names), [names]),
    root = useRef<HTMLElement>(null);
  const [node, setNode] = useState(''),
    [error, setError] = useState('');
  useEffect(() => root.current?.querySelector<HTMLElement>('[role=combobox]')?.focus(), []);
  const useNode = () => {
    let id = 0;
    try {
      id = parseNode(node);
    } catch {
      // Not a number at all: refused below, like the two numbers that belong to nobody.
    }
    if (id === 0 || id === broadcast) setError('This is not a node ID. It has 8 digits and letters from a to f.');
    else onChoose(personConversation(id.toString(16).padStart(8, '0')));
  };
  return (
    <section ref={root} className="messages__pane mb-surface" aria-labelledby="messages-title">
      <header className="messages__head">
        <h2 id="messages-title">New message</h2>
      </header>
      <div className="messages__new">
        <Field label="To" description="Type a name to find somebody, or choose a channel to write to everyone on it.">
          {(link) => (
            <Combobox
              {...link}
              label="Recipients"
              placeholder="Name or channel"
              value=""
              options={options}
              onChange={(id) => id && onChoose(id)}
            />
          )}
        </Field>
        {protocol === 'meshtastic' && (
          <details>
            <summary>More options</summary>
            <Field
              label="Node ID"
              description="For somebody this radio has not heard yet. It looks like !87654321."
              error={error}
            >
              {(link) => (
                <TextField
                  {...link}
                  monospace
                  value={node}
                  onChange={(v) => {
                    setNode(v);
                    setError('');
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') useNode();
                  }}
                />
              )}
            </Field>
            <Button onClick={useNode}>Write to this node</Button>
          </details>
        )}
      </div>
    </section>
  );
}
