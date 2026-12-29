# Changelog

## 0.6.43: Messages stay where you are reading
- **Fix, jump back to the newest message:** if you scrolled up in a conversation at the moment the list was updated, it could jump back to the end. It was rare, and more likely on a busy computer.
- **Tests:** a message that arrives before the browser has reported the scrolling does not move the reader.
- **Gates:** none changed.

## 0.6.42: The browser interface shows what you chose last
- **Fix, wrong reading or track in the browser interface:** if you chose another reading, node or track while the one before was still loading, the slower answer could replace the one you wanted. The chart named the reading it showed, but that was not the one you had chosen. The Windows app was not affected.
- **Fix, a new traceroute missing in the topology:** the result was reported before it was stored, so the topology could miss it until the next refresh.
- **Tests:** an outdated answer that arrives late, for readings and for tracks; a traceroute is stored when its result is reported. The tests for pauses in the readings no longer depend on how fast the computer is; that stopped the first release build of 0.6.41. The test for deleting the history waits for its own deletion, not for the message of the one before.
- **Gates:** none changed.

## 0.6.41: A Bluetooth search cannot crash the app
- **Fix, crash while a Bluetooth search ends:** MeshBridge could close without a message when a search was stopped, or its time was up, at the moment Windows ended it as well. It is most likely when the computer has no Bluetooth or it is switched off. The check of the Bluetooth adapter in the diagnostics uses the same search. Earlier versions with Bluetooth are affected too.
- **Fix, "Stop searching" without effect:** if Windows does not answer, the search now ends after 5 seconds with a message, and you can search again. Before, it could stay on "Searching" until a restart.
- **Cause:** the Bluetooth library frees its search object while a request to stop may still use it. MeshBridge now runs the search itself (`internal/transport/ble_watcher_windows.go`); connections still use the library. `docs/BLE.md` has the details.
- **Tests:** a search that hangs, fails or is stopped at any moment. `TestLiveScanStopsAtAnyMoment` crashed the old code in every run and runs on Windows for every push.
- **CI:** when the test of the Windows app fails, the reason is shown on the page of the run.
- **Release:** 0.6.40 was not released, because this crash stopped its build. This version contains its changes.
- **Gates:** none changed.

## 0.6.40: Maps with streets, and the final check of the redesign (UX redesign S9)
- **Maps show streets:** a map made from Protomaps data is now drawn as a street map: water, parks, buildings, borders, and roads by their importance, each with an outline. Until now a motorway and a footpath were the same thin line. Your maps need no new import. Other map files look as before. There are still no place names, because MeshBridge ships no fonts for maps.
- **Tracks and areas of uncertainty** on the map are purple with a white edge, so they stand out from roads, water and parks. The copyright note on the map is readable in the dark theme.
- **Keyboard:** the bar at the bottom of the Configuration no longer hides the setting that has the focus. A "Skip to content" link is the first stop of the Tab key. Esc closes a side panel from the page behind it too, and Tab stays inside a panel that fills the window.
- **High contrast in Windows:** the current page, remote node and module are marked with the selection colours of the system. Before, nothing marked them.
- **Small windows and 200 % zoom:** Remote nodes no longer scrolls sideways at 800 × 600. At 200 % zoom, messages, maps, channels, modules and remote nodes put their parts below each other instead of squeezing them.
- **Tests:** `test/desktop_matrix.py` finds every page and tab by itself and checks it in four window sizes, both themes, high contrast, with wider text spacing and with the keyboard. It found the defects above. It runs for every pull request, with the tests of the components and of the map views, which ran only by hand before.
- **CI and releases use Node 24** instead of 22.
- **Documents:** `desktop/PARITY.md` is ordered by the pages of the app.
- **Gates:** none changed.

## 0.6.39: Questions inside the app (UX redesign S8)
- **No more Windows message boxes before an action:** sending, deleting and changing a radio ask in a dialog of the app, in its theme. It says what happens in one sentence and lists the radio, the node or the old and new value. Cancel is selected, so Enter and Escape change nothing.
- **Remote settings that can cut a node off** need the first eight characters of its key typed, so they cannot be confirmed by habit.
- **Quitting with unfinished work** still asks in a Windows dialog.
- **Problems that belong to no page** (settings that could not be read, a choice that was not saved) appear as a banner with a plain title. The original error text is under "Technical details", and the banner goes away when the same thing works again.
- **Raw console** uses the same fields, buttons and messages as the other pages. Its errors appear beside it.
- **Code:** the old interface files (`ui.tsx`, `api.ts`, `style.css`) and the binding `Confirm` are gone; `main.tsx` only starts the app. `state/confirmation.ts` holds the question, `state/useLongOp.ts` the action behind it.
- **Tests:** 278 frontend tests. The browser suites and the native smoke answer the questions with their buttons, with Yes and No. A Go test about secrets failed now and then because a random device ID contained its test PIN by chance; it no longer does. The script for the Windows file dialogs works with the redesigned pages again.
- **Gates:** none changed.

## 0.6.38: Several offline maps as one
- **All maps together:** with more than one offline map, the map shows them as one. A coarse map of the country is visible when zoomed out; a detailed map of your area takes over at the zoom where the coarse one has no more detail. Any single map can still be chosen.
- **Smaller map files:** one large detailed file is no longer needed. A map of the lower 48 states up to zoom 9 and one of Florida up to zoom 14 take about 775 MB together, instead of 3 GB. `docs/MAPS-TOPOLOGY.md` has the commands.
- **Fix, first view:** a map cut out of a larger one opened on the whole world. It now opens on its own area.
- **Code:** `GET maps/style/{ids}` takes several map IDs separated by commas (`internal/maps/style.go`); both front ends take their choices from `observe/maps.ts`.
- **Tests:** 274 frontend tests; Go tests of the order, the zoom levels and the covered areas; the browser suites of both front ends show two maps as one and one of them alone. Checked by eye with the two files above.
- **Gates:** none changed.

## 0.6.37: Guided setup (UX redesign S7)
- **The first start guides you to a connected radio:** choose USB, Bluetooth, network or the simulator, find the radio, set its region and name, done. "Try the simulator" is one click. "Skip setup" ends it, and the sidebar leads away from it at any time.
- **"Add radio" uses the same steps** instead of a form at the side. The connection is saved for next time unless you switch that off.
- **The settings step offers what a new radio needs:** region (never guessed) and name for Meshtastic; name, location sharing and clock for MeshCore. They go through the same review as on the Configuration page, and the last step shows what the radio confirmed. Without a region it says that the radio cannot send yet.
- **Run it again** from Help ("Set up your radio") or the search ("Run setup again"). If you already have a saved connection, it does not open by itself.
- **Fix, several changes that restart a Meshtastic radio:** the second one was always refused with "A setting in this section changed on the radio", because its values had been read before the first restart. MeshBridge now reads the section again and writes only if it still holds what you reviewed. The refused change was not written.
- **Fix, simulator without a name:** it came back from a restart as a different radio, so no change that restarts it could be confirmed. It now takes the name of the radio in the list.
- **Window title:** the automated Windows test no longer opens a window titled "NATIVE SMOKE"; it uses the normal title and ignores clicks and keys, so that using it by mistake cannot fail the test. The released app never had that text.
- **Code:** `features/setup`; reviewing and applying changes moved from the Configuration page to `config/useReview.tsx`, which both use.
- **Tests:** 269 frontend tests. The browser suite covers the first start and the setup for both firmwares, with accessibility scans in both themes; the native smoke adds its radios through the setup. Tested with simulators, not with a radio.
- **Gates:** none changed.

## 0.6.36: Request a node's name and key
- **"Request name and key"** in the details of a Meshtastic node, and below a private message that was not sent because the key of the recipient is missing. It sends the name and key of your radio to that node and asks for the same. Before, only waiting for hours or restarting a radio helped.
- **It says what came of it, usually within seconds:** the key arrived, the node has your key but did not send its own, or it was not reached. Meshtastic nodes answer the same radio only once in 12 hours.
- **Clearer text** when the recipient did not have the key of your radio: the radio sends it by itself, so trying again is enough.
- **Tested with two real radios** (Heltec V3, Meshtastic 2.7.26, both on USB at once): channel and private messages in both directions, delivery confirmations, traceroutes, and this request: both confirmed it, and after a restart one also answered with its name and key.
- **Fix, changes that restart a Meshtastic radio:** over USB, MeshBridge could report a restart as not confirmed although the radio was back within seconds. From 12 seconds after the command it closed every new connection before the radio could answer. This affects the restart command and every setting that restarts the radio. Found on a real radio; the fix is tested with real timings in the simulator, not yet on a radio.
- **Fix, connecting a saved connection:** now and then the app stayed on the radio shown before instead of switching to the new one.
- **Fix, local web interface:** about 1 in 50 requests to remove a radio lost its answer when the program that asked closes the connection after each request, as scripts do. The radio was removed all the same. The desktop app was not affected.
- **Code:** traceroute and this request share one way to ask a node over the mesh (`internal/session/mesh_request.go`). The simulator refuses private messages to unknown nodes, as the firmware does.
- **Gates:** none changed.

## 0.6.35: Activity, Settings and Help (UX redesign S6)
- **Activity** lists what MeshBridge has done since it was started, on every radio: when, what, how it ended and how long it took. Filter it by radio or by result. A change the radio did not confirm is called "Not confirmed", never "Failed". The list is empty again after a restart.
- **Settings** (Ctrl+,): the theme, the page MeshBridge opens with, and notifications about new messages. The notifications button on the Radios page moved here.
- **Maps & data** moved from Nodes & map to Settings: offline maps, how long observations are kept, and deleting everything a radio heard. What is stored about one node is deleted from its details.
- **Help** (F1): first steps, what to try when something does not work, all keyboard shortcuts, and the version and licence.
- **No raw error texts in the list of jobs** in the status bar any more; "All activity" leads to the entry, which keeps them under "Technical details".
- **MeshBridge has its own icon:** a bridge whose towers form an M. It is on the program file, in the title bar and the taskbar, and beside the name in the sidebar. The README shows it too, with screenshots of the app.
- **Small windows:** the sidebar shows every page without scrolling, down to 800×600.
- **Code:** `features/activity`, `features/settings` and `features/help`. No backend behaviour changed.
- **Tests:** 256 frontend tests. The browser suites cover the three pages with accessibility scans in both themes; the native smoke uses the settings, the help and the moved maps. A Go test that could look at the conversations before the simulator's last answer had arrived now waits for it.
- **Not yet:** the switch between Standard and Advanced, running the setup again, and the audit log. Tested with simulators, not with a radio.
- **Gates:** none changed.

## 0.6.34: Overview page (UX redesign S6)
- **The first page shows how your radio is doing:** connection, name and ID, battery, nodes heard and unread messages in one row, with Connect or Disconnect and "Send message" above it. MeshBridge opens on it, "Open" in the list of radios leads to it, and it is the first page in the sidebar.
- **What needs a look is listed, with a button that leads there:** a failed connection, no region, a change that was written but not verified, a wrong clock (MeshCore), an offline map that cannot be used, a notification Windows did not show, new contacts, and messages waiting in the outbox. "Everything looks fine" only appears when every check was made.
- **Key settings and latest messages** are on the same page. A click opens the setting or the conversation. When the radio is away, the values read last stay and say when they were read.
- **The settings search moved** to the top right of the Configuration page, level with the title, so the tabs start higher.
- **Before the first connection** the page offers "Connect a radio" and your saved connections.
- **Keyboard:** Ctrl+1 is the Overview now, so the other pages moved by one: Ctrl+2 Messages to Ctrl+7 Diagnostics.
- **Fix:** the error of a failed connection attempt stayed on the Radios page after the radio had connected by itself.
- **Code:** `features/overview`, with its rules in a tested module. It changes nothing on the radio and adds no backend route.
- **Tests:** 251 frontend tests. The browser suite covers the page on both firmwares and the raw console, with accessibility scans in both themes; the native smoke opens it. The browser suite now passes errors on as plain text, like the desktop app does.
- **Not yet:** the Activity, Settings and Help pages. Tested with simulators and a refused network connection, not with a radio.
- **Gates:** none changed.

## 0.6.33: Nodes & map page (UX redesign S6)
- **Nodes first:** a table of everything the radio has heard, with search, a filter and sorting. A name opens the details beside it: signal, battery, location, and the way to its messages, readings, traceroute or contact.
- **Map:** choose a node in the list and the map moves to it. Two chosen nodes show their distance, one shows where it has been. Nodes without a location are listed separately; MeshBridge never guesses a place.
- **Topology:** solid lines are direct radio links, dashed lines are known routes or possible hops, and a legend says so. The same links are available as a list. Traceroute is beside the graph with the earlier answers.
- **Readings** (called telemetry before): what a node measured, with names and units people know, as a chart or a list. A pause in the readings stays visible as a pause.
- **Export** opens in a side panel. Locations are left out unless you switch them on.
- **Maps & data:** offline maps, how long observations are kept, and deleting them have a tab of their own until there is a Settings page.
- **No Refresh button:** the page reads by itself every few seconds while it is open. A traceroute goes on while you use another page.
- **Problems in plain words:** a wrong map file, a traceroute nobody answered or one sent too soon says what happened and what to do.
- **Fix, also in the browser console:** nodes at the edge of the topology graph were cut off, and the values of both directions of a link were printed on top of each other.
- **Code:** the desktop has its own React views in `features/nodes`; rules, geometry, map and drawings stay shared with the browser console in `observe/`. No backend behaviour changed.
- **Tests:** 240 frontend tests. The browser suite covers every tab with accessibility scans in both themes and at three window sizes; the native smoke drives the new page.
- **Not yet:** the questions before a traceroute, a deletion, new limits and an export with locations are still Windows message boxes. Tested with simulators and a small test map only, not with a radio.
- **Gates:** none changed.

## 0.6.32: Messages page (UX redesign S6)
- **One page for all messages:** your conversations on the left, the selected one on the right with the newest message at the bottom, and one text field that is always in sight. The separate "live chat" and "persistent chat & outbox" with their two text fields are gone.
- **The list shows where something is new:** each conversation has its last message, the time and its unread count. Channels nobody has written on yet are listed too.
- **Names instead of numbers:** channels, nodes and contacts are shown by name, also while the radio is not connected. "New message" (Ctrl+N) finds a person or a channel by name; a Meshtastic node that was never heard can be reached by its ID under "More options".
- **Enter sends.** Without a connection the same field saves to the outbox and says so; "Release to radio" on the message sends it later. The limit is counted in bytes while you type, and a message that is too long cannot be sent.
- **Delivery in plain words:** "Delivered", "Passed on by another radio, delivery not confirmed", "Not delivered: nobody answered after several tries". Only a confirmed delivery reads "Delivered". A message that may or may not have been sent says so and keeps your text.
- **Read marks work by themselves:** what you have seen for a second is read, and so is what is above it in that conversation. "Mark all as read" is in the menu.
- **Search covers every conversation** (Ctrl+F) and leads from a result to its conversation. Older messages load at the top without moving the one you read.
- **Hidden messages are mentioned:** messages from an earlier connection, for example Bluetooth instead of USB, or from before a channel change were silently left out. The page now says how many there are and shows them on request.
- **Code:** `features/messages`, with its rules in tested modules. New route `history/conversations` (`internal/chat/summary.go`) with the newest record and the unread and queued counts of each conversation. It is additive; no other backend behaviour changed.
- **Tests:** 230 frontend tests and a Go test of the summaries. The browser suite covers the page on both firmwares with accessibility scans in both themes; the native smoke drives it.
- **Not yet:** the map pages keep their old layout. The questions before releasing and deleting a message are still Windows message boxes. Tested with simulators only, not with a radio.
- **Gates:** none changed.

## 0.6.31: Radios page (UX redesign S6)
- **One list of your radios** with status, firmware, connection and unread messages, and Connect, Disconnect and Open in the row. Less common actions are in the "…" menu. The old rows of connection and profile fields are gone.
- **Add radio** opens a side panel that asks only what your kind of connection needs: USB, Bluetooth, network or simulator. A single USB port is chosen for you, port 4403 is added to a network address without one, and a Bluetooth result also sets the firmware. Speed and typed-in port names are under "More options".
- **Saved connections** (called profiles before) have their own tab. A radio you add is saved unless you switch that off, because added radios leave the list when MeshBridge closes. "Connect" brings back the radio with the name of the saved connection, with its message history; if it is not in the list, it is added.
- **Problems in plain words:** a refused, busy or missing connection says what happened and what to do, instead of the text of the operating system. A text MeshBridge does not know is kept under "Technical details".
- **Combinations that never work are not offered:** MeshCore over the network, and the raw console over Bluetooth.
- **Connecting blocks nothing:** the other pages stay usable while a radio connects, and the console keeps its log when it connects again.
- **Fix:** unsaved changes of a removed radio no longer reappear for a new radio with the same name.
- **Tests:** 209 frontend tests. The browser suite covers the page with accessibility scans in both themes; the native smoke drives the new panel.
- **Not yet:** the guided "Add radio" with setup steps (S7). "Turn notifications on" stays on this page until there is a Settings page. The Messages and map pages keep their old layout. Tested with simulators and a refused network connection, not with a radio.
- **Gates:** none changed.

## 0.6.30: Maintenance, Remote nodes, Diagnostics and Contacts pages (UX redesign S6)
- **The Configuration page holds settings only.** What used to follow below it has its own place now: backup, restore and the report are on **Maintenance**; repeaters, room servers and sensors on **Remote nodes**; battery, signal, traffic and sensors under **Diagnostics › Device health** (the console is the tab beside it); contacts and announcements under **Nodes & map › Contacts** (MeshCore only). Ctrl+1–6 open the pages in the order of the sidebar.
- **Maintenance:** one form creates a backup and one compares and restores it, for both firmwares. The differences are shown in words ("Hop limit 2 → 3") instead of raw field names and data, and each part is restored with its own button. A restore whose result is not known says "Written, unverified", never "restored".
- **Remote nodes:** a list of the nodes beside the selected one, with the tabs Status, Telemetry, Settings and Access. Settings have plain names, units and an editor that fits; a change that can cut the node off carries a warning. Refusals and timeouts are explained in plain words. You can use the other pages while a node takes its time to answer.
- **Contacts:** new contacts show their whole key before you save them. Saved contacts are a table; Details opens the route, sharing, export and removal, and leads to Remote nodes for a node that can be administered.
- **Diagnostics:** readings have names and units, show when they were read, and stay visible when a refresh fails.
- **Fix:** the number of hops to a contact was wrong when the mesh uses path IDs longer than one byte.
- **Code:** the three old files `settings.tsx`, `meshcore.tsx` and `meshtastic.tsx` are gone. Each page has a folder under `desktop/frontend/src/features/`, with its wording and rules in small tested modules.
- **Tests:** 196 frontend tests. The browser suite covers the new pages with accessibility scans in both themes, including wrong passphrases, unknown outcomes and simulated remote nodes. The native smoke drives the new pages.
- **Not yet:** the Radios, Messages and map pages keep their old layout. The question before a remote change that can cut the node off keeps its old wording. The new pages were tested with simulators only, not with a radio.
- **Gates:** none changed.

## 0.6.29: device check without PowerShell
- **The environment check on Windows is fast and starts no other program:** it asks Windows directly (SetupAPI and the Configuration Manager), like the list of serial ports already does. It usually takes about 0.2 s instead of more than a second, and may take up to 20 s on a busy PC. When the old PowerShell query needed more than 20 seconds, the check reported "Could not list devices".
- **Closing the window always ends the app:** rarely (2 of about 150 test closes), the window stayed open after a close, as if it had not been clicked, because the quit message was lost in the window libraries. MeshBridge now asks again until the shutdown begins, without asking about unsaved changes twice.
- **Radios with power saving connect:** a Meshtastic radio in power-saving light sleep loses what arrives over USB while it sleeps, and may take up to 5 minutes (the default) to stay awake long enough to answer. MeshBridge asked once and gave up after 20 s. It now asks again every second, recognises a sleeping radio by its log, keeps trying for up to 6 minutes, and shows that the radio is asleep and that pressing its button connects at once. A radio that shows no sign of life is given up after 40 s (was 20 s). Bluetooth sends a single request, as before.
- **Firmware jobs:** a finished job frees its port before it is reported as done. A job started right after another could be refused with "port busy".
- **File properties:** Windows now shows the product name, version and licence of the program; they were blank.
- **CI:** that limit made the Windows core tests fail on GitHub's runners, so the desktop static analysis, native smoke and restart steps after them did not run there. The desktop static analysis now runs after the build, because it needs the built frontend. Failures of the Linux race test are now published as annotations, like those of the normal tests.
- **Releases:** pushing a version tag builds, tests and packs the Windows app as a zip with its licences and a checksum, and creates a draft pre-release on GitHub. It is published by hand. The program is not signed.
- **Gates:** none changed.

## 0.6.28: MeshCore settings on the Configuration page (UX redesign S6)
- **MeshCore radios get the same Configuration page as Meshtastic:** tabs (General, Radio, Channels, Privacy & contacts, Advanced), one line per setting with plain labels and the ⓘ help, drafts, "Review and apply…", the settings search (Ctrl+F) and the command palette. The old forms with their "Read …" and "Apply … and verify" buttons are gone.
- **Units people use:** frequency in MHz, bandwidth in kHz, delays and the airtime factor as plain numbers instead of thousandths. "Client repeat" is now "Repeat traffic for others", "Path hash mode" is "Path ID size". The old names still work in the search.
- **Several changes in one review:** name, position, modem, power, sharing and repeat options can be changed together. They are written in an order that works: repeating is switched off before the frequency changes and switched on after it.
- **RF changes** to the modem or the transmit power cannot be applied before you confirm that they are authorised for your location, board and antenna.
- **Channels:** a list of the used slots with "Add channel" for the first free one. The radio needs the key with every change, also for a rename, and the page says so before anything is sent. Deleting a channel is a reviewed change with a warning; the primary channel cannot be deleted.
- **Clock:** shows how far the radio's clock is off. "Sync clock" asks and then runs at once.
- **Honest results:** MeshCore's own error texts are now told apart. "Not applied" appears only when it is known that the radio kept its old value; anything else is "Written, unverified" until you read again. When a section needs several requests and a later one is refused, the panel says which settings were applied. The page stays open when the connection ends, so this is not lost.
- **Older firmware:** a setting the radio's firmware is too old for stays visible with the version it needs.
- **After a restore** from a backup (both protocols), the open settings are read again instead of showing the old values.
- **Jobs** name the settings group in words ("Writing LoRa radio", not "Writing config.lora").
- **Tests:** 174 frontend tests (what every MeshCore write sends, the backend's error texts, review content, catalog completeness). The browser suite covers the order of writes, an unknown outcome and a lost connection on MeshCore, with accessibility scans in both themes. The native smoke drives the new page; the review replaces the native confirmations of the old forms.
- **Not yet:** contacts, diagnostics, telemetry, adverts, remote administration and backup keep their old panels below the page. The new page was tested with the simulator only, not with a MeshCore radio.
- **Gates:** none changed.

## 0.6.27: settings search and the Modules list (UX redesign S5c)
- **Settings search:** the field at the top of the Meshtastic Configuration page (Ctrl+F) filters the settings of every tab by name, other names, options, help or raw name. Tabs show how many settings match, the page goes to the best match ("position" opens Position), advanced settings are found without opening their group, Enter steps through the matches and Esc clears.
- **Command palette:** Ctrl+K now finds every Meshtastic setting too, shows where it is, and opens it with the row highlighted and its control focused. Channel settings open channel 0. The best match is always first, so Enter runs it.
- **Modules:** a list beside the selected module replaces the dropdown. Modules show their settings directly, with a dot for unsaved changes. Four modules MeshBridge does not edit are listed with the reason.
- **Less noise in the rows:** raw setting names are no longer shown, and the Advanced tag appears only in search results.
- **Ctrl+S** opens the review from anywhere on the page instead of only while a setting has focus.
- **Fixes:** an unsaved change to an advanced setting keeps its group open; component buttons (close, clear, show) are no longer stretched by the old button style; the extra gap above panel titles is gone.
- **Tests:** 137 frontend tests (search, ranking, palette settings, and that every section is either on the page or listed as not editable). The browser suite covers search, palette and Modules by keyboard with accessibility scans in both themes; the native smoke opens a setting from the palette and searches.
- **Not yet:** MeshCore settings are not searchable, and there is no Standard/Advanced switch.
- **Gates:** none changed.

## 0.6.26: Meshtastic configuration pages (UX redesign S5b)
- **New Configuration page for Meshtastic radios:** settings are in tabs (General, Radio, Channels, Position, Connectivity, Security, Modules) with one line per setting, plain labels and the ⓘ help from 0.6.25. Less common settings sit under "Show N advanced settings" in each panel. The old section picker, "Read config.x" and "Apply config.x and verify" buttons are gone.
- **Edits are drafts:** change as many settings as you like across tabs and channels; the footer counts them, Discard drops them, and "Review and apply…" (or Ctrl+S on the page) lists each change as Setting, Current, New with what it will do: the radio restarts, Bluetooth disconnects, the radio joins another network, location sharing changes. Nothing is sent before that review. Each section is written and read back in turn; the rest are not sent after a failure.
- **Results you can trust:** only a verified read-back is shown as success. A write whose result could not be confirmed stays on its panel as "Written, unverified" until you read it again, and a setting changed on the radio since you read it is refused with "Changed on the radio". A rebooting write shows how long it has waited and can continue in the background: exactly what was reviewed is written, settings edited meanwhile stay unsaved, and a second write cannot start until the first has ended, also after switching to another radio and back.
- **Restart notes:** settings that restart the radio are tagged, and panels where any change does (Position, Network, Bluetooth, MQTT, most modules) say so in their heading.
- **Channels** are a list; Edit opens a slot in a slide-out. Keys are never shown: a key row says Set or Not set, and "Change…" accepts a new key for this write only (with "Generate key" for channels). Review rows for secrets say "Changed (not shown)".
- **Removed:** "Reveal secrets on the next read" for channel keys, and the read-only channel summary and OLED line that preceded the editor (the Channels tab and the Display panel replace them). Backup, restore and the redacted report are unchanged and still follow the settings.
- **Messages:** validation messages in the rows and the review no longer start with the raw field name ("Must be 1–7", not "hop_limit must be 1–7"). The two refusals that named raw fields (a channel whose stored key is public or empty, and a setting changed on the radio since it was read) are worded plainly and shown on the panel they concern.
- **Switches** are drawn at their intended 20 px height; the app-wide button rule had stretched them to 32 px.
- **Tests:** 127 frontend tests (page layout, row helpers, validation and refusal text, drafts after a write, write state). The browser suite edits settings during a background write and switches radios. The native WebView2 smoke now drives the review dialog for channel writes and key handling, stale and out-of-range values, rebooting writes and the unverified outcome; the browser suites follow the new page. The native "REBOOTS the radio" confirmation is no longer required because the review dialog replaces it.
- **Not yet:** settings search (Ctrl+F) and the Modules master-detail polish come in 0.6.27; the MeshCore pages and the browser host UI are unchanged.
- **Gates:** none changed.

## 0.6.25: info buttons and the configuration engine (UX redesign S5a)
- **Info buttons:** settings rows put their description and extended help behind an ⓘ button instead of inline text and "More", so each row is one line. Click, Enter or Space opens the help; Esc, a second click or a click elsewhere closes it, and focus stays on the button. A dependency's reason ("Available when GPS is on.") stays visible under the label, and the description is still read out with the control. This is in the design-system components now; the Configuration pages adopt it in S5b.
- **Configuration engine (not yet wired to the app):** drafts per radio and setting group that stay dirty only while they differ from the radio, and that on a fresh read keep edits the radio did not change and mark the ones it did as conflicts; plan and write requests built from the read (the read's values, revision and node, secrets only when edited); a review builder with plain labels, secrets never shown, invalid values, conflicts and impact notes for restarts, Bluetooth drops, network changes and location sharing; and an apply runner that writes groups one after another, stops after a failure and treats anything but a verified readback as unverified or failed.
- **Field catalog:** labels, help, placement and dependencies for all 133 editable Meshtastic settings and the identity values, written from the Meshtastic protocol definitions and the backend's field notes. A test fails when an editable setting has no entry or an entry names a setting the backend does not have; a Go test keeps the backend metadata the catalog is checked against up to date.
- **Review dialog:** values the radio changed after you edited them are listed and must be acknowledged before Apply. A secret's current state reads "Set" or "Not set" instead of always "Set".
- **Validation:** values outside an exact list (LoRa bandwidth: 31, 62, 125, 250 or 500) and lists that are too long, repeat an entry or hold an out-of-range number (ignored nodes) are flagged before sending.
- **Tests:** 111 frontend tests (drafts, write bodies, review, apply, error classification, catalog completeness and presentation, validation). The component gallery suite checks the info button by keyboard and mouse, with axe scans of the open popover in both themes, and the conflict acknowledgement.
- **Gates:** none changed.

## 0.6.24: radio switcher, command palette and jobs (UX redesign S4b)
- **Radio switcher:** the active-radio dropdown at the top of the sidebar becomes a button showing the radio's status, name and "firmware · transport". It opens a list of every session with its status, unread count and a check on the active one, plus "Add radio…" and "Manage radios". Arrow keys, Home, End and type-ahead move through the list, Enter or a click switches, Esc closes and returns focus. Ctrl+Shift+O opens it. While an action is running, switching is blocked and the list says why.
- **Last page per radio:** each radio reopens on the page it was last showing, and MeshBridge reopens the radio you used last. Both are kept in the preferences file. Preference saves run one at a time, so a quick page change right after choosing a theme no longer drops the theme.
- **Breadcrumb:** pages for the selected radio show "radio / page"; the radio part goes to Radios. Radios, an application page, has none.
- **Command palette:** Ctrl+K or the sidebar's Search button opens it. It lists the pages, switching to each other radio, "Add radio…", the three themes and turning native notifications on or off. Ctrl+1 to Ctrl+4 open the pages for the selected radio. F5, Ctrl+R and Ctrl+P are ignored, so a WebView reload or print can no longer drop the app state.
- **Jobs:** long reads and writes appear in the status bar with their radio and running time while they run. Clicking the item lists what is running and what finished in this session, with failures and their messages.
- **Polling:** one shared poller replaces each view's own timer. Requests no longer overlap, and while the window is hidden they slow to every 5 s, except the radio list, which keeps its rate so reconnects are noticed.
- **Layout fix:** a page taller than the window scrolled the whole window and pushed the status bar out of sight; this had been the case since 0.6.23. Only the page content scrolls now, and the frontend suite checks it on a long Configuration page.
- **Tests:** unit tests for radio status, jobs, the poller, page memory, shortcuts, palette commands and queued preference saves (70 frontend tests). The Playwright frontend suite drives the switcher by mouse and keyboard, the breadcrumb, shortcuts, the palette and a job, with axe scans of the open switcher, palette and jobs list in both themes. The native WebView2 smoke switches radios through the switcher, chooses the theme in the palette, checks that a rebooting write shows as a job, and after restart reads back the theme, the last radio and each radio's last page.
- **Gates:** none changed.

## 0.6.23: desktop sidebar shell (UX redesign S4a)
- **Desktop UI:** the single scrolling page and its tab bar are replaced by a sidebar with five pages: Messages, Nodes & map, Configuration and Diagnostics for the selected radio, and Radios for sessions, connections and saved profiles. The active-radio picker sits at the top of the sidebar. Only the page content scrolls; a status bar along the bottom shows the connection state, the selected radio, unread messages across all histories and the version. Messages shows chat and saved history side by side on wide windows. Messages, Configuration, Diagnostics and Radios keep their state while another page is shown; Nodes & map reloads its observations each time it opens.
- **Composers keep newer text:** the raw console, Meshtastic chat, MeshCore chat, outbox and "New radio ID" fields cleared themselves when the send or add request returned, erasing anything typed after a reply had already arrived. They now clear only if they still hold the text that was sent. Found as an intermittent native-smoke timeout under load; a Playwright regression holds the send response back to reproduce it.
- **Offline maps in the desktop app:** packages with gzip tiles (the usual kind, including Protomaps extracts and the test fixture) imported but never drew: every tile failed with "Unable to parse the tile". WebView2 does not apply `Content-Encoding` to responses the app supplies itself, so MapLibre received gzip bytes. The desktop map route now serves tiles decompressed (capped at 16 MiB per tile); the browser host still sends gzip over HTTP. The native smoke missed it because tiles that fail to parse still count as loaded; it now fails if the WebView receives gzip bytes or a map error is shown. Checked with Protomaps US extracts (lower 48 and Alaska to zoom 12, Hawaii and Florida to zoom 15).
- **Spacing:** an empty status line no longer reserves a blank row, and cards on a page are separated only by the page gap.
- **Tests:** the native WebView2 smoke and both Playwright suites navigate by page, and a failed smoke run now reports the page shown, the visible headings and the end of the page text; the frontend suite adds axe scans of the Radios page in both themes.
- **Design decisions (docs/ux):** S4 is split into S4a (this shell) and S4b (radio switcher, breadcrumb, status-bar jobs, command palette). Settings rows will move descriptions into a click- or keyboard-opened info button (design system section 5.25a).
- **Gates:** none changed.

## 0.6.22: dependency audit, CP2102 hardware tests, plain error text, list layout
- **Toolchain and dependencies:** the root module pins `toolchain go1.27.5` (go1.27.3 and older carry GO-2026-7052, GO-2026-7038 and GO-2026-6859). The desktop module requires Go 1.27.5 and moves golang.org/x to x/net v0.65.0, x/text v0.45.0, x/sys v0.51.0, x/crypto v0.61.0 and x/term v0.49.0, which fixes two reachable x/net/html findings that come in through Wails. govulncheck v1.11.0 finds nothing in either module or in the production exe (binary mode); the desktop audit needs `-tags desktop,production` (docs/evidence/0.6.22-govulncheck).
- **User-facing text:** firmware source citations no longer reach either UI (they stay in code comments and docs); a guard test fails if one comes back.
- **Serial (Windows):** discovery asks SetupAPI directly instead of running PowerShell, which under load hit its 4 s limit and dropped the USB vendor and product IDs. An unplugged or powered-off device now reports "serial device disconnected: the USB cable was unplugged or the radio lost power" instead of raw Win32 text, and diagnostics still classify it as CONN_PORT_DISAPPEARED.
- **Hardware tests:** `go test -tags hardware` (internal/transport/serial_hardware_test.go) covers enumeration, 115200 8N1 with DTR/RTS held off, exclusive open, traffic without a reset, unplug and replug, and reboot and reconnect against a real CP2102 radio. All of them passed on a Heltec V3 running Meshtastic 2.7.26. The desktop app recovered from a cable pull both with a manual reconnect and with Auto reconnect.
- **Desktop UI:** channel and contact rows put their buttons on the right. Empty contact lists say "No pending contacts" or "No saved contacts". Edit channel now opens the slot in the section editor: it scrolls there, moves focus to it and reads the slot (the button used to change only the dropdown, which is off-screen). The header no longer shows the "Native desktop (Wails / WebView2)" subtitle. Map & topology waits for the radio's state before it builds its views: opened right after switching radios, it could build Meshtastic trace destinations for a MeshCore radio and keep them until Refresh (found by the native smoke, which then failed with "Sim repeater is not offered as a traceable destination").
- **Repository:** Go, test-tool, editor and OS files are git-ignored; logs are ignored except under the evidence folders.
- **Gates:** none changed. Independent QA of `desktop-stack` confirmed that the govulncheck condition is closed, but it failed the gate because the native smoke ended without a result in 3 of 15 runs. A traced repeat showed the cause: a mouse click on the smoke window's close button during its longest step, not MeshBridge code. The smoke now reports such a close, and the step it interrupted, instead of "did not complete". That finding is not yet independently reviewed (see docs/evidence/0.6.22-govulncheck/SUMMARY.txt).

## 0.6.21: Windows verification, native BLE, generated protobufs, full radio administration, GPL-3.0
- **License:** relicensed to GPL-3.0-only (the owner's decision), because the project now includes code generated from the GPL-3.0 Meshtastic schema. Releases up to 0.6.20 remain Apache-2.0.
- **Toolchain:** Go directive 1.25.0 (built and tested with Go 1.27.5); Wails v2.14.0 (v2.11 to v2.13 CLIs fail with current Go); reviewed lockfiles (`desktop/go.sum`, `desktop/frontend/package-lock.json`), npm audit 0.
- **Windows runtime:** first native Windows execution of the whole suite. SQLite via winsqlite3 and DPAPI key protection verified; new DPAPI key-file and newer-schema rejection tests; `database-foundation` passed after independent QA review. An operator-run cross-account DPAPI check script was added (not yet executed).
- **Desktop:** locked native Wails/React build with a WebView2 smoke test; full parity with the browser UI; native save/open/confirm dialogs; a startup failure is shown and exits 1; restart and Win32 dialog automation tests; native BLE scan/connect UI; Meshtastic and MeshCore administration UIs in both front ends; accessibility fixes (axe clean).
- **Native BLE:** a Go-native Windows GATT transport (`ble-native`, tinygo.org/x/bluetooth v0.17.0) for Meshtastic and MeshCore, with pinned GATT contracts, bounded queues, write-once with no retransmit, MTU and frame limits, reconnect without replay, and owned/zeroed buffers. A live adapter scan and cancel were verified. Physical radio sessions are unverified.
- **Meshtastic:** official schema v2.7.26 vendored, with code generated using pinned protoc/protoc-gen-go and reproducible generation; the hand-written codec was removed; interoperability fixtures from the official Python client, plus fuzzing. Full typed configuration of 125 editable fields across all sections, 8 channels and owner, with field metadata sharing a single source with validation. A firmware-derived write plan: a direct write with readback, or begin/commit with reboot, reconnect and verified readback; "written, unverified" is never success. Full encrypted backup v2. Delivery labels distinguish a destination ACK, an implicit relay ACK and named routing failures.
- **MeshCore:** companion-v1.19.0 command matrix (all 105 codes cited). Added local tuning, auto-add, custom vars, radio options, diagnostics, advert, contact operations and self telemetry; remote repeater/room/sensor login, status, telemetry, an allowlisted CLI, location/RF (with a strand-risk confirmation) and password changes; bounded early-ACK correlation (the early-ACK caveat is resolved); simulator ACK outcomes and incoming DMs.
- **Security and identity:** network fingerprints are invalidated before network-changing writes (fixed a lost-ACK fail-open); every config path has a fail-closed test; secret canary tests on all new routes; native Windows notifications verified content-free against the OS notification store.
- **Fixes:** a deadlock in admin routes over a browser BLE lease; the client-repeat reset on v9+ modem edits; a MeshCore channel datagram dropping the session; a session readiness race.
- **QA:** browser E2E suite `test/e2e_browser_chat.py` (Playwright, axe-core, keyboard-only) at 12/12 in 3 of 3 independent runs.
- **Gates:** 7 pass, 1 open (`meshcore-admin`, pending its final UI), 11 blocked before 0.7.0. The hardware gates need physical radios; `desktop-stack` needs a Go dependency audit (govulncheck), which this session's permission policy blocks. At the owner's direction, 0.7.0 code has started, tracked as verification pending; no 0.7 gate is claimed.

## 0.6.20 — Meshtastic device, position and power administration
- Shared correlated local admin exchanges now support device, position and power variants as well as display, with a typed field allowlist, fresh session-bound revisions, explicit confirmation and readback. Unknown fields preserved in writes; unsupported fields cannot be edited.
- Optional encrypted extended settings backup and verified one-section restore; backward compatible display-only backups. Both UI sources updated.
- Full firmware administration and external validation remain open; no acceptance gate closed.

## 0.6.19 — MeshCore modem and power administration
- Fresh device RF read, separate modem and power writes, explicit confirmation and exact readback. Frequency in kHz and bandwidth in Hz; conservative same-band limits, supported bandwidth/SF/CR choices and reported power cap. Not regulatory certification or full radio band support.
- Network fingerprint invalidated before modem changes, stale verified messages rejected; reconnect or read all channel slots to derive a new fingerprint. Encrypted settings bundles now include RF parameters; legacy bundles without RF remain readable, per-section restore uses fresh expected values. Browser and React source updated.
- Remaining firmware administration and external validation unchanged; no gate closed.

## 0.6.18 — Full MeshCore channel inventory backup
- Opt-in encrypted inventory of all reported channel slots (1–64), including empty secondary slots. Redacted per-slot diff, verified one-slot restoration, fresh inventory preview before each additional write, and rejection of conflicting single/all selections. Both UI sources support inventory export/import.
- Inventory reads are sequential, not atomic on firmware. Full administration and external validation remain outstanding; no acceptance gate closed.

## 0.6.17 — MeshCore encrypted channel backup
- Optional one-slot MeshCore backup includes its actual channel secret only inside the authenticated encrypted settings bundle; older backups remain readable. Preview shows slot/name/key presence and whether key changes, never the key itself.
- Explicit restore, same reported identity and firmware, fresh serialized identity check, same-name key change detection, stale/replay rejection and exact secret readback. Supports restoring an empty secondary slot; primary deletion prohibited. Both UI sources updated.
- Linux unit/integration tests, vet, targeted race checks, compiled SQLite smoke and Windows x64 cross-build pass. Full race suite did not complete within execution window. Native UI and physical radio remain unverified; no gate closure.

## 0.6.16 — Encrypted local settings backup
- Passphrase-protected AES-256-GCM settings bundle with PBKDF2-HMAC-SHA256 (600,000 rounds), random salt and nonce; distinct authenticated format from key recovery.
- Live preview, reported-radio identity and protocol matching, time-limited session-bound revision, one explicitly selected section per restore, existing validated writes and readback. Browser and React panels.
- Simulator/bridge round trips for Meshtastic display and MeshCore name, position and policy; malformed bundle, wrong passphrase, tamper, stale and replay protection and reconnect tests. Not a full configuration backup; no gate closed.

## 0.6.15 — MeshCore manual contacts
- Bounded pending-advertisement inventory, explicit approval/dismissal and saved contact removal, serialized with other radio operations. Fresh identity and inventory, per-session revision for approval/dismissal, and post-write contact inventory verification. New contacts do not inherit route or telemetry permission flags.
- Browser and React controls, Go bridge routes, v3/v5/v7 synthetic tests. Pending entries are session-local; newer protocol formats, independent firmware and broader administration are unverified. No acceptance gate closed.

## 0.6.14 — Companion policy and host validation
- MeshCore local privacy/contact policy controls: version-gated manual contacts, advertised-location sharing, telemetry access and extra acknowledgments. Explicit confirmation, fresh identity and policy comparison, validated values and verified readback. Reject unknown policy values; no automatic RF send.
- Browser and React source controls plus fixed-byte v3/v5/v7 and simulator/bridge tests. Manual contact approval and newer auto-add configuration are not implemented.
- Cross-platform host validation collector with test, vet, build, storage runtime logs, hashes and optional Windows native desktop smoke. No ledger mutations. Linux collector run passes; Windows and physical hardware still unverified. No formal gate closed.

## 0.6.13 — Extended local firmware settings
- Meshtastic: carousel interval, bold headings and motion wake edit/readback; bounded and duplicate-field validation; preserve untouched fields.
- MeshCore: local advertised coordinates read/edit/readback with signed microdegree bounds, fresh identity/name/position checks, explicit confirmation, no automatic location collection or advertisement. Coordinates are excluded from normal snapshots and diagnostic exports.
- Browser and React source controls; fixed-byte and simulator/bridge regression tests. No gate closed; native runtime and firmware validation pending.

## 0.6.12 — Local Meshtastic display administration
- Fresh correlated local admin reads, session-scoped HMAC revisions, explicitly confirmed screen timeout/flip changes, optional returned session passkey echo, local routing ACK and verified readback.
- Preserve other display fields and reject ambiguous config, stale edits, wrong radio and uncorrelated replies; timeout is an unverified outcome, not a retry.
- Browser and React controls, Go bridge/API integration, fixed-wire, simulator and timeout tests. Full settings and backup/restore remain open; no hardware or native UI sign-off.

## 0.6.11 — Protected chat metadata and portable key recovery
- Migrate chat relational schema to `chat-aead-v3`: authenticated complete records, radio identities, bindings and tombstones, keyed opaque indexes and archive manifest. Preserve the original key and network proof identity. Reject modified or deleted rows on reopen.
- Add offline passphrase-protected key export/restore for chat and profiles, PBKDF2-HMAC-SHA256 (600,000 rounds) and AES-256-GCM; refuse overwrite.
- Linux unit/integration, race, vet, SQLite process smoke, acceptance-gate tests and Windows cross-build/cross-vet pass. Encryption implementation gate moves to blocked Windows runtime validation; no formal acceptance closure.

## 0.6.10 — Profile protection and configuration reports
- Encrypt all saved profile fields (including names and endpoints) with AES-256-GCM and a separate OS-protected key; domain-separated HMAC indexes, empty-store key verifier, transactional JSON/snapshot/relational migration, downgrade rejection and tamper tests. Shared key vault preserves existing chat key format.
- Export redacted, explicitly non-restorable reported settings for synchronized Meshtastic and MeshCore sessions through the browser and desktop source; exclude channel secrets, transport endpoint, history, contact locations and network fingerprint.
- Linux Go tests, race detector, vet, compiled SQLite process smoke and Windows x64 cross-build pass. Configuration writes/restore, broader chat metadata encryption, dependency-backed desktop and physical/runtime validation remain open. No gate closure.

## 0.6.9 — Device configuration remediation
- MeshCore local advertised name and host-clock updates with fresh identity and expected-name checks, confirmation, serialized requests and readback.
- Meshtastic typed read-only OLED and display settings; fixed-byte decoding and malformed field regression tests.
- Browser and React settings source, Go API and desktop bridge. Linux Go tests, vet and race detector pass; Windows cross-build and UI syntax validation. Full settings, hardware, native desktop and all 13 prior acceptance gates remain open.

## 0.6.8 — Network binding and native notifications remediation
- Installation-keyed HMAC-SHA256 fingerprints for reported radio and channel settings, included in durable outbox bindings and authenticated message metadata. Changes invalidate pending release; legacy drafts lack proof and cannot be released.
- Transactional encrypted history schema migration to `chat-aead-v2`; existing message bodies and key files retained.
- Opt-in native notifications with Windows notification-area API and Linux/macOS OS helpers, content-free batched notifications across radio histories, explicit failure state, and disable/shutdown cleanup. Browser and desktop source controls included.
- Linux Go and simulator tests, notification fake-sink tests, storage smoke, race detection, vet and Windows cross-build. Native notification display, complete configuration readback on real firmware, Wails/React and Windows runtime remain unverified. Criterion 12 moved from open implementation work to externally blocked; no acceptance gate closure.

## 0.6.7 — Message protection and all-radio unread remediation
- AES-256-GCM encrypted SQLite message bodies, authenticated record metadata, random per-write nonces, and fail-closed key verification, including empty archives.
- Windows user-scoped DPAPI key wrapper; Linux/macOS restricted local key file. Transactional migration from plaintext relational history, snapshots and JSON; secure-delete enabled. Metadata and profiles remain plaintext; not full database encryption.
- Content-free all-radio unread summary and process-local new-arrival counter, browser notifications across radio sessions, and React unread indicators. Native OS notifications and safe network identity verification remain open.
- Regression tests for migration, tampering, key loss/wrong keys, rollback, search and restart, plus unread summary and native bridge integration. No minor advancement or acceptance gate closure.

## 0.6.6 — Configuration remediation
- Add MeshCore Companion channel read, create/update and delete (except deletion of slot zero). Explicit confirmation, local radio identity, session-scoped HMAC revision, secret redaction and exact readback checks.
- Decode Meshtastic channel inventory and configuration section presence without returning keys or unrecognized config values.
- Browser and native desktop source settings UI and shared authenticated API/bridge.
- Fixed-byte, simulator, stale-edit, redaction and API tests; full firmware administration, runtime/hardware and dependencies remain outstanding. No minor milestone closed.

## 0.6.5 — Desktop verification remediation
- Add a separately tagged native WebView2 simulator smoke harness exercising the actual React DOM and Wails Go bindings, session isolation, profile save, chat archive, offline draft, graceful close and SQLite reopen. No test harness is embedded in the normal executable.
- Windows build now supports reviewed lockfile enforcement, module verification, one frontend build, and optional native smoke execution. Connected CI runs the smoke harness; Windows execution remains unverified here.
- Prevent transport/profile changes during connected/retrying sessions, reject stale radio-list responses, and refresh history after mutation using the current query instead of an old page.
- Extract native export validation and exclusive file creation into tested Go application services (size, type, Unicode, non-overwrite).
- Linux Go tests, vet, race, storage smoke, standalone API typecheck, TSX syntax and Windows cross-build pass. Native build/full React typecheck and actual WebView2 smoke remain blocked by registry DNS and Windows runtime availability. All 13 prior gate criteria remain unresolved.

## 0.6.4 — Desktop architecture remediation
- Shared Go application lifecycle and in-process allowlisted request bridge; no local HTTP listener in native host.
- Wails v2 host and React TypeScript preview with radio/profile controls, raw console, both mesh chat views, node/contact data, history/outbox and native export dialogs.
- Windows build script and connected CI workflow; independent Go bridge tests for simulator messaging, SQLite restart, session isolation and invalid requests.
- Root application builds and tests pass; native Wails compilation, full React typecheck, lockfiles, UI parity and runtime tests blocked by registry DNS failures. Native BLE and notifications remain absent from the preview; Windows ZIP is the existing browser host. No milestone closed.

## 0.6.3 — Relational SQLite remediation
- Individual message and profile rows, normalized radio identities/bindings, tombstones, indexed conversations and enforced foreign keys.
- Transactional, versioned migration from JSON or 0.6.2 snapshots; fail closed on schema conflicts or downgrade artifacts.
- Incremental changed-row writes; rollback, identity preservation, typed parameter and upgrade regression tests.
- Linux runtime verified; Windows cross-build only. Wails/React, storage encryption and physical validation remain open. No minor milestone closed.
## 0.6.2 — SQLite foundation remediation
- Use native SQLite for production profiles and message snapshots on Windows and cgo-enabled Linux/macOS; no external Go module downloads.
- One-time non-destructive legacy JSON import, bounded transactions, restart recovery and corrupt-file rejection.
- Add Linux/Windows storage QA workflow and executable-level API restart test.
- Linux validation passes; Windows runtime, normalized schema, encryption and Wails/React remain open. No milestone sign-off.

## 0.6.1 — milestone remediation
- Freeze new minor work until all preceding milestones pass. Add explicit acceptance ledger, gate CLI, tests and CI workflow.
- Reject invalid Meshtastic text frames and ambiguous routing variants; correlate routing responses with local destination, expected peer and channel. These are protocol-level acknowledgments, not authenticated delivery proof.
- Browser smoke test reads the executable version rather than hardcoding it.
- All previously documented external blockers remain; no milestone declared complete.

## 0.6.0
- Persistent local message archive for both firmware drivers, per-radio and identity filters, sender metadata, conversation search, paging, unread states and JSON export.
- Durable outbox records before immediate sends, offline draft queue, explicit release against matching radio identity and endpoint, and uncertain-send recovery without automatic replay.
- Browser notification opt-in (active radio), in-app unread counts, cancel/delete and mark-read actions.
- Tests cover restart, reconnect, storage errors, authorization, cross-radio isolation and duplicate dispatch.
- Partial: SQLite/encryption-at-rest, native notifications and physical interoperability remain outstanding.

## 0.5.0
- Up to 16 independent radio sessions, endpoint reservation, session switching, manual disconnect and bounded USB/TCP reconnect.
- Persistent named connection profiles with atomic file replacement.
- Experimental Web Bluetooth GATT transport for Meshtastic and MeshCore, bounded queues, per-connection lease and fail-closed disconnect.
- Tests for session isolation, TCP reconnect, profile persistence, GATT framing, both simulated firmware round trips, API lease isolation.
- Native Go BLE and physical hardware/browser validation remain outstanding.

## 0.4.0
- MeshCore companion USB protocol v3 client: device/self info, contact sync, channel/direct chat, message polling, ACK matching, battery and read-only RF settings.
- MeshCore simulator, separate UI and API, bounded command sequencer and timeout handling.
- Meshtastic device telemetry decoding and display.
- Golden-byte, malformed handshake, API and simulator tests.
- Partial: firmware interoperability, full settings, repeater/room administration, BLE and generated protobufs outstanding.

## 0.3.0
- Meshtastic serial/TCP framing, handshake, text messages, node/position updates, simulator, separate raw mode.
- Partial milestone: official protobuf code generation, configuration editing, reliable acknowledgments and hardware validation outstanding.

## 0.2.0
- Native Windows and Linux serial transport, port discovery, baud selector and CP2102 metadata where exposed.

## 0.1.0
- Loopback UI, authenticated API, raw console, TCP transport and echo simulation.
