import React from 'react';

/** The original text of an error MeshBridge has no words for: there when someone needs it, out of the way until then. */
export function TechnicalDetails({ children }: { children: string }) {
  return (
    <details className="feature-details">
      <summary>Technical details</summary>
      <span className="feature-key">{children}</span>
    </details>
  );
}
