MeshBridge 0.7.0 maps-topology, backend half: evidence (code complete, verification pending)
=========================================================================================
Role: GIS and telemetry engineer (agents/06-maps-telemetry.md). Gate status NOT changed.
Base: main 84a4dd7. The commit containing this file is the evidence commit.

Environment (local, no radios attached; simulators and synthetic fixtures only)
  OS: Windows 11 Pro x64, Microsoft Windows [Version 10.0.26300.9974]
  Go 1.27.5 windows/amd64 (portable, GOTOOLCHAIN=local), no cgo (no -race); SQLite = System32 winsqlite3.dll
  Python 3.14.10 (scratch venv outside the repo), Playwright for Python 1.66.0, bundled Chromium (chromium-1259)
  axe-core 4.14.1 (npm pack; axe.min.js sha256 29348999450cdf2849a8e70b7912fc2da85a849da39c0d0d5394f51d4a9ed95c)
  Node 24.22.1 (only to fetch axe-core)

Files
  go-test.txt        go test -count=1 ./... (exit code at the end)
  checks.txt         gofmt -l, go vet ./..., GOOS=linux go build ./... and vet (exit codes)
  fuzz.txt           60 s fuzzing per target (PMTiles reader x2, Meshtastic observation decoder, MeshCore path and RX log decoders)
  performance.txt    100,400-observation large-history test and 3,000-point session track (timings)
  e2e/               test/e2e_browser_chat.py run against this commit (console log, results JSON, exit code)

What this does not show
  - No real Meshtastic/MeshCore firmware, NodeDB, NeighborInfo, traceroute, LOG_RX_DATA or telemetry capture.
  - No MapLibre rendering in a browser or WebView2; no desktop UI (built separately against docs/MAPS-TOPOLOGY.md).
  - Windows DPAPI protection of observations.sqlite3.key under a real user account was exercised only by these
    tests running as the current user (same mechanism as the chat key; not separately audited).
  - No coordinates or names from real people or places are in this evidence; all values are simulator constants.
