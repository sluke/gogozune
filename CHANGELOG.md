# Changelog

## 0.1.0 - 2026-12-26

### Features
- Initial release of Gogozune for macOS (Apple Silicon), built with Go 1.27+ and MyGo Native UI, referencing `skrud/zune-manager`.
- Browse Microsoft Zune 30 GB libraries over USB (Artists 3-column list & album grid, Genres, Playlists, Photos, Videos) with real-time search, natural sorting, and lazy-loaded album artwork.
- Three-tier safety model starting in `Read-Only`, with `Add-Only` confirmed MP3 sync (using the narrow `AddTrackClient` interface) and confirmation-gated `Full Manage` unlocked per session.
- Complete library editing in `Full Manage`: single/batch track metadata editing (incremental per-property updates via `LIBMTP_Set_Object_String` / `LIBMTP_Set_Object_u16`), album rename/artist editing, album cover replacement (auto-oriented JPEG/PNG scaled to `<= 240×240`), album object grouping, playlist creation/edit/reorder/delete, photo & video sync/export/delete, and overwrite/delete with confirmation.
- Shared, verifiable backup export (`ExportItems`) requiring an empty directory, Unicode NFC/case/sanitization conflict detection, size and SHA-256 verification, and atomic non-overwriting `manifest.json` publication.
- Read-only terminal diagnostic CLI (`gogozune-probe`) and synthetic MP3 fixture generator.

### Safety & Reliability
- Pre-write validation for MTPZ authentication, supported Zune model, stock 3.3 firmware, complete library listing, available space (with 10 MiB margin), and source file SHA-256 fingerprints.
- Bound `(generation, opID)` operation ownership: uncertain write outcomes immediately abort the batch, revoke write permission back to `Read-Only`, and record items for read-only reconciliation without blind retries.
- Separated queue-wait timeout/cancellation from execution timeout in `device.Worker` so queued cancellations do not trip the stuck circuit breaker.
- Idempotent session cleanup on connect failure, detach, and quit; delayed USB attach timers cancel immediately on detach or quit.
- Image decode dimension/area bounds guards and fuzz tests for ID3v2 and artwork parsing.

### Performance
- Single-pass `ArtistCounts` and `GenreCounts` indexing (5,000 synthetic tracks: empty artist counts ~0.29 ms / 9.5 KB vs. 8.31 ms / 22.71 MB).

### Documentation
- Added bilingual English and Chinese READMEs with UI screenshots rendered from synthetic test fixtures.

### Platform Notes
- **macOS (Apple Silicon)** only in `v0.1.0`. Windows release artifacts are omitted because `internal/mtp` and `internal/usb` do not yet implement Windows USB/MTP backends (currently stubs).
- **Hardware verification note**: Offline checks (unit, regression, headless UI, benchmarks, fuzz, CGO race, `vet`, and ad-hoc bundle signing) pass. Post-refactor changes and newly added editing flows remain pending real-device verification.
