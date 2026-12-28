import React, { useEffect, useRef, type ReactNode } from 'react';

/** The title of a step. It takes the focus, so that a screen reader and the keyboard go on from there. */
export function StepHeading({ title, children }: { title: string; children?: ReactNode }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus(), []);
  return (
    <div className="setup__heading">
      <h2 ref={heading} tabIndex={-1}>
        {title}
      </h2>
      {children && <p>{children}</p>}
    </div>
  );
}
