/**
 * Type-ahead for lists and menus (ARIA APG): characters typed within 500 ms form one search string. A single
 * character, or the same character repeated, moves to the next matching item after the current one; a longer string
 * may stay on the current item. Returns the index to focus, or -1 when nothing matches.
 */
export function createTypeahead(now: () => number = Date.now) {
  let buffer = '',
    at = 0;
  return (key: string, labels: string[], current: number): number => {
    const t = now();
    buffer = (t - at > 500 ? '' : buffer) + key.toLowerCase();
    at = t;
    const repeated = [...buffer].every((c) => c === buffer[0]),
      search = repeated ? buffer[0] : buffer;
    const start = repeated ? current + 1 : Math.max(current, 0);
    for (let i = 0; i < labels.length; i++) {
      const j = (start + i) % labels.length;
      if (labels[j].toLowerCase().startsWith(search)) return j;
    }
    return -1;
  };
}
/** True for a key that should feed type-ahead (one printable character, no Ctrl/Alt/Meta). */
export const isTypeaheadKey = (e: { key: string; ctrlKey: boolean; altKey: boolean; metaKey: boolean }) =>
  e.key.length === 1 && e.key !== ' ' && !e.ctrlKey && !e.altKey && !e.metaKey;
