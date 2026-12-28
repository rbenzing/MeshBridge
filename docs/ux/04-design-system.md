# 04 — Design system specification (phase C)

The visual and interaction system for the MeshBridge desktop app. Engineers implement it as plain CSS custom
properties and React components in `desktop/frontend/src/ui/` ([07 §2](07-implementation-plan.md#2-module-architecture)).
No CSS framework, no component library, no web fonts, no icon package at runtime.

## 1. Direction

MeshBridge is an **operating tool**: people complete tasks (connect, read, reply, configure, verify) and need to
trust every state the screen shows. The reference points are Windows 11 Settings (structure, settings rows,
restraint) and professional developer tools such as VS Code and GitHub Desktop (density, status bar, command
palette, keyboard-first). The look is quiet and precise; colour is reserved for state and the one accent.

Rules that follow from this:

- **One accent (teal), used only for** primary actions, the current selection and links. Everything else is
  neutral. Semantic colours (success, warning, danger, info) appear only for state.
- **No decorative gradients, glows, glass, illustrations or hero sections.** Empty states use one icon and text.
- **Flat surfaces, one level of containment.** Panels sit on the window background; panels never contain cards.
  Groups inside a panel are separated by dividers and headings, not by boxes.
- **Small radii:** 4 px controls, 6 px panels and menus, 8 px dialogs. No pills except badges and switches.
- **Compact density:** 32 px controls, 56 px settings rows, 14 px body text. Dense tables use 32 px rows.
- **Headings are small:** page title 20 px, panel title 16 px. Hierarchy comes from weight and position.
- **Motion conveys state only**, 100–240 ms, and is removed under reduced motion.
- **System fonts.** Segoe UI Variable on Windows 11, Segoe UI on Windows 10.
- **Device text is data:** names and messages from radios are rendered as text, never as markup, and are
  truncated with an ellipsis plus a tooltip containing the full value.

## 2. Tokens

### 2.1 Token file

This is the complete token file (`desktop/frontend/src/styles/tokens.css`). Components reference only these
variables; no hex values appear elsewhere in component CSS (one exception: the MapLibre style supplied by a map
package).

```css
/* MeshBridge desktop design tokens. Dark is the default; [data-theme=light] on <html> selects light. */
:root{
 color-scheme:dark;
 /* Typography */
 --font-ui:"Segoe UI Variable Text","Segoe UI",system-ui,-apple-system,"Noto Sans",sans-serif;
 --font-mono:"Cascadia Mono","Cascadia Code",Consolas,"Liberation Mono",monospace;
 --text-xs:0.75rem;   /* 12px: captions, badges, status bar, table meta */
 --text-sm:0.8125rem; /* 13px: descriptions, help, table cells */
 --text-md:0.875rem;  /* 14px: body, controls, navigation */
 --text-lg:1rem;      /* 16px: panel and dialog titles */
 --text-xl:1.25rem;   /* 20px: page title */
 --text-2xl:1.5rem;   /* 24px: onboarding step title only */
 --leading-tight:1.25;--leading-normal:1.43;--leading-relaxed:1.55;
 --weight-regular:400;--weight-medium:500;--weight-semibold:600;
 /* Spacing: 4px grid */
 --space-0:0;--space-1:4px;--space-2:8px;--space-3:12px;--space-4:16px;--space-5:20px;--space-6:24px;--space-8:32px;--space-10:40px;
 /* Sizes */
 --control-h:32px;--control-h-sm:24px;--row-min-h:56px;--table-row-h:32px;--target-min:24px;
 --sidebar-w:208px;--sidebar-w-collapsed:48px;--statusbar-h:28px;--panel-max-w:960px;--slideout-w:440px;--dialog-w:520px;--dialog-w-wide:720px;
 /* Radii */
 --radius-sm:4px;--radius-md:6px;--radius-lg:8px;--radius-full:999px;
 /* Motion */
 --dur-fast:100ms;--dur-base:160ms;--dur-slow:240ms;
 --ease-standard:cubic-bezier(.2,0,0,1);--ease-exit:cubic-bezier(.4,0,1,1);
 /* Layers */
 --z-sticky:10;--z-slideout:30;--z-dialog:40;--z-toast:50;--z-menu:60;--z-tooltip:70;
 /* Colour roles: dark theme */
 --color-bg-sidebar:#141619;--color-bg-window:#191b1f;--color-bg-panel:#1f2226;--color-bg-raised:#272b30;
 --color-bg-hover:#2d3238;--color-bg-active:#343a41;--color-bg-selected:#203a36;
 --color-border-subtle:#30353c;--color-border-control:#7a838e;--color-border-strong:#4a525c;
 --color-text:#e8eaed;--color-text-secondary:#aab1ba;--color-text-tertiary:#8b939d;--color-text-disabled:#6b737c;
 --color-accent:#5ec8b0;--color-accent-hover:#74d4be;--color-accent-text:#6fd6be;--color-on-accent:#0c1a17;
 --color-focus:#8cc4ff;
 --color-success:#5fcf7a;--color-warning:#e2b341;--color-danger:#ff7b72;--color-info:#79b8ff;
 --color-success-bg:#17301f;--color-warning-bg:#33280f;--color-danger-bg:#3a1a19;--color-info-bg:#16263a;
 --color-danger-fill:#c9353b;--color-danger-fill-hover:#b52f35;--color-on-danger:#ffffff;
 --color-marker-stale:#8b939d;--color-on-marker-stale:#0c1a17;--color-marker-unknown:#4a525c;--color-on-marker-unknown:#e8eaed;
 --color-overlay:rgba(0,0,0,.55);
 --shadow-popover:0 4px 16px rgba(0,0,0,.45),0 0 0 1px var(--color-border-subtle);
 --shadow-dialog:0 12px 32px rgba(0,0,0,.55),0 0 0 1px var(--color-border-subtle);
}
:root[data-theme=light]{
 color-scheme:light;
 --color-bg-sidebar:#eceef1;--color-bg-window:#f6f7f9;--color-bg-panel:#ffffff;--color-bg-raised:#ffffff;
 --color-bg-hover:#e6e9ed;--color-bg-active:#dde1e6;--color-bg-selected:#d7efe9;
 --color-border-subtle:#d9dde2;--color-border-control:#7d858f;--color-border-strong:#b7bdc4;
 --color-text:#1a1d21;--color-text-secondary:#545b64;--color-text-tertiary:#6a717a;--color-text-disabled:#9aa1a9;
 --color-accent:#0b7a68;--color-accent-hover:#09695a;--color-accent-text:#0a6e5e;--color-on-accent:#ffffff;
 --color-focus:#0a5fd1;
 --color-success:#18762f;--color-warning:#8a5d00;--color-danger:#c4252e;--color-info:#0a5fd1;
 --color-success-bg:#e6f4ea;--color-warning-bg:#fbf1dc;--color-danger-bg:#fbe9ea;--color-info-bg:#e5effc;
 --color-danger-fill:#c4252e;--color-danger-fill-hover:#a91f27;--color-on-danger:#ffffff;
 --color-marker-stale:#6a717a;--color-on-marker-stale:#ffffff;--color-marker-unknown:#545b64;--color-on-marker-unknown:#ffffff;
 --color-overlay:rgba(16,20,24,.35);
 --shadow-popover:0 4px 16px rgba(16,20,24,.14),0 0 0 1px var(--color-border-subtle);
 --shadow-dialog:0 12px 32px rgba(16,20,24,.2),0 0 0 1px var(--color-border-subtle);
}
@media (prefers-reduced-motion:reduce){:root{--dur-fast:0ms;--dur-base:0ms;--dur-slow:0ms}}
@media (forced-colors:active){:root{--color-focus:Highlight;--color-border-control:ButtonBorder;--color-border-subtle:CanvasText}}
```

### 2.2 Theme selection

- Preference `theme` ∈ `system` (default) | `light` | `dark` ([07 §5.1](07-implementation-plan.md#51-preferences)).
- `system`: the shell sets `data-theme` from `matchMedia('(prefers-color-scheme: light)')` and listens for
  changes. WebView2 reports the Windows app mode; the Go side sets `options.Windows.Theme = windows.SystemDefault`
  so the title bar matches.
- Theme changes apply instantly without animation (no colour transitions on `:root`).
- The `<html>` element gets `data-theme` **before** first paint: `index.html` loads a small inline-free
  bootstrap script (`theme-boot.js`, same-origin, CSP-compatible) that reads the cached choice from
  `GetPreferences` when available and falls back to the media query.
- `color-scheme` makes native scrollbars, form popups and date pickers follow the theme.

### 2.3 Measured contrast (WCAG 2.x relative luminance)

All pairs used for text meet 4.5:1; all non-text UI boundaries and state indicators meet 3:1. Computed with the
WCAG formula from the token hex values; the rendered reference mock was also checked with axe-core 4.14.1
`color-contrast` (0 violations in both themes).

| Theme | Foreground → background | Ratio | Required | Use |
|---|---|---:|---:|---|
| Dark | text `#e8eaed` → window `#191b1f` | 14.31 | 4.5 | Body |
| Dark | text → panel `#1f2226` | 13.25 | 4.5 | Body in panels |
| Dark | text → sidebar `#141619` | 15.04 | 4.5 | Navigation |
| Dark | text → raised `#272b30` | 11.82 | 4.5 | Input values |
| Dark | text → hover `#2d3238` | 10.72 | 4.5 | Hovered rows |
| Dark | text → selected `#203a36` | 10.13 | 4.5 | Selected nav item / row |
| Dark | text-secondary `#aab1ba` → panel | 7.38 | 4.5 | Descriptions |
| Dark | text-secondary → hover | 5.97 | 4.5 | Descriptions on hover |
| Dark | text-tertiary `#8b939d` → panel | 5.14 | 4.5 | Placeholders, meta |
| Dark | border-control `#7a838e` → panel | 4.16 | 3.0 | Input/checkbox boundaries |
| Dark | border-control → raised | 3.71 | 3.0 | Boundary vs input fill |
| Dark | accent-text `#6fd6be` → panel | 9.15 | 4.5 | Links |
| Dark | on-accent `#0c1a17` → accent `#5ec8b0` | 8.82 | 4.5 | Primary button label |
| Dark | accent → panel | 7.88 | 3.0 | Primary button, switch on, tab underline |
| Dark | focus `#8cc4ff` → panel / window / sidebar | 8.71 / 9.41 / 9.89 | 3.0 | Focus ring |
| Dark | success `#5fcf7a` / warning `#e2b341` / danger `#ff7b72` / info `#79b8ff` → panel | 8.13 / 8.18 / 6.33 / 7.69 | 4.5 | State text, dots |
| Dark | success / warning / danger / info → own banner bg | 7.23 / 7.41 / 6.21 / 7.37 | 4.5 | Banner title/icon |
| Dark | text → success / warning / danger / info banner bg | 11.78 / 12.01 / 12.99 / 12.69 | 4.5 | Banner body |
| Dark | on-danger `#ffffff` → danger-fill `#c9353b` | 5.18 | 4.5 | Destructive button |
| Dark | danger-fill → panel | 3.08 | 3.0 | Destructive button boundary |
| Dark | on-marker-stale → marker-stale | 5.75 | 4.5 | Stale map marker label |
| Dark | on-marker-unknown → marker-unknown | 6.57 | 4.5 | Unknown map marker label |
| Light | text `#1a1d21` → window `#f6f7f9` | 15.78 | 4.5 | Body |
| Light | text → panel `#ffffff` | 16.91 | 4.5 | Body in panels |
| Light | text → sidebar `#eceef1` | 14.55 | 4.5 | Navigation |
| Light | text → hover `#e6e9ed` | 13.89 | 4.5 | Hovered rows |
| Light | text → selected `#d7efe9` | 14.02 | 4.5 | Selected nav item / row |
| Light | text-secondary `#545b64` → panel / sidebar / hover | 6.87 / 5.91 / 5.64 | 4.5 | Descriptions |
| Light | text-tertiary `#6a717a` → panel / window | 4.93 / 4.60 | 4.5 | Placeholders, meta |
| Light | border-control `#7d858f` → panel / window | 3.73 / 3.48 | 3.0 | Control boundaries |
| Light | accent-text `#0a6e5e` → panel / selected | 6.17 / 5.11 | 4.5 | Links, selected accent text |
| Light | on-accent `#ffffff` → accent `#0b7a68` | 5.25 | 4.5 | Primary button label |
| Light | accent → panel | 5.25 | 3.0 | Primary button, switch on, tab underline |
| Light | focus `#0a5fd1` → panel / window / sidebar | 5.88 / 5.49 / 5.06 | 3.0 | Focus ring |
| Light | success `#18762f` / warning `#8a5d00` / danger `#c4252e` / info `#0a5fd1` → panel | 5.72 / 5.76 / 5.75 / 5.88 | 4.5 | State text, dots |
| Light | success / warning / danger / info → own banner bg | 5.04 / 5.13 / 4.91 / 5.06 | 4.5 | Banner title/icon |
| Light | text → banner bgs | 14.45–15.07 | 4.5 | Banner body |
| Light | on-danger → danger-fill `#c4252e` | 5.75 | 4.5 | Destructive button |
| Light | on-marker-stale → marker-stale / on-marker-unknown → marker-unknown | 4.93 / 6.87 | 4.5 | Map marker labels |

Notes:

- `--color-border-subtle` and `--color-border-strong` are **decorative** dividers (2.0:1 and below). They never
  carry meaning on their own; controls use `--color-border-control`.
- Disabled text (`--color-text-disabled`) is exempt under 1.4.3 but every disabled control also has a reason
  ([§5.14](#514-button-set)).
- The focus ring sits 2 px **outside** the element, so it is measured against the surrounding surface, not against
  the accent fill of a primary button.

### 2.4 Type scale

| Token | Size / line height | Weight | Use |
|---|---|---|---|
| `--text-2xl` | 24 / 30 px | 600 | Onboarding step title (only) |
| `--text-xl` | 20 / 25 px | 600 | Page title |
| `--text-lg` | 16 / 22 px | 600 | Panel title, dialog title, slide-out title |
| `--text-md` | 14 / 20 px | 400; 500 for row labels; 600 for selected nav | Body, controls, navigation, setting labels |
| `--text-sm` | 13 / 18 px | 400 | Setting descriptions, help, table cells, banner body in dense areas |
| `--text-xs` | 12 / 16 px | 400; 600 for badges and group labels | Status bar, badges, captions, timestamps |
| `--font-mono` 13 px | 13 / 18 px | 400 | Node IDs, keys, console output, raw values, typed-acknowledgement phrase |

Ratio between steps is 1.07–1.25. Sizes are `rem` so WebView zoom scales them. No uppercase transforms; group
labels are sentence case.

### 2.5 Spacing and layout

- 4 px grid. Inside controls: 8 px horizontal padding. Between label and description: 2 px. Settings row padding:
  12 px vertical, 16 px horizontal. Between panels: 16 px. Page padding: 20 px top, 32 px sides (20 px below
  1024 px).
- Text panels max 960 px wide, left aligned (not centred); tables, maps, console and Messages use the full
  content width.
- Settings rows: two columns `minmax(0,1fr)` (label + description) and `minmax(200px, 280px)` (control,
  right-aligned). Below 720 px content width the control drops under the description.

### 2.6 Radii and elevation

| Token | Value | Use |
|---|---|---|
| `--radius-sm` | 4 px | Buttons, inputs, selects, tags, kbd |
| `--radius-md` | 6 px | Panels, banners, menus, popovers, nav items, toasts |
| `--radius-lg` | 8 px | Dialogs, slide-out (inner edge), command palette |
| `--radius-full` | — | Badges, status dots, switch track |

Elevation is expressed by **surface colour + border**, not shadow, except for floating layers: menus/popovers
(`--shadow-popover`), dialogs and the command palette (`--shadow-dialog`), slide-out (left border + popover
shadow). Panels have no shadow.

### 2.7 Motion

| Transition | Duration / easing | Reduced motion |
|---|---|---|
| Hover/active colour of controls | `--dur-fast` standard | none (instant) |
| Popover, menu, tooltip appear | `--dur-fast` opacity + 4 px translate | opacity only, 0 ms |
| Slide-out panel enter/exit | `--dur-slow` translateX / `--dur-base` exit | instant |
| Dialog enter | `--dur-base` opacity + scale .98→1 | instant |
| Toast enter/exit | `--dur-base` | instant |
| Disclosure expand | `--dur-base` height (via `grid-template-rows`) | instant |
| Indeterminate progress | 1.2 s loop | replaced by a static striped bar plus elapsed-seconds text |
| Search match highlight | background fades over 2 s | static highlight for 2 s |

No page-transition animation, no skeleton shimmer under reduced motion (static skeleton), no animated status dots
(a reconnecting dot uses the warning colour and the text "Reconnecting", not a pulse).

## 3. Iconography

- **Format:** inline SVG, 16×16 viewBox, 1.5 px stroke, `stroke="currentColor"`, round caps and joins, no fill
  (except status dots). Rendered at 16 px everywhere; 20 px only in empty states and onboarding.
- **Source:** vendor the needed subset of **Lucide** icon path data (ISC licence, compatible with GPL-3.0) into one
  TypeScript module `src/ui/icons.ts` as a `Record<IconName, string[]>` of path `d` strings, rendered by an
  `<Icon name>` component. Add the ISC notice to `third_party/` and Help › About. No npm package, no runtime fetch,
  no sprite file. Justification: consistent professional drawing without a dependency; ~45 icons ≈ 8 KB minified.
  The alternative (drawing the set by hand) is acceptable if the coordinator prefers no third-party code (D9).
- **Accessibility:** icons are `aria-hidden="true"`; meaning comes from adjacent text or the button's accessible
  name. Icon-only buttons have `aria-label` and a tooltip with the same text.
- **Required set** (Lucide name → use): `layout-grid` Overview · `message-square` Messages · `map` Nodes & map ·
  `sliders-horizontal` Configuration · `wrench` Maintenance · `radio-tower` Remote nodes · `activity` Diagnostics
  · `radio` Radios · `history` Activity · `settings` Settings · `circle-help` Help · `chevrons-up-down` switcher ·
  `chevron-right`/`chevron-down`/`chevron-left` disclosure and back · `search` · `x` close · `check` ·
  `circle-check` success/delivered · `triangle-alert` warning · `octagon-alert` critical · `circle-x`
  error/failed · `info` · `circle-help` unconfirmed · `clock` pending · `inbox` outbox · `plus` add · `trash-2`
  delete · `download` export · `upload` import · `copy` · `refresh-cw` refresh/read again · `ellipsis` more ·
  `bluetooth` · `usb` · `network` TCP · `cpu` simulator · `lock` secret · `eye`/`eye-off` reveal/hide · `power`
  shutdown · `rotate-ccw` reboot · `hard-drive-download` firmware · `shield` security · `key-round` keys ·
  `map-pin` position · `route` traceroute · `signal` SNR/RSSI · `battery` · `thermometer` sensors · `send` ·
  `panel-left` sidebar toggle · `command` palette · `keyboard` shortcuts · `file-text` report · `sun`/`moon`/
  `monitor` theme · `filter`.

## 4. Data visualisation colours

| Element | Token |
|---|---|
| Single telemetry series, confirmed topology link, recent map marker fill | `--color-accent` (marker label `--color-on-accent`) |
| Route path / unconfirmed hop link (dashed 6 4) | `--color-warning` |
| Stale marker (dashed border) | `--color-marker-stale` / `--color-on-marker-stale` |
| Unknown / never heard marker | `--color-marker-unknown` / `--color-on-marker-unknown` |
| Selected marker / node | 3 px `--color-focus` outline (not colour fill alone; also "Selected" in the list) |
| Axes, gridlines | `--color-border-strong`; tick labels `--color-text-secondary` |
| Gap in a series | break in the line plus "gap" row in the table (never interpolated) |

The observe module's hard-coded colours become `var(--obs-…, <current value>)` so the browser host keeps its
appearance and the desktop maps the variables to these tokens ([07 §2.3](07-implementation-plan.md#23-the-shared-observe-module)).

## 5. Components

Each component lists anatomy, variants, states, keyboard behaviour and the ARIA pattern. "Focus ring" always
means `outline: 2px solid var(--color-focus); outline-offset: 2px` on `:focus-visible`. All interactive targets
are at least 24×24 px; standard controls are 32 px high.

### 5.1 App shell

- **Anatomy:** `<div class="shell">` grid: sidebar (`<nav aria-label="Main">`), `<main id="content">` (breadcrumb,
  page header, tabs, page body, action footer), slide-out host, `<footer aria-label="Status">` status bar, toast
  region, dialog host, skip link.
- **Skip link:** first focusable element, visually hidden until focused: "Skip to content" → focuses the content area
  (`<main tabindex="-1">`).
- **Landmarks:** `nav` (Main), `nav` (Breadcrumb), `main`, `footer` (the status bar; contentinfo landmark,
  `aria-label="Status bar"`), `aside` for the slide-out with `aria-labelledby` its title.
- **Focus on navigation:** after a page or tab change, focus moves to the page `<h1>` (page change) or stays on
  the tab (tab change); the new title is announced by the live region "Configuration, Radio tab".
- **Document title:** "MeshBridge" (native title adds the unread count via `SetUnreadTitle`).

### 5.2 Sidebar and navigation item

- **Anatomy:** radio switcher; group label (`--text-xs` semibold, secondary colour); nav items (16 px icon, label,
  optional badge or dirty dot); flexible spacer; experience-level row; collapse toggle.
- **Nav item:** 32 px high, 8 px padding, radius 6. States: default (text), hover (`--color-bg-hover`), active
  pressed (`--color-bg-active`), current (`--color-bg-selected` fill, 3 px inset accent bar on the left,
  semibold), focus ring, disabled (not used: items are hidden, never disabled).
- **Badge:** unread count (neutral badge, max "99+"); dirty dot (warning colour, accessible name "unsaved
  changes"); job spinner icon when a job runs on that page.
- **Collapsed rail (48 px):** icons only, tooltip with label (and badge text) on hover/focus; group labels become
  8 px dividers; badges become 6 px dots at the icon's top-right; the switcher becomes a status dot button.
- **Keyboard:** items are links (`<a href="#<pageId>">`, click handled by the router; the hash is not a source
  of state) with `aria-current="page"` on the current one. Tab moves through items in order; `Ctrl+1…7` jump. No
  roving tabindex (the list is short).
- **ARIA:** `<nav aria-label="Main">` containing two `<ul>` lists each preceded by its group label; each list has
  `aria-labelledby` its group label. Current item `aria-current="page"`. Badge text is included in the accessible
  name ("Messages, 3 unread").

### 5.3 Radio switcher

- **Anatomy:** button (status dot, display name, second line, chevrons-up-down icon) → popover listbox (rows:
  status dot + text, name, session ID in secondary text, unread badge, unsaved marker) → separator → actions
  "Add radio…", "Manage radios".
- **States:** connected (success dot), synchronizing (info dot + "Synchronizing"), reconnecting (warning dot),
  disconnected (hollow dot, tertiary border), error (danger dot). The state word is always in text in the list
  and in the button's accessible name.
- **Keyboard:** Enter/Space/Down opens; focus goes to the current radio's option; Up/Down move; Home/End;
  type-ahead; Enter selects; Esc closes and returns focus to the button; Tab closes and moves on.
  `Ctrl+Shift+O` opens from anywhere.
- **ARIA:** button `aria-haspopup="listbox" aria-expanded`; popover `role="listbox" aria-label="Radios"`; options
  `role="option" aria-selected`; the action rows are a separate `role="group"` of buttons after the listbox (not
  options). Button name: "Radio: Base station, Meshtastic, connected. Switch radio".

### 5.4 Breadcrumb

- **Anatomy:** segments separated by "/" (`aria-hidden`), last segment is plain text with
  `aria-current="page"`; others are links.
- **ARIA:** `<nav aria-label="Breadcrumb"><ol>`.
- Truncates the radio name to 24 characters with a tooltip.

### 5.5 Page header

- **Anatomy:** title (`<h1>`, `--text-xl`), description (one line, secondary, `--text-md`), right-aligned page
  actions (search field, at most one primary page button, secondary buttons).
- The description is static per page ([03 §4](03-information-architecture.md#4-navigation-tree)); it is not
  a live region.

### 5.6 Tabs

- **Anatomy:** row of tab buttons on a 1 px bottom divider; active tab: text colour + semibold + 2 px accent
  underline inset 8 px; inactive: secondary text. Optional trailing dirty dot (warning) or count (search
  matches). Overflow: tabs that do not fit move into a "More" menu button at the end of the row.
- **States:** default, hover (text colour), focus ring, selected, with-dirty-marker, with-advanced-tag (in search
  results only).
- **Keyboard (ARIA APG tabs, manual activation is not needed: automatic activation):** Tab enters the tablist on
  the selected tab; Left/Right move and activate; Home/End; `Ctrl+Tab`/`Ctrl+Shift+Tab` from anywhere on the
  page.
- **ARIA:** `role="tablist" aria-label="<Page> sections"`, `role="tab" aria-selected aria-controls`, panels
  `role="tabpanel" aria-labelledby`. Inactive panels are **not rendered** unless they hold drafts; drafts live in
  the draft store, so unmounting loses nothing ([05 §3.3](05-modes-onboarding-config.md#33-drafts-and-dirty-tracking)).
  Dirty marker adds ", unsaved changes" to the tab name.

### 5.7 Status bar

- **Anatomy (28 px, `--text-xs`):** left: status dot + "Connected · synchronized" / "Reconnecting…" / "Not
  connected" / error title, for the selected radio; centre: save state ("All changes applied", "2 unsaved changes
  in Configuration", "Applying changes… 34 s", "1 change unverified"); right: jobs ("No tasks running" / spinner +
  "2 tasks running"), unread ("3 unread"), version.
- **Each item is a button** (24 px high target): left → connection slide-out; centre → the page with drafts or
  the unverified panel; jobs → Activity › Recent; unread → Messages; version → Help › About.
- **ARIA:** `<footer aria-label="Status bar">`; the centre and jobs texts are mirrored into the shell's polite
  live region, which announces only changes in text, at most once per 2 s (the buttons themselves are not live
  regions, so focusing them is not noisy).

### 5.8 Banner and callout

- **Anatomy:** 16 px icon, title (semibold), body (one or two sentences), optional action button(s) on the right,
  optional dismiss (only for info). Background `--color-*-bg`, 1 px border of the semantic colour at 40–45 %
  mix, radius 6.
- **Variants and their role:**

  | Variant | Icon | When | ARIA |
  |---|---|---|---|
  | Info | `info` | Neutral context: not connected, read-only sections | none (static) |
  | Success | `circle-check` | "Everything looks fine", verified result summaries | `role="status"` when it appears as a result |
  | Warning | `triangle-alert` | Impact before applying, unverified writes, stale data | `role="status"` when raised by an action |
  | Error | `circle-x` | Failed action, connection error | `role="alert"` when raised by an action |
  | Critical | `octagon-alert` | Data-loss or device-destructive context (factory reset, flash interrupted) | `role="alert"`; cannot be dismissed |

- Banners are **never hidden by the experience level** and never auto-dismiss. Inline callouts (same styles,
  12 px padding, no border) are used inside panels and dialogs.

### 5.9 Panel

- **Anatomy:** bordered container (`--color-bg-panel`, 1 px `--color-border-subtle`, radius 6): header (title
  `<h2>` 16 px, optional meta text right — e.g. "Read 14:02 · verified" — and panel actions: Refresh, overflow
  menu with "Reset panel to defaults" when supported), body (settings rows, table or content), optional footer
  disclosure ("Show N advanced settings").
- **States:** loading (skeleton rows), ready, unavailable (body replaced by an empty state with the reason),
  dirty (header meta shows "N unsaved"), applying (header meta shows progress; rows read-only), unverified
  (warning banner as the first body element), error.
- **ARIA:** `<section aria-labelledby="<h2 id>">`. Panels are never nested.

### 5.10 Settings row

- **Anatomy:** left column: label (`--text-md` medium) + optional tags ("Restarts radio", "Secret", "Read-only",
  "Advanced", "Customised") + an info button (ⓘ, §5.25a) that holds the description and the extended help, so the
  row stays one line; a dependency's disabled reason stays visible under the label (it explains why the control
  cannot be used, so it is never hidden behind the button); right column: control, right-aligned, with the previous value under it when dirty ("Was: Long Fast",
  `--text-xs` secondary) and validation message under it.
- **States:**

  | State | Visual | Text/ARIA |
  |---|---|---|
  | Default | — | label is the control's accessible name; description via `aria-describedby` |
  | Hover | none (controls have their own hover) | — |
  | Dirty | 3 px inset warning bar on the left; "Was: …" under the control | `aria-describedby` adds "Changed from …" |
  | Invalid | control border `--color-danger`, message with `circle-x` icon under the control | `aria-invalid="true"`, message in `aria-describedby`; announced via the panel's alert on Review |
  | Disabled by dependency | control disabled, description ends with the reason ("Available when GPS mode is Enabled.") | `aria-disabled` + reason in description |
  | Read-only | value as text (not a disabled input); "Read-only" tag | — |
  | Not supported | row hidden in Standard; in Advanced a single collapsed "N settings not editable in MeshBridge" group lists name, value and reason | — |
  | Secret | value shows "Set" / "Not set" with `lock` icon; "Change…" button opens the secret editor (password field) for this write only; "Reveal" (Advanced) re-reads with secrets | never copies to clipboard |
  | Search match | background highlight for 2 s and a left accent bar | — |
  | Highlighted after navigation | same as search match | focus moves to the control |
  | Customised (advanced value not at its known default) | "Customised" tag | text, not colour |

- **Dependency indicator:** a row that controls others shows "Affects: Smart position interval, Minimum distance"
  in its extended help; dependent rows show the reason when disabled. Dependencies come from the field catalog
  ([05 §1.5](05-modes-onboarding-config.md#15-field-catalog)).

### 5.11 Form controls

All controls: 32 px high, radius 4, 1 px `--color-border-control`, fill `--color-bg-raised`, text `--text-md`.
States: default, hover (border `--color-text-secondary`), focus (focus ring; border stays), invalid (border
danger), disabled (fill `--color-bg-panel`, text disabled, border subtle; always with a reason nearby), read-only
(rendered as text instead).

| Control | Specifics | ARIA / keyboard |
|---|---|---|
| Text field | Optional leading icon, trailing clear button (search only), byte counter for byte-limited fields ("12 / 31 bytes", turns danger above limit) | `<input>` with `<label for>`; counter in `aria-describedby` with polite updates only when crossing the limit |
| Number field | Right-aligned digits, unit suffix inside the field ("dBm", "s"), bounds shown in help text ("1–7"), no spinners; `inputmode="numeric"` | Up/Down step by 1 (Shift ×10) within bounds |
| Secret field | Password input with "Show" toggle (only for the value being typed, never for stored secrets), `autocomplete="off"`/`"new-password"` as today; cleared after submit | Toggle is a button with `aria-pressed` |
| Text area | Console composer only; monospace | — |
| Checkbox | 16 px box drawn with CSS on a native `<input type=checkbox>`, label to the right; whole row clickable (≥ 24 px) | native semantics |
| Radio group | Native radios, vertical list with descriptions | `role="radiogroup"` via `<fieldset><legend>` |
| Segmented control | 2–4 options inline (e.g. Theme: System/Light/Dark) | native radio group styled as segments |
| Byte-aware text | For names: counts UTF-8 bytes, not characters | — |

### 5.12 Select, switch and combobox

- **Select:** native `<select>` styled (chevron icon, 32 px). Used for ≤ 25 options. Options use plain labels;
  the raw enum name appears in the option text only in Advanced ("Long Fast (LONG_FAST)"). The current value,
  when not allowed by MeshBridge, is shown as "<label> (current; not allowed by MeshBridge)" exactly as today.
- **Switch:** for on/off settings that take effect on Apply (not instantly; the row becomes dirty). 36×20 track,
  12 px thumb; on: accent fill, on-accent thumb; off: raised fill, control border, secondary thumb; text label is
  the row label; state text "On/Off" is not rendered (the row description explains). `role="switch"
  aria-checked`; Space toggles. Switches in the sidebar (experience level) and Settings › General
  (notifications) apply immediately and say so in their description.
- **Combobox (recipient picker, node picker, radio session picker):** text input + listbox popup with filtering;
  ARIA APG combobox with listbox popup (`role="combobox" aria-expanded aria-controls aria-activedescendant`);
  Down opens; Enter selects; Esc closes then clears.

### 5.13 Dialog, confirmation and typed acknowledgement

All dialogs are in-app, rendered with the native `<dialog>` element opened by `showModal()` (focus trap and
inert background from the platform), width `--dialog-w` (520 px) or `--dialog-w-wide` (720 px), radius 8,
`--shadow-dialog`, overlay `--color-overlay`.

- **Anatomy:** title (`<h2>`, 16 px), body, footer with buttons right-aligned: secondary (Cancel) left of the
  primary/destructive action. The default (Enter) action of a destructive dialog is **Cancel**.
- **Keyboard:** focus on open goes to the first interactive element in the body, or to Cancel for confirmations;
  Tab cycles inside; Esc = Cancel (except while an action is running, then Esc does nothing and the dialog says
  so); focus returns to the invoking control on close.
- **ARIA:** `<dialog aria-labelledby aria-describedby>` (`aria-modal` implied by `showModal`).

Variants:

| Variant | Use | Content | Primary button |
|---|---|---|---|
| **Confirmation** | Tier 2 actions: transmit (release draft, flood advert, traceroute), delete local data, remove radio, remote setting change, include secrets | Title states the action ("Release this message to the radio?"); one-sentence consequence; facts list (radio, recipient, channel) | Action verb ("Release", "Delete record"); destructive actions use the danger button |
| **Review changes** | Tier 1: every configuration apply and restore section ([05 §3.5](05-modes-onboarding-config.md#35-review-and-apply)) | Wide dialog: per write unit a table Setting · Current · New; impact callouts from the server plan (restart, Bluetooth drop, network proof change, secrets included); acknowledgement checkbox when the plan restarts the radio ("I understand the radio will restart and reconnect"); count of restarts | "Apply N changes" (disabled until required acknowledgements are checked) |
| **Typed acknowledgement** | Tier 3: factory reset, node database reset, shut down, firmware flash, strand-risk remote settings | Critical banner with consequences and what cannot be undone; identification of the exact target (radio display name, session ID, node identifier); a text field "Type <identifier> to confirm" where the identifier is the Meshtastic node ID (`!xxxxxxxx`) or the first 8 hex digits of the MeshCore public key (or the remote node's), shown in monospace with a copy-free rendering (user must type it) | Danger button, enabled only when the typed value matches exactly (case-insensitive for hex) |

Rules: no dialog opens another dialog; a dialog never hides a running job's progress (progress shows in the dialog
until the job is backgrounded with "Continue in background"); confirmation texts must contain the facts the native
prompts contain today (the native smoke checks these strings, [07 §9](07-implementation-plan.md#9-test-migration-map)).

### 5.14 Button set

| Variant | Visual | Use |
|---|---|---|
| Primary | Accent fill, on-accent text | The one main action per region (Review and apply, Send, Connect, Next) |
| Secondary | Raised fill, control border, text colour | Other actions |
| Ghost | No fill/border, accent text | Low-emphasis actions in footers and toolbars (Discard, Cancel in toolbars) |
| Danger | Danger fill, on-danger text | Confirming destructive actions inside dialogs; never on a page surface |
| Danger-secondary | Secondary with danger text | "Factory reset…" entry points on pages (opens the dialog) |
| Icon button | 32×32 (24×24 in dense rows), icon only, tooltip + `aria-label` | Toolbar refresh, close, overflow |
| Split button | Primary + chevron menu | Send / Save to outbox instead; Announce: Nearby only / Whole mesh |

- Height 32 px (24 px "small" in table rows), padding 12 px, radius 4, `--weight-medium`. Labels are verbs in
  sentence case; an ellipsis "…" marks buttons that open a dialog or native file dialog.
- **States:** hover, active (darker fill), focus ring, disabled (opacity is not used: disabled colours plus a
  reason via tooltip and `aria-describedby`; a disabled button stays focusable with `aria-disabled="true"` so the
  reason can be read), busy (label kept, leading 16 px spinner, `aria-busy="true"`, not clickable).

### 5.15 Table and list

- **Table:** `<table>` with sticky header, 32 px rows, `--text-sm`, left-aligned text, right-aligned numbers with
  units in the header ("SNR (dB)"), sortable headers (button in `<th>` with `aria-sort`), row hover, selected row
  (`--color-bg-selected`, plus `aria-selected` on the row in selectable grids), row actions in the last column
  (icon buttons + overflow menu). Empty and loading rows use the components in §5.19.
- **Selection model:** single-select tables (Nodes, Sessions) use row click/Enter to open detail; the table is a
  plain table with a focusable "Open" button per row; no ARIA grid unless multi-cell keyboard navigation is
  needed (not needed in 1.0).
- **List (conversation list, node list in master-detail):** `<ul role="listbox">` with roving focus (Up/Down,
  Home/End, type-ahead), `aria-selected` on the current item, each option labelled with name + unread count.
- **Message thread:** `<ol aria-label="Messages with <conversation>">` of `<li>` (not a live region); new incoming
  messages are announced once by a separate polite live region ("New message from Demo peer") only when the
  thread has focus and the user is at the bottom.

### 5.16 Slide-out panel

- **Anatomy:** right-hand panel, `--slideout-w` (440 px; full content width below 1024 px), full height between
  header and status bar, title + close button, scrollable body, optional sticky footer actions.
- **Behaviour:** non-modal; the page stays interactive. Opening another slide-out replaces the current one (if
  it has drafts, they stay in the draft store and the tab dot shows). Esc closes when focus is inside it.
- **ARIA:** `<aside role="complementary" aria-labelledby>`; on open, focus moves to the title; on close, back to
  the invoking element.

### 5.17 Toast and notification

- **Toast:** bottom-right, max 3 stacked, 360 px wide, icon + one line + optional action ("Undo" is not offered
  for radio writes; "View" opens the result). Info/success auto-dismiss after 6 s (paused on hover/focus);
  warning/error toasts do not auto-dismiss. Every toast's content is also recorded in Activity › Recent, so a toast
  is never the only record.
- **ARIA:** container `role="region" aria-label="Notifications"`; success/info toasts are announced through the
  shell's polite status region; error toasts through the assertive region; toasts are focusable via `F6` cycling
  regions.
- **Native notifications:** unchanged backend behaviour (content-free count); no in-app duplicate.

### 5.18 Progress and job indicator

- **Determinate bar:** 4 px track (`--color-bg-active`), accent fill, label above ("Flashing… 412 / 1 024 KB")
  and percentage text; `role="progressbar" aria-valuenow/min/max aria-valuetext`.
- **Bounded wait (long routes without progress):** an indeterminate bar plus elapsed time and the bound:
  "Waiting for the radio to restart and reconnect… 34 s (up to 160 s)". This replaces the current `<progress>`
  filled by elapsed seconds, which suggested progress that does not exist.
- **Job indicator (status bar and sidebar):** spinner icon + count; the Activity › Recent entry shows label,
  radio, elapsed, cancel (only when the job is cancellable: BLE scan, 0.8 firmware stages that allow it).
- **Spinner:** 16 px ring, 0.8 s rotation; static under reduced motion with the text unchanged.

### 5.19 Empty, loading and error states

| State | Anatomy | Rules |
|---|---|---|
| Empty | 20 px icon, title (`--text-md` semibold), one sentence that teaches, one primary action | Never "No data". Example: "No offline map installed" + "Import a PMTiles package to see nodes on a map." + "Import map package…" |
| Loading (first load) | Skeleton rows matching the final layout (label bar + control bar), `--color-bg-active` blocks | Shown after 150 ms (no flash for fast reads); `aria-busy="true"` on the panel; static under reduced motion |
| Loading (refresh) | Existing content stays; panel meta shows "Reading…" with spinner | Never blank out data that is still valid |
| Error (panel) | Error banner inside the panel with the server message, "Try again" | Data from before the error stays visible with "Last read hh:mm" |
| Error (page) | Page-level error banner under the header | Only for failures that make the whole page unusable |
| Unavailable | Info empty state with the reason ("Requires companion protocol v9 or newer (this radio reports v7)") | No disabled controls shown for unavailable features |

### 5.20 Menu and context menu

- **Anatomy:** popover (`--shadow-popover`, radius 6, 4 px padding), items 28 px high with optional icon,
  label, shortcut hint right-aligned; separators; destructive items in danger text at the end, separated.
- **Keyboard (APG menu button / menu):** Enter/Space/Down opens on the first item; Up/Down, Home/End,
  type-ahead; Enter activates; Esc closes and returns focus; context menus open with right-click,
  `Shift+F10` or the Menu key at the focused element.
- **ARIA:** trigger `aria-haspopup="menu" aria-expanded`; `role="menu"`, `role="menuitem"`.

### 5.21 Command palette

- **Anatomy:** centred overlay 640 px wide at 15 % from the top, radius 8: search input with `command` icon,
  grouped results (Go to, Radios, Actions, Settings), each row: icon, label, location breadcrumb in secondary
  text, "Advanced" tag when applicable, shortcut hint; footer hints ("↑↓ to move · Enter to open · Esc to close").
- **Behaviour:** fuzzy match on label, aliases and raw identifiers (e.g. `hop_limit`), recent items first when the
  query is empty; max 50 results; disabled actions are listed with their reason and are not executable.
- **ARIA:** modal `<dialog>` containing an APG combobox (`role="combobox"`) controlling a `role="listbox"` with
  `role="group"` sections labelled by their headings; `aria-activedescendant` for the highlighted option.

### 5.22 Search field

- **Anatomy:** 32 px field, `search` icon, placeholder ("Search settings"), shortcut hint (`Ctrl+F`) as a
  `<kbd>` that hides while typing, clear button.
- **Behaviour:** filters as you type (150 ms debounce); result count announced politely ("6 settings match");
  Enter moves to the next match; Esc clears then blurs.
- **ARIA:** `<input type="search" aria-label="Search settings" aria-describedby="<count id>">` inside
  `role="search"`.

### 5.23 Badge, status dot and tag

- **Badge:** count pill, `--text-xs` semibold, 16 px high, neutral (`--color-bg-active`) or accent for "new".
- **Status dot:** 8 px circle; always paired with text (visible or in the accessible name). Shapes differ as well
  as colours: connected = filled, disconnected = hollow ring, error = filled with a 1 px window-coloured inner
  ring, reconnecting = half-filled.
- **Tag:** 1 px border, radius 4, `--text-xs` medium; semantic tags ("Restarts radio" warning, "Secret" neutral
  with lock icon, "Advanced" neutral, "Customised" neutral, "Read-only" neutral).

### 5.24 Disclosure ("Show advanced settings")

- **Anatomy:** full-width ghost row at the end of a panel: chevron icon, "Show N advanced settings", and when
  applicable " · M customised" (secondary text); expanded: "Hide advanced settings" and the rows appear inside the
  same panel under a 1 px divider with the group label "Advanced".
- **ARIA:** `<button aria-expanded aria-controls>`.
- **Rules:** see [05 §1.3](05-modes-onboarding-config.md#13-mechanisms) (never hides dirty, invalid or warning
  rows; expansion is not persisted).

### 5.25 Tooltip

- Appears after 500 ms hover or immediately on keyboard focus; dismissible with Esc (WCAG 1.4.13); hoverable;
  `role="tooltip"` referenced by `aria-describedby` (or used as the name for icon buttons via `aria-label` with
  identical text). Never contains interactive content or information unavailable elsewhere.

### 5.25a Info button (toggletip)

- Owner decision 2026-12-13: settings help moves out of the rows into an info button, to cut length and scrolling.
- A 24 px icon button (ⓘ, accessible name "About <label>") after the label. Click, Enter or Space toggles a popover
  (`--shadow-popover`, max 360 px wide) with the description and the extended help; it stays open until Esc, a
  second activation, or a click outside it, and its text can be selected. Focus stays on the button; the popover
  is a polite live region announced when it opens, and `aria-expanded` reflects its state.
- Unlike a tooltip it may contain links. It never holds the only copy of something needed to use the control:
  disabled reasons, validation errors, "Was: …" and impact tags stay in the row.

### 5.26 Delivery state indicator

Since 0.6.32 the desktop shows these labels in words (`deliveryText` in `bridge/delivery.ts`); icon, colour and class
still follow the backend label below. The browser host keeps the labels.

| Backend label (shown verbatim) | Icon | Colour token | Class kept for tests |
|---|---|---|---|
| "acknowledged by destination", "mesh acknowledged…" | `circle-check` | success | `status-delivered` |
| "relayed (implicit acknowledgment; delivery unconfirmed)", other unconfirmed/uncertain labels | `circle-help` | warning | `status-unconfirmed` |
| "routing failed: …", "failed", "rejected" | `circle-x` | danger | `status-failed` |
| "submitted to transport", "radio accepted; delivery unconfirmed", "received" | `clock` (outgoing) / none (incoming) | secondary text | `status-neutral` |
| "queued" | `inbox` | secondary text, "In outbox" prefix | `status-neutral` |

The classification stays in the shared `deliveryClass` function; the text node contains exactly the backend label
and the icon is `aria-hidden`.

### 5.27 Stepper (onboarding, add radio, firmware)

- **Anatomy:** left vertical step list (number, title, state: done ✓ / current / upcoming / blocked) at ≥ 1024 px,
  compact "Step 2 of 5 · Find your radio" line below; content area with step title (`--text-2xl` in onboarding,
  `--text-xl` elsewhere), body, footer: "Skip setup" (ghost, onboarding only), Back (secondary), Next/primary.
- **ARIA:** step list is `<ol aria-label="Setup steps">` with `aria-current="step"`; completed steps are buttons
  that return to that step (if allowed).

## 6. Writing style

- Sentence case everywhere. Verbs on buttons. No exclamation marks. No "please".
- Name things by what users recognise: "Modem preset" not `modem_preset`; "Restarts the radio" not "REBOOTS".
  The raw field path is shown as secondary text in Advanced and is searchable.
- Errors say what happened, why if known, and what to do: "The radio did not answer within 160 s. The change may
  or may not be applied. Read the settings again before retrying."
- Never claim success that was not verified: "Applied" is not used; "Verified" means a readback matched.
- Units are always shown: dBm, s, kHz, MHz, %, V.
- Device-supplied text is quoted only when ambiguity requires it.
