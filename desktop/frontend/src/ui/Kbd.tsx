import React from 'react';
import './Kbd.css';

/** A key or key combination ("Ctrl+K"); each key is its own <kbd>. */
export function Kbd({ keys }: { keys: string }) {
  const parts = keys.split('+');
  return (
    <kbd className="mb-kbd">
      {parts.map((k, i) => (
        <React.Fragment key={i}>
          {i > 0 && '+'}
          <kbd>{k}</kbd>
        </React.Fragment>
      ))}
    </kbd>
  );
}
