import React from 'react';
import { Icon, type IconName } from './Icon';
import { deliveryClass } from '../bridge/delivery';
import './DeliveryState.css';

/**
 * Delivery state (04 §5.26): the backend label verbatim in its own text node, an icon (aria-hidden) and the colour of
 * the shared deliveryClass, whose class names the tests rely on. "queued" reads "In outbox: queued".
 */
export function DeliveryState({ status, outgoing }: { status: string; outgoing: boolean }) {
  const cls = deliveryClass(status);
  const icon: IconName | undefined =
    cls === 'status-delivered'
      ? 'circle-check'
      : cls === 'status-unconfirmed'
        ? 'circle-help'
        : cls === 'status-failed'
          ? 'circle-x'
          : status === 'queued'
            ? 'inbox'
            : outgoing
              ? 'clock'
              : undefined;
  return (
    <span className={`mb-delivery ${cls}`}>
      {icon && <Icon name={icon} />}
      {status === 'queued' && <span className="mb-delivery__prefix">In outbox: </span>}
      <span className="mb-delivery__label">{status}</span>
    </span>
  );
}
