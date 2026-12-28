import React from 'react';
import { Button, type ButtonVariant } from './Button';
import { Icon } from './Icon';
import { MenuList, useMenuButton, type MenuEntry } from './Menu';
import './SplitButton.css';

/**
 * Split button (04 §5.14): the main action plus a chevron menu of alternatives ("Send" / "Save to outbox instead").
 * The chevron is its own menu button named by `menuLabel`.
 */
export function SplitButton({
  label,
  onClick,
  items,
  menuLabel,
  variant = 'primary',
  disabledReason,
  busy,
}: {
  label: string;
  onClick: () => void;
  items: MenuEntry[];
  menuLabel: string;
  variant?: Extract<ButtonVariant, 'primary' | 'secondary'>;
  disabledReason?: string;
  busy?: boolean;
}) {
  const m = useMenuButton();
  const { ref, ...triggerProps } = m.props;
  return (
    <span className="mb-split-button" data-variant={variant} data-disabled={disabledReason !== undefined || undefined}>
      <Button variant={variant} onClick={onClick} disabledReason={disabledReason} busy={busy}>
        {label}
      </Button>
      <button ref={ref} type="button" className="mb-split-button__menu" {...triggerProps} aria-label={menuLabel}>
        <Icon name="chevron-down" />
      </button>
      {m.open && (
        <MenuList
          id={m.menuId}
          items={items}
          label={menuLabel}
          initial={m.open}
          onClose={m.close}
          anchor={m.trigger}
          align="end"
        />
      )}
    </span>
  );
}
