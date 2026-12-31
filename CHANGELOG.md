# Changelog

All notable changes to **lapis** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Builds for macOS (Apple silicon and Intel, macOS 13 or later) and 64-bit ARM Linux.
  Every release file is now an archive with the licence and README, and there is a file
  with their checksums. The tests run on all these systems at every change;
  nobody has tried a downloaded release on a Mac yet.
- On Linux and macOS, `--time` now prints a one-time note to stderr: the inode change
  time (`ctime`) cannot be set from userspace and will show when lapis ran.

### Fixed
- **`no-camera` and `clean` remove everything after the end of the image.** Many cameras
  put a second, smaller copy of the photo there, often with the maker's name in it, and
  phones the video of a motion photo. Every level copied it. `no-gps` still does.
- **Metadata between the scans of a progressive JPEG** is now treated like the rest, at
  every level. All of them, `clean` included, let it through.
- **`no-camera` removes comments and all data it doesn't recognise**, such as other
  makers' own segments and the index of pictures after the image. It kept them, names and
  places included. It now keeps only what is needed to show the image, the colour
  information (ICC profile, Adobe colour transform) and the shooting data.
- **`clean` no longer gives CMYK photos wrong colours.** It dropped Adobe's colour
  transform, which most CMYK JPEGs from Photoshop need. Those 12 bytes now stay.
- `no-camera` and `clean` remove a thumbnail or camera data stored in or beside the JFIF
  header.
- **`no-gps` no longer passes on EXIF it can't read.** It kept such data as it was,
  GPS position included, and reported success. The photo now counts as an error and
  nothing is written for it; `no-camera` and `clean` still process it, by dropping
  that data.
- **`no-gps` removes the location from IPTC split over several segments**, as Photoshop
  writes large blocks, and treats IPTC that can't be read and may hold a location as
  an error, like EXIF. It passed both on unchanged.
- **Extended XMP** (the part of a large XMP that doesn't fit one segment): `no-gps`
  now blanks the location in it, and `no-camera` removes it. Both left it in the file.
- **`no-gps` and `no-camera` recognise XMP with a nonstandard header.** Both passed it
  through untouched, names and location included.
- `no-gps` removes the location from EXIF and XMP stored inside a Photoshop block,
  and from XMP, IPTC and Photoshop data stored inside the EXIF block.
- **`no-gps` blanks more locations in XMP:** all GPS fields, the destination's
  position included; the ones DJI drones write (`drone-dji:GpsLatitude`); place names
  stored per language.
- **`no-gps --time` also rewrites the dates in XMP and IPTC**, edit history included.
  They kept the real date. A date inside a longer text (a title, say) stays, and so
  do dates in the camera maker's own data (MakerNotes).
- **`no-gps` and `no-camera` recognise EXIF with a nonstandard header** (such as a
  stray byte in front). Both levels passed it through untouched, although ExifTool
  can read the GPS position in it.
- **`no-gps` no longer damages camera metadata or drops the thumbnail.** It
  rebuilt the EXIF block of every photo, with GPS or without, which broke the
  offsets in many MakerNotes (on a Sony photo 121 of 239 tags were lost or
  changed, on an Olympus 54 of 109) and always removed the embedded thumbnail. It
  now removes the GPS data in place. Only when that can't remove all of it does it
  rebuild as before. Checked with ExifTool on 14 photos from seven camera makers: no
  GPS left, nothing else lost.
- `no-gps --time` also rewrites the date stored with the thumbnail, now that the
  thumbnail is kept.

### Changed
- exifscalpel updated from v0.2.0 to v0.6.1.
- Project moved to GitHub: the module path is now `github.com/elkarrde/lapis`
  (was `codeberg.org/elkarrde/lapis`). The `exifscalpel` dependency stays on
  Codeberg at `codeberg.org/elkarrde/exifscalpel`.

## [0.2.0] - 2026-07-02

### Added
- `no-gps` now strips location beyond the EXIF GPS IFD: IPTC-IIM location
  datasets in APP13 (Content Location Code/Name, City, Sub-location,
  Province/State, Country code/name) and location/GPS fields in XMP
  (`exif:GPS*`, `photoshop:City/State/Country`, `Iptc4xmpCore:*`, and the
  structured `Iptc4xmpExt:LocationCreated`/`LocationShown`). The XMP block is
  kept and only its location values are blanked; an APP13 that carries only
  location data is dropped entirely.

### Changed
- Metadata engine now comes from the first-party, pure-Go library **exifscalpel**
  (`codeberg.org/elkarrde/exifscalpel` v0.2.0, MPL-2.0): its `jpeg`/`exif`
  packages hold the segment parser/writer and TIFF/IFD engine, and its `iptc`
  package + `xmp.CleanLocation` power the new `no-gps` location stripping. lapis
  keeps only the stripping policy. The library statically links into the same
  one-file binary and is **vendored** (`vendor/` committed), so builds stay
  offline and the shipped executable stays self-contained — the "no run-time
  dependencies" rule is now judged by that binary, not by a zero-`require`
  `go.mod`.

### Fixed
- `lapis <file>` (a single file, default output) no longer fails trying to
  create `<file>/_lapis/`; the `_lapis/` directory is now created beside the
  file. Broken since the first release.
- `--in-place` now overwrites the original instead of writing a `<name>_1` copy
  beside it. The write is atomic (temp file + rename); with `--rename` it is a
  move. Broken since the first release.

## [0.1.0] - 2026-05-22

### Added
- `internal/strip` JPEG segment stripping engine: raw-byte segment parser/writer,
  EXIF IFD parser/serializer, and the stripping levels (`no-gps`, `no-camera`, `clean`).
- New `reencoded` stripping level (and `--reencode` shorthand) reserved for future
  pixel-level rework (the `goindigo` engine). Not yet implemented: `Strip` returns
  `ErrReencodeNotImplemented` and the CLI exits non-zero before writing any file.
- `internal/rename` filename scrambling (`scramble`, `uuid`) using `crypto/rand`.
- `internal/timestamp` filesystem timestamp editing (`random`, `shift`, `now`) via `os.Chtimes`.
- `cmd/lapis` CLI entry point with flag parsing and batch/recursive orchestration.
- `cmd/indigo` placeholder binary (prints "not yet implemented").
- White-box test suites for `strip` and `rename` using synthetic JPEG fixtures.
- Project logo (`lapis-logo.svg`) and `dist/` packaging folder.
- Sublime Text project configuration.

### Changed
- Renamed the stripping levels to be less role-specific: `scout` → `no-gps`,
  `journalist` → `no-camera` (still the default), `ghost` → `clean`. The old names
  are no longer accepted by `--level`.
- Relicensed the project to **MPL-2.0**; added SPDX headers across sources.
- Updated motto and project documentation (README, CLAUDE.md, STATUS.md, EXIFSCALPEL.md)
  to reflect the implemented v1 core.

### Notes
- First public release (2026-05-22): Linux and Windows binaries on Codeberg.
- The shipped binary is a single self-contained executable with no run-time
  dependencies; at this release `go.mod` had zero `require` entries.

[0.2.0]: https://github.com/elkarrde/lapis/releases/tag/v0.2.0
[0.1.0]: https://github.com/elkarrde/lapis/releases/tag/v0.1.0
