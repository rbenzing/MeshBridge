# 08 — Mobile users (investigation task)

**Status:** open, not scheduled. Requested by the owner on 2026-12-27. This is an investigation that ends in a
recommendation for the owner. It changes no milestone gate. Building whatever is chosen becomes its own plan.

## Goal

Make MeshBridge easy to use from a phone, especially for the three tasks people do most away from a desk:

1. **Chatting:** reading conversations and sending messages.
2. **Reading settings:** checking how a radio is set up.
3. **Configuring:** changing settings safely, with the same review and confirmation steps as on the desktop.

## Where we are today

- MeshBridge is a Windows desktop app (Wails and WebView2). The radio is attached to the PC by USB serial or
  Bluetooth LE.
- The console host serves the same UI to a browser, but only on `127.0.0.1` and with a one-time token, so a
  phone cannot reach it (`cmd/meshbridge/main.go`).
- The layout is designed for windows of 800 px and wider ([03 §3](03-information-architecture.md)). Below that
  there are no rules: the sidebar, settings rows, review dialog and slide-out panels are not designed for a
  390 px wide touch screen.

## Ways to get there (to evaluate, not decided)

| Option | What it means | Main questions |
|---|---|---|
| A. Narrow layout | Add a phone-width layout to the existing UI: bottom navigation, one pane at a time, larger touch targets, a chat-first home screen | Needed by every other option. How much of the configuration UI works at 390 px? |
| B. Phone as a screen for the PC | The PC keeps the radio; a phone on the same network opens the UI | Pairing and authentication, TLS on a local network, what happens when two screens edit at once, privacy of message history. Needs a security review before anything listens beyond `127.0.0.1` |
| C. Phone app that talks to the radio | A mobile app connects to the radio over Bluetooth LE without a PC | Which framework can reuse the Go core (for example gomobile) and the React UI? Store distribution and signing. Overlap with the official Meshtastic and MeshCore apps: what would MeshBridge add? |
| D. Installable web app | Option B packaged so it can be added to the home screen | Only useful together with B; offline behaviour |

## Questions for the investigation

- Who are the mobile users, and do they already use the official Meshtastic or MeshCore phone apps?
- Which tasks must work on a phone, and which can stay desktop-only (for example firmware updates, backups,
  offline map import)?
- Which phones and browsers must be supported?
- Do offline map packages fit on a phone, or does a phone view show nodes without the map?
- What needs to change in the safety rules ([05](05-modes-onboarding-config.md)) when the screen is small, for
  example the review dialog and typed acknowledgements?

## Deliverables

1. A short summary of users and tasks, with the tasks ranked.
2. A recommended option (or combination) with reasons, risks and a rough effort estimate.
3. Narrow-layout mock-ups at 390 × 844 for Messages, a settings page with its review dialog, and the radio
   status, using the existing design system ([04](04-design-system.md)).
4. For option B or C: a threat model (who can connect, what they can see and change) reviewed before any code.
5. A proposal for where the work fits in the milestones, for the owner to decide.

## Constraints

- The constraints of [07 §1](07-implementation-plan.md#1-constraints) still apply: no new runtime dependency
  without a recorded decision, the content security policy stays as it is, and the backend keeps the rules.
- Nothing may listen beyond `127.0.0.1` without authentication, encryption and an explicit opt-in.
- No identifiers, positions or message content leave the user's devices.
