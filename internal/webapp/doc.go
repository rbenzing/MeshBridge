// Package webapp serves MeshBridge's HTTP API and its browser interface.
//
// HandlerWith builds the http.Handler; Handler and HandlerHub are shorter
// forms of it. The browser interface in ui/ is embedded into the binary, so
// there is nothing to install next to it. The API sits in front of a
// radios.Hub: a request picks its radio with the "radio" query parameter and is
// routed to that radio's session. The route files are split by area:
// administration, diagnostics, MeshCore maintenance, Meshtastic settings and
// remote administration, and observation.
//
// Requests are checked before they reach a radio. Every request must have the
// Host the server was started with. Every /api/ request must also carry the
// access token as an Authorization bearer header, which is compared in constant
// time, and an Origin header, if present, must match that host. Responses are
// sent with a strict Content-Security-Policy and no caching.
//
// Options adds the optional services: notifications and the offline map
// store. Their routes are only served when the service is set.
package webapp
