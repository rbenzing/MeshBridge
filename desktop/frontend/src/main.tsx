import React from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app/App';
import { loadPreferences } from './app/preferences';
import { applyTheme } from './app/theme';

/** Bootstrap: preferences first (theme), then the app. A preferences problem is shown, never fatal. */
async function start() {
  const root = document.getElementById('root');
  if (!root) throw Error('Missing desktop root');
  const { preferences, error } = await loadPreferences();
  applyTheme(preferences.theme ?? 'system');
  createRoot(root).render(<App startupError={error} />);
}
void start();
