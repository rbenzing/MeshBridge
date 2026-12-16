// Minimal DOM helpers. Text is always set through text nodes, never HTML, so radio-supplied strings stay inert.
type Child = Node | string | number | null | undefined | false;
type Attrs = Record<string, string | number | boolean | ((e: Event) => void) | undefined>;

export function h<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs: Attrs = {},
  ...children: Child[]
): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === false) continue;
    if (typeof v === 'function') e.addEventListener(k.replace(/^on/, '').toLowerCase(), v as EventListener);
    else if (k === 'className') e.className = String(v);
    else if (v === true) e.setAttribute(k, '');
    else e.setAttribute(k, String(v));
  }
  for (const c of children)
    if (c !== null && c !== undefined && c !== false) e.append(c instanceof Node ? c : String(c));
  return e;
}
export const SVG = 'http://www.w3.org/2000/svg';
export function s<K extends keyof SVGElementTagNameMap>(
  tag: K,
  attrs: Record<string, string | number> = {},
  ...children: (Node | string)[]
): SVGElementTagNameMap[K] {
  const e = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
  for (const c of children) e.append(c);
  return e;
}
/** A visible label tied to its control by id (the control's accessible name is exactly the label text). */
export function labelled(text: string, control: HTMLElement): HTMLElement {
  if (!control.id) control.id = uid('obs-field');
  return h('span', { className: 'obs-field' }, h('label', { for: control.id }, text), control);
}
export function errorText(e: unknown) {
  return e instanceof Error ? e.message : String(e);
}
let seq = 0;
export const uid = (p: string) => `${p}-${++seq}`;
export function when(t?: number) {
  return t ? new Date(t * 1000).toLocaleString() : 'never';
}
