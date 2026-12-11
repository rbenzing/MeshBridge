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

- **Sends RF.** Requires `confirm: true` and the radio's current identity (`identity`, the local node in `!xxxxxxxx` form), so a stale page cannot trace from the wrong radio.
- Meshtastic only (`TRACEROUTE_APP`). One traceroute per radio per 30 s (firmware also rate-limits). Times out after 60 s with an error; a late reply is discarded. It is a long route (`webapp.LongRoutes`).
- `route` is the full forward path, from this radio to the target; `back` is the return path from the target to this radio, present only when the firmware reported it. Each hop's `snr` is the SNR measured by that hop receiving from the previous one; it is absent for the first hop and when unknown.
- **MeshCore is excluded.** `CMD_SEND_TRACE_PATH` (code 36, `MyMesh.cpp:1804-1829` at commit `a2921870`) and `PUSH_CODE_TRACE_DATA` (0x89, `MyMesh.cpp:842-873`) exist, but the command traces a caller-supplied path of 1–3-byte repeater hashes rather than discovering a route to a node, and the reply identifies hops only by those hash prefixes. A correct implementation needs path-hash-mode-aware path construction and the companion command worker, which belongs to the MeshCore administration work. It is not offered; the route returns an error for a MeshCore radio.

### Export

`POST observe/export {"format":"geojson|kml|csv","kind":"nodes|positions|links|telemetry","includeLocation":false,"from":"...","to":"...","node":"..."}` → `{"filename":"meshbridge-nodes-default-20261210-140300.geojson","mime":"application/geo+json","content":"..."}`

- **Location is omitted unless `includeLocation` is true.** Without it, GeoJSON features have `"geometry": null`, KML placemarks have no geometry and CSV has no coordinate columns. A positions export is refused without `includeLocation`.
- GeoJSON follows RFC 7946 (`[lon, lat(, alt)]`); a track that crosses the antimeridian is split into a `MultiLineString` (RFC 7946 §3.1.9). KML is KML 2.2 (`http://www.opengis.net/kml/2.2`). Telemetry is exported as CSV or GeoJSON (null geometry); KML supports nodes, positions and links.
- Redaction: network fingerprints and the observing radio's identity are never exported; MeshCore public keys are shortened to their 6-byte prefix (12 hex characters). CSV text cells beginning with `=`, `+`, `-`, `@`, tab or carriage return are prefixed with `'` (spreadsheet formula injection).
- Output is validated before it is returned (well-formed JSON/XML, coordinate ranges). Content is capped at 8 MiB; narrow the time window if exceeded.
- MIME: `application/geo+json`, `application/vnd.google-earth.kml+xml`, `text/csv`.

### Retention and deletion

`GET observe/retention` and `POST observe/retention` (desktop bridge: `observe/retention/set`) with `{"positionDays":30,"telemetryDays":30,"linkDays":30,"maxRowsPerRadio":200000}`. Days 1–3650; `maxRowsPerRadio` 1000–2,000,000 and applies to each history table (positions, telemetry, links, routes) per radio. The POST returns the stored settings and applies them immediately.

`POST observe/delete {"node":"!87654321","confirm":true}` deletes one node's history on this radio; `{"all":true,"confirm":true}` deletes this radio's entire observation history. Returns `{"deleted": <rows>}`.

### Map packages

| Route | Result |
|---|---|
| `GET maps/packages` | `[{"id","name","kind":"raster\|vector","format":"png\|jpeg\|webp\|avif\|mvt","minZoom","maxZoom","bounds":[w,s,e,n],"center":[lon,lat,zoom]?,"attribution","sizeBytes","importedAt"}]` |
| `POST maps/import?name=` | Browser host only. Body: the raw `.pmtiles` file (`Content-Type: application/octet-stream`), streamed to a temporary file (at most 4 GiB), validated, then stored. Returns the package. |
| `POST maps/delete {"id","confirm":true}` | `{"ok":true}` |
| `GET maps/tile/{id}/{z}/{x}/{y}` | Tile bytes; `Content-Type` from the tile type, `Content-Encoding: gzip` when the package stores gzip tiles; 204 for a missing tile; 400 bad coordinates; 404 unknown package. |
| `GET maps/style/{id}` | MapLibre style JSON (version 8) whose only source is the local tile URL. |

`attribution` is plain text (HTML removed); render it as text, never as HTML. When empty, show "attribution not provided by package".

## Desktop integration (Go hooks)

- **Import:** `(*application.Application).ImportMapPackage(path, name string) (maps.Package, error)`. The desktop chooses the path with a native open dialog and calls this; the file is copied and validated, the original is never modified.
- **Tiles and styles:** `(*application.Application).MapHandler() http.Handler` serves `/maps/tile/{id}/{z}/{x}/{y}` and `/maps/style/{id}`. Mount it on the Wails `AssetServer` (`assetserver.Options.Handler`, or a middleware that routes `/maps/` to it) without `http.StripPrefix`. The style then points MapLibre at `http://wails.localhost/maps/tile/...`. The browser host serves the same handler at `/api/maps/` behind the token; MapLibre must add the bearer header with `transformRequest`.
- **Packages list/delete:** use the bridge routes `maps/packages` and `maps/delete`.
- MapLibre must run without `blob:` workers under the browser host's Content-Security-Policy: use the CSP build and a same-origin worker (`maplibregl.setWorkerUrl`). Styles never reference glyphs, sprites or remote URLs.
