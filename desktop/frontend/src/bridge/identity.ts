import type { Target } from './types.ts';

export { meshtasticId as nodeID } from '../observe/contract.ts';
export function parseNode(value: string) {
  const s = value.trim().replace(/^!|^0x/i, '');
  if (!/^[0-9a-f]{1,8}$/i.test(s)) throw Error('Invalid hexadecimal node ID');
  return parseInt(s, 16);
}
export function sameTarget(a: Target, b: Target) {
  return (
    !!a.identity &&
    a.protocol === b.protocol &&
    a.identity === b.identity &&
    a.kind === b.kind &&
    a.address === b.address &&
    !!a.network &&
    a.network === b.network
  );
}
