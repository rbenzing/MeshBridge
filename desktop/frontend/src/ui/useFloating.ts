import { useLayoutEffect, useEffect, useRef, type RefObject } from 'react';
import { placeNear, placeAtPoint, type Align } from './placement';
import './floating.css';

/**
 * Shows `floating` in the top layer (HTML popover, manual mode) while `open`, positioned next to `anchor` or at a
 * pointer position, and repositioned on scroll and resize. The top layer keeps menus and tooltips above dialogs and
 * slide-outs without z-index or portals; Esc and outside clicks are handled by each component (APG focus rules).
 */
export function useFloating(
  open: boolean,
  anchor: RefObject<HTMLElement | null>,
  floating: RefObject<HTMLElement | null>,
  { align = 'start', point, gap = 4 }: { align?: Align; point?: { x: number; y: number }; gap?: number } = {},
) {
  useLayoutEffect(() => {
    const el = floating.current;
    if (!open || !el) return;
    if (!el.hasAttribute('popover')) el.setAttribute('popover', 'manual');
    if (!el.matches(':popover-open')) el.showPopover();
    const update = () => {
      const size = { width: el.offsetWidth, height: el.offsetHeight },
        viewport = { width: innerWidth, height: innerHeight };
      const a = anchor.current?.getBoundingClientRect();
      const p = point
        ? placeAtPoint(point.x, point.y, size, viewport)
        : a
          ? placeNear(a, size, viewport, align, gap)
          : undefined;
      if (!p) return;
      el.style.top = `${p.top}px`;
      el.style.left = `${p.left}px`;
      el.dataset.side = p.side;
    };
    update();
    addEventListener('resize', update);
    addEventListener('scroll', update, true);
    return () => {
      removeEventListener('resize', update);
      removeEventListener('scroll', update, true);
      if (el.matches(':popover-open')) el.hidePopover();
    };
  }, [open, anchor, floating, align, point?.x, point?.y, gap]);
}

/** Calls `onOutside` for a pointer press outside every given element while `active`. */
export function useOutsidePress(active: boolean, refs: RefObject<HTMLElement | null>[], onOutside: () => void) {
  const latest = useRef({ refs, onOutside });
  latest.current = { refs, onOutside };
  useEffect(() => {
    if (!active) return;
    const handler = (e: PointerEvent) => {
      const { refs, onOutside } = latest.current;
      if (!refs.some((r) => r.current?.contains(e.target as Node))) onOutside();
    };
    document.addEventListener('pointerdown', handler, true);
    return () => document.removeEventListener('pointerdown', handler, true);
  }, [active]);
}
