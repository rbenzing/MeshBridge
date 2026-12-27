import { contactRoles, type Contact } from '../../bridge/types.ts';

export const contactName = (c: Pick<Contact, 'name'>) => c.name || 'Unnamed';
/** "Repeater", "Room server"; an unknown role keeps its number. */
export const roleName = (role: number) => {
  const name = contactRoles[role] ?? `role ${role}`;
  return name === 'chat' ? 'Person' : name.charAt(0).toUpperCase() + name.slice(1);
};
/** How many repeaters an advert passed. The upper two bits of the firmware's length say how long each ID is. */
export const hopCount = (pathLen: number) => pathLen & 63;
/** The route of a contact's card; an empty key means this radio's own. */
export const cardRoute = (identity: string, key = '') =>
  `meshcore/contact/export?identity=${encodeURIComponent(identity)}&key=${encodeURIComponent(key)}`;
