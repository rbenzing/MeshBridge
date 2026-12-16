/**
 * Visual class of a delivery status (internal/session/meshtastic_delivery.go, meshcore/acks.go, chat/store.go).
 * An implicit relay ACK or any other unconfirmed outcome must never look delivered; failures look like errors.
 */
export function deliveryClass(status: string) {
  if (/^routing failed|failed|rejected/.test(status)) return 'status-failed';
  if (
    /unconfirmed|uncertain|implicit|ambiguous|ACK timeout|not tracked|awaiting/.test(status) &&
    !/^mesh acknowledged after ACK timeout$/.test(status)
  )
    return 'status-unconfirmed';
  if (status === 'acknowledged by destination' || /^mesh acknowledged/.test(status)) return 'status-delivered';
  return 'status-neutral';
}
