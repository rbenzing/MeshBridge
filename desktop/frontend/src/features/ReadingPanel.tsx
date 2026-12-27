import React, { type ReactNode } from 'react';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { Panel } from '../ui/Panel';
import type { useReading } from './useReading';
import './features.css';

/** "Read 14:02" */
export const readAt = (at: Date) => `Read ${at.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`;

/** A panel for one reading (useReading): when it was made, a Refresh button and what went wrong. */
export function ReadingPanel<T>({
  title,
  reading,
  actions,
  children,
}: {
  title: string;
  reading: ReturnType<typeof useReading<T>>;
  actions?: ReactNode;
  children: (value: T) => ReactNode;
}) {
  const { value, at, error, loading, refresh } = reading;
  return (
    <Panel
      title={title}
      loading={loading && value === undefined}
      meta={at && readAt(at)}
      actions={
        <>
          {actions}
          <Button
            size="sm"
            icon="refresh-cw"
            busy={loading}
            aria-label={`Refresh ${title}`}
            onClick={() => void refresh()}
          >
            Refresh
          </Button>
        </>
      }
    >
      {error && (
        <Banner variant="error" inline title="This could not be read">
          {error}
        </Banner>
      )}
      {value !== undefined && <div className="feature-body">{children(value)}</div>}
    </Panel>
  );
}
