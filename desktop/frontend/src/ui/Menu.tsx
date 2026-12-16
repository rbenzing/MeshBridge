import React, {
  useCallback,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactElement,
  type RefObject,
} from 'react';
import { Icon, type IconName } from './Icon';
import { Button } from './Button';
import { IconButton } from './IconButton';
import { useFloating, useOutsidePress } from './useFloating';
import { createTypeahead, isTypeaheadKey } from './typeahead';
import './Menu.css';

export type MenuAction = {
  id: string;
  label: string;
  icon?: IconName;
  shortcut?: string;
  onSelect: () => void;
  destructive?: boolean;
  /** Shown and announced; the item stays focusable but cannot run. */
  disabledReason?: string;
};
export type MenuEntry = MenuAction | { separator: true; id: string };
const isAction = (e: MenuEntry): e is MenuAction => !('separator' in e);

/**
 * The popup of a menu button, split button or context menu (04 §5.20, ARIA APG menu): roving focus, Up/Down wrap,
 * Home/End, type-ahead, Enter/Space run the item, Esc closes and returns focus, Tab closes.
 */
export function MenuList({
  id,
  items,
  label,
  labelledBy,
  initial,
  onClose,
  anchor,
  point,
  align = 'start',
}: {
  id?: string;
  items: MenuEntry[];
  label?: string;
  labelledBy?: string;
  initial: 'first' | 'last';
  onClose: (returnFocus: boolean) => void;
  anchor?: RefObject<HTMLElement | null>;
  point?: { x: number; y: number };
  align?: 'start' | 'end';
}) {
  const ref = useRef<HTMLDivElement>(null),
    fallback = useRef<HTMLElement | null>(null);
  const actions = useMemo(() => items.filter(isAction), [items]);
  const [active, setActive] = useState(initial === 'first' ? 0 : actions.length - 1);
  const typeahead = useMemo(() => createTypeahead(), []);
  useFloating(true, anchor ?? fallback, ref, { align, point });
  useOutsidePress(true, [ref, ...(anchor ? [anchor] : [])], () => onClose(false));
  useLayoutEffect(() => {
    ref.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.focus();
  }, [active]);
  const run = (a: MenuAction) => {
    if (a.disabledReason !== undefined) return;
    onClose(true);
    a.onSelect();
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    const n = actions.length;
    let next = -1;
    if (e.key === 'ArrowDown') next = (active + 1) % n;
    else if (e.key === 'ArrowUp') next = (active - 1 + n) % n;
    else if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = n - 1;
    else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose(true);
      return;
    } else if (e.key === 'Tab') {
      onClose(false);
      return;
    } else if (isTypeaheadKey(e)) {
      next = typeahead(
        e.key,
        actions.map((a) => a.label),
        active,
      );
      if (next < 0) return;
    } else return;
    e.preventDefault();
    setActive(next);
  };
  let index = -1;
  return (
    <div
      ref={ref}
      id={id}
      role="menu"
      aria-label={label}
      aria-labelledby={labelledBy}
      className="mb-menu mb-floating"
      onKeyDown={onKeyDown}
    >
      {items.map((entry) => {
        if (!isAction(entry)) return <div key={entry.id} role="separator" className="mb-menu__separator" />;
        const i = ++index,
          reason = entry.disabledReason;
        return (
          <button
            key={entry.id}
            type="button"
            role="menuitem"
            tabIndex={i === active ? 0 : -1}
            data-index={i}
            className="mb-menu__item"
            data-destructive={entry.destructive || undefined}
            aria-disabled={reason !== undefined || undefined}
            onClick={() => run(entry)}
            onMouseMove={() => {
              if (i !== active) setActive(i);
            }}
          >
            <span className="mb-menu__icon">{entry.icon && <Icon name={entry.icon} />}</span>
            <span className="mb-menu__text">
              <span className="mb-menu__label">{entry.label}</span>
              {reason !== undefined && <span className="mb-menu__reason">{reason}</span>}
            </span>
            {entry.shortcut && (
              <span className="mb-menu__shortcut" aria-hidden="true">
                {entry.shortcut}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

export type MenuTriggerProps = {
  ref: RefObject<HTMLButtonElement>;
  id: string;
  'aria-haspopup': 'menu';
  'aria-expanded': boolean;
  'aria-controls'?: string;
  onClick: () => void;
  onKeyDown: (e: React.KeyboardEvent) => void;
};

/** Menu-button state: Enter/Space/Down open on the first item, Up on the last; closing returns focus to the trigger. */
export function useMenuButton() {
  const trigger = useRef<HTMLButtonElement>(null),
    id = useId(),
    menuId = useId();
  const [open, setOpen] = useState<false | 'first' | 'last'>(false);
  const close = useCallback((returnFocus: boolean) => {
    setOpen(false);
    if (returnFocus) trigger.current?.focus();
  }, []);
  const props: MenuTriggerProps = {
    ref: trigger,
    id,
    'aria-haspopup': 'menu',
    'aria-expanded': !!open,
    'aria-controls': open ? menuId : undefined,
    onClick: () => setOpen((o) => (o ? false : 'first')),
    onKeyDown: (e) => {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        setOpen(e.key === 'ArrowUp' ? 'last' : 'first');
      }
    },
  };
  return { open, close, props, trigger, id, menuId };
}

/** Menu button with an icon trigger (overflow "More") or a text trigger with a chevron. */
export function Menu({
  items,
  label,
  icon,
  text,
  align = 'start',
  variant = 'secondary',
}: {
  items: MenuEntry[];
  label: string;
  icon?: IconName;
  text?: string;
  align?: 'start' | 'end';
  variant?: 'secondary' | 'ghost';
}) {
  const m = useMenuButton();
  const { ref, ...triggerProps } = m.props;
  const trigger: ReactElement = text ? (
    <Button ref={ref} {...triggerProps} variant={variant} icon={icon}>
      {
        <>
          {text}
          <Icon name="chevron-down" />
        </>
      }
    </Button>
  ) : (
    <IconButton ref={ref} {...triggerProps} icon={icon ?? 'ellipsis'} label={label} />
  );
  return (
    <span className="mb-menu-button">
      {trigger}
      {m.open && (
        <MenuList
          id={m.menuId}
          items={items}
          labelledBy={text ? m.id : undefined}
          label={text ? undefined : label}
          initial={m.open}
          onClose={m.close}
          anchor={m.trigger}
          align={align}
        />
      )}
    </span>
  );
}
