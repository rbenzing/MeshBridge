// Placement of floating layers (menus, listboxes, tooltips) next to their anchor, inside the viewport. Pure, so it is
// unit-tested with node --test; the components apply the result as computed geometry (style top/left).
export type Box = { top: number; left: number; width: number; height: number };
export type Align = 'start' | 'end' | 'center';
export const viewportMargin = 8;

/**
 * Below the anchor when it fits, otherwise above it when there is more room there; horizontally aligned to the
 * anchor's start, end or centre and kept at least 8 px inside the viewport.
 */
export function placeNear(
  anchor: Box,
  floating: { width: number; height: number },
  viewport: { width: number; height: number },
  align: Align = 'start',
  gap = 4,
): { top: number; left: number; side: 'below' | 'above' } {
  const below = viewport.height - (anchor.top + anchor.height) - gap - viewportMargin,
    above = anchor.top - gap - viewportMargin;
  const side = floating.height <= below || below >= above ? 'below' : 'above';
  let top = side === 'below' ? anchor.top + anchor.height + gap : anchor.top - gap - floating.height;
  top = Math.max(viewportMargin, Math.min(top, viewport.height - viewportMargin - floating.height));
  let left =
    align === 'start'
      ? anchor.left
      : align === 'end'
        ? anchor.left + anchor.width - floating.width
        : anchor.left + (anchor.width - floating.width) / 2;
  left = Math.max(viewportMargin, Math.min(left, viewport.width - viewportMargin - floating.width));
  return { top: Math.round(top), left: Math.round(left), side };
}

/** Placement at a pointer position (context menus): the same rules with a zero-size anchor. */
export function placeAtPoint(
  x: number,
  y: number,
  floating: { width: number; height: number },
  viewport: { width: number; height: number },
) {
  return placeNear({ top: y, left: x, width: 0, height: 0 }, floating, viewport, 'start', 0);
}
