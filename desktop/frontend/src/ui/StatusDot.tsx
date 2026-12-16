import React from 'react';
import './StatusDot.css';

export type DotState = 'connected' | 'synchronizing' | 'reconnecting' | 'disconnected' | 'error';
const words: Record<DotState, string> = {
  connected: 'Connected',
  synchronizing: 'Synchronizing',
  reconnecting: 'Reconnecting',
  disconnected: 'Not connected',
  error: 'Error',
};

/**
 * Status dot (04 §5.23): shape as well as colour — filled (connected), half-filled (reconnecting), hollow ring
 * (disconnected), filled with an inner ring (error). Always paired with text: visible, or in the accessible name.
 */
export function StatusDot({
  state,
  label = words[state],
  showLabel = false,
}: {
  state: DotState;
  label?: string;
  showLabel?: boolean;
}) {
  return (
    <span className="mb-status-dot" data-state={state}>
      <span className="mb-status-dot__mark" aria-hidden="true" />
      <span className={showLabel ? 'mb-status-dot__label' : 'mb-visually-hidden'}>{label}</span>
    </span>
  );
}
