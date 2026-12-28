import React, { useLayoutEffect, useRef } from 'react';

/** Shows a drawing of observe/draw.ts, made again when `make` changes. */
export function Drawing({ make, className }: { make: () => SVGSVGElement; className: string }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const started = performance.now(),
      e = ref.current!;
    e.replaceChildren(make());
    e.dataset.renderMs = (performance.now() - started).toFixed(1); // read by the smoke tests
  }, [make]);
  return <div ref={ref} className={className} />;
}
