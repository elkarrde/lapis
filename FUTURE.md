# FUTURE — lapis

Design notes for work beyond the next release. The Windows right-click app is
now scheduled (v0.4.0, see `TODO.md`); the rest is not yet committed to a release. Mirrors the plan written for the sibling tool in
`../tidy-exif/FUTURE.md` (same exifscalpel foundation, same use-case shape), with
the lapis-specific differences called out.

---

## Windows: right-click app on winkit  *(decided 2026-12-06; scheduled for v0.4.0)*

**Goal:** let Windows users strip JPEGs by right-clicking files, a selection or a
folder in Explorer, with the CLI still available. Task list: `TODO.md` §"v0.4.0".

This section replaces the 2026-09-24 sketch (dual-use exe, Send to as the batch
path). tidy-exif has since shipped the same kind of app (v0.2.0 2026-12-05,
v0.3.0 2026-12-06, owner-tested on Windows 10 and 11), and its Windows code is
now the shared library **winkit** (`github.com/elkarrde/winkit`, `../winkit`).
lapis follows that proven shape instead of designing its own.

### Shape (winkit's release shape)

- **Two exes from one source**, not one dual-use exe: `cmd/lapis-win` built with
  `-H=windowsgui` (no console flash), installed as `lapis.exe`; the console CLI
  ships as **`lapis-cli.exe`** on Windows. Linux/macOS keep `lapis` for the CLI.
  This renames the Windows CLI — accepted, since nobody uses `lapis.exe` yet and a
  break is cheaper now than later.
- **The setup exe is the app:** released as `lapis-setup-<v>.exe`, a bare launch
  under a name containing "setup" installs per-user (`setup.IsSetupName`) into
  `%LOCALAPPDATA%\Programs\lapis`, with HKCU verbs, Send To, Start menu and a
  Settings → Apps entry. No admin anywhere; asInvoker manifest.
- **One zip per release:** `lapis-<v>-windows-amd64.zip` → `lapis-<v>/` with the
  setup exe, `lapis-cli.exe`, `LICENSE.txt`, `README.md` (`cmd/winzip`).
- Icon, version info and manifest via winkit `cmd/winres` (replaces the go-winres plan).

### Batching: `winui.Gather` settles the old worry

Explorer starts the exe once per selected file. The 2026-09-24 notes feared this
would break `--time shift` (one offset per batch) and race `--rename`/collision
handling in `_lapis/`, and made Send to the preferred batch path. winkit's
`winui.Gather` (from tidy-exif, proven on real Windows incl. 15+ files) merges
those launches into **one process and one batch**, so the right-click verb is
batch-safe: one shift offset, one summary, no concurrent writers. Send To stays as
a second entry point; folders and folder background get the verb too.

### Flow

1. Gather the selection; collect `.jpg`/`.jpeg` (folders: like the CLI).
2. **Inspect** each file (new `strip.Inspect`) and confirm once: the level, what
   was found (e.g. "GPS in 3 of 12 files, camera serial in 12"), where output goes
   (`_lapis/` beside each input), and the settings file if one is in use.
3. Strip into `_lapis/` — **never `--in-place` from the menu**; originals untouched.
4. Summary box: `Processed / Skipped / Errors`, names the `_lapis/` folder, offers
   to open it. At `clean`, the **steganography warning appears in a box** — the one
   message this level must never lose.

`Inspect` is also the CLI's `--dry-run` (the v2 audit item, pulled forward because
the confirm box needs it anyway).

### Level choice: settings first, a submenu later

v0.4.0: **one verb**, "Remove metadata (lapis)", using the level from the settings
file (default `no-camera`), named in the confirm box. Simplest, and exactly what
tidy-exif proved. Considered and deferred:
- three flat verbs (one per level) — clutters every JPEG's menu;
- a **"Lapis ▸ Remove GPS / Remove camera info / Remove everything" submenu** — the
  right end state for journalists who pick a level per job, but needs cascade
  support in winkit (`SubCommands`, the same work as the shared "EXIF…" cascade,
  `../tidy-exif/FUTURE.md`). Also check how `Gather` behaves when two verbs with
  different levels are launched at once (it batches paths, not flags).

### Settings file

`%APPDATA%\lapis\lapis.toml` per winkit's convention (README §"Per-user
settings"): keys `level`, `rename`, `time`, `time-range-start`, `time-range-end`.
No file = defaults; `-settings` creates an inert, all-commented template and opens
it in Notepad (Start menu: "lapis settings"); bad syntax or an unknown key stops
the run before anything is written, naming the file; updates and uninstall keep
it (uninstall says where). Parsed with `github.com/BurntSushi/toml` (MIT, pure Go,
same as tidy-exif). The CLI keeps flags only for now.

Privacy: no settings file unless the user asks for one, no logs, no telemetry —
the app leaves nothing behind but its install and `_lapis/` output.

### Dependencies and the run-time rule

winkit (MPL-2.0) + `golang.org/x/sys` (BSD-3) + BurntSushi/toml (MIT): all pure Go,
statically linked into the one exe — the single-self-contained-binary rule holds.
**winkit must be tagged first** (it is untagged with no app on it as of
2026-12-06): lapis builds are vendored and offline from the repo alone, so a
`replace => ../winkit` is not acceptable. Let tidy-exif or kmd-exif move onto
winkit first (proven apps with Wine checks, so a regression points at winkit),
tag winkit v0.1.0, then build lapis on it.

### Multi-select findings  *(contextexif test, 2026-09-24; kept for reference)*

With `MultiSelectModel = Document`: ≤ 15 files → one process per file; ≥ 16 files
→ the verb was hidden; launch order depends on where you right-clicked. tidy-exif
later found selections of 15+ files working on Windows 10 with winkit's
registration (2026-12-05) — re-test with lapis on real Windows.

---

## Browser version (WASM) — strip in the browser, no upload  *(decided, not scheduled; 2026-09-24)*

**Goal:** a page on lapis-web where someone drops JPEGs and gets stripped copies
back, processed entirely in the browser — the file never reaches a server.

### Feasibility (probed 2026-09-24)

`internal/strip` compiles to `GOOS=js GOARCH=wasm` **unchanged** and offline
(`GOPROXY=off`, vendored): a ~20-line `syscall/js` wrapper around `strip.Strip`
built with `-ldflags="-s -w"` is **2.9 MB raw / 0.83 MB gzipped** — fine
lazy-loaded on first drop. TinyGo untried.

### Design notes

- **Header-only processing works here too, even though lapis changes lengths.**
  `jpeg.Parse` hands back the scan data + EOI (+ anything after) as an opaque
  tail that `Strip` writes verbatim, so the output is exactly
  `strippedHeader + file.slice(sosOffset)`. Slice the first ~128 KB, strip that in
  WASM, and splice. Needs a small header-only entry point (return the stripped
  header plus the SOS offset) — `Strip` itself expects the whole file and
  re-parses its output for validation.
- **What maps and what does not:**
  - `--level` → a level picker; `--rename` → the download/written filename.
  - `_lapis/` → Chromium's `showDirectoryPicker` can write into a real `_lapis/`
    subfolder; elsewhere, a single download or a zip for a batch.
  - `--time`: the **EXIF DateTime rewrite works** (it is inside `Strip`), but
    **filesystem timestamps cannot be set from a browser** — a download or an FS
    Access write gets "now". Say so on the page rather than offer it silently.
  - `--in-place` → FS Access overwrite on Chromium only; do not offer elsewhere.

### No logging — the tidy-exif plan's debug log does not carry over

lapis is a privacy tool for journalists; the page has to be trustworthy *and
verifiably so*:

- **No debug log, no analytics, no beacon.** Even "which fields were found" says
  something about a source's camera. If diagnostics are ever wanted, opt-in only,
  version + outcome, never on by default.
- **Make "no upload" checkable, not just claimed:** a strict
  `Content-Security-Policy` (`connect-src 'none'`, scripts/wasm from self only)
  so the browser itself forbids any request after load; a note telling users they
  can disconnect from the network before dropping files.
- **No third-party requests at all on that page** — self-host fonts rather than
  the Google Fonts CDN lapis-web uses, since every CDN hit reports the visitor's
  IP to a third party.
- Consider a service worker so the page works fully offline once loaded (and can
  be installed as a PWA).

### Next step when scheduled

Prototype: the header-only strip entry point + a bare drop page with the CSP in
place, to prove the splice on a real file before any design work.

---

## Opaque tail — moved to `TODO.md` v0.3.0  *(2026-12-06)*

Noted while checking the WASM splice: exifscalpel's `jpeg.Parse` stops at the
**first** SOS and returns everything after it as the opaque tail, which `Strip`
writes **verbatim at every level, including `clean`** — data after EOI (Google
Motion Photo MP4, Samsung trailer) and segments between progressive scans. This
is now scheduled as a fix for v0.3.0. Note for the WASM plan: once the tail is
cleaned, the output is no longer `strippedHeader + file.slice(sosOffset)` — the
header-only entry point must also return where the kept scan data ends (EOI). Since
2026-12-30 segments between the scans are edited too, so for a progressive file it needs
the whole image, not just the header.
