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

const words: Record<string, string> = {
  received: '',
  queued: 'In outbox',
  dispatching: 'Sending…',
  submitting: 'Sending…',
  'submitted to transport': 'Sent to the radio',
  'submitted; delivery unconfirmed': 'Sent, delivery not confirmed',
  'radio accepted; delivery unconfirmed': 'Sent, delivery not confirmed',
  'radio accepted; ACK not tracked': 'Sent, delivery not confirmed',
  'radio accepted; awaiting ACK': 'Sent, waiting for confirmation',
  'ACK timeout; delivery unconfirmed': 'Sent, but nobody confirmed it',
  'ACK received; ambiguous message match': 'A confirmation came, but maybe for another message',
  'acknowledged by destination': 'Delivered',
  'mesh acknowledged': 'Delivered',
  'mesh acknowledged after ACK timeout': 'Delivered, confirmed late',
  'relayed (implicit acknowledgment; delivery unconfirmed)': 'Passed on by another radio, delivery not confirmed',
  'radio rejected': 'The radio refused it',
};
/** Routing.Error of the Meshtastic firmware (internal/protocol/meshtastic/meshpb). */
const routing: Record<string, string> = {
  NO_ROUTE: 'no way to the recipient was found',
  GOT_NAK: 'a radio on the way refused it',
  TIMEOUT: 'nobody answered in time',
  NO_INTERFACE: 'the radio cannot transmit',
  MAX_RETRANSMIT: 'nobody answered after several tries',
  NO_CHANNEL: 'the recipient does not have this channel',
  TOO_LARGE: 'the message is too long',
  NO_RESPONSE: 'the recipient did not answer',
  DUTY_CYCLE_LIMIT: 'the radio has used up its sending time for now',
  NOT_AUTHORIZED: 'the recipient did not allow it',
  PKI_FAILED: 'it could not be encrypted',
  // The firmware reacts to this one by sending its key to the recipient.
  PKI_UNKNOWN_PUBKEY: 'the recipient did not have the key of this radio. It is being sent, so try again in a moment',
  PKI_SEND_FAIL_PUBLIC_KEY: 'the key of the recipient is not known yet',
  RATE_LIMIT_EXCEEDED: 'too many messages in a short time',
};
/** The radio kept a private message back because it does not have the recipient's key; it can be asked for. */
export const needsRecipientKey = (status: string) => status === 'routing failed: PKI_SEND_FAIL_PUBLIC_KEY';
/** A delivery status in words, never better than it is: only a confirmed delivery reads "Delivered". */
export function deliveryText(status: string): string {
  if (status in words) return words[status];
  const failure = /^routing failed: (.*)$/.exec(status)?.[1];
  if (failure !== undefined) return `Not delivered: ${routing[failure] ?? failure}`;
  if (/^send (failed|outcome) (or )?uncertain/.test(status)) return 'Maybe not sent. Check before you send it again';
  return status;
}
