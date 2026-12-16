// After an awaited send, clear a composer only if it still holds the text that was sent. A reply can arrive (and the
// user can start the next message) before the send's own response returns; an unconditional clear would erase that.
export const clearIfUnchanged = (sent: string) => (current: string) => (current === sent ? '' : current);
