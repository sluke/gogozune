# Gogozune

English | [中文](README-CN.md)

A native macOS desktop app and read-only diagnostic CLI for browsing, backing up, syncing, and managing a first-generation **Microsoft Zune 30 GB** (stock firmware 3.3) over USB — built with **Go 1.27+** and **[egoist/mygo](https://github.com/egoist/mygo)** Native UI, referencing **[skrud/zune-manager](https://github.com/skrud/zune-manager)** for its Zune MTP design, `libmtp` patches, and safety workflow.

No hardware modification, jailbreaking, firmware flashing, formatting, or factory reset is performed.

## Screenshots

> Rendered from MyGo's headless UI tester using synthetic sample data.

![Artists 3-Column Browser (Light)](assets/screenshots/artists-light.png)

| Album Grid (Dark) | Sync Plan Preview |
| --- | --- |
| ![Album Grid (Dark)](assets/screenshots/album-grid-dark.png) | ![Sync Plan Preview](assets/screenshots/plan-preview-light.png) |

| Playlists (Full Manage) | Track Metadata Editor |
| --- | --- |
| ![Playlists (Full Manage)](assets/screenshots/playlists-full-manage-light.png) | ![Edit Track Info](assets/screenshots/edit-track-info-light.png) |

| Photos | Videos |
| --- | --- |
| ![Photos](assets/screenshots/photos-light.png) | ![Videos](assets/screenshots/videos-light.png) |

---

## Architecture

Gogozune keeps all business logic, indexing, tag parsing, planning, and UI rendering in **pure Go** (zero CGO needed for offline tests), isolating `libmtp` and macOS `IOKit` inside two thin Darwin-only CGO leaf packages.

```mermaid
flowchart TD
    GUI["cmd/gogozune (MyGo Native UI)"] --> UI["internal/ui"]
    CLI["cmd/gogozune-probe (Read-Only CLI)"] --> Store["internal/store"]
    UI --> Store
    Store --> Planning["internal/planning"]
    Store --> Library["internal/library"]
    Store --> Local["internal/local"]
    Store --> Device["internal/device"]
    Device -->|"ReadOnlyClient / AddTrackClient / WritableClient"| MTP["internal/mtp (CGO: libmtp-zune)"]
    GUI --> USB["internal/usb (CGO: IOKit 045E:0710)"]
```

### Reference & Key Improvements over Upstream

This project adapts the core architecture of [skrud/zune-manager](https://github.com/skrud/zune-manager) (and reuses the `zune-mtpz` `libmtp` fixes, notably `DEVICE_FLAG_BROKEN_MTPGETOBJPROPLIST_ALL`, progress callbacks, and uncached `LIBMTP_Object_Exists_On_Device`) with several architectural refinements:

- **Three-tier separated device interfaces** (`internal/device/client.go`):
  - `ReadOnlyClient` — browse, search, album art, storage refresh, object existence check, and verified export.
  - `AddTrackClient` — minimal write surface used exclusively by `Add-Only` track sync (`SendSong`, `CreateAlbum`, `UpdateAlbum`, `SetAlbumArt`).
  - `WritableClient` — full management surface (`UpdateTrackMetadata`, playlists, pictures, videos, delete).
- **Pre-write safety & session ownership** (`internal/store/{store,session,ops,flow,add}.go`):
  - Every connection starts in **`Read-Only`**. Preconditions (MTPZ auth verified, supported Zune model, stock 3.3 firmware, complete library listing, and no pending rescan) are enforced before any write.
  - `Add-Only` previews are bound to the exact connection generation, library version, file SHA-256 fingerprints, target albums, and expected bytes. Confirmations are consumed one-shot (preventing double-click duplicates), and existing album `ItemIDs` are validated before updates.
  - Every operation carries a `(generation, opID)` token. Any uncertain write outcome immediately aborts the batch, revokes write permissions back to `Read-Only`, requires reconnect + rescan before further writes, and records pending items for read-only reconciliation (`ReconcilePending`) without blind retries.
  - Late callbacks from detached sessions are isolated in `staleRecords` so they never pollute a new session.
- **Separated queue vs. execution timeouts** (`internal/device/worker.go`):
  - All `libmtp` calls run strictly serially on one worker goroutine.
  - Queue wait timeouts/cancellations return `KindQueueTimeout` without tripping the circuit breaker; only an *executing* call that exceeds its timeout marks the worker `stuck`.
- **Verifiable atomic backups** (`internal/planning/export.go`, `internal/store/export.go`):
  - Shared `ExportItems` implementation used by both GUI and CLI.
  - Full backups require an empty directory, check Unicode NFC / case / sanitization path collisions up front, write to exclusive temp files, verify byte size and SHA-256 checksums, re-read disk files to confirm integrity, and publish `manifest.json` atomically without overwriting existing manifests.
- **Partial metadata updates** (`internal/mtp/session_darwin.go`):
  - Track metadata editing uses `LIBMTP_Set_Object_String` / `LIBMTP_Set_Object_u16` to send *only modified properties* (title, artist, album, genre, track number), avoiding zeroing out duration, bitrate, sample rate, play counts, or ratings.
- **Single-pass library indexing** (`internal/library/index.go`):
  - `ArtistCounts` and `GenreCounts` compute totals and naturally sorted group counts in a single pass with NFC/accent-folding normalization.
- **Pure-Go media parsing** (`internal/local/`):
  - ID3v2.2/v2.3/v2.4/ID3v1 parser with UTF-16, UTF-8, and GBK/GB18030 fallback plus MP3 frame/Xing/VBRI duration estimation.
  - Pure-Go JPEG/PNG decoding with `image.DecodeConfig` dimension/area safety guards, EXIF orientation correction, and scaling (`<= 240×240` for album art, `<= 640px` for photos).

### Package Layout

| Path | Responsibility |
| --- | --- |
| `cmd/gogozune` | Desktop app entry point, macOS menus, native pickers, USB attach/detach wiring, safe quit |
| `cmd/gogozune-probe` | Read-only terminal diagnostic CLI and synthetic MP3 fixture generator |
| `internal/model` | Domain types (`MediaItem`, `AlbumObject`, `PlaylistObject`, `TrackMetadataEdit`, `SafetyMode`, `DeviceIdentity`) |
| `internal/device` | `ReadOnlyClient` / `AddTrackClient` / `WritableClient`, error classification, serial `Worker` |
| `internal/mtp` | Darwin CGO binding to `libmtp-zune` (plus non-CGO stub for offline builds/tests) |
| `internal/usb` | Darwin CGO `IOKit` watcher for `045E:0710` (plus stub) |
| `internal/library` | NFC-normalized index, natural sort, search, single-pass artist/genre counts |
| `internal/local` | File scanner, ID3 tag reader, MP3 duration estimator, artwork/picture resizer |
| `internal/planning` | Duplicate detection, peak-space `AddPlanner` (10 MiB margin), `DeletePlanner`, conflict-checked backup manifest |
| `internal/store` | State machine, session/op lifecycle, `AddFlow`, shared export, metadata/album/playlist/media operations |
| `internal/ui` | MyGo Native UI (sidebar, 3-column browser, album grid, genres, playlists, photos, videos, dialogs) |
| `internal/testutil` | Synthetic MP3/image fixture generators and in-memory `FakeZuneDevice` |

---

## Prerequisites

- macOS (Apple Silicon tested) with Xcode Command Line Tools
- **Go 1.27+**
- Local patched `libmtp` built at `../.local-build/mtp` (see workspace root [README.md](../README.md) and `bash ../tools/build-local-libmtp.sh`)
- User-provided MTPZ authentication file (`~/.mtpz-data`) kept **outside** the repository

---

## Usage

### Build & Package

Run commands from the `Gogozune/` directory:

```sh
# Build standalone macOS app bundle (bundles dylibs & ad-hoc signs)
bash scripts/bundle-macos.sh
# Output: build/Gogozune.app

# Build read-only diagnostic CLI
CGO_ENABLED=1 go build -o build/gogozune-probe ./cmd/gogozune-probe
```

### Desktop App (`Gogozune.app`)

1. Optional USB check (opens no device session):
   ```sh
   zsh ../tools/check-usb.zsh
   ```
2. Launch `build/Gogozune.app` and connect your Zune 30 over USB. The app waits 2 seconds for enumeration to settle, performs MTPZ verification, reads tracks/albums/playlists/media, and always enters **`Read-Only`** mode.
3. **Safety Modes** (toolbar popover):
   - **`Read-Only` (default)** — Browse Artists (3-column list or album grid), Genres, Playlists, Photos, Videos; search & sort; preview sync plans (Dry-Run); run full SHA-256 backups to an empty directory (`⌘B`).
   - **`Add-Only`** — Add new MP3 tracks via file picker (`⌘O`) or drag-and-drop. Duplicates are skipped automatically. Review the plan preview (new songs, new/appended albums, cover art actions, incoming bytes) and confirm device model, firmware 3.3, power, and backup before copying.
   - **`Full Manage` (confirmation-gated)** — Click `Full Manage` and confirm the warning dialog to unlock full editing for the *current session only* (disconnect/reconnect resets back to locked `Read-Only`):
     - **Track metadata editing** (single & batch): Right-click track(s) → `Edit Info…` to edit title, artist, album, genre, and track number (batch mode leaves blank fields unchanged).
     - **Album editing & cover art**: Right-click an album → `Edit Album…`, `Set Cover Art…` (JPEG/PNG auto-scaled to `<= 240×240`), or `Create Album Object…`; right-click selected tracks → `Group into New Album…`.
     - **Playlists**: Create, rename, add tracks, reorder (`↑`/`↓`), remove tracks, or delete playlists (without deleting underlying songs).
     - **Photos & Videos**: Add/export/delete photos (auto-oriented JPEG `<= 640px`) and videos (`.wmv`/`.mp4`/`.m4v`, direct sync without transcoding; Zune 30 natively plays `320×240 WMV` ≤30 fps).
     - **Overwrite & Delete**: Replace duplicates or delete selected items/albums with confirmation dialogs.
4. **Recovery**: If an operation reports an uncertain outcome, writes are automatically aborted and locked back to `Read-Only`. Reconnect and rescan to reconcile before taking further write actions. If the device becomes unresponsive (`stuck`), quit Gogozune and soft-reset the Zune (`Back + Up`).

### Diagnostic CLI (`gogozune-probe`)

The CLI is **strictly read-only**. All write commands are rejected before opening a USB connection (even if `--allow-write` is passed). Use the desktop app for confirmed writes.

```sh
# Read-only inspection
./build/gogozune-probe info
./build/gogozune-probe list
./build/gogozune-probe albums
./build/gogozune-probe genres
./build/gogozune-probe playlists
./build/gogozune-probe folders
./build/gogozune-probe files
./build/gogozune-probe exists <id>
./build/gogozune-probe get <id> <file>
./build/gogozune-probe art-get <albumID> <file>
./build/gogozune-probe read-check <dir>
./build/gogozune-probe backup <empty-dir>   # Exports all tracks & writes verified manifest.json

# Synthetic test fixtures (offline, no device needed)
./build/gogozune-probe make-test-album <dir>
./build/gogozune-probe make-unicode-check <dir>

# Print connect stage timings
ZUNE_PROBE_PROGRESS=1 ./build/gogozune-probe info
```

---

## Development & Offline Checks

All offline tests use synthetic fixtures and never touch a real device:

```sh
# Quick pure-Go unit & headless MyGo UI tests
bash scripts/test.sh

# Full offline verification suite
gofmt -l cmd internal
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 -cover ./...
CGO_ENABLED=0 go test -run=^$ -bench='Benchmark(Artist|Genre)Counts' -benchmem ./internal/library
CGO_ENABLED=0 go test -fuzz=FuzzParseID3v2 -fuzztime=3s ./internal/local
CGO_ENABLED=0 go test -fuzz=FuzzZuneAlbumArt -fuzztime=3s ./internal/local
CGO_ENABLED=1 go test -race -count=1 ./...
CGO_ENABLED=1 go vet ./... && CGO_ENABLED=1 go build ./cmd/...
```

## Documentation & Verification Status

- [Refactoring Plan](docs/refactoring-plan.md) · [Code Quality Plan](docs/code-quality-plan.md) · [Workspace Safety Rules](../AGENTS.md)
- **Offline verification**: All unit tests, regression tests (A1–D2), headless UI tests, benchmarks, fuzz tests, CGO race checks, `vet`, and `Gogozune.app` ad-hoc bundle signing pass.
- **Real-device verification (baseline recorded 2026-12-25; re-verify after latest edits)**:
  - Passed on baseline: USB detection (`045e:0710`), firmware `03.30.00039.00-00435` & MTPZ read check, 4/4 full backup with SHA-256 manifest, single MP3 add + readback + 240×240 art, reconnect integrity check, native playlist read/create & on-device playback, `folders`/`files` read probe, picture upload & reconnect readback.
  - **Pending device verification**: All changes introduced in the code-quality refactor (A–F), GUI dry-run/confirmation flow, track/album metadata editing, album cover replacement, album grouping, playlist edit/reorder/delete, video sync/playback, `Pictures` menu display, on-device audio playback for newly added tracks, and disconnect/cancel recovery.
