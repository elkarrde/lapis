// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"codeberg.org/elkarrde/exifscalpel/exif"
	"codeberg.org/elkarrde/exifscalpel/iptc"
	"codeberg.org/elkarrde/exifscalpel/jpeg"
)

// ---- Synthetic JPEG builder ----
//
// A minimal valid JPEG: SOI + APP0 + optional APP1 + SOF0 + EOI.
// All segments have plausible structure; pixel data is omitted for brevity.
// Segment write/parse and EXIF (de)serialization come from the exifscalpel
// library; these helpers only assemble fixtures and read them back.

type jpegBuilder struct {
	segs []jpeg.Segment
}

func (b *jpegBuilder) add(marker byte, data []byte) {
	b.segs = append(b.segs, jpeg.Segment{Marker: marker, Data: data})
}

func (b *jpegBuilder) bytes() []byte {
	var buf bytes.Buffer
	// jpeg.Write emits SOI, the segments, then the tail (EOI) verbatim.
	_ = jpeg.Write(&buf, b.segs, []byte{0xFF, 0xD9})
	return buf.Bytes()
}

// app0 returns a minimal JFIF APP0 payload.
func app0() []byte {
	return []byte{'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
}

// sof0 returns a minimal SOF0 payload (1x1 greyscale).
func sof0() []byte {
	return []byte{8, 0, 1, 0, 1, 1, 1, 0x11, 0}
}

// ---- IPTC (APP13) and XMP (APP1) fixture builders ----

// iimDataset builds one IPTC-IIM dataset (standard 2-byte length).
func iimDataset(record, number byte, value string) []byte {
	b := []byte{0x1C, record, number}
	b = binary.BigEndian.AppendUint16(b, uint16(len(value)))
	return append(b, value...)
}

// photoshopAPP13 assembles an APP13 payload: the "Photoshop 3.0\0" signature
// plus a single 0x0404 IPTC-IIM resource block wrapping the given datasets.
func photoshopAPP13(datasets ...[]byte) []byte {
	var iim []byte
	for _, d := range datasets {
		iim = append(iim, d...)
	}
	irb := []byte("8BIM")
	irb = binary.BigEndian.AppendUint16(irb, 0x0404)
	irb = append(irb, 0, 0) // empty, even-padded Pascal name
	irb = binary.BigEndian.AppendUint32(irb, uint32(len(iim)))
	irb = append(irb, iim...)
	if len(iim)%2 != 0 {
		irb = append(irb, 0)
	}
	return append([]byte("Photoshop 3.0\x00"), irb...)
}

// xmpLocationPayload builds an XMP APP1 payload (xap signature + XML) carrying
// GPS coordinates and a place-name alongside a non-location field, with an
// xpacket padding region so length-preserving cleaning has room to pad.
func xmpLocationPayload() []byte {
	const sig = "http://ns.adobe.com/xap/1.0/\x00"
	const xml = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
      xmlns:exif="http://ns.adobe.com/exif/1.0/"
      xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"
      xmlns:xmp="http://ns.adobe.com/xap/1.0/"
      exif:GPSLatitude="52,31.5N"
      exif:GPSLongitude="13,24.3E"
      photoshop:City="Berlin"
      xmp:CreatorTool="Adobe Lightroom Classic 13.0"/>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`
	return append([]byte(sig), xml...)
}

// ---- EXIF/TIFF builders ----

// buildEXIFPayload serializes an APP1 EXIF payload from the given IFDs via the
// library's rebuild path. Build reconciles the sub-IFD pointer entries from the
// populated sub-IFDs, so callers pass only real tag entries.
func buildEXIFPayload(t *testing.T, bo binary.ByteOrder, ifd0, exifSub, gpsSub []exif.Entry) []byte {
	t.Helper()
	d := &exif.Data{ByteOrder: bo, IFD0: ifd0, ExifSub: exifSub, GPSSub: gpsSub}
	payload, err := d.Build()
	if err != nil {
		t.Fatalf("build EXIF: %v", err)
	}
	return payload
}

// makeRATIONAL encodes a RATIONAL value (two uint32s, LE).
func makeRATIONAL(num, den uint32) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b[0:], num)
	binary.LittleEndian.PutUint32(b[4:], den)
	return b
}

// makeU16 encodes a SHORT value (LE).
func makeU16(v uint16) []byte {
	b := make([]byte, 2)
	binary.LittleEndian.PutUint16(b, v)
	return b
}

// jpegWithGPS builds a JPEG whose EXIF has a Make tag in IFD0 and a GPS sub-IFD.
func jpegWithGPS(t *testing.T) []byte {
	t.Helper()

	gpsEntries := []exif.Entry{
		{Tag: 0x0001, Type: 2, Count: 2, Value: []byte{'N', 0}},                                                                     // GPSLatitudeRef (ASCII "N\0")
		{Tag: 0x0002, Type: 5, Count: 3, Value: append(makeRATIONAL(51, 1), append(makeRATIONAL(30, 1), makeRATIONAL(0, 1)...)...)}, // GPSLatitude
	}
	ifd0 := []exif.Entry{
		{Tag: 0x010F, Type: 2, Count: 5, Value: []byte{'T', 'e', 's', 't', 0}}, // Make
	}
	exifData := buildEXIFPayload(t, binary.LittleEndian, ifd0, nil, gpsEntries)

	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xE1, exifData)
	b.add(0xC0, sof0())
	return b.bytes()
}

func jpegWithNoMetadata(t *testing.T) []byte {
	t.Helper()
	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xC0, sof0())
	return b.bytes()
}

func jpegWithFullEXIF(t *testing.T) []byte {
	t.Helper()
	// JPEG with EXIF containing Make and a fake APP13 (IPTC).
	ifd0 := []exif.Entry{
		{Tag: 0x010F, Type: 2, Count: 5, Value: []byte{'F', 'u', 'j', 'i', 0}}, // Make
	}
	exifData := buildEXIFPayload(t, binary.LittleEndian, ifd0, nil, nil)

	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xE1, exifData)
	b.add(0xED, []byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x00")) // fake IPTC APP13
	b.add(0xC0, sof0())
	return b.bytes()
}

// jpegWithDateTimes builds a JPEG whose EXIF carries DateTime (IFD0) plus
// DateTimeOriginal and DateTimeDigitized (Exif sub-IFD), all set to the same
// original capture time.
func jpegWithDateTimes(t *testing.T) []byte {
	t.Helper()
	dt := func(s string) []byte { return append([]byte(s), 0) } // ASCII + NUL
	ifd0 := []exif.Entry{
		{Tag: 0x010F, Type: 2, Count: 5, Value: []byte{'F', 'u', 'j', 'i', 0}}, // Make
		{Tag: 0x0132, Type: 2, Count: 20, Value: dt("2019:07:01 12:00:00")},    // DateTime
	}
	exifSub := []exif.Entry{
		{Tag: 0x9003, Type: 2, Count: 20, Value: dt("2019:07:01 12:00:00")}, // DateTimeOriginal
		{Tag: 0x9004, Type: 2, Count: 20, Value: dt("2019:07:01 12:00:00")}, // DateTimeDigitized
	}
	exifData := buildEXIFPayload(t, binary.LittleEndian, ifd0, exifSub, nil)

	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xE1, exifData)
	b.add(0xC0, sof0())
	return b.bytes()
}

// ---- Helpers ----

func stripTo(t *testing.T, input []byte, level Level) []byte {
	t.Helper()
	return stripToTime(t, input, level, nil)
}

func stripToTime(t *testing.T, input []byte, level Level, exifTime *time.Time) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := Strip(bytes.NewReader(input), &out, level, exifTime); err != nil {
		t.Fatalf("Strip: %v", err)
	}
	return out.Bytes()
}

// exifDateTime parses the output's APP1 EXIF and returns the NUL-trimmed value
// of the given tag in the named IFD, plus whether it is present.
func exifDateTime(t *testing.T, data []byte, id exif.IFDID, tag uint16) (string, bool) {
	t.Helper()
	app1 := findSegment(data, 0xE1)
	if app1 == nil {
		return "", false
	}
	return exifDateTimeIn(t, app1, id, tag)
}

// exifDateTimeIn is exifDateTime for an EXIF payload.
func exifDateTimeIn(t *testing.T, app1 []byte, id exif.IFDID, tag uint16) (string, bool) {
	t.Helper()
	d, err := exif.Parse(app1)
	if err != nil {
		t.Fatalf("exif.Parse on output: %v", err)
	}
	e, ok := d.Find(id, tag)
	if !ok {
		return "", false
	}
	return string(bytes.TrimRight(e.Value, "\x00")), true
}

func findSegment(data []byte, marker byte) []byte {
	segs, _, err := jpeg.Parse(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	for _, s := range segs {
		if s.Marker == marker {
			return s.Data
		}
	}
	return nil
}

func hasMarker(data []byte, marker byte) bool {
	segs, _, err := jpeg.Parse(bytes.NewReader(data))
	if err != nil {
		return false
	}
	for _, s := range segs {
		if s.Marker == marker {
			return true
		}
	}
	return false
}

// ---- Tests ----

func TestNoGPS_RemovesGPS(t *testing.T) {
	input := jpegWithGPS(t)
	out := stripTo(t, input, LevelNoGPS)

	// Output must still be a valid JPEG with APP1
	if !hasMarker(out, 0xE1) {
		t.Fatal("no-gps: EXIF APP1 missing from output")
	}

	// Parse the output EXIF and verify GPS tags are gone
	app1 := findSegment(out, 0xE1)
	if app1 == nil {
		t.Fatal("no-gps: could not find APP1")
	}
	d, err := exif.Parse(app1)
	if err != nil {
		t.Fatalf("no-gps: exif.Parse on output: %v", err)
	}
	for _, e := range d.IFD0 {
		if e.Tag == exif.GPSIFDPointer {
			t.Error("no-gps: GPS IFD pointer still present in IFD0")
		}
	}
	if len(d.GPSSub) > 0 {
		t.Error("no-gps: GPS sub-IFD still present")
	}

	// Make tag should be preserved
	found := false
	for _, e := range d.IFD0 {
		if e.Tag == 0x010F {
			found = true
		}
	}
	if !found {
		t.Error("no-gps: Make tag unexpectedly removed")
	}
}

// cameraEXIF lays out by hand what a camera writes and Build can't: a MakerNote
// holding an offset from the TIFF header, and IFD1 with a thumbnail.
// Offsets below are from the TIFF header (payload index 6).
type cameraEXIF struct {
	payload []byte
	bo      binary.AppendByteOrder
}

const (
	camDate      = "2019:07:01 12:00:00"
	camThumbDate = "2019:07:01 12:00:01"
	camPreview   = "MAKERNOTE-PREVIEW"
	camThumb     = "\xFF\xD8THUMBNAIL\xFF\xD9"
	camLat       = "GPSLATITUDE-24-BYTES-XYZ"

	camIFD1GPS = 1 << iota // IFD1 has a GPS pointer too
	camNoGPS               // no GPS IFD at all
	camShared              // the GPS value overlaps the MakerNote
)

func newCameraEXIF(bo binary.AppendByteOrder, opts int) cameraEXIF {
	const (
		ifd0, exifIFD, gpsIFD, ifd1            = 8, 100, 200, 250
		date, note, preview, lat, tdate, thumb = 350, 380, 400, 420, 450, 480
		size                                   = 500
	)
	b := make([]byte, size)
	entries := func(at, next int, es ...[4]int) {
		out := bo.AppendUint16(nil, uint16(len(es)))
		for _, e := range es {
			out = bo.AppendUint16(out, uint16(e[0]))
			out = bo.AppendUint16(out, uint16(e[1]))
			out = bo.AppendUint32(out, uint32(e[2]))
			out = bo.AppendUint32(out, uint32(e[3]))
		}
		copy(b[at:], bo.AppendUint32(out, uint32(next)))
	}
	if bo.String() == "LittleEndian" {
		copy(b, "II")
	} else {
		copy(b, "MM")
	}
	copy(b[2:], bo.AppendUint32(bo.AppendUint16(nil, 42), ifd0))

	main := [][4]int{{0x0132, 2, 20, date}, {0x8769, 4, 1, exifIFD}}
	if opts&camNoGPS == 0 {
		main = append(main, [4]int{0x8825, 4, 1, gpsIFD})
		latAt := lat
		if opts&camShared != 0 {
			latAt = note
		}
		entries(gpsIFD, 0, [4]int{0x0002, 5, 3, latAt})
		copy(b[lat:], camLat)
	}
	entries(ifd0, ifd1, main...)
	entries(exifIFD, 0, [4]int{0x9003, 2, 20, date}, [4]int{0x9004, 2, 20, date}, [4]int{0x927C, 7, 8, note})
	thumbIFD := [][4]int{{0x0132, 2, 20, tdate}, {0x0201, 4, 1, thumb}, {0x0202, 4, 1, len(camThumb)}}
	if opts&camIFD1GPS != 0 {
		thumbIFD = append(thumbIFD, [4]int{0x8825, 4, 1, gpsIFD})
	}
	entries(ifd1, 0, thumbIFD...)

	copy(b[date:], camDate)
	copy(b[note:], append([]byte("MKN\x00"), bo.AppendUint32(nil, preview)...))
	copy(b[preview:], camPreview)
	copy(b[tdate:], camThumbDate)
	copy(b[thumb:], camThumb)
	return cameraEXIF{append([]byte("Exif\x00\x00"), b...), bo}
}

// strip runs Strip on a JPEG holding the payload and returns the EXIF it leaves.
func (c cameraEXIF) strip(t *testing.T, ts *time.Time) []byte {
	t.Helper()
	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xE1, c.payload)
	b.add(0xC0, sof0())
	out := findSegment(stripToTime(t, b.bytes(), LevelNoGPS, ts), 0xE1)
	if out == nil {
		t.Fatal("EXIF APP1 missing from output")
	}
	return out
}

// checkIntact follows the MakerNote's offset and the thumbnail's.
func (c cameraEXIF) checkIntact(t *testing.T, out []byte) {
	t.Helper()
	if len(out) != len(c.payload) {
		t.Fatalf("EXIF length %d, want %d", len(out), len(c.payload))
	}
	start, _, found, err := exif.ValueRange(out, exif.ExifIFD, 0x927C)
	if err != nil || !found {
		t.Fatalf("MakerNote gone (err %v)", err)
	}
	at := 6 + int(c.bo.(binary.ByteOrder).Uint32(out[start+4:]))
	if at+len(camPreview) > len(out) || string(out[at:at+len(camPreview)]) != camPreview {
		t.Error("the MakerNote's offset no longer leads to its data")
	}
	if !bytes.Contains(out, []byte(camThumb)) {
		t.Error("thumbnail gone")
	}
}

func eachByteOrder(t *testing.T, f func(t *testing.T, bo binary.AppendByteOrder)) {
	for _, bo := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		t.Run(bo.String(), func(t *testing.T) { f(t, bo) })
	}
}

func TestNoGPS_KeepsMakerNoteAndThumbnail(t *testing.T) {
	eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
		c := newCameraEXIF(bo, 0)
		out := c.strip(t, nil)
		c.checkIntact(t, out)
		if hasGPSPointer(out) || bytes.Contains(out, []byte(camLat)) {
			t.Error("GPS data left in the output")
		}
	})
}

func TestNoGPS_WithoutGPSLeavesEXIFUntouched(t *testing.T) {
	eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
		c := newCameraEXIF(bo, camNoGPS)
		if !bytes.Equal(c.strip(t, nil), c.payload) {
			t.Error("EXIF without GPS was changed")
		}
	})
}

// When the location can't be removed in place, removing it wins over keeping
// MakerNotes and the thumbnail.
func TestNoGPS_FallsBackToRebuild(t *testing.T) {
	for name, opts := range map[string]int{"GPS pointer in IFD1": camIFD1GPS, "shared bytes": camShared} {
		t.Run(name, func(t *testing.T) {
			eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
				out := newCameraEXIF(bo, opts).strip(t, nil)
				if hasGPSPointer(out) || bytes.Contains(out, []byte(camLat)) {
					t.Error("GPS data left in the output")
				}
				if _, ok := exifDateTimeIn(t, out, exif.ExifIFD, 0x9003); !ok {
					t.Error("the rebuild lost DateTimeOriginal")
				}
			})
		})
	}
}

// damagedEXIF returns payloads that exif.Parse rejects but that still hold a GPS
// position, most of which ExifTool can read.
func damagedEXIF(bo binary.AppendByteOrder) map[string][]byte {
	edit := func(f func(p []byte)) []byte {
		p := newCameraEXIF(bo, 0).payload
		f(p)
		return p
	}
	return map[string][]byte{
		"TIFF magic":       edit(func(p []byte) { copy(p[8:], "\x2B\x2B") }),
		"byte order":       edit(func(p []byte) { copy(p[6:], "ZZ") }),
		"IFD0 entry count": edit(func(p []byte) { copy(p[14:], "\xFF\xFF") }),
		"header last byte": edit(func(p []byte) { p[5] = 0xFF }),
		"header case":      edit(func(p []byte) { copy(p, "EXIF") }),
		"byte in front":    append([]byte{0xFF}, newCameraEXIF(bo, 0).payload...),
	}
}

func TestUnreadableEXIF(t *testing.T) {
	eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
		for name, payload := range damagedEXIF(bo) {
			t.Run(name, func(t *testing.T) {
				var b jpegBuilder
				b.add(0xE0, app0())
				b.add(0xE1, payload)
				b.add(0xC0, sof0())

				var out bytes.Buffer
				err := Strip(bytes.NewReader(b.bytes()), &out, LevelNoGPS, nil)
				if !errors.Is(err, ErrUnreadable) {
					t.Errorf("no-gps: error = %v, want ErrUnreadable", err)
				}
				if out.Len() != 0 {
					t.Errorf("no-gps: wrote %d bytes despite the error", out.Len())
				}
				if hasMarker(stripTo(t, b.bytes(), LevelNoCamera), 0xE1) {
					t.Error("no-camera: unreadable EXIF kept")
				}
			})
		}
	})
}

func TestNoGPS_TimeInPlace(t *testing.T) {
	ts := time.Date(2021, 3, 4, 9, 8, 7, 0, time.UTC)
	eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
		c := newCameraEXIF(bo, 0)
		out := c.strip(t, &ts)
		c.checkIntact(t, out)
		if bytes.Contains(out, []byte(camDate)) || bytes.Contains(out, []byte(camThumbDate)) {
			t.Error("an original date is left (IFD0, Exif or IFD1)")
		}
		for id, tag := range map[exif.IFDID]uint16{exif.IFD0: 0x0132, exif.ExifIFD: 0x9003} {
			if got, _ := exifDateTimeIn(t, out, id, tag); got != "2021:03:04 09:08:07" {
				t.Errorf("tag 0x%04X = %q", tag, got)
			}
		}
	})
}

func TestNoGPS_StripsIPTCLocation(t *testing.T) {
	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xED, photoshopAPP13(
		iimDataset(2, 80, "Jane Photographer"), // By-line — keep
		iimDataset(2, 120, "A caption"),        // Caption — keep
		iimDataset(2, 90, "Berlin"),            // City — strip
		iimDataset(2, 95, "Berlin"),            // Province/State — strip
		iimDataset(2, 101, "Germany"),          // Country name — strip
		iimDataset(2, 26, "US-CA"),             // Content Location Code — strip
	))
	b.add(0xC0, sof0())

	out := stripTo(t, b.bytes(), LevelNoGPS)

	app13 := findSegment(out, 0xED)
	if app13 == nil {
		t.Fatal("no-gps: APP13 dropped, but descriptive datasets should keep it")
	}
	for _, gone := range []string{"Berlin", "Germany", "US-CA"} {
		if bytes.Contains(app13, []byte(gone)) {
			t.Errorf("no-gps: location value %q still present in APP13", gone)
		}
	}
	for _, keep := range []string{"Jane Photographer", "A caption"} {
		if !bytes.Contains(app13, []byte(keep)) {
			t.Errorf("no-gps: descriptive value %q was removed from APP13", keep)
		}
	}
	// Rebuilt APP13 must remain structurally valid IPTC.
	d, err := iptc.Parse(app13)
	if err != nil {
		t.Fatalf("no-gps: rebuilt APP13 does not parse: %v", err)
	}
	if n := len(d.Datasets()); n != 2 {
		t.Errorf("no-gps: expected 2 surviving datasets, got %d", n)
	}
}

func TestNoGPS_DropsEmptyIPTCSegment(t *testing.T) {
	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xED, photoshopAPP13( // location-only IPTC
		iimDataset(2, 90, "Berlin"),
		iimDataset(2, 101, "Germany"),
	))
	b.add(0xC0, sof0())

	out := stripTo(t, b.bytes(), LevelNoGPS)

	if hasMarker(out, 0xED) {
		t.Error("no-gps: APP13 carrying only location data should be dropped entirely")
	}
}

func TestNoGPS_PreservesNonPhotoshopAPP13(t *testing.T) {
	var b jpegBuilder
	b.add(0xE0, app0())
	weird := []byte("AdobeCMResource-not-a-photoshop-block")
	b.add(0xED, weird)
	b.add(0xC0, sof0())

	out := stripTo(t, b.bytes(), LevelNoGPS)

	if got := findSegment(out, 0xED); !bytes.Equal(got, weird) {
		t.Error("no-gps: non-Photoshop APP13 should pass through unchanged")
	}
}

func TestNoGPS_StripsXMPLocation(t *testing.T) {
	var b jpegBuilder
	b.add(0xE0, app0())
	payload := xmpLocationPayload()
	b.add(0xE1, payload)
	b.add(0xC0, sof0())

	out := stripTo(t, b.bytes(), LevelNoGPS)

	// Unlike no-camera, no-gps keeps the XMP segment and only blanks location.
	xmpSeg := findSegment(out, 0xE1)
	if xmpSeg == nil {
		t.Fatal("no-gps: XMP APP1 dropped; it should be kept with location blanked")
	}
	for _, gone := range []string{"52,31.5N", "13,24.3E", "Berlin"} {
		if bytes.Contains(xmpSeg, []byte(gone)) {
			t.Errorf("no-gps: XMP location value %q survived", gone)
		}
	}
	if !bytes.Contains(xmpSeg, []byte("Adobe Lightroom Classic 13.0")) {
		t.Error("no-gps: non-location XMP field (CreatorTool) should be preserved")
	}
	if len(xmpSeg) != len(payload) {
		t.Errorf("no-gps: XMP length not preserved: got %d, want %d", len(xmpSeg), len(payload))
	}
}

// TestNoGPS_SplitIPTC: Photoshop splits blocks too big for one segment, wherever
// the limit falls. Here that is inside a big resource that isn't IPTC.
func TestNoGPS_SplitIPTC(t *testing.T) {
	big := bytes.Repeat([]byte("big"), 30000)
	payload := photoshopAPP13(iimDataset(2, 80, "Jane"), iimDataset(2, 90, "Berlin"))
	payload = append(payload, "8BIM\x03\xE8\x00\x00"...)
	payload = append(binary.BigEndian.AppendUint32(payload, uint32(len(big))), big...)

	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xED, payload[:60000])
	b.add(0xED, append([]byte(photoshopSig), payload[60000:]...))
	b.add(0xC0, sof0())

	segs, _, err := jpeg.Parse(bytes.NewReader(stripTo(t, b.bytes(), LevelNoGPS)))
	if err != nil {
		t.Fatal(err)
	}
	if n := photoshopRun(segs[1:]); n != 2 || len(segs) != 4 {
		t.Fatalf("got %d segments with %d APP13, want 4 with 2", len(segs), n)
	}
	joined := append(bytes.Clone(segs[1].Data), segs[2].Data[len(photoshopSig):]...)
	d, err := iptc.Parse(joined)
	if err != nil {
		t.Fatal(err)
	}
	if ds := d.Datasets(); len(ds) != 1 || string(ds[0].Value) != "Jane" {
		t.Errorf("datasets = %v, want only the By-line", ds)
	}
	if !bytes.Contains(joined, big) {
		t.Error("the resource that isn't IPTC was damaged")
	}
}

func TestNoGPS_UnreadableIPTC(t *testing.T) {
	strip := func(payload []byte) ([]byte, []byte, error) {
		var b jpegBuilder
		b.add(0xED, payload)
		b.add(0xC0, sof0())
		var out bytes.Buffer
		err := Strip(bytes.NewReader(b.bytes()), &out, LevelNoGPS, nil)
		return b.bytes(), out.Bytes(), err
	}
	city := photoshopAPP13(iimDataset(2, 90, "Berlin"))

	for name, payload := range map[string][]byte{
		"junk after the blocks": append(bytes.Clone(city), "junk"...),
		"cut off":               city[:len(city)-3],
		"old Photoshop header":  append([]byte("Adobe_Photoshop2.5:"), city[len(photoshopSig):]...),
	} {
		if _, out, err := strip(payload); !errors.Is(err, ErrUnreadable) || len(out) != 0 {
			t.Errorf("%s: error = %v with %d bytes written, want ErrUnreadable and none", name, err, len(out))
		}
	}

	// Without a location in it, unreadable data is no reason to refuse the photo.
	in, out, err := strip(append(photoshopAPP13(iimDataset(2, 80, "Jane")), "junk"...))
	if err != nil || !bytes.Equal(in, out) {
		t.Errorf("no location: error = %v, unchanged = %v", err, bytes.Equal(in, out))
	}
}

// resource appends a Photoshop resource with a name, so the header isn't minimal.
func resource(payload []byte, id uint16, data []byte) []byte {
	payload = binary.BigEndian.AppendUint16(append(payload, "8BIM"...), id)
	payload = append(payload, "\x02ab\x00"...)
	payload = binary.BigEndian.AppendUint32(payload, uint32(len(data)))
	payload = append(payload, data...)
	if len(data)%2 != 0 {
		payload = append(payload, 0)
	}
	return payload
}

func TestNoGPS_PhotoshopEXIFAndXMP(t *testing.T) {
	const xml = `<rdf:RDF photoshop:City="Berlin" photoshop:Credit="Jane"/>`
	const blanked = `<rdf:RDF photoshop:City="" photoshop:Credit="Jane"/>      `
	eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
		// "shared bytes" and "GPS pointer in IFD1" make the EXIF shrink in a rebuild.
		for name, opts := range map[string]int{"in place": 0, "rebuilt": camShared, "rebuilt, IFD1": camIFD1GPS} {
			t.Run(name, func(t *testing.T) {
				tiff := newCameraEXIF(bo, opts).payload[6:]
				payload := resource([]byte(photoshopSig), 1000, []byte("odd"))
				payload = resource(payload, resEXIF, tiff)
				payload = resource(payload, resXMP, []byte(xml))
				payload = resource(payload, 1001, []byte("last"))

				ts := time.Date(2021, 3, 4, 9, 8, 7, 0, time.UTC)
				var b jpegBuilder
				b.add(0xED, payload)
				b.add(0xC0, sof0())
				out := findSegment(stripToTime(t, b.bytes(), LevelNoGPS, &ts), 0xED)

				if _, err := iptc.Parse(out); err != nil {
					t.Fatalf("output doesn't parse: %v", err)
				}
				if hasGPSPointer(out) || bytes.Contains(out, []byte(camLat)) {
					t.Error("GPS data left in the EXIF resource")
				}
				if bytes.Contains(out, []byte(camDate)) || !bytes.Contains(out, []byte("2021:03:04 09:08:07")) {
					t.Error("the EXIF resource keeps the original date")
				}
				want := resource(resource(nil, resXMP, []byte(blanked)), 1001, []byte("last"))
				if !bytes.HasSuffix(out, want) {
					t.Errorf("the output should end in the blanked XMP and the last resource")
				}
				if first := resource([]byte(photoshopSig), 1000, []byte("odd")); !bytes.HasPrefix(out, first) {
					t.Error("the first resource changed")
				}
			})
		}

		t.Run("unreadable", func(t *testing.T) {
			tiff := newCameraEXIF(bo, 0).payload[6:]
			copy(tiff[2:], "\x2B\x2B")
			whole := resource([]byte(photoshopSig), resEXIF, tiff)
			packet := resource([]byte(photoshopSig), resXMP, []byte(xml))
			for name, payload := range map[string][]byte{
				"EXIF":            whole,
				"block with EXIF": append(resource([]byte(photoshopSig), resEXIF, newCameraEXIF(bo, 0).payload[6:]), "junk"...),
				"block with XMP":  append(packet, "junk"...),
			} {
				var b jpegBuilder
				b.add(0xED, payload)
				b.add(0xC0, sof0())
				var out bytes.Buffer
				err := Strip(bytes.NewReader(b.bytes()), &out, LevelNoGPS, nil)
				if !errors.Is(err, ErrUnreadable) || out.Len() != 0 {
					t.Errorf("%s: error = %v with %d bytes written, want ErrUnreadable and none", name, err, out.Len())
				}
			}
		})

		t.Run("no location", func(t *testing.T) {
			payload := resource([]byte(photoshopSig), resEXIF, newCameraEXIF(bo, camNoGPS).payload[6:])
			payload = resource(payload, resEXIF3, []byte("not a TIFF block"))
			payload = resource(payload, resXMP, []byte(blanked))
			var b jpegBuilder
			b.add(0xED, payload)
			b.add(0xC0, sof0())
			if in := b.bytes(); !bytes.Equal(stripTo(t, in, LevelNoGPS), in) {
				t.Error("changed a file with no location")
			}
		})
	})
}

// The library decides which XMP fields are a location; this guards the version used.
func TestNoGPS_XMPDroneAndLanguageAlternative(t *testing.T) {
	const xml = `<a drone-dji:GpsLatitude="45.8" exif:GPSDestLatitude="45,48N" drone-dji:GimbalYaw="10"/>` +
		`<Iptc4xmpExt:LocationName><rdf:Alt><rdf:li xml:lang="hr">Zagreb</rdf:li></rdf:Alt></Iptc4xmpExt:LocationName>`
	var b jpegBuilder
	b.add(0xE1, []byte(xmpSig+xml))
	b.add(0xC0, sof0())
	out := stripTo(t, b.bytes(), LevelNoGPS)
	for _, leak := range []string{"45.8", "45,48N", "Zagreb"} {
		if bytes.Contains(out, []byte(leak)) {
			t.Errorf("%q left in the XMP", leak)
		}
	}
	if !bytes.Contains(out, []byte(`GimbalYaw="10"`)) {
		t.Error("a field that is no location was changed")
	}
}

func TestXMPWithNonstandardHeader(t *testing.T) {
	const xml = `<rdf:RDF photoshop:City="Berlin" photoshop:Credit="Jane"/>`
	const blanked = `<rdf:RDF photoshop:City="" photoshop:Credit="Jane"/>      `
	for _, header := range []string{
		xmpSig, "http://ns.adobe.com/xap/1.0/ ", "http://example.com/\x00", "XMP\x00", "",
		"other\x00<?xpacket begin=''?>", "\x00" + xmpSig,
	} {
		var b jpegBuilder
		b.add(0xE1, []byte(header+xml))
		b.add(0xC0, sof0())
		if got := findSegment(stripTo(t, b.bytes(), LevelNoGPS), 0xE1); string(got) != header+blanked {
			t.Errorf("no-gps, header %q: got %q", header, got)
		}
		if hasMarker(stripTo(t, b.bytes(), LevelNoCamera), 0xE1) {
			t.Errorf("no-camera, header %q: XMP kept", header)
		}
	}
}

// extendedXMP returns the segments of an XMP whose extended part, xml, is split
// into chunks of at most size bytes.
func extendedXMP(xml string, size int) []jpeg.Segment {
	guid := extendedGUID([]byte(xml))
	segs := []jpeg.Segment{{Marker: 0xE1, Data: []byte(xmpSig + `<x xmpNote:HasExtendedXMP="` + guid + `"/>`)}}
	for off := 0; off < len(xml); off += size {
		p := []byte(extendedXMPSig + guid)
		p = binary.BigEndian.AppendUint32(p, uint32(len(xml)))
		p = binary.BigEndian.AppendUint32(p, uint32(off))
		segs = append(segs, jpeg.Segment{Marker: 0xE1, Data: append(p, xml[off:min(off+size, len(xml))]...)})
	}
	return segs
}

func TestExtendedXMP(t *testing.T) {
	const xml = `<rdf:Description photoshop:City="Berlin" dc:format="image/jpeg"/>`
	good := extendedXMP(xml, 36) // splits "Berlin"
	if bytes.Contains(good[1].Data, []byte("Berlin")) || bytes.Contains(good[2].Data, []byte("Berlin")) {
		t.Fatal("fixture: the city should be split over two segments")
	}
	build := func(segs ...jpeg.Segment) []byte {
		b := jpegBuilder{segs: append(segs, jpeg.Segment{Marker: 0xC0, Data: sof0()})}
		return b.bytes()
	}

	t.Run("no-gps", func(t *testing.T) {
		// Segments may come in any order.
		segs, _, err := jpeg.Parse(bytes.NewReader(stripTo(t, build(good[0], good[2], good[1]), LevelNoGPS)))
		if err != nil {
			t.Fatal(err)
		}
		want := `<rdf:Description photoshop:City="" dc:format="image/jpeg"/>      `
		got := string(segs[2].Data[extendedXMPHeader:]) + string(segs[1].Data[extendedXMPHeader:])
		if got != want {
			t.Errorf("extended XMP = %q, want %q", got, want)
		}
		for i, s := range segs[:3] {
			if !bytes.Contains(s.Data, []byte(extendedGUID([]byte(want)))) {
				t.Errorf("segment %d doesn't carry the new checksum", i)
			}
		}
	})
	t.Run("no-gps without a location", func(t *testing.T) {
		in := build(extendedXMP(`<rdf:Description dc:format="image/jpeg"/>`, 20)...)
		if !bytes.Equal(stripTo(t, in, LevelNoGPS), in) {
			t.Error("changed a file with no location")
		}
	})
	t.Run("no-camera", func(t *testing.T) {
		if hasMarker(stripTo(t, build(good...), LevelNoCamera), 0xE1) {
			t.Error("extended XMP kept")
		}
	})

	otherSize := jpeg.Segment{Marker: 0xE1, Data: bytes.Clone(good[2].Data)}
	otherSize.Data[extendedXMPHeader-5]++
	short := jpeg.Segment{Marker: 0xE1, Data: good[1].Data[:extendedXMPHeader-1]}
	for name, segs := range map[string][]jpeg.Segment{
		"chunk missing":      {good[0], good[1]},
		"chunk twice":        {good[0], good[1], good[2], good[2]},
		"sizes disagree":     {good[0], good[1], otherSize},
		"header is cut off":  {good[0], short},
		"first chunk absent": {good[0], good[2]},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			err := Strip(bytes.NewReader(build(segs...)), &out, LevelNoGPS, nil)
			if !errors.Is(err, ErrUnreadable) || out.Len() != 0 {
				t.Errorf("error = %v with %d bytes written, want ErrUnreadable and none", err, out.Len())
			}
		})
	}
}

func TestClean_KeepsOnlyStructuralSegments(t *testing.T) {
	// A JPEG carrying a broad spread of metadata/app/comment segments alongside
	// the structural ones. Clean must keep only the structural set and drop the
	// rest — including vendor APPn segments that can carry identifying info.
	ifd0 := []exif.Entry{{Tag: 0x010F, Type: 2, Count: 5, Value: []byte{'F', 'u', 'j', 'i', 0}}}
	exifData := buildEXIFPayload(t, binary.LittleEndian, ifd0, nil, nil)

	var b jpegBuilder
	b.add(0xE0, app0())                                                  // APP0 / JFIF   keep
	b.add(0xE1, exifData)                                                // APP1 EXIF     drop
	b.add(0xE1, append([]byte("http://ns.adobe.com/xap/1.0/\x00"), '<')) // APP1 XMP      drop
	b.add(0xE2, []byte("ICC_PROFILE\x00\x01\x01"))                       // APP2 ICC      drop
	b.add(0xEC, []byte("Ducky\x00\x01"))                                 // APP12 Ducky   drop
	b.add(0xED, []byte("Photoshop 3.0\x008BIM"))                         // APP13 IPTC    drop
	b.add(0xEF, []byte{0x00})                                            // APP15         drop
	b.add(0xFE, []byte("a private comment"))                             // COM           drop
	b.add(0xDB, []byte{0x00, 0x01, 0x02})                                // DQT           keep
	b.add(0xC4, []byte{0x00, 0x01, 0x02})                                // DHT           keep
	b.add(0xC0, sof0())                                                  // SOF0          keep
	b.add(0xDA, []byte{0x01, 0x01, 0x00, 0x00, 0x3F, 0x00})              // SOS header    keep
	input := b.bytes()

	out := stripTo(t, input, LevelClean)

	// Output must still parse as a JPEG.
	if _, _, err := jpeg.Parse(bytes.NewReader(out)); err != nil {
		t.Fatalf("clean: output is not a valid JPEG: %v", err)
	}

	// Non-structural markers must all be gone: APP1–APP15 and COM.
	for m := byte(0xE1); m <= 0xEF; m++ {
		if hasMarker(out, m) {
			t.Errorf("clean: APP%d segment (0x%02X) still present", m-0xE0, m)
		}
	}
	if hasMarker(out, 0xFE) {
		t.Error("clean: COM segment still present")
	}

	// Structural markers must survive.
	for _, m := range []byte{0xE0, 0xDB, 0xC4, 0xC0, 0xDA} {
		if !hasMarker(out, m) {
			t.Errorf("clean: structural marker 0x%02X unexpectedly removed", m)
		}
	}
}

func TestStrip_OutputIsValidJPEG(t *testing.T) {
	// Strip re-parses its own output before returning; assert that every working
	// level over a range of fixtures produces something that reads back as a
	// JPEG (and that the validation never rejects legitimate output).
	fixtures := map[string][]byte{
		"withGPS":    jpegWithGPS(t),
		"fullEXIF":   jpegWithFullEXIF(t),
		"noMetadata": jpegWithNoMetadata(t),
	}
	for _, lvl := range []Level{LevelNoGPS, LevelNoCamera, LevelClean} {
		for name, input := range fixtures {
			out := stripTo(t, input, lvl)
			if _, _, err := jpeg.Parse(bytes.NewReader(out)); err != nil {
				t.Errorf("level %d on %s: output is not a valid JPEG: %v", lvl, name, err)
			}
		}
	}
}

func TestTimestamp_RewritesSurvivingEXIFDateTimes(t *testing.T) {
	input := jpegWithDateTimes(t)
	ts := time.Date(2021, 3, 4, 9, 8, 7, 0, time.UTC)
	const want = "2021:03:04 09:08:07"
	const orig = "2019:07:01 12:00:00"

	// no-gps keeps all three DateTime fields; each must be rewritten.
	out := stripToTime(t, input, LevelNoGPS, &ts)
	for _, tc := range []struct {
		name string
		id   exif.IFDID
		tag  uint16
	}{
		{"DateTime", exif.IFD0, 0x0132},
		{"DateTimeOriginal", exif.ExifIFD, 0x9003},
		{"DateTimeDigitized", exif.ExifIFD, 0x9004},
	} {
		got, ok := exifDateTime(t, out, tc.id, tc.tag)
		if !ok {
			t.Errorf("no-gps: %s missing from output", tc.name)
			continue
		}
		if got != want {
			t.Errorf("no-gps: %s = %q, want %q", tc.name, got, want)
		}
	}

	// no-camera keeps only DateTimeOriginal: it must be rewritten, and the rewrite
	// must not reintroduce the two fields the level dropped.
	out = stripToTime(t, input, LevelNoCamera, &ts)
	if got, ok := exifDateTime(t, out, exif.ExifIFD, 0x9003); !ok || got != want {
		t.Errorf("no-camera: DateTimeOriginal = %q (present=%v), want %q", got, ok, want)
	}
	if _, ok := exifDateTime(t, out, exif.IFD0, 0x0132); ok {
		t.Error("no-camera: DateTime should have been dropped, not rewritten")
	}
	if _, ok := exifDateTime(t, out, exif.ExifIFD, 0x9004); ok {
		t.Error("no-camera: DateTimeDigitized should have been dropped, not rewritten")
	}

	// A nil time leaves the original EXIF timestamp untouched.
	out = stripToTime(t, input, LevelNoGPS, nil)
	if got, _ := exifDateTime(t, out, exif.IFD0, 0x0132); got != orig {
		t.Errorf("nil time: DateTime = %q, want original %q", got, orig)
	}
}

func TestNonJPEG_GracefulError(t *testing.T) {
	input := []byte("this is not a jpeg")
	var out bytes.Buffer
	err := Strip(bytes.NewReader(input), &out, LevelClean, nil)
	if err == nil {
		t.Fatal("expected error for non-JPEG input, got nil")
	}
	if out.Len() != 0 {
		t.Errorf("expected no output on error, got %d bytes", out.Len())
	}
}

func TestReencoded_NotImplemented(t *testing.T) {
	input := jpegWithFullEXIF(t)
	var out bytes.Buffer
	err := Strip(bytes.NewReader(input), &out, LevelReencoded, nil)
	if !errors.Is(err, ErrReencodeNotImplemented) {
		t.Fatalf("reencoded: expected ErrReencodeNotImplemented, got %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("reencoded: expected no output, got %d bytes", out.Len())
	}
}

func TestNoMetadata_PassesThroughClean(t *testing.T) {
	input := jpegWithNoMetadata(t)
	out := stripTo(t, input, LevelNoCamera)

	// Must still be parseable
	if _, _, err := jpeg.Parse(bytes.NewReader(out)); err != nil {
		t.Fatalf("output is not a valid JPEG: %v", err)
	}
}

func TestNoCamera_RemovesEmbeddedThumbnail(t *testing.T) {
	// Build EXIF with an ImageWidth tag in IFD0 and an ISO tag in the Exif
	// sub-IFD. no-camera must keep shooting data (ISO) and drop everything else.
	ifd0 := []exif.Entry{
		{Tag: 0x0100, Type: 4, Count: 1, Value: []byte{1, 0, 0, 0}}, // ImageWidth=1
	}
	exifSub := []exif.Entry{
		{Tag: 0x8827, Type: 3, Count: 1, Value: makeU16(400)}, // ISO=400
	}
	exifData := buildEXIFPayload(t, binary.LittleEndian, ifd0, exifSub, nil)

	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xE1, exifData)
	b.add(0xC0, sof0())
	input := b.bytes()

	out := stripTo(t, input, LevelNoCamera)
	app1 := findSegment(out, 0xE1)
	if app1 == nil {
		t.Fatal("no-camera: EXIF APP1 missing")
	}
	d, err := exif.Parse(app1)
	if err != nil {
		t.Fatalf("no-camera: exif.Parse on output: %v", err)
	}

	// Make tag must be absent (not in the no-camera keep list).
	for _, e := range d.IFD0 {
		if e.Tag == 0x010F {
			t.Error("no-camera: Make tag should have been removed")
		}
	}
	// ISO should survive in the Exif sub-IFD.
	found := false
	for _, e := range d.ExifSub {
		if e.Tag == 0x8827 {
			found = true
		}
	}
	if !found {
		t.Error("no-camera: ISO tag missing from output")
	}
}
