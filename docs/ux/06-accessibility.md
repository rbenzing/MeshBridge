# 06 — Accessibility (WCAG 2.2 AA)

Target: **WCAG 2.2 level AA** for the desktop app, applied to a WebView2 application per WCAG2ICT (the "page" is a
view of the app). Accessibility is built into the components of [04](04-design-system.md); pages inherit it by
composing those components and must not bypass them.

Platforms to verify: Windows 11 with Narrator and NVDA, keyboard only, Windows contrast themes (forced colours),
display scaling 100/125/150/200 %, WebView zoom 50–200 %, reduced motion ("Animation effects" off).

## 1. Applicable success criteria and how the design meets them

| SC | Requirement | How MeshBridge meets it |
|---|---|---|
| 1.1.1 Non-text content | Text alternatives | Icons `aria-hidden` with adjacent text or `aria-label`; map and topology SVG have a summary `aria-label` and an equivalent table/list (node list, link table, sample table); status dots always paired with text |
| 1.3.1 Info and relationships | Structure in markup | Landmarks (`nav` Main and Breadcrumb, `main`, `footer` status bar, `aside` slide-out); one `h1` per page, `h2` per panel; labels bound with `for`/wrapping; fieldsets for radio groups; tables with `th scope` and captions; lists for nav and threads |
| 1.3.2 Meaningful sequence | DOM order = visual order | Settings rows: label, description, control, previous value, error in DOM order; footer after content |
| 1.3.3 Sensory characteristics | Not shape/colour/position only | Instructions name controls ("Select Review and apply"), never "the green button" |
| 1.3.4 Orientation | — | Not restricted |
| 1.3.5 Identify input purpose | `autocomplete` for personal data | Not applicable to most fields; passwords use `autocomplete="off"`/`"new-password"` as today |
| 1.4.1 Use of colour | Not colour alone | Delivery states have icons and text; dirty rows have a bar **and** "Was: …"; status dots differ in shape; links in text are underlined; invalid fields have an icon and message |
| 1.4.3 Contrast (minimum) | 4.5:1 text, 3:1 large | Measured table in [04 §2.3](04-design-system.md#23-measured-contrast-wcag-2x-relative-luminance); lowest text pair 4.60:1 (light tertiary on window) |
| 1.4.4 Resize text | 200 % without loss | `rem` sizing; WebView zoom stays enabled (`IsZoomControlEnabled: true` must be set once `options.Windows` is added, [07 §5.4](07-implementation-plan.md#54-window-theme-zoom-and-background)); layouts tested at 200 % |
| 1.4.5 Images of text | — | None used |
| 1.4.10 Reflow | 320 CSS px for content | At 400 % of the 800 px minimum window (200 CSS px) the app is outside scope; at 200 % of 1280 px (640 CSS px) all pages reflow to one column with the sidebar collapsed. Maps, tables, console and charts are 2-D content exempt from reflow but scroll inside their own region |
| 1.4.11 Non-text contrast | 3:1 UI boundaries, states, focus | Control borders 3.48–4.49:1; focus ring 5.06–9.89:1; switch-on, tab underline, primary button ≥ 5.25:1; danger button boundary 3.08:1 |
| 1.4.12 Text spacing | No loss with increased spacing | No fixed heights on text containers except controls (32 px with `min-height`, text can grow); tested with the text-spacing bookmarklet CSS |
| 1.4.13 Content on hover or focus | Dismissible, hoverable, persistent | Tooltips: Esc dismisses, hoverable, stay while hovered/focused; menus/popovers close only on Esc, outside click or selection |
| 2.1.1 Keyboard | Everything operable | Every action has a keyboard path; map markers are focusable buttons and the node list is the full alternative; context-menu actions also available as visible buttons or row menus |
| 2.1.2 No keyboard trap | — | Modal dialogs trap focus by design with Esc to leave; slide-outs and the map canvas do not trap |
| 2.1.4 Character key shortcuts | Single-key shortcuts must be remappable or off | All shortcuts use `Ctrl`/`F`-keys; none are single printable characters |
| 2.2.1 Timing adjustable | — | The restore preview expires after ~2 min (backend); the UI shows the remaining time and "Preview again" without losing the passphrase field content, so no data is lost on expiry |
| 2.2.2 Pause, stop, hide | Moving content | No auto-updating content moves focus; spinners stop under reduced motion; the console auto-scroll pauses when the user scrolls up and shows "Resume auto-scroll" |
| 2.3.1 Three flashes | — | No flashing |
| 2.4.1 Bypass blocks | Skip repeated content | "Skip to content" link; landmarks; `Ctrl+1…7` page shortcuts |
| 2.4.2 Page titled | — | Window title "MeshBridge"; each view has a unique `h1`; view changes announced ("Configuration, Radio tab, Base station") |
| 2.4.3 Focus order | Logical | Sidebar → breadcrumb → header → tabs → content → footer actions → status bar; slide-outs receive focus on open and return it on close |
| 2.4.4 Link purpose (in context) | — | Link texts are specific ("Open Messages", not "Click here") |
| 2.4.5 Multiple ways | — | Sidebar, command palette, settings search, contextual links |
| 2.4.6 Headings and labels | Descriptive | Plain-language labels from the field catalog; raw paths only as secondary text |
| 2.4.7 Focus visible | — | 2 px focus ring, 2 px offset on every focusable element; never removed |
| 2.4.11 Focus not obscured (minimum) | Focused element not hidden by sticky UI | Sticky footer and status bar: the content area reserves `scroll-padding-bottom` equal to their height; toasts never cover the focused element (they sit above the status bar at the right and move up when a slide-out footer is present) |
| 2.5.1 Pointer gestures | — | No path-based gestures required; map pan/zoom also via keyboard (arrow keys, +/−) and buttons |
| 2.5.2 Pointer cancellation | Activate on up-event | Native buttons; custom controls activate on `click` |
| 2.5.3 Label in name | Visible label in accessible name | Accessible names start with the visible label (badges append after) |
| 2.5.4 Motion actuation | — | Not used |
| 2.5.7 Dragging movements | Alternative to dragging | Map dragging has keyboard and button alternatives; no other drag interactions |
| 2.5.8 Target size (minimum) | 24×24 px | Controls 32 px; dense table actions 24 px; checkboxes have row-sized label targets; status bar buttons 24 px high |
| 3.1.1 Language of page | — | `<html lang="en">` |
| 3.1.2 Language of parts | — | Device-supplied names may be any language; not marked (unknown); acceptable under the SC's exception for proper names |
| 3.2.1 On focus / 3.2.2 On input | No unexpected context change | Selecting a value never applies it; changes need Review and apply. Exceptions stated in their descriptions: experience level, theme, notifications switch, radio switcher |
| 3.2.3 Consistent navigation / 3.2.4 Consistent identification | — | Same shell on every page; same component and verb for the same function |
| 3.2.6 Consistent help | Help in the same place | Help & support in the sidebar on every page; `F1` |
| 3.3.1 Error identification | Errors in text | Field errors under the field with icon and text; panel and page errors as banners |
| 3.3.2 Labels or instructions | — | Labels plus one-line descriptions; bounds in help ("1–7") |
| 3.3.3 Error suggestion | — | Messages say how to fix ("Use 1–39 bytes"; "Read the settings again before retrying") |
| 3.3.4 Error prevention (legal, financial, data) | Reversible, checked or confirmed | Applies to device writes and deletions: review dialog with old → new for every write, confirmation for transmit/delete, typed acknowledgement for irreversible device actions |
| 3.3.7 Redundant entry | — | Onboarding pre-fills values already read; the restore flow keeps the passphrase for the whole preview/apply sequence (memory only) |
| 3.3.8 Accessible authentication (minimum) | No cognitive function test | Remote node passwords and backup passphrases are ordinary password fields; paste is allowed; no CAPTCHA. The typed acknowledgement is a safety confirmation, not authentication, and the identifier is displayed next to the field |
| 4.1.2 Name, role, value | — | Native elements first; ARIA patterns per [04 §5](04-design-system.md#5-components) |
| 4.1.3 Status messages | Announced without focus | One polite and one assertive live region in the shell; components post messages to them (below) |

## 2. Live-region policy

Today every panel has its own `role=status` paragraph, which makes screen readers chatty and some messages are
re-rendered by polling. The new shell owns exactly two live regions:

| Region | Politeness | Used for | Rules |
|---|---|---|---|
| `#announce-polite` | `polite` | Navigation ("Configuration, Radio tab"), results ("Verified LoRa"), counts ("6 settings match"), new message when reading the thread, status bar changes | De-duplicated; at most one message per 1 s; polling never posts unless the text changes |
| `#announce-assertive` | `assertive` | Errors from a user action, unverified results, connection lost while applying, critical banners | Only for events caused by or affecting the current task |

Panels still render visible status text, but not as live regions. Inline field errors are linked with
`aria-describedby` and announced when Review opens with errors ("1 setting needs attention: Hop limit must be
1–7").

Test hooks: the existing tests read `p[role=status]` and `p.error[role=alert]` texts. The migration keeps
visible text equivalents with stable `data-testid` attributes ([07 §9](07-implementation-plan.md#9-test-migration-map)).

## 3. Per-component requirements

| Component | Must |
|---|---|
| Skip link | First Tab stop; visible on focus; moves focus to the content area (`main`) |
| Sidebar | `nav` with label; `aria-current="page"`; badge text in name; collapsed rail items keep names via `aria-label` and tooltips |
| Radio switcher | Button name includes radio and state; listbox keyboard per APG; state as text in options |
| Tabs | APG tabs with automatic activation; dirty marker in name |
| Settings row | Label `for` control; description and "Was" and errors in `aria-describedby`; dependency reason readable; read-only values as text |
| Switch | `role="switch"`, `aria-checked`; label is the row label |
| Select / combobox | Native select, or APG combobox with `aria-activedescendant` |
| Buttons | Disabled buttons that need a reason use `aria-disabled="true"` and stay focusable with the reason in `aria-describedby`; busy buttons `aria-busy` |
| Banner | Role by variant ([04 §5.8](04-design-system.md#58-banner-and-callout)); title text first |
| Dialog | `<dialog>` + `showModal()`; labelled and described; initial focus rules; Esc; focus return; destructive default is Cancel |
| Typed acknowledgement | The identifier to type is visible text, not only in a placeholder; mismatch hint after the field loses focus |
| Slide-out | `aside` labelled; focus to title on open, back on close; Esc closes |
| Table | Caption or `aria-label`; `th scope`; sortable headers with `aria-sort`; row actions with names that include the row ("Open Demo peer") |
| Conversation list | `listbox` with roving focus; unread count in option name |
| Message thread | `ol` with label; each message is one `li` whose accessible text reads sender, time, text, delivery state |
| Progress | `role="progressbar"` with `aria-valuetext` ("34 s of up to 160 s"); indeterminate bars omit `aria-valuenow` |
| Toast | Announced via shell regions; reachable with `F6`; not auto-dismissed if it contains an action or an error |
| Menu / context menu | APG menu; opens with right-click, `Shift+F10`, Menu key; every item exists elsewhere |
| Command palette | APG combobox + listbox in a modal dialog; groups labelled |
| Map | Map region labelled; markers are buttons named "<node>, last heard <time>, <freshness>"; keyboard pan/zoom; node list equivalent |
| Charts / topology | SVG `role="img"` with summary; data table equivalent (existing) |
| Console | `role="log"` with label (kept); auto-scroll pause; output not announced live (would flood) |
| Forced colours | Focus ring uses `Highlight`; borders `ButtonBorder`/`CanvasText`; status dots get a `CanvasText` outline; no information carried by background colour only |

## 4. Test method

### 4.1 Automated: axe-core 4.14.1

- Reuse the existing injection approach (`test/desktop_frontend_smoke.py` `run_axe`), but run it **always** in CI
  for the desktop UI (today it is skipped unless `AXE_CORE` is set; the workflow does not set it). The axe file
  is vendored for tests only under `test/vendor/axe-core-4.14.1/axe.min.js` with its MPL-2.0 licence, or fetched
  by the workflow with a pinned checksum — coordinator decision D8.
- Scan **every page and every tab** in both Standard and Advanced, in **dark and light**, at 1280×800, against
  the simulators: roughly 30 views × 2 themes. Also scan: open radio switcher, open menu, review dialog,
  typed-acknowledgement dialog, slide-out, command palette, onboarding steps 1–8.
- Fail on any violation of impact `serious` or `critical`; report `moderate`/`minor` and fail on new ones
  compared with a checked-in baseline (expected empty).
- Rules: default WCAG 2.0/2.1/2.2 A/AA tags (`wcag2a`, `wcag2aa`, `wcag21a`, `wcag21aa`, `wcag22aa`) plus
  `best-practice` reported but not failing.

### 4.2 Keyboard walk scripts (Playwright)

New file `test/desktop_keyboard_walk.py` drives the built React bundle with the existing test binding shim and
the real Go console host. Each script presses keys only (no mouse) and asserts focus targets by accessible name:

| Script | Steps and assertions |
|---|---|
| K1 Skip and landmarks | Tab once → "Skip to content" visible and focused; Enter → focus on the content area (`main`) of the current page |
| K2 Sidebar order | From the skip link, Tab through the radio switcher, each sidebar item in order, the level switch; assert names and `aria-current` |
| K3 Page shortcuts | `Ctrl+1…7` land on each visible workspace page; `Ctrl+,` on Settings; `F1` on Help |
| K4 Radio switcher | `Ctrl+Shift+O` opens; Down/Up/Home/End/type-ahead; Enter switches (breadcrumb text changes); Esc returns focus to the switcher button |
| K5 Tabs | Focus tablist; Right/Left/Home/End activate tabs; `Ctrl+Tab` cycles from inside a panel |
| K6 Edit and review | On Configuration › Radio (simulator): change Hop limit with keyboard, `Ctrl+S` opens review, focus is in the dialog, Tab order: table → acknowledgement → Cancel → Apply; Esc closes and focus returns to the footer button; dirty marker present |
| K7 Typed acknowledgement | Open a typed-ack dialog (0.8 or the strand-risk remote setting against the remote simulator): Apply disabled until the identifier is typed; Enter on an empty field does not apply |
| K8 Menus | Open a row menu with `Shift+F10`; arrow navigation; Esc closes and focus returns |
| K9 Command palette | `Ctrl+K`, type "hop", Down, Enter → Configuration › Radio with Hop limit focused and highlighted |
| K10 Messages | `Ctrl+N` → recipient combobox; select channel; type; Enter sends; delivery state text present in the new row |
| K11 Focus visibility | At every stop in K1–K10, assert the focused element has a computed outline width ≥ 2 px and is not covered by sticky footer/status bar (bounding-box check) |
| K12 No trap | From the map region, Tab leaves the canvas within 3 presses |

### 4.3 Visual and media checks

- Forced colours: run the axe and keyboard suites once with `page.emulate_media(forced_colors="active")` and
  capture screenshots for review.
- Reduced motion: `emulate_media(reduced_motion="reduce")`; assert computed transition durations are 0 s on the
  slide-out, dialog and disclosure, and that `document.getAnimations()` is empty after the view settles.
- Zoom: screenshots at device scale factor 1, 1.25, 1.5, 2 and page zoom 200 %; assert no horizontal scrollbar on
  the document at 640 px width except inside maps/tables/console.
- Text spacing: inject the WCAG 1.4.12 CSS and assert no text clipping (no element with `scrollHeight >
  clientHeight` among settings rows, buttons and banners).

### 4.4 Manual checks (each release candidate)

1. NVDA + WebView2: onboarding end to end; send a message and hear the delivery state; change a setting and hear
   the review and the verified result; switch radio.
2. Narrator: the same three journeys.
3. Windows contrast theme "Night sky" and "Desert": every page readable; focus visible.
4. Display scaling 150 % on a 1366×768 screen; 200 % zoom.
5. Keyboard only for a full session (no mouse).

Results are recorded as evidence by QA; this document does not claim them.
