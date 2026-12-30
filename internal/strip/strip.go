// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"codeberg.org/elkarrde/exifscalpel/iptc"
	"codeberg.org/elkarrde/exifscalpel/jpeg"
	"codeberg.org/elkarrde/exifscalpel/xmp"
)

// Level controls how aggressively metadata is stripped.
type Level int

const (
	LevelNoGPS     Level = iota + 1 // GPS and location data only
	LevelNoCamera                   // all identifying metadata; keep shooting data
	LevelClean                      // keep only structural segments; excise all metadata
	LevelReencoded                  // clean + pixel rework (planned; not yet implemented)
)

// ErrReencodeNotImplemented is returned when the reencoded level is requested.
// Pixel-level rework is planned future work (goindigo) and is not yet available.
var ErrReencodeNotImplemented = errors.New("reencoded level not yet implemented: pixel rework is planned (goindigo)")

// ErrUnreadable is returned (wrapped) at the no-gps level for a photo with EXIF,
// IPTC or extended XMP that can't be parsed: a location in it can't be found, let
// alone removed, and neither can a date that should be rewritten.
var ErrUnreadable = errors.New("cannot be read, so a location or date in it could remain (levels no-camera and clean drop such data whole)")

const cleanWarning = `WARNING: Pixel-level steganographic fingerprints are not addressed by --level clean.
         Camera manufacturers (Canon, Nikon, Fuji) may embed invisible identifying
         patterns in image data. Use --level reencoded (planned) for full mitigation.`

// ParseLevel converts a string flag value to a Level.
func ParseLevel(s string) (Level, error) {
	switch s {
	case "no-gps":
		return LevelNoGPS, nil
	case "no-camera":
		return LevelNoCamera, nil
	case "clean":
		return LevelClean, nil
	case "reencoded":
		return LevelReencoded, nil
	default:
		return 0, fmt.Errorf("unknown level %q: must be no-gps, no-camera, clean, or reencoded", s)
	}
}

// Strip reads a JPEG from r, applies the given stripping level, and writes
// the result to w. Returns an error if r is not a valid JPEG.
//
// If exifTime is non-nil, any EXIF DateTime field that survives the level's
// filtering is rewritten to that time (DateTimeOriginal at no-camera; also
// DateTime and DateTimeDigitized at no-gps), and at no-gps so are the dates in XMP
// and IPTC. Dates in MakerNotes stay. It is the caller's job to pass the
// same value it applies to the filesystem timestamp. Pass nil to leave EXIF
// times untouched.
//
// The byte-level segment parse/write and EXIF/XMP identification come from
// codeberg.org/elkarrde/exifscalpel; this package keeps the stripping policy
// (levels and the per-level segment processing in processSegments).
func Strip(r io.Reader, w io.Writer, level Level, exifTime *time.Time) error {
	segs, tail, err := jpeg.Parse(r)
	if err != nil {
		return err
	}
	out, err := processSegments(segs, level, exifTime)
	if err != nil {
		return err
	}
	if level != LevelNoGPS {
		tail = cutTail(tail)
	}

	// Serialize into a buffer and re-parse it before writing a single byte to w.
	// We never emit output we can't read back as a JPEG: this catches a rebuilt
	// segment that overflowed its 16-bit length, and it matters most for the
	// CLI's --in-place mode, where a corrupt result would overwrite the original.
	var buf bytes.Buffer
	if err := jpeg.Write(&buf, out, tail); err != nil {
		return err
	}
	if _, _, err := jpeg.Parse(bytes.NewReader(buf.Bytes())); err != nil {
		return fmt.Errorf("output validation failed: stripped result is not a valid JPEG: %w", err)
	}
	_, err = w.Write(buf.Bytes())
	return err
}

func processSegments(segs []jpeg.Segment, level Level, exifTime *time.Time) ([]jpeg.Segment, error) {
	var out []jpeg.Segment
	switch level {

	case LevelReencoded:
		// Pixel rework is planned future work (goindigo); refuse rather than
		// emit a file that misleadingly implies pixels were touched.
		return nil, ErrReencodeNotImplemented

	case LevelClean:
		fmt.Fprintln(os.Stderr, cleanWarning)
		for _, s := range segs {
			// allow-list: keep only structural segments, drop everything else
			// (APP1–APP15, COM, and any vendor segment that can carry metadata)
			if s, ok := structural(s); ok {
				out = append(out, s)
			}
		}

	case LevelNoCamera:
		// allow-list, like clean, plus the shooting data and what the colours need
		for _, s := range segs {
			if holdsEXIF(s) {
				newData, err := processNoCameraEXIF(s.Data, exifTime)
				if err == nil {
					out = append(out, jpeg.Segment{Marker: 0xE1, Data: newData})
				}
				// on parse failure, drop segment rather than expose raw data
			} else if s, ok := colour(s); ok {
				out = append(out, s)
			} else if s, ok := structural(s); ok {
				out = append(out, s)
			}
		}

	case LevelNoGPS:
		for i := 0; i < len(segs); i++ {
			s := segs[i]
			switch {
			case holdsEXIF(s):
				newData, err := processNoGPSEXIF(s.Data, exifTime)
				if err != nil {
					// Fail the file: keeping the segment could leave the location
					// in, and dropping it would lose what no-gps promises to keep.
					return nil, unreadable("the EXIF data", err)
				}
				out = append(out, jpeg.Segment{Marker: 0xE1, Data: newData})
			case holdsXMP(s): // XMP APP1 — blank location values, keep the rest
				newData, _, err := cleanXMP(s.Data, exifTime)
				if err != nil {
					return nil, err
				}
				out = append(out, jpeg.Segment{Marker: 0xE1, Data: newData})
			case s.Marker == 0xED: // APP13 / IPTC — strip location data only
				n := max(1, photoshopRun(segs[i:]))
				var err error
				if out, err = appendNoGPSPhotoshop(out, segs[i:i+n], exifTime); err != nil {
					return nil, err
				}
				i += n - 1
			default:
				out = append(out, s)
			}
		}
		if err := cleanExtendedXMP(out, exifTime); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// holdsEXIF reports whether s is an EXIF segment, including one whose header is
// not the standard "Exif\0\0" that jpeg.IsEXIF and exif.Parse require: another
// last byte, other letter case, or up to four stray bytes in front. ExifTool reads
// those, so they must not pass through as an unknown APP1.
func holdsEXIF(s jpeg.Segment) bool {
	head := s.Data[:min(len(s.Data), 4+len("Exif\x00"))]
	return s.Marker == 0xE1 && bytes.Contains(bytes.ToLower(head), []byte("exif\x00"))
}

// noGPSLocationDatasets are the IPTC-IIM record-2 datasets that carry location
// data, removed at the no-gps level. Everything else in APP13 — descriptive
// datasets (By-line, Caption, Keywords, Object Name, ...) and the other Photoshop
// resources (thumbnail, ICC, ...) — is preserved, except the location in EXIF and
// XMP stored there (cleanPhotoshopResources).
var noGPSLocationDatasets = []struct{ record, number uint8 }{
	{2, 26},  // Content Location Code (repeatable)
	{2, 27},  // Content Location Name (repeatable)
	{2, 90},  // City
	{2, 92},  // Sub-location
	{2, 95},  // Province/State
	{2, 100}, // Country/Primary Location Code
	{2, 101}, // Country/Primary Location Name
}

// photoshopSig starts an APP13 segment that holds Photoshop resource blocks.
const photoshopSig = "Photoshop 3.0\x00"

// photoshopRun returns how many segments from the start of segs are Photoshop
// APP13. Photoshop splits blocks too big for one segment over consecutive ones, so
// a run has to be read as a whole.
func photoshopRun(segs []jpeg.Segment) int {
	n := 0
	for n < len(segs) && segs[n].Marker == 0xED && bytes.HasPrefix(segs[n].Data, []byte(photoshopSig)) {
		n++
	}
	return n
}

// appendNoGPSPhotoshop strips the location from run, a run of Photoshop APP13
// segments or a single other APP13, and appends the result to out: IPTC location
// datasets, and the location in EXIF and XMP stored as Photoshop resources. It also
// rewrites the dates in all of those if exifTime isn't nil. Segments with nothing to
// change pass through as they are; if stripping leaves no resource blocks, they are
// dropped. It returns ErrUnreadable for data that can't be parsed but may hold a
// location, or a date to rewrite.
func appendNoGPSPhotoshop(out, run []jpeg.Segment, exifTime *time.Time) ([]jpeg.Segment, error) {
	payload := bytes.Clone(run[0].Data)
	for _, s := range run[1:] {
		payload = append(payload, s.Data[len(photoshopSig):]...)
	}

	d, err := iptc.Parse(payload)
	if err != nil {
		if mayHold(payload, exifTime) {
			return nil, unreadable("the Photoshop/IPTC data", err)
		}
		return append(out, run...), nil
	}
	newData, err := cleanPhotoshopResources(payload, exifTime)
	if err != nil {
		return nil, err
	}
	if d, err = iptc.Parse(newData); err != nil {
		return nil, fmt.Errorf("rebuilding the Photoshop data: %w", err)
	}
	removed := 0
	for _, ds := range noGPSLocationDatasets {
		removed += d.Remove(ds.record, ds.number)
	}
	if removed > 0 {
		if d.Empty() {
			return out, nil
		}
		if newData, err = d.Build(); err != nil {
			return nil, fmt.Errorf("rebuilding the IPTC data: %w", err)
		}
	} else if bytes.Equal(newData, payload) {
		return append(out, run...), nil // keep the original segments
	}
	const room = jpeg.MaxSegmentData - len(photoshopSig)
	for blocks := newData[len(photoshopSig):]; len(blocks) > 0; {
		n := min(len(blocks), room)
		out = append(out, jpeg.Segment{Marker: 0xED, Data: append([]byte(photoshopSig), blocks[:n]...)})
		blocks = blocks[n:]
	}
	return out, nil
}

// mayHold reports whether b, Photoshop or IPTC data that can't be parsed, has the
// start of an IPTC location dataset, a GPS IFD pointer or an XMP location anywhere,
// or, if exifTime isn't nil, a date.
func mayHold(b []byte, exifTime *time.Time) bool {
	if exifTime != nil && mayHoldDate(b) {
		return true
	}
	for _, ds := range noGPSLocationDatasets {
		if bytes.Contains(b, []byte{0x1C, ds.record, ds.number}) {
			return true
		}
	}
	_, xmpLocation, err := cleanXMP(b, nil)
	return xmpLocation || err != nil || hasGPSPointer(b)
}

// holdsXMP reports whether s holds main (not extended) XMP, including XMP whose
// header is not the one jpeg.IsXMP requires. ExifTool tries every APP1 that starts
// or looks like this, so those must not pass through as an unknown APP1.
func holdsXMP(s jpeg.Segment) bool {
	if s.Marker != 0xE1 || isExtendedXMP(s) {
		return false
	}
	for _, start := range []string{"http", "XMP\x00"} {
		if bytes.HasPrefix(s.Data, []byte(start)) {
			return true
		}
	}
	for _, mark := range []string{"<?xpacket", "<x:xmpmeta", "<rdf:RDF", "<exif:"} {
		if bytes.Contains(s.Data, []byte(mark)) {
			return true
		}
	}
	return false
}

// cleanXMP blanks the location and GPS values in XMP, and rewrites its dates if
// exifTime isn't nil. The length stays the same. The XMP may have any header or none.
func cleanXMP(data []byte, exifTime *time.Time) (out []byte, changed bool, err error) {
	// CleanLocation insists on the standard header, but only edits what follows.
	out, _, err = xmp.CleanLocation(append([]byte(xmpSig), data...))
	if err != nil {
		return nil, false, fmt.Errorf("blanking the location in XMP: %w", err)
	}
	out = out[len(xmpSig):]
	if exifTime != nil {
		setXMPDates(out, *exifTime)
	}
	return out, !bytes.Equal(out, data), nil
}

// structural returns the part of s that a viewer needs to decode the image, and
// whether there is any. The allow-list is the JFIF header (APP0: density/units), the
// frame and coding-table markers in 0xC0–0xCF (SOF0–SOF15, DHT at 0xC4, DAC at 0xCC;
// the unused JPG extension marker 0xC8 is excluded), DQT (0xDB), DRI (0xDD), and SOS
// (0xDA).
//
// SOI, EOI and RST markers never reach the segment list — jpeg.Parse emits SOI
// itself and returns the scan data plus EOI as the opaque tail — so they need no
// case here and are always preserved by jpeg.Write.
//
// Everything not on this list is dropped: APP1–APP15 (EXIF, XMP, ICC, IPTC/
// Photoshop, MPF, C2PA, "Ducky", and every other vendor APPn), the COM comment
// segment (0xFE), and any other non-structural marker. So is an APP0 that isn't JFIF
// (a JFXX thumbnail, Canon's CIFF camera data), and a thumbnail in the JFIF header.
func structural(s jpeg.Segment) (jpeg.Segment, bool) {
	switch m := s.Marker; {
	case m == 0xE0:
		const size = 14 // up to and including the thumbnail's width and height
		if len(s.Data) < size || !bytes.HasPrefix(s.Data, []byte("JFIF\x00")) {
			return s, false
		}
		s.Data = bytes.Clone(s.Data[:size])
		s.Data[size-2], s.Data[size-1] = 0, 0
		return s, true
	case m >= 0xC0 && m <= 0xCF && m != 0xC8: // SOF0–15, DHT (0xC4), DAC (0xCC)
		return s, true
	case m == 0xDB, m == 0xDD, m == 0xDA: // DQT, DRI, SOS
		return s, true
	}
	return s, false
}

// colour returns the part of s that tells how to show the image's colours, and
// whether there is any: an ICC profile (APP2), or Adobe's colour transform (APP14),
// without which CMYK and RGB images can come out in wrong colours.
func colour(s jpeg.Segment) (jpeg.Segment, bool) {
	const adobe = 12 // "Adobe", version, two flag words, transform
	switch {
	case s.Marker == 0xE2 && bytes.HasPrefix(s.Data, []byte("ICC_PROFILE\x00")):
		return s, true
	case s.Marker == 0xEE && len(s.Data) >= adobe && bytes.HasPrefix(s.Data, []byte("Adobe")):
		s.Data = s.Data[:adobe]
		return s, true
	}
	return s, false
}
