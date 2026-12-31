# TODO

## Roadmap (decided 2026-12-06)

Planned after reviewing the siblings: tidy-exif shipped its Windows right-click
app (v0.2.0/v0.3.0, real-Windows tested), and its Windows code became the shared
`winkit` library (`../winkit`, on GitHub, untagged, no app on it yet). Order:
**v0.3.0** maintenance + the opaque-tail privacy fix → **v0.4.0** Windows
right-click app on winkit → WASM page → v2 formats. Mimic rename, `--time-set`
and the shared "EXIF…" cascade are parked. Nothing below is started.

## Next release — v0.3.0: maintenance + opaque-tail fix

**v0.3.0** rather than v0.2.1: the module path change affects `go install`
users, and the tail fix changes what `clean` writes.

Already on `main` since v0.2.0:
- Module path moved to `github.com/elkarrde/lapis` (`9a9d067`)
- Linux `ctime` note when `--time` is used (`54c25e4`)
- `no-gps` edits EXIF in place: MakerNotes and the thumbnail survive
- exifscalpel v0.6.1 re-vendored (`jpeg.Write` no longer wraps an oversized segment)

Work:
- [ ] **Opaque tail (the priority — a privacy gap, not a feature).** exifscalpel's
      `jpeg.Parse` stops at the first SOS; `Strip` writes everything after it verbatim
      at every level, `clean` included. That covers data after EOI (Google Motion Photo
      MP4 — which can carry its own GPS/udta metadata —, Samsung trailers, …) and any
      APPn/COM segment between the scans of a progressive JPEG. This contradicts the
      documented `clean` contract ("everything else is excised").
  - [ ] Collect real samples first: a Pixel Motion Photo, a Samsung phone shot. Record what each carries
        (exiftool `-a -G1 -ee`) in `docs/` before changing code.
    - [x] Camera previews: four photos already in the corpus (`DSC01296`, `P1080364`,
          `P2660960`, `PICT0512`), recorded in `docs/TAIL-SAMPLES.md`.
  - [x] Check with `exifinspector --leaks` (commands in `docs/TAIL-SAMPLES.md`): was 4 of 32
        at `no-camera` and `clean`, now 0.
  - [x] Where the tail is dropped, drop the MPF index (APP2) that points into it as well.
  - [ ] `no-gps`: keeps the tail for now. Plan: keep camera previews, like the thumbnail; a
        motion photo's video can hold a location, so decide from the phone samples.
  - [x] Drop everything after EOI at `clean` and `no-camera` (`splitScans`).
        Find EOI by walking markers after SOS (in entropy-coded data `0xFF` is
        stuffed as `FF00`, RSTn are `FFD0`–`FFD7`), not by searching the last `FFD9`.
  - [x] Between-scan segments of progressive files: same level policy as the header
        segments (`splitScans`, 2026-12-30). Kept in lapis; move it to exifscalpel if a
        second tool needs it.
  - [x] Tests with synthetic fixtures (trailer, between-scan metadata). Still to do: the
        built binary against the phone samples.
  - [x] Document the behaviour in README / CLAUDE.md level table; changelog entry.
- [x] **`no-camera` (the default) kept JPEG comments and every segment it didn't know**
      (COM, vendor APPn). Seen 2026-12-30 with a made-up file: a name and place in a comment
      and a serial number in an APP5 survived. Now an allow-list as at `clean`,
      plus the filtered EXIF, the ICC profile and Adobe's colour transform.
- [x] `clean` dropped Adobe's colour transform (APP14), so a CMYK JPEG saved as YCCK
      (Photoshop's usual kind) came out in wrong colours. Its 12 bytes now stay, although
      they hint at the software that saved the file (owner's decision, 2026-12-30).
- [x] `--time` left the dates in XMP and IPTC as they were at `no-gps`.
- [x] `no-gps` kept an EXIF segment it can't parse, GPS and all, and reported success.
      Now fails the file (`ErrUnreadable`). EXIF with a nonstandard header also
      passed through, at `no-camera` too; now recognised (`holdsEXIF`).
- [x] `no-gps` kept IPTC it can't parse, City and all, and IPTC split over segments.
- [x] Extended XMP (APP1 `http://ns.adobe.com/xmp/extension/`) passed through `no-gps`
      and `no-camera`.
- [x] XMP with a nonstandard header passed through `no-camera` and `no-gps`.
- [x] `no-gps` left a location in EXIF or XMP stored inside a Photoshop APP13.
- [x] `no-gps` left a location in XMP or IPTC stored inside the EXIF block.
- [ ] `--time` at `no-gps` leaves the capture date in MakerNotes (seen on the Pentax and
      Sony corpus photos: `Pentax:Date`, `Sony:SonyDateTime`). Rewriting it takes
      knowledge of each maker's format; `no-camera` drops MakerNotes. At least say so in
      the README (done).
- [x] `no-gps` left some XMP locations (`exif:GPSDest*`, DJI drones, per-language names):
      fixed in exifscalpel v0.6.1.
- [x] Release builds: `make dist` makes archives for Linux (amd64, arm64), macOS (amd64,
      arm64) and Windows, with checksums. linux-arm64 tested 2026-12-30 on two devices (Debian 13
      and Armbian): all tests pass, output identical to amd64.
- [x] Tests at every push on all five release platforms (`.github/workflows/test.yml`).
      First run 2026-12-31: all pass. On macOS `--time` moves the creation date back with a
      time in the past; a time in the future is not tried.
- [ ] macOS: someone with a Mac should download a release with a browser and check that
      Gatekeeper blocks it and the `xattr` command in the README is enough.

Release steps:
- [x] `CHANGELOG.md`: `[Unreleased]` covers the module path move and the ctime note
- [x] Changelog: add the tail fix, new platforms
- [ ] Bump `version` in `cmd/lapis/main.go`; turn `[Unreleased]` into `[0.3.0]` with the date and a link
- [ ] `make dist` (runs the tests first)
- [ ] Tag `v0.3.0` and publish a GitHub Release with the archives and `SHA256SUMS`. This makes `go install github.com/elkarrde/lapis/cmd/lapis@latest` work (`v0.1.0`/`v0.2.0` declare the old `codeberg.org/elkarrde/lapis` module path)
- [ ] lapis-web: bump `[params].version` in `hugo.toml`, add the macOS/arm64 downloads, rebuild (`rm -rf public && hugo --minify`), user uploads `public/` to `iso3200.org/lapis/`
- [ ] Update `STATUS.md` (both repos)

**Codeberg: archive it.** Same reason tidy-exif left (Codeberg restricts
LLM-assisted projects). Keep the "moved to GitHub" pointer README (last synced
at `d1bce71`), archive the repo in Codeberg's settings (owner does this in the
web UI), and stop pushing to the `codeberg` remote; then `git remote remove codeberg`.
exifscalpel stays on Codeberg (separate decision).

---

## v0.4.0 — Windows right-click app, on winkit

Design in `FUTURE.md` §"Windows: right-click app". Blocked on winkit being
tagged — see the first item.

- [ ] **Prerequisite (in winkit, not here):** tidy-exif or kmd-exif moves onto
      winkit first and passes its `wine-check.sh` + real Windows, so a regression
      is clearly winkit's; then tag winkit **v0.1.0**. lapis must not use
      `replace => ../winkit`: builds have to stay vendored and offline from the
      repo alone (`GOPROXY=off`).
- [ ] `require github.com/elkarrde/winkit` + `golang.org/x/sys` (BSD-3, pure Go, links
      into the one file — run-time rule holds); `go mod vendor`
- [ ] `internal/strip`: an `Inspect` (what a file carries, per level: GPS, IPTC/XMP
      location, camera/serial fields, thumbnail, trailer) — feeds the confirm box
- [ ] CLI `--dry-run`: report what `Inspect` finds, write nothing (the v2 audit item, pulled forward)
- [ ] `cmd/lapis-win` (`-H=windowsgui`), installed as `lapis.exe`: `winui.Gather` →
      inspect → confirm once → strip into `_lapis/` → summary box (`Processed / Skipped /
      Errors`, the `_lapis/` folder, offer to open it). The `clean` steganography
      warning goes in a message box. Never `--in-place` from the menu.
- [ ] One verb, "Remove metadata (lapis)", on `.jpg`/`.jpeg`, folders and folder background;
      Send To entry. Level from the settings file (default `no-camera`), named in the
      confirm box.
- [ ] Settings: `%APPDATA%\lapis\lapis.toml` (`level`, `rename`, `time`,
      `time-range-start/end`) via `github.com/BurntSushi/toml` (MIT, pure Go; same as
      tidy-exif). winkit's convention: no file = defaults; `-settings` creates an inert
      template and opens Notepad; Start-menu "lapis settings"; bad syntax / unknown key
      stops before writing; uninstall keeps it and says where. CLI keeps flags only
      (maybe a `--config` later).
- [ ] `-install` / `-uninstall` / `-uninstall-quiet`, setup exe via `setup.IsSetupName`
- [ ] **Breaking (accepted — nobody uses `lapis.exe` yet):** the Windows CLI becomes
      `lapis-cli.exe`; `lapis.exe` is the installed right-click app. Linux/macOS keep `lapis`.
      Changelog + README + site must say so.
- [ ] Icon + version + asInvoker manifest via winkit `cmd/winres` (replaces the
      go-winres plan): rounded-square `logo-bg.svg` from `lapis-web/static/img/`, rendered
      at 16/32/48/256 (plain outline is too faint at 16px). Commit the `.syso`; regenerate each release.
- [ ] Release zip via winkit `cmd/winzip`: `lapis-<v>-windows-amd64.zip` →
      `lapis-<v>/` with `lapis-setup-<v>.exe`, `lapis-cli.exe`, `LICENSE.txt`, `README.md`
- [ ] `wine-check.sh` ported from tidy-exif; then owner tests on real Windows 10 + 11
      (incl. 15+ file selections and `--time shift` across a batch)
- [ ] winkit STATUS/TODO: record lapis as a user

---

## v1 — MVP

### Setup
- [x] Initialise `go.mod` (Go 1.22+; now `github.com/elkarrde/lapis`, originally `codeberg.org/elkarrde/lapis`)
- [x] Create directory structure: `cmd/lapis/`, `cmd/indigo/`, `internal/strip/`, `internal/rename/`, `internal/timestamp/`
- [x] Add `cmd/indigo/main.go` placeholder

### `internal/strip` — JPEG segment stripping engine
- [x] JPEG segment parser (walk `0xFF` markers, extract type + length + payload)
- [x] EXIF IFD tag reader (IFD0, GPS sub-IFD, Exif sub-IFD) supporting both byte orders
- [x] Segment parser/writer and IFD engine moved to the first-party `exifscalpel` library (vendored); `internal/strip` keeps only the stripping policy
- [x] `no-gps` level: remove GPS IFD pointer from APP1
- [x] `no-gps` level: remove location from APP13 IPTC **and** XMP. Built `exifscalpel/iptc` package + opt-in `xmp.CleanLocation` (incl. structured `Iptc4xmpExt`, handled by value-blanking at every nesting depth), shipped as exifscalpel v0.2.0, re-vendored, and wired the lapis `no-gps` policy (strip the 7 record-2 location datasets; blank XMP location/GPS, keeping the XMP block). See [`docs/IPTC-XMP-LOCATION-SCOPE.md`](docs/IPTC-XMP-LOCATION-SCOPE.md).
- [x] `no-camera` level: excise APP13 entirely; rebuild APP1 retaining only shooting data tags; remove XMP APP1 segments; remove IFD1 (embedded thumbnail)
- [x] `clean` level: drop ALL non-structural segments (APP1–APP15, COM `0xFFFE`, vendor); keep only APP0, SOF, DHT, DQT, DRI, SOS/SOI/EOI/RST; print steganography warning to stderr
- [x] `reencoded` placeholder: `--level reencoded` / `--reencode` accepted, `Strip` returns `ErrReencodeNotImplemented` (the actual re-encode is v3, see below)
- [x] Output validation: verify result is a parseable JPEG before writing
- [x] Write to `_lapis/` subdirectory by default; `--in-place` flag to modify originals
- [x] Collision avoidance: append `_1`, `_2` etc. if output filename already exists

### `internal/rename` — filename scrambling
- [x] `scramble` mode: 8-char lowercase hex string via `crypto/rand`
- [x] `uuid` mode: UUID4 via `crypto/rand` (implemented directly, no library)

### `internal/timestamp` — timestamp editing
- [x] `--time random`: random `time.Time` in configurable range, applied via `os.Chtimes`
- [x] `--time shift`: single random offset per batch run, applied uniformly to preserve ordering
- [x] `--time now`: set to `time.Now()`
- [x] Apply chosen timestamp to surviving EXIF DateTime fields (DateTimeOriginal etc.)
- [x] Windows creation time: `syscall.CreateFile` + `SetFileTime` behind `//go:build windows`
- [x] Document Linux `ctime` limitation in tool output (`ctimeNote`: printed once to stderr when `--time` is used on Linux)

### `cmd/lapis/main.go` — CLI
- [x] Flag definitions: `--level`, `--rename`, `--time`, `--time-range-start`, `--time-range-end`, `--in-place`, `--recursive`, `--verbose`, `--version`, `--reencode`
- [x] Single file processing path
- [x] Directory batch processing (`.jpg`/`.jpeg`, case-insensitive)
- [x] `--recursive` with mirrored directory structure inside `_lapis/`
- [x] Per-file error handling: warn and skip non-JPEG files, do not abort batch
- [x] End-of-run summary: `Processed: N  Skipped: N  Errors: N`
- [x] Flags and paths in any order (`interleave`)
- [x] Windows `/flag` style accepted on every platform, path-safe (`normaliseArgs`)
- [x] Exit code `1` when any file errored (scriptable)
- [x] Windows double-click: pause for Enter before exiting
- [x] Fix: single-file default output (`lapis photo.jpg` wrote nothing) and `--in-place` actually overwriting (atomic temp-file write) — v0.2.0

### Tests
- [x] Valid JPEG with GPS data → GPS tags absent after `no-gps`
- [x] Valid JPEG → only structural segments remain after `clean` (APP1–APP15, COM all absent)
- [x] Non-JPEG file → graceful error, no output written
- [x] JPEG with no metadata → passes through without corruption
- [x] JPEG with embedded IFD1 thumbnail → thumbnail absent after `no-camera`
- [x] `reencoded` level → `Strip` returns `ErrReencodeNotImplemented`, no output written
- [x] Synthetic test JPEG generator (used by test setup, not real photos)
- [x] `cmd/lapis`: argument handling + end-to-end output path (single file, `--in-place`, `--in-place --rename`)
- [x] `internal/timestamp`: mtime application + mode parsing
- [x] `internal/rename`: scramble / UUID4 format

---

## After v0.4.0

- [ ] In-browser WASM version — see `FUTURE.md` §"Browser version"

## Parked (v1.5 leftovers; not scheduled)

- [ ] `--rename mimic`: camera-style filename schemas (Sony, Canon, Nikon, Fuji, Olympus/OM) with randomised numbers
- [ ] `--mimic-style [brand]`: force a specific brand schema
- [ ] `rotate-file` / `rotate-folder` rotation modes for mimic
- [ ] `--time-set YYYY-MM-DD`: set to a specific date
- [ ] Unreadable EXIF as a choice (owner's idea, 2026-12-29, undecided): ship it on purpose
      so its content is unavailable, behind a flag, checkbox or dialog; `indigo` needs an
      answer too. Caveat: what lapis can't parse, ExifTool often can (3 of 5 damaged
      variants still gave the GPS position), so the bytes would have to be overwritten.
- [ ] Shared "EXIF…" cascade (and a "Lapis ▸ Remove GPS / camera info / everything"
      submenu) — needs cascade support in winkit first; see `FUTURE.md`
- [x] Windows binary (shipped since v0.1.0)
- [x] ~~Windows `.exe` icon via go-winres~~ → moved to v0.4.0, via winkit `cmd/winres`
- [x] ~~macOS binary~~ → moved to v0.3.0
- [x] ~~Opaque tail check~~ → moved to v0.3.0 (now a fix, not a check)

---

## v2

- [ ] RAW format support: CR2, ARW, NEF, DNG
- [ ] PNG support
- [ ] TIFF support
- [x] ~~Audit / dry-run mode~~ → moved to v0.4.0 (`Inspect` + `--dry-run`, needed by the confirm box)
- [ ] `indigo` companion binary: no-options, hardcoded clean + UUID + time-random

---

## v3

- [ ] `goindigo` (`--level reencoded`): full JPEG re-encode to scrub pixel-level steganographic fingerprints
- [ ] Quality option for re-encode
- [ ] Lossless option for re-encode
