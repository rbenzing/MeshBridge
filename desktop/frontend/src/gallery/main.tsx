// Development-only component gallery (docs/ux/07-implementation-plan.md §8.2). Built by `node build.mjs --gallery`
// into dist-gallery/; never imported by the app and never embedded in the Wails build.
// URL parameters: theme=system|light|dark (default system); only=<data-component> renders one section.
import React, { useState } from 'react';
import { createRoot } from 'react-dom/client';
import '../styles/tokens.css';
import '../styles/base.css';
import { applyTheme, isThemePreference, type ThemePreference } from '../app/theme';
import { Segmented } from '../ui/Segmented';
import * as demos from './demos';
import './gallery.css';

const sections = [
  demos.IconsDemo,
  demos.ButtonsDemo,
  demos.IconButtonsDemo,
  demos.SplitButtonDemo,
  demos.MenuDemo,
  demos.ContextMenuDemo,
  demos.TextFieldDemo,
  demos.NumberFieldDemo,
  demos.SecretFieldDemo,
  demos.TextAreaDemo,
  demos.CheckboxDemo,
  demos.RadioGroupDemo,
  demos.SegmentedDemo,
  demos.SelectDemo,
  demos.SwitchDemo,
  demos.ComboboxDemo,
  demos.SearchFieldDemo,
  demos.SettingsDemo,
  demos.PageHeaderDemo,
  demos.TabsDemo,
  demos.BreadcrumbDemo,
  demos.BannerDemo,
  demos.IndicatorsDemo,
  demos.TableDemo,
  demos.ListboxDemo,
  demos.DialogsDemo,
  demos.SlideOutDemo,
  demos.ToastDemo,
  demos.ProgressDemo,
  demos.TooltipDemo,
  demos.StepperDemo,
  demos.DeliveryDemo,
];
const names = [
  'icons',
  'button',
  'icon-button',
  'split-button',
  'menu',
  'context-menu',
  'text-field',
  'number-field',
  'secret-field',
  'text-area',
  'checkbox',
  'radio-group',
  'segmented',
  'select',
  'switch',
  'combobox',
  'search-field',
  'settings-row',
  'page-header',
  'tabs',
  'breadcrumb',
  'banner',
  'indicators',
  'table',
  'listbox',
  'dialogs',
  'slide-out',
  'toast',
  'progress',
  'tooltip',
  'stepper',
  'delivery-state',
];

const params = new URLSearchParams(location.search);
const requested = params.get('theme');
const only = params.get('only');

function Gallery() {
  const [theme, setTheme] = useState<ThemePreference>(isThemePreference(requested) ? requested : 'system');
  const shown = only ? sections.filter((_, i) => names[i] === only) : sections;
  return (
    <>
      <header className="gallery-header">
        <h1>MeshBridge component gallery</h1>
        <Segmented
          legend="Theme"
          hideLegend
          value={theme}
          onChange={(t) => {
            setTheme(t);
            applyTheme(t);
          }}
          options={[
            { value: 'system', label: 'System', icon: 'monitor' },
            { value: 'light', label: 'Light', icon: 'sun' },
            { value: 'dark', label: 'Dark', icon: 'moon' },
          ]}
        />
      </header>
      <main className="gallery">
        {shown.map((S, i) => (
          <S key={i} />
        ))}
      </main>
    </>
  );
}

applyTheme(isThemePreference(requested) ? requested : 'system');
const root = document.getElementById('root');
if (!root) throw Error('Missing gallery root');
createRoot(root).render(<Gallery />);
