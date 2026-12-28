import React from 'react';
import type { RouteRecord } from '../../observe/contract';
import { routeText } from './observations';

/** Answers to traceroutes, the newest first. */
export function Routes({ routes, name }: { routes: RouteRecord[]; name: (id: string) => string }) {
  return (
    <ul className="feature-list" aria-label="Earlier traceroutes">
      {[...routes].reverse().map((r) => (
        <li key={r.observedAt}>
          <strong>{new Date(r.observedAt).toLocaleString()}</strong>
          <span>There: {routeText(r.route, name) || 'not reported'}</span>
          <span>Back: {routeText(r.back, name) || 'not reported'}</span>
        </li>
      ))}
    </ul>
  );
}
