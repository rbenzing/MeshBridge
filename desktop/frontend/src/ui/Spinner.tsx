import React from 'react';
import './Spinner.css';

/** 16 px ring, 0.8 s rotation (04 §5.18); static under reduced motion. Decorative: the state is always in text. */
export function Spinner({ size = 16 }: { size?: 16 | 20 }) {
  return <span className="mb-spinner" data-size={size} aria-hidden="true" />;
}
