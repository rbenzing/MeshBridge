// Package session runs one radio connection from open link to decoded state.
//
// A Manager owns a single transport.Link. It reads frames from the link,
// decodes them with the Meshtastic or MeshCore protocol package, and keeps a
// bounded in-memory picture of the radio: its most recent events, the node
// list, the message list, channels and configuration. Snapshot returns that
// picture, with only the events after a cursor, so a UI can poll cheaply.
//
// Writes go through the same Manager. Chat messages can be sent with a
// tracking ID so a UI can follow them. Settings, maintenance and remote
// administration are in the meshtastic_* and meshcore_* files. A settings write
// whose result could not be confirmed returns ErrUnverified. Chat records are
// handed to the observer set with SetHistory.
//
// A Manager serves one radio. Package radios coordinates several of them and
// is the layer the rest of the application normally talks to.
package session
