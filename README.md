<p align="center">
  <img src="lapis-logo.svg" width="64" height="64" alt="lapis logo">
</p>

> [!IMPORTANT]
> **lapis has moved to GitHub: <https://github.com/elkarrde/lapis>**
>
> This Codeberg repository is no longer updated. New code, issues and releases
> are on GitHub. The module path is now `github.com/elkarrde/lapis`.

# Lapis

CLI tool for stripping identifying metadata from photos and image files.

Built for people who need to share images without exposing their location, equipment, or identity — journalists working in hostile environments, documentary scouts, fixers, activists. Most tools strip everything or nothing. Lapis lets you choose your paranoia level.

---

## The problem

Photos carry more identifying information than most people realise:

- **GPS coordinates** — where you were when you took the shot
- **Device identifiers** — camera serial numbers, lens serial numbers
- **Timestamps** — exact date and time, sometimes timezone
- **Software fingerprints** — what app processed or edited the image
- **Embedded thumbnails** — a separate JPEG inside the file with its own EXIF
- **XMP/IPTC metadata** — additional layers beyond standard EXIF

Sharing a photo without stripping this data can expose your location, your equipment, your identity, and your timeline.

---

## Stripping levels

**`no-gps`** — Strip GPS and location data only. Keep everything else: camera model, lens, shooting data, and what is stored after the image, such as a preview or the video of a motion photo. lapis doesn't look for a location in that part yet. If a photo's metadata is too damaged to read, lapis reports an error and writes nothing, because the location could still be in it; `no-camera` and `clean` drop such data instead.

**`no-camera`** *(default)* — Strip GPS, device identifiers, serial numbers, owner/artist/copyright fields, software fingerprints, unique image IDs, embedded thumbnail, XMP and IPTC blocks, comments, previews and videos stored after the image, and anything lapis doesn't recognise. Keep the colour profile and shooting data: shutter speed, aperture, ISO, focal length, exposure compensation, capture time, dimensions, colour space.

**`clean`** — Strip everything addressable. Drop all non-structural segments: EXIF, XMP, IPTC, colour profile, comments, and any vendor-specific blocks. Keep only APP0 (JFIF), the 12 bytes of APP14 that say how the colours are stored (without them many CMYK photos come out in wrong colours), SOF, DHT, DQT, DRI, and pixel data markers, and cut everything after the end of the image. Rebuilds a clean file structure without re-encoding pixel data. Warns about steganographic fingerprints (see below).

**`reencoded`** *(planned)* — Everything `clean` does, plus reworking the pixel data itself to defeat pixel-level fingerprints (the future `goindigo` engine). Not yet implemented: selecting it (via `--level reencoded` or the `--reencode` shorthand) exits with an error rather than writing a file.

---

## Usage

```
lapis [options] <file|directory>

Options:
  --level       no-gps | no-camera | clean | reencoded   (default: no-camera)
  --reencode    shorthand for --level reencoded (planned; not yet implemented)
  --rename      scramble | uuid             (default: none, keep original filename)
  --time        random | shift | now        (default: none, keep original timestamps)
  --time-range-start  YYYY-MM-DD            (default: 2015-01-01)
  --time-range-end    YYYY-MM-DD            (default: 2023-12-31)
  --in-place    modify files directly instead of writing to _lapis/ subdirectory
  --recursive   process subdirectories
  --verbose     print per-file actions
  --version     print version and exit
```

By default, processed files are written to a `_lapis/` subdirectory alongside the input. Originals are never modified unless `--in-place` is explicitly passed.

### Examples

```sh
# Strip GPS only, keep original filename
lapis --level no-gps image.jpg

# Full no-camera strip on a folder
lapis --level no-camera ./photos

# Maximum anonymisation: clean strip, UUID filename, randomised timestamps
lapis --level clean --rename uuid --time random ./photos

# Process subdirectories, mirror structure in _lapis/
lapis --level no-camera --recursive ./archive
```

---

## Filename scrambling

`--rename scramble` — Random 8-character hex string: `a3f9c2d1.jpg`

`--rename uuid` — Full UUID4: `550e8400-e29b-41d4-a716-446655440000.jpg`

---

## Timestamp editing

`--time random` — Random date within a configurable range (default 2015–2023). Applied to both filesystem timestamps and any EXIF DateTime fields that survive stripping.

`--time shift` — Random offset applied uniformly across a batch, preserving relative ordering between files.

`--time now` — Set to current time.

At `no-gps`, which keeps XMP and IPTC, the dates in those are rewritten too. The camera maker's own data (MakerNotes) can still hold the real date: some Pentax and Sony cameras write it there. If the date matters, use `no-camera` or `clean`, which drop that data.

**Note on Linux and macOS:** `ctime` (inode change time) cannot be set from userspace and will reflect the time of processing. lapis says so when you use `--time`. On macOS the creation date moves back along with a time in the past; with a time in the future, expect it to show when lapis ran.

---

## A note on steganographic fingerprints

`--level clean` addresses all addressable metadata. Some camera manufacturers (Canon, Nikon, Fuji) embed near-invisible identifying patterns directly in pixel data. These survive metadata stripping and cannot be removed without re-encoding the image.

`--level reencoded` (planned, the `goindigo` engine, v3) will perform a full JPEG re-encode to mitigate pixel-level fingerprints.

---

## Website

[iso3200.org/lapis](https://iso3200.org/lapis/) — source at [github.com/elkarrde/lapis](https://github.com/elkarrde/lapis)

---

## Companion tools

**`indigo`** *(planned, v2)* — No-options binary. Hardcoded to clean stripping + UUID filename + random timestamps. One command, no decisions. For field use when options are a liability.

**`goindigo`** *(planned, v3)* — Full JPEG re-encode to scrub pixel-level steganographic fingerprints that survive metadata stripping.

---

## Install

From v0.3.0 on, [GitHub Releases](https://github.com/elkarrde/lapis/releases) has one archive per system. Unpack it and run `lapis`; it needs nothing else.

| Archive ends in | For |
|---|---|
| `linux-amd64.tar.gz` | Linux on a PC |
| `linux-arm64.tar.gz` | Linux on 64-bit ARM, such as a Raspberry Pi with a 64-bit system |
| `darwin-arm64.tar.gz` | macOS 13 or later, Apple silicon |
| `darwin-amd64.tar.gz` | macOS 13 or later, Intel |
| `windows-amd64.zip` | Windows |

**On macOS**, the program isn't signed by an Apple developer account, so macOS blocks it if you downloaded it with a browser. Check the download against the `SHA256SUMS` file, then allow it once:

```sh
xattr -d com.apple.quarantine ./lapis
```

lapis is tested on macOS 26, Apple silicon and Intel, by GitHub's servers at every change. Nobody has tried a downloaded release on a Mac yet, so please report problems.

---

## Build

```sh
make build    # or: go build -o lapis ./cmd/lapis
make dist     # tests, then archives for all systems and their checksums, in dist/
```

Requires Go 1.22+. No external dependencies.

---

## Roadmap

| Version | Scope |
|---------|-------|
| **v1** | JPEG stripping levels (`no-gps`, `no-camera`, `clean`), filename scramble + UUID, timestamp random/shift/now, batch directory processing, Linux binary |
| **v1.5** | Filename mimic mode (Sony/Canon/Nikon/Fuji/Olympus schemas), `--time-set`, Windows + macOS binaries |
| **v2** | RAW support (CR2/ARW/NEF/DNG), PNG + TIFF, audit/dry-run mode, `indigo` companion binary |
| **v3** | `--level reencoded` (`goindigo` engine) — full JPEG re-encode, steganography mitigation |

---

## License

lapis is licensed under the **Mozilla Public License 2.0 (MPL-2.0)**. See [LICENSE](LICENSE).

This places no restriction on using the tool: clean as many photos as you like, for any purpose, including commercial. MPL's file-level copyleft only applies if you modify and redistribute lapis's own source files — those modifications must stay open under MPL.
