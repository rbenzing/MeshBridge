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

Results (this tree)
  go test -count=1 ./...            exit 0, all 15 packages with tests pass (go-test.txt)
  gofmt / vet / linux build+vet     all exit 0 (checks.txt)
  fuzz, 60 s each, all exit 0, no crashers (fuzz.txt):
    internal/maps FuzzOpen 22,354,438 execs; FuzzDirectory 5,680,261
    internal/observe FuzzFromMeshtastic 15,005,843; FuzzPathHops 14,579,652
    internal/protocol/meshcore FuzzParseRxLog 23,322,532
  large history: 100,400 observations ingested in ~14 s (250-item batches); bounded queries 1–40 ms,
    retention pass ~110 ms; 3,002-point simulator track through the real session reader in ~0.6 s,
    0 dropped (performance.txt)
  e2e: python test/e2e_browser_chat.py --axe <scratch>/axe.min.js --evidence <scratch>/run1
    Ran 12 tests, OK, exit 0 (e2e/). One run; the new simulator observation traffic is not chat and
    did not change any asserted message count.

Follow-up ticket (commit 51904fe; merged main 8fa21c0 first)
  followup-cross-version-and-keys.txt  binaries built from main 8fa21c0 (git archive) and from 51904fe:
    coordinator-cross-version-compat.py OLD NEW   PASS, exit 0 (chat history and profile written by OLD read by NEW)
    profiles-cross-version-compat.py OLD NEW      PASS, exit 0 (4 profiles OLD->NEW identical; NEW write read
                                                  identically by OLD: profiles-aead-v1 format unchanged)
    key-recovery-cli.py NEW                       PASS, exit 0 (chat, profiles, observations: export, loss refused,
                                                  wrong passphrase refused, restore, restart)
  go-test.txt / checks.txt                      re-recorded on 51904fe, all exit 0
  e2e-followup/                                 test/e2e_browser_chat.py --exe <51904fe binary>

What this does not show
  - No real Meshtastic/MeshCore firmware, NodeDB, NeighborInfo, traceroute, LOG_RX_DATA or telemetry capture.
  - No MapLibre rendering in a browser or WebView2; no desktop UI (built separately against docs/MAPS-TOPOLOGY.md).
  - Windows DPAPI protection of observations.sqlite3.key under a real user account was exercised only by these
    tests running as the current user (same mechanism as the chat key; not separately audited).
  - No coordinates or names from real people or places are in this evidence; all values are simulator constants.
