import { api } from '../bridge/api.ts';

/** Answer of meshtastic/request-user (internal/session/userinfo.go). */
export type NameAnswer = { answered: boolean; hasKey: boolean; durationMs: number };

/** How long a request can take (session.TracerouteTimeout). */
export const nameRequestSeconds = 60;

/** What came of asking `name` for its name and key. */
export function nameAnswerText(name: string, a: NameAnswer): string {
  if (!a.answered)
    return `${name} has the name and key of this radio now, but did not send its own. Nodes answer the same radio only once in 12 hours, and asking again starts that time anew. They also send both by themselves, after a restart and every few hours.`;
  return a.hasKey
    ? `${name} sent its name and key. You can write to it now.`
    : `${name} answered, but without a key. Its firmware may be too old for private messages.`;
}

/** Sends the name and key of the radio `self` to `node` and asks for the same. Both are Meshtastic IDs (!xxxxxxxx). */
export const requestName = async (radio: string, self: string, node: string, name: string) =>
  nameAnswerText(
    name,
    await api<NameAnswer>('meshtastic/request-user', radio, { identity: self, node, confirm: true }),
  );
