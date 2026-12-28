import React from 'react';
import { Icon, type IconName } from './Icon';
import { deliveryClass, deliveryText } from '../bridge/delivery';
import './DeliveryState.css';

/**
 * Delivery state (04 §5.26): the state in words, an icon (aria-hidden) and the colour of the shared deliveryClass, whose
 * class names the tests rely on. An incoming message has no state worth showing.
 */
export function DeliveryState({ status, outgoing }: { status: string; outgoing: boolean }) {
  const cls = deliveryClass(status),
    text = deliveryText(status);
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
  if (!text) return null;
  return (
    <span className={`mb-delivery ${cls}`}>
      {icon && <Icon name={icon} />}
      <span>{text}</span>
    </span>
  );
}
