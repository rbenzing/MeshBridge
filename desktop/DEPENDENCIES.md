# Front-end dependencies and licence audit (MeshBridge is GPL-3.0-only)

All versions are pinned exactly in `frontend/package.json` and locked in `frontend/package-lock.json`;
`npm audit` reports 0 vulnerabilities (evidence logs). Every licence below is permissive and GPL-3.0-compatible
(MIT, ISC, BSD-2-Clause, BSD-3-Clause; `@maplibre/mlt` is dual MIT OR Apache-2.0, and Apache-2.0 is GPL-3.0-compatible).
Build-only tools: TypeScript 5.7.3 (Apache-2.0), esbuild 0.25.12 (MIT; its install script is denied), Prettier 3.10.3
(MIT; formats and checks the sources only).

Vendored, not installed: the icon path data in `frontend/src/ui/icons.ts` is a generated subset of Lucide
(lucide-static 1.90.0, ISC with MIT for Feather-derived icons; licence, provenance and the extraction script in
`third_party/lucide/`). Test-only: axe-core 4.14.1 (MPL-2.0) in `test/vendor/axe-core-4.14.1/`, loaded only by the
Playwright tests and never bundled.

## 0.7 maps-topology choices

| Need | Choice | Why |
|---|---|---|
| Offline map | **MapLibre GL JS 6.22.0** (BSD-3-Clause) | Maintained open-source WebGL renderer; consumes the backend's style and tile URLs only (PMTiles are read server-side). Markers are HTML elements and trails are a line layer, so no remote glyphs, sprites or fonts are needed. Its worker module is served from the same origin (`maplibre-gl-worker.js`), so the existing CSP (`script-src 'self'`, `connect-src 'self'`) needs no relaxation. The logo is disabled; the package attribution is always rendered as text. |
| Topology graph | **Hand-rolled SVG** (no dependency) | A deterministic ring layout by hop count is enough for the node counts one radio hears; it keeps the confirmed (solid) versus route-path (dashed) distinction explicit and accessible (SVG `role=img` summary plus a link table) without adding ~400 kB of Cytoscape.js. |
| Telemetry charts | **Hand-rolled SVG** (no dependency) | Gaps must be drawn as gaps (runs split at missing samples or time gaps); a small polyline renderer plus a data table does this without a chart library. |

The shared views live in `frontend/src/observe/` (framework-free TypeScript). The desktop imports them from source;
`npm run build` also emits `internal/webapp/ui/observe.js`, `observe.css` and `maplibre-gl-worker.js` for the browser
host (pinned outputs; `build-windows.ps1 -Locked` fails if they differ from what the source produces).

## Installed runtime packages

| Package | Licence |
|---|---|
| `@mapbox/jsonlint-lines-primitives@2.0.3` | MIT |
| `@mapbox/point-geometry@1.1.0` | ISC |
| `@mapbox/tiny-sdf@2.3.0` | BSD-2-Clause |
| `@mapbox/unitbezier@1.0.0` | BSD-2-Clause |
| `@mapbox/vector-tile@3.0.0` | BSD-3-Clause |
| `@maplibre/geojson-vt@7.0.1` | ISC |
| `@maplibre/maplibre-gl-style-spec@27.2.0` | ISC |
| `@maplibre/mlt@1.4.0` | MIT OR Apache-2.0 |
| `@maplibre/vt-pbf@4.3.3` | MIT |
| `@types/geojson@7946.0.16` | MIT |
| `bidi-js@1.1.0` | MIT |
| `earcut@3.2.4` | ISC |
| `gl-matrix@3.4.4` | MIT |
| `json-stringify-pretty-compact@4.0.0` | MIT |
| `kdbush@4.1.0` | ISC |
| `maplibre-gl@6.22.0` | BSD-3-Clause |
| `minimist@1.2.8` | MIT |
| `murmurhash-js@1.0.0` | MIT |
| `pbf@5.2.1` | BSD-3-Clause |
| `potpack@2.1.0` | ISC |
| `protocol-buffers-schema@3.6.1` | MIT |
| `quickselect@3.0.0` | ISC |
| `react@18.3.1`, `react-dom@18.3.1`, `scheduler@0.23.2`, `loose-envify@1.4.0`, `js-tokens@4.0.0` | MIT |
| `require-from-string@2.0.2` | MIT |
| `tinyqueue@3.0.0` | ISC |
| `zustand@5.1.0` | MIT |
| `@types/react@18.3.18`, `@types/prop-types@15.7.15`, `csstype@3.2.4` (types only) | MIT |

Bundled licence comments are kept at the end of each output file (`legalComments: 'eof'`).
