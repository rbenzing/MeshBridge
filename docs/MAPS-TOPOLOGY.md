# Maps, topology and telemetry (0.7.0 `maps-topology`, backend)

Status: code complete for the backend half, verification pending. The gate stays `open`. This file is the API contract for the desktop and browser user interfaces. Nothing here proves real-firmware interoperability: every observation path is tested with the simulators and synthetic fixtures only.

## API

Every route lives under `/api/` in the browser host and is called through `Bridge.Request(route, radio, body)` in the desktop host. Every route takes `?radio=` (default `default`) and uses the same bearer-token and origin checks as the rest of the API. Observation routes only ever read and write the named radio's rows; one radio's observations never appear in another radio's queries. Map packages are global (not radio-scoped), but the routes still accept `radio`.

Times are RFC 3339 strings in UTC (`2026-12-10T14:03:00.123Z`) in responses. Query parameters `from` and `to` accept RFC 3339 or Unix milliseconds; both are inclusive. Lists are bounded: each route has a default and a maximum `limit`, and returns the newest rows first in time order (see "Paging").

Errors are HTTP 400 with `{"error": "..."}`, as for every other route.

### Nodes

`GET observe/nodes?q=&limit=` (default 500, max 4096)

```json
[{"node":"!87654321","firmware":"meshtastic","network":"<fingerprint>","name":"Demo peer","shortName":"PEER",
  "role":"CLIENT","lastHeard":"...","stale":false,
  "position":{"lat":26.562,"lon":-81.862,"alt":12,"observedAt":"...","source":"self-report","precisionBits":32},
  "battery":87,"voltage":3.98,"snr":6.25,"rssi":-71,"hops":0}]
```

- `node`: Meshtastic `!xxxxxxxx` (node number in hex) or the MeshCore public key (64 hex characters).
- `firmware`: `meshtastic` or `meshcore`.
- `network`: the keyed network fingerprint the radio reported when this node was last observed (empty when not yet established). It is an opaque digest, never a key.
- `role`: Meshtastic `User.role` name (`CLIENT`, `ROUTER`, ...) or MeshCore advert type (`chat`, `repeater`, `room`, `sensor`, `unknown`). Empty when not reported.
- `lastHeard`: the newest time any observation of this node was made. `stale` is true when it is more than 2 hours old.
- `q` matches node ID, name or short name (case-insensitive substring). Sorted by `lastHeard`, newest first.
- Optional fields are absent when nothing was reported. **No position means none was reported; MeshBridge never estimates one.**

### Positions

`GET observe/positions?node=&from=&to=&limit=` (`node` required; default 1000, max 10000)

`[{"lat":..,"lon":..,"alt":..,"observedAt":"...","source":"self-report","precisionBits":13}]`, oldest first.

### Links

`GET observe/links?from=&to=&limit=` (default 2000, max 5000)

`[{"a":"!12345678","b":"!87654321","kind":"neighbor","snr":6.5,"rssi":-80,"observedAt":"...","source":"self-report","confirmed":true}]`

Only the newest observation of each `(a, b, kind)` within the window is returned. `a` → `b` is the direction of the measurement: `snr`/`rssi` were measured by `b` receiving from `a`.

| kind | Evidence | confirmed |
|---|---|---|
| `neighbor` | A Meshtastic NeighborInfo entry: node `a` was heard by the reporting node `b` with the reported SNR. | true |
| `traceroute` | One hop of a Meshtastic traceroute reply. | true only when the hop's SNR was reported (not `INT8_MIN`) |
| `route-path` | A MeshCore contact's stored outbound path (`out_path`). | **always false** |

A MeshCore contact list or stored path is **not physical adjacency**. It is the route the companion will try, learned from flood adverts or path updates, and it may be stale. Path hops are 1–3-byte hashes of repeater keys: a hop is shown as the contact key only when exactly one known contact matches the prefix, otherwise as `hash:<hex>`. The UI must label these links as unconfirmed routes, never as radio links. MeshBridge never infers an RF link from a contact list, never claims complete mesh visibility, and never draws coverage it did not measure.

`source` for links: `self-report` (NeighborInfo, reported by node `b`), `observer` (a traceroute run by this radio) and `advert` (MeshCore path learned from adverts).

### Routes (traceroute history, addition to the original contract)

`GET observe/routes?node=&from=&to=&limit=` (default 100, max 1000) returns earlier traceroute results, oldest first: `[{"node","route":[...],"back":[...],"observedAt","durationMs"}]` with the same hop shape as below.

### Telemetry

`GET observe/telemetry/metrics?node=` → `[{"metric":"device.battery_level","unit":"%","count":12,"first":"...","last":"..."}]`

`GET observe/telemetry?node=&metric=&from=&to=&limit=` (default 1000, max 10000) → `{"metric":"device.battery_level","unit":"%","points":[{"t":"...","v":87}]}`, oldest first.

Absent values are absent, never zero-filled: a metric is recorded only when the packet carried the field.

Metric names are `<group>.<field>`, using the Meshtastic protobuf field names: groups `device`, `environment`, `power`, `air_quality`, `local_stats`, `health`, and `radio` for measurements of received packets (`radio.rx_snr` dB, `radio.rx_rssi` dBm, `radio.hops`). MeshCore telemetry (Cayenne LPP) uses `lpp.<channel>.<type name>[.<axis>]`, e.g. `lpp.1.voltage`. GPS records in Cayenne LPP are not stored as telemetry and are never used as positions.

### Traceroute

`POST observe/traceroute {"identity":"!12345678","node":"!87654321","confirm":true}` → `{"route":[{"node":"!12345678"},{"node":"!87654321","snr":6.25}],"back":[...],"durationMs":2140}`

- **Sends RF.** Requires `confirm: true` and the radio's current identity (`identity`: the Meshtastic local node as `!xxxxxxxx`, or the MeshCore companion's public key), so a stale page cannot trace from the wrong radio.
- One traceroute per radio per 30 s, one at a time. Requests refused before transmitting (wrong identity, unknown node, not traceable) do not use the slot. It is a long route (`webapp.LongRoutes`).
- `route` is the full forward path, from this radio to the target; `back` is the return path from the target to this radio, present only when the firmware reported it. Each hop's `snr` is the SNR measured by that hop receiving from the previous one; it is absent for the first hop and when unknown.
- **Meshtastic** (`TRACEROUTE_APP`, `node` = `!xxxxxxxx`): any node. Times out after 60 s with an error; a late reply is discarded.
- **MeshCore** (`node` = a saved contact's full public key): **saved repeaters with a stored path only.** Firmware basis at commit `a2921870`: `CMD_SEND_TRACE_PATH` (36, `examples/companion_radio/MyMesh.cpp:1804-1829`) sends a TRACE packet direct along a caller-supplied list of hashes, whose size is 2^(flags & 3) bytes (v1.11+). Each node whose key starts with the next hash appends the SNR it measured and forwards it; when the list is used up, the receiving node reports it (`src/Mesh.cpp:42-65`). Only repeaters forward, and `PUSH_CODE_TRACE_DATA` (0x89, `MyMesh.cpp:842-873`) returns the hashes, one SNR per forwarding hop and the final SNR. The command does not discover routes, so MeshBridge traces **out and back** along what the companion already knows: the contact's stored `out_path` hashes, the repeater's own hash, then the stored hashes reversed. The companion is in range of the first hop, so it hears the final retransmission. The trace uses 1-byte hashes, or 2-byte hashes when the stored path uses 2- or 3-byte hashes (firmware code 10+). The contact's type and path are reread from the radio before transmitting. Correlation uses the push's path length, flags and random tag (`RESP_CODE_SENT` echoes the tag), and the reply must echo the exact hashes sent. The timeout comes from the firmware's estimate (at least 6 s); a late or foreign push is ignored. Hops other than the target are hash prefixes, shown as the only saved contact matching the prefix or `hash:<hex>`. A short hash can match more than one repeater on the air; this is inherent to MeshCore routing and is why intermediate hops are labelled by hash.
- **Not traceable on MeshCore** (refused without transmitting): chat, room and sensor contacts (they do not forward traces), contacts reached by flood (no stored path), paths longer than 63 hashes and unknown firmware versions.

### Name and key request (Meshtastic)

`POST meshtastic/request-user {"identity":"!12345678","node":"!87654321","confirm":true}` → `{"node":"!87654321","answered":true,"name":"Demo peer","shortName":"PEER","hasKey":true,"durationMs":2140}`

- **Sends RF.** Same rules as a traceroute: `confirm: true`, the radio's current identity, one at a time, one per 30 s, a long route. It has a rate limit of its own.
- Sends this radio's own user record (read from the radio, without the hardware address, and without the key for licensed operators) as `NODEINFO_APP` with `want_response` and `want_ack` over the primary channel. Encrypted direct messages need the key on both sides; without the recipient's key firmware refuses to send them (`PKI_SEND_FAIL_PUBLIC_KEY`).
- `answered: false` means that the node confirmed the request, and so has this radio's name and key, but did not send its own. Firmware v2.7.26 answers a node only when that node has not asked within 12 hours, and every request starts them anew; nor does it answer within about 10 minutes of its last announcement (`src/modules/NodeInfoModule.cpp`).
- A node that cannot be reached ends as `name request failed: MAX_RETRANSMIT`. An implicit acknowledgment by a relay is not a confirmation. The API reports whether the answer had a key, never the key.
- Checked on two Heltec V3 radios with firmware 2.7.26: a request confirmed but not answered, in both directions; and, 13 minutes after a restart of the answering radio, a request answered with name and key.

### Export

`POST observe/export {"format":"geojson|kml|csv","kind":"nodes|positions|links|telemetry","includeLocation":false,"from":"...","to":"...","node":"..."}` → `{"filename":"meshbridge-nodes-default-20261210-140300.geojson","mime":"application/geo+json","content":"..."}`

- **Location is omitted unless `includeLocation` is true.** Without it, GeoJSON features have `"geometry": null`, KML placemarks have no geometry and CSV has no coordinate columns. A positions export is refused without `includeLocation`.
- GeoJSON follows RFC 7946 (`[lon, lat(, alt)]`); a track that crosses the antimeridian is split into a `MultiLineString` (RFC 7946 §3.1.9). KML is KML 2.2 (`http://www.opengis.net/kml/2.2`). Telemetry is exported as CSV or GeoJSON (null geometry); KML supports nodes, positions and links.
- Redaction: network fingerprints and the observing radio's identity are never exported; MeshCore public keys are shortened to their 6-byte prefix (12 hex characters). CSV text cells beginning with `=`, `+`, `-`, `@`, tab or carriage return are prefixed with `'` (spreadsheet formula injection).
- Output is validated before it is returned (well-formed JSON/XML, coordinate ranges). Content is capped at 8 MiB; narrow the time window if exceeded.
- MIME: `application/geo+json`, `application/vnd.google-earth.kml+xml`, `text/csv`.

### Ingestion statistics (addition)

`GET observe/stats` → `{"written","dropped","rejected","failed","lastError"}`: batches committed, batches dropped because the ingestion queue was full or the store closed, individual observations rejected by validation (for example an out-of-range or 0/0 position), batches whose transaction failed, and the last error. Nothing is dropped silently.

### Retention and deletion

`GET observe/retention` and `POST observe/retention` (desktop bridge: `observe/retention/set`) with `{"positionDays":30,"telemetryDays":30,"linkDays":30,"maxRowsPerRadio":200000}`. Days 1–3650; `maxRowsPerRadio` 1000–2,000,000 and applies to each history table (positions, telemetry, links, routes) per radio. The POST returns the stored settings and applies them immediately.

`POST observe/delete {"node":"!87654321","confirm":true}` deletes one node's history on this radio; `{"all":true,"confirm":true}` deletes this radio's entire observation history. Returns `{"deleted": <rows>}`.

### Map packages

| Route | Result |
|---|---|
| `GET maps/packages` | `[{"id","name","kind":"raster\|vector","format":"png\|jpeg\|webp\|avif\|mvt","minZoom","maxZoom","bounds":[w,s,e,n],"center":[lon,lat,zoom]?,"attribution","sizeBytes","importedAt"}]` |
| `POST maps/import?name=` | Browser host only. Body: the raw `.pmtiles` file (`Content-Type: application/octet-stream`), streamed to a temporary file (at most 4 GiB), validated, then stored. Returns the package. |
| `POST maps/delete {"id","confirm":true}` | `{"ok":true}` |
| `GET maps/problems` | `["file stray.pmtiles is not in the index and is not served", ...]`: issues found when the store opened (a listed package whose file is missing or no longer valid and was dropped, a package file the index does not list, a temporary file that could not be removed). File names only, never full paths; `[]` when there are none. Show them so a user knows why a package disappeared. |
| `GET maps/tile/{id}/{z}/{x}/{y}` | Tile bytes; `Content-Type` from the tile type, `Content-Encoding: gzip` when the package stores gzip tiles (browser host; the desktop `/maps/` route sends them decompressed, at most 16 MiB, because WebView2 ignores `Content-Encoding` on responses the app supplies); 204 for a missing tile; 400 bad coordinates; 404 unknown package. |
| `GET maps/style/{ids}` | MapLibre style JSON (version 8) whose only tile sources are the local tile URLs. `{ids}` is one package ID, or several separated by commas, which are drawn as one map (see Styles). 404 when one of them is unknown. |

`attribution` is plain text (HTML removed); render it as text, never as HTML. When empty, show "attribution not provided by package".

## Desktop integration (Go hooks)

- **Import:** `(*application.Application).ImportMapPackage(path, name string) (maps.Package, error)`. The desktop chooses the path with a native open dialog and calls this; the file is copied and validated, the original is never modified.
- **Tiles and styles:** `(*application.Application).MapHandler() http.Handler` serves `/maps/tile/{id}/{z}/{x}/{y}` and `/maps/style/{ids}`. Mount it on the Wails `AssetServer` (`assetserver.Options.Handler`, or a middleware that routes `/maps/` to it) without `http.StripPrefix`. The style then points MapLibre at `//wails.localhost/maps/tile/...`. The browser host serves the same handler at `/api/maps/` behind the token; MapLibre must add the bearer header with `transformRequest`.
- **Packages list/delete:** use the bridge routes `maps/packages` and `maps/delete`.
- MapLibre must run without `blob:` workers under the browser host's Content-Security-Policy: use the CSP build and a same-origin worker (`maplibregl.setWorkerUrl`). Styles never reference glyphs, sprites or remote URLs.
- The style's tile URL is **scheme-relative**: `//<request host><prefix>tile/<id>/{z}/{x}/{y}`. It takes the scheme of the page that loads it: `http` in the browser host and Windows WebView2, or the custom scheme a Wails build uses on other platforms. MapLibre resolves it against the page (or its same-origin worker). If a MapLibre build resolves URLs against a `blob:` worker instead, make the URL absolute in `transformRequest` with `new URL(url, location.href)`.

## Data model and storage

`observations.sqlite3` sits beside the chat history database (the directory of `messages.json.sqlite3`), with its own key `observations.sqlite3.key` (DPAPI on Windows, an owner-only key file elsewhere, via `vault.LoadKey` as for chat and profiles). Map packages live in the `maps` directory beside it; they are public map data, not encrypted, and have no key. Back up the observations key with `meshbridge -key-export <bundle> -key-purpose observations` (see ENCRYPTION.md); `meshbridge -key-list` prints every encrypted store's key file.

| Table | One row per | Opaque index columns | Plain columns |
|---|---|---|---|
| `obs_nodes` | radio × node (merged current view) | `id`, `radio`, `network` | `firmware`, `heard` (ms) |
| `obs_positions` | position observation | `id`, `radio`, `network`, `node` | `firmware`, `t` (ms) |
| `obs_links` | link observation (route-path: one row per stored path, refreshed) | `id`, `radio`, `network`, `link` | `firmware`, `t` |
| `obs_routes` | traceroute result | `id`, `radio`, `network`, `node` | `firmware`, `t` |
| `obs_telemetry` | telemetry value | `id`, `radio`, `network`, `node`, `metric` | `firmware`, `t` |
| `obs_settings` | retention settings (JSON) | — | payload |
| `observe_schema` | schema kind, version, key verifier | — | — |

Indexes: `(radio, heard)` on nodes; `(radio, node, t)` and `(radio, firmware, network, t)` on positions; `(radio, t)` and `(radio, firmware, network, t)` on links; `(radio, node, t)` on routes; `(radio, node, metric, t)` and `(radio, firmware, network, t)` on telemetry.

- **Encryption.** Every row payload (names, node IDs, coordinates, values, SNR, routes, network fingerprints) is AES-256-GCM with a fresh random nonce, using keys derived from the store key by the same scheme as `chat-aead-v3`. The helper is shared with the chat store (`internal/vault/rows.go`); there is no second crypto design. The associated data binds each payload to its table, row ID, radio, node/link/metric index and time, so a payload moved to another row or radio fails authentication. Radio IDs, node IDs, networks, link keys and metric names appear only as HMAC-SHA256 indexes. A test scans the database file for plaintext names, node IDs, coordinates, values and the radio ID.
- **Visible metadata.** Observation times (ms), firmware family (`meshtastic`/`meshcore`), row counts, equality of opaque indexes and ciphertext lengths. Deletion and whole-file rollback are not detected (there is no manifest, unlike chat): this is history, not an authenticated archive. SQLite `secure_delete` is on, but deleted data can survive in free pages, journals, backups or SSD remapping. Use full-disk encryption.
- **Schema versioning.** Version 1. A new database is created together with its key ("migration from nothing"). These are refused at startup rather than replaced or misread: a key without its database, a database without its key, a wrong key, another store's database, and a higher schema version (written by a newer MeshBridge). Do not downgrade.
- **Duplicates and order.** Row IDs are keyed hashes of the observation's identity (radio, node, time, source and, for positions, coordinates), so a packet heard twice, or a NodeDB entry re-sent at every connection, is stored once. Each merged node field remembers when it was observed; an older observation arriving late is kept in the history but never overwrites newer current values. `lastHeard` is the newest receive time, clamped to the local clock.
- **Bounds.** Ingestion is asynchronous and never blocks a radio reader: frames are queued (4096 batches) and written by one worker with group commit (up to 256 batches per transaction; a failed group is retried batch by batch). A full queue drops and counts. Each batch is capped at 512 items, each radio at 4096 nodes, each history table at `maxRowsPerRadio` rows per radio, and every query at the limits above. Retention runs at most once a minute during ingestion and immediately when settings change.
- **Multi-radio.** Every row carries the radio's opaque index and every query filters on it; one radio session's rows are never returned for another. The scope is the radio session ID: devices connected under the same session ID share its history.
- **Measured:** `docs/evidence/0.7-maps-backend/performance.txt`.

## Provenance rules

| Data | Meshtastic | MeshCore | `source` |
|---|---|---|---|
| Node name/role | `NODEINFO_APP` User; NodeDB `NodeInfo.user` | contact name and advert type | — |
| Position | `POSITION_APP`; NodeDB `NodeInfo.position` | contact advert latitude/longitude | `self-report` / `advert` |
| Position time | `Position.timestamp`, then `Position.time`, then the packet `rx_time`, then the local receive time. NodeDB entries without a plausible `last_heard` or position time are not recorded: no time is invented. | `last_advert` (sender's clock), then `lastmod` (radio clock); otherwise rejected | |
| SNR / RSSI / hops | `MeshPacket.rx_snr`, `rx_rssi`, `hop_start − hop_limit` of packets received over the air (not our own, not via MQTT) | `PUSH_CODE_LOG_RX_DATA` (0x88) only for an ADVERT heard with zero path hashes, i.e. from its originator | `observer` |
| Telemetry | `TELEMETRY_APP`: every numeric field present in device, environment, power, air-quality, local-stats and health metrics | `PUSH_CODE_TELEMETRY_RESPONSE` (0x8B) when its 6-byte prefix is the companion's own key (self telemetry, `GET meshcore/telemetry`; recorded under the companion's own node) or matches exactly one saved contact (the reply to a user-requested remote telemetry) | `self-report` |
| Links | NeighborInfo (only the reporter's own list), traceroute | contact `out_path` (route-path, never confirmed) | see Links |

A device timestamp is plausible when it is after 2020-01-01 and at most 10 minutes ahead of the local receive time. Positions must be finite and within ±90°/±180° (the poles and the antimeridian are valid). They must not be exactly 0/0, which both firmwares use for "no position". Altitude must be between −1000 m and 100 km, and precision bits between 1 and 32. Rejected data is counted, never stored. A node with no valid position has none: nothing is estimated from neighbours, routes or signal strength.

Meshtastic fields with explicit presence (proto3 `optional`) are recorded only when set. Fields without presence (for example `LocalStats` counters) follow protobuf semantics: a zero value is indistinguishable from "not sent" and is not recorded.

Meshtastic `precision_bits` below 32 mean the sender deliberately truncated its position (channel position precision). The stored coordinates are what was sent, and `precisionBits` must be shown so the map can draw the uncertainty instead of a falsely precise point.

## Privacy

- Location history is only what radios received. MeshBridge never looks up, geocodes or uploads a location, and never fetches map data from the network.
- Exports omit locations unless `includeLocation` is true, never contain network fingerprints or the observer's identity, and shorten MeshCore public keys.
- `observe/delete` removes one node's history or one radio's entire history; retention deletes old rows automatically.
- Evidence and bug reports must not contain real coordinates or node names.

## Offline map packages

### Format choice (audit)

| | PMTiles v3 (chosen) | MBTiles |
|---|---|---|
| Container | One file: 127-byte header, varint-encoded Hilbert-ordered directories, JSON metadata, tile blobs; bounded random reads | An SQLite database (`tiles` table, key/value `metadata`, TMS y-flip) |
| Safety | Parsed by MeshBridge's own bounded reader (`internal/maps`): every offset, length, count, decompressed size, directory depth and total walk is capped; fuzzed; checked against an official fixture | An imported file is an untrusted SQLite database opened by the SQLite engine, which exposes the whole file-format attack surface; SQLite's own guidance treats untrusted database files as hazardous |
| Dependencies | Standard library only (gzip) | SQLite (cgo on Linux) |
| Licensing | Specification public domain/CC0; reference implementations BSD-3-Clause (none used in production; one BSD-3 test fixture, provenance in `internal/maps/testdata/PROVENANCE`) | Specification and tools under permissive licences |

Accepted: internal compression none or gzip; tile compression none or gzip; tile types MVT (vector) and PNG, JPEG, WebP, AVIF (raster); zoom 0–24; bounds within ±180°/±90° with min ≤ max. Packages whose bounds cross the antimeridian are rejected. Brotli/zstd compression and MapLibre Tile (MLT) are refused with a clear error, because the standard library cannot decode and validate them.

Limits: 4 GiB per package, 16 GiB in total, 32 packages. Directories: at most 16 MiB decompressed (leaf directories at most 4 MiB compressed), 1,048,576 entries each, leaf depth 4; import walks at most 50 million entries and 1 million directories. Tiles at most 4 MiB, metadata 1 MiB, attribution 1024 characters, name 80.

Import copies the file to a temporary file in the `maps` directory and fsyncs it. It then validates the header, metadata and **every** directory and tile entry, renames the file into place and records it in `packages.json` (written atomically). Invalid, truncated, oversized or malicious files are rejected and their temporary copy removed. On startup, packages whose file is missing or no longer valid are dropped from the list and reported; a corrupt `packages.json` stops startup rather than being silently replaced. Tile and style read failures are logged (package ID and tile coordinates only).

### Styles

- **Raster:** a background layer and the raster source.
- **Protomaps basemaps** (packages with the layers `earth`, `water` and `roads`, `internal/maps/basemap.go`): a street map with land, parks, water, buildings from zoom 13, borders, and roads by their `kind` (highway, major, minor, path, rail, ferry), each road with an outline. Places and points of interest are left out, because without text a dot says nothing.
- **Other vector packages:** a background layer, then for each of the package's `vector_layers` (at most 64) a fill, a line and a circle layer, filtered by geometry type (single and multi geometries), in a fixed muted palette. **No text labels:** MeshBridge ships no licensed glyph set, and the style references no `glyphs`, `sprite` or remote URL, so it renders fully offline. Node names come from MeshBridge's own markers, not from the basemap.

- **Several packages as one map:** the server orders them, whatever the order of the IDs: packages without bounds at the bottom, then from coarse to detailed (`maxZoom`) and from large to small.
  - A package whose bounds lie inside those of a coarser one appears at the map zoom where the coarser one has no more detail. Other packages are drawn at every zoom.
  - Below the layers of a vector package, one rectangle per zoom in the background colour covers what lies below: the area of the tiles that touch its bounds, because tiles are drawn whole. So no place is drawn twice. Where such a package has a gap inside its bounds, the background shows, not the coarser map. Raster packages are drawn over what lies below.
  - A source layer has the same colour in every package.
- Both front ends offer "All maps" first when there is more than one package (`desktop/frontend/src/observe/maps.ts`). A map opens at the centre its package names, or on its whole extent when there is none or its zoom is 0, which is what `pmtiles extract` writes.

### Obtaining legally usable PMTiles

MeshBridge never downloads maps. Supply a file you are licensed to use, for example:

1. **A Protomaps basemap extract.** On a networked machine, install the `pmtiles` command-line tool (BSD-3) and extract a region from a published daily build, e.g. `pmtiles extract <build URL> region.pmtiles --bbox=<w,s,e,n> --maxzoom=14`. Protomaps basemap tiles are derived from OpenStreetMap and licensed under the ODbL: display "© OpenStreetMap contributors" (and Protomaps where the build asks for it). MeshBridge renders vector basemaps without labels.
   The size depends mostly on `--maxzoom`: one more level makes a file about twice as large. Use a coarse map of the country and a detailed one of your area. With the build of 27 December 2026:

   | Area | `--bbox` | `--maxzoom` | Size |
   |---|---|---|---|
   | Lower 48 states | `-125,24.4,-66.9,49.4` | 9 | 158 MB |
   | | | 10 | 388 MB |
   | | | 11 | 842 MB |
   | Florida | `-87.7,24.4,-79.9,31.1` | 12 | 177 MB |
   | | | 13 | 338 MB |
   | | | 14 | 616 MB |

2. **Your own raster tiles** (licensed imagery or your own survey), converted with `pmtiles convert` from MBTiles on a trusted machine.

Then import the file: in the desktop app through the native open dialog; in the browser host by uploading it (`POST maps/import`). The package `attribution` comes from its metadata; MeshBridge does not verify licences. Check the attribution and licence terms before sharing screenshots or exports.

## Simulator traffic

The Meshtastic simulator (`docs/DEVICE-SETTINGS.md`) also sends, once per connection after configuration sync (times relative to the connection):

| From | Traffic |
|---|---|
| Demo peer `!87654321` (direct, SNR 6.25 dB, RSSI −71 dBm) | full-precision position (26.562, −81.862, 5 m); device telemetry (battery 87 %, 3.98 V, channel utilization 12.5 %, air utilization 3.1 %, uptime 3600 s); NeighborInfo listing the local node (6.5 dB) and Chatty peer (2.25 dB) |
| Chatty peer `!13572468` (2 hops) | environment telemetry (21.5 °C, 40 %, 1013.2 hPa); a position at latitude 95° and a 0/0 position, both of which must be rejected |
| Distant node `!0d15ea5e` (3 hops) | two 13-bit-precision positions either side of the antimeridian (16.5° S 179.95° E, then 179.95° W); `SimOptions.TrackPoints` further positions for large-history tests |

Traceroute (`TRACEROUTE_APP` with `want_response`): Demo peer replies directly; Chatty peer via Demo peer; Distant node via Demo peer and Chatty peer, with the last forward hop's SNR unknown. Any other node never replies. Name requests: Demo peer and Chatty peer answer the first one with a key, Distant node without one; later ones are only acknowledged; any other node is out of reach. Demo peer's NodeDB entry now carries `last_heard` and a position time.

The MeshCore simulator (`docs/MESHCORE.md`) gives Demo peer a recent `last_advert` with its position. After every contact inventory it pushes two `PUSH_CODE_LOG_RX_DATA` frames: an advert from Demo peer heard directly (7.25 dB, −68 dBm, attributed) and an advert from the pending contact relayed over two path hashes (not attributed). With `SimulateWithRemoteNodes`, Sim repeater advertises 16.6° S 179.9° E. The simulator answers `CMD_SEND_TRACE_PATH` with `RESP_CODE_SENT` and a `PUSH_CODE_TRACE_DATA` in which hop *i* measured 6 − 1.5 *i* dB and the final reception 7.25 dB (a trace of Sim repeater runs `ab, 44, ab`); a path containing the silent repeater's hash is never answered. Self telemetry reports 4.12 V and 21.5 °C.

None of this traffic is chat, so the browser chat suite's message counts are unchanged.

## Limitations (verification pending)

- Mostly simulator and synthetic-fixture evidence. On Meshtastic hardware only the direct traceroute and the name and key request have been checked, between two Heltec V3 radios with firmware 2.7.26 on the same computer; a route with relays has not. NeighborInfo and telemetry captures from real Meshtastic radios, and everything here for MeshCore (including LOG_RX_DATA), are untested on hardware. Real firmware may omit `hop_start`, `rx_time` or neighbour timestamps; those cases fall back as documented above.
- MeshCore traceroute covers saved repeaters with a stored path only (see Traceroute), and has been run only against the simulator. Self and remote telemetry are recorded only when the user requests them; MeshBridge does not poll.
- User interface: the desktop page `desktop/frontend/src/features/nodes/` and the browser host's views in `desktop/frontend/src/observe/` use this contract; see `desktop/PARITY.md`. MapLibre renders the vector style of the BSD-3 test fixture offline in Chromium (`test/observe_ui_smoke.py`) and WebView2 (native smoke). Two Protomaps extracts (lower 48 states to zoom 9, Florida to zoom 14) were drawn as one map in Chromium and checked by eye. No raster package has been rendered.
