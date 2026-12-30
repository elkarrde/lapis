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
	"fmt"
	"io"
	"strings"
	"testing"

	"codeberg.org/elkarrde/exifscalpel/exif"
	"codeberg.org/elkarrde/exifscalpel/jpeg"
)

func TestSplitScans(t *testing.T) {
	const preview = "\xFF\xD8\xFF\xDA\x00\x03\x01\x9A\xFF\xD9"
	const open = "\x12\xFF\x00\x34" // image data without an end marker
	// segs is what is found, as marker and data: d0 image data, d8 stray data.
	for _, tt := range []struct{ name, in, segs, rest string }{
		{"nothing after", open + "\xFF\xD9", "d0:12ff0034 ", "\xFF\xD9"},
		{"restart and fill bytes", "\x12\xFF\xD0\x56\xFF\xFF\xD9", "d0:12ffd056ff ", "\xFF\xD9"},
		{"two scans", "\x12\xFF\xC4\x00\x04\xFF\xD9\xFF\xDA\x00\x03\x01\x78\xFF\xD9", "d0:12 c4:ffd9 da:01 d0:78 ", "\xFF\xD9"},
		{"stray data", "\x12\xFF\xFE\x00\x03AB\xFF\xFF\xDA\x00\x02\x78\xFF\xD9", "d0:12 fe:41 d8:42ff da: d0:78 ", "\xFF\xD9"},
		{"preview", open + "\xFF\xD9\x00\x00" + preview, "d0:12ff0034 ", "\xFF\xD9\x00\x00" + preview},
		{"Minolta preview", open + "\xFF\xD9\x02" + preview[1:], "d0:12ff0034 ", "\xFF\xD9\x02" + preview[1:]},
		{"no scan", "\xFF\xD9secret", "", "\xFF\xD9secret"},
		{"no end marker", open, "d0:12ff0034 ", ""},
		{"no end marker, then a preview", open + preview, "d0:12ff0034 ", preview},
		{"segment past the end", open + "\xFF\xE1\x40\x00Exif", "d0:12ff0034 ", "\xFF\xE1\x40\x00Exif"},
		{"damage in the image data", "\x12\xFF\x05\x34\xFF\xD9", "d0:12ff0534 ", "\xFF\xD9"},
		{"ends in FF", open + "\xFF", "d0:12ff0034ff ", ""},
		{"empty", "", "", ""},
	} {
		segs, rest := splitScans([]byte(tt.in))
		var got string
		for _, s := range segs {
			got += fmt.Sprintf("%x:%x ", s.Marker, s.Data)
		}
		if got != tt.segs || string(rest) != tt.rest {
			t.Errorf("%s: got %s and %x, want %s and %x", tt.name, got, rest, tt.segs, tt.rest)
		}
		if out, err := writeJPEG(segs, rest); err != nil || string(out) != "\xFF\xD8"+tt.in {
			t.Errorf("%s: written as %x (%v)", tt.name, out, err)
		}
	}
}

func TestWriteJPEG_SegmentTooLong(t *testing.T) {
	if _, err := writeJPEG([]jpeg.Segment{{Marker: 0xE1, Data: make([]byte, jpeg.MaxSegmentData+1)}}, nil); err == nil {
		t.Error("no error")
	}
}

// TestStrip_BetweenScans puts every kind of metadata between two scans.
func TestStrip_BetweenScans(t *testing.T) {
	gps := findSegment(jpegWithGPS(t), 0xE1)
	ext := "<x:xmpmeta><rdf:Description photoshop:City=\"Berlin\"/>" + strings.Repeat(" ", 100) + "</x:xmpmeta>"
	guid := extendedGUID([]byte(ext))
	mainXMP := append(xmpLocationPayload(), "<!-- "+guid+" -->"...) // in the header, its extension isn't

	scan := func(b *jpegBuilder, data string) {
		b.add(0xDA, []byte{1, 1, 0, 0, 0x3F, 0})
		b.add(imageData, []byte(data))
	}
	build := func(between ...jpeg.Segment) []byte {
		var b jpegBuilder
		b.add(0xE0, app0())
		b.add(0xE1, mainXMP)
		b.add(0xC2, sof0())
		scan(&b, "\x12\xFF\x00\x34")
		b.segs = append(b.segs, between...)
		scan(&b, "\x56\x78")
		out, err := writeJPEG(b.segs, endOfImage)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	table := jpeg.Segment{Marker: 0xC4, Data: []byte{0, 1, 2}}
	lines := jpeg.Segment{Marker: 0xDC, Data: []byte{0, 1}}
	between := []jpeg.Segment{
		lines,
		{Marker: 0xE1, Data: gps},
		{Marker: 0xED, Data: photoshopAPP13(iimDataset(2, 90, "Berlin"), iimDataset(2, 5, "Title"))},
		{Marker: 0xFE, Data: []byte("comment")},
		{Marker: strayData, Data: []byte("stray")},
		table,
	}
	between = append(between, extendedXMP(ext, 60)...)
	in := build(between...)

	out := stripTo(t, in, LevelNoGPS)
	for _, gone := range []string{"Berlin", "52,31.5N", guid} {
		if bytes.Contains(out, []byte(gone)) {
			t.Errorf("no-gps: %q is still there", gone)
		}
	}
	for _, kept := range []string{"Title", "comment", "stray", "\x12\xFF\x00\x34", "\x56\x78\xFF\xD9"} {
		if !bytes.Contains(out, []byte(kept)) {
			t.Errorf("no-gps: %q is gone", kept)
		}
	}
	if hasGPSPointer(out) {
		t.Error("no-gps: a GPS pointer is still there")
	}
	if len(extendedXMP(ext, 60)) < 2 {
		t.Error("the extended XMP should be in several segments")
	}

	// clean leaves the two scans and what they need.
	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xC2, sof0())
	scan(&b, "\x12\xFF\x00\x34")
	b.segs = append(b.segs, lines, table)
	scan(&b, "\x56\x78")
	want, _ := writeJPEG(b.segs, endOfImage)
	if out := stripTo(t, in, LevelClean); !bytes.Equal(out, want) {
		t.Errorf("clean: got %q, want %q", out, want)
	}
	out = stripTo(t, in, LevelNoCamera)
	for _, gone := range []string{"Berlin", "52,31.5N", "Title", "comment", "stray", guid} {
		if bytes.Contains(out, []byte(gone)) {
			t.Errorf("no-camera: %q is still there", gone)
		}
	}
	if hasGPSPointer(out) {
		t.Error("no-camera: a GPS pointer is still there")
	}
	// Damaged EXIF is refused there as it is in the header.
	for name, data := range damagedEXIF(binary.LittleEndian) {
		err := Strip(bytes.NewReader(build(jpeg.Segment{Marker: 0xE1, Data: data})), io.Discard, LevelNoGPS, nil)
		if !errors.Is(err, ErrUnreadable) {
			t.Errorf("no-gps, damaged EXIF (%s): got %v, want ErrUnreadable", name, err)
		}
	}
}

func TestStrip_DataAfterImage(t *testing.T) {
	var b jpegBuilder
	b.add(0xE0, app0())
	b.add(0xE2, []byte("MPF\x00index of the preview"))
	b.add(0xC0, sof0())
	b.add(0xDA, []byte{1, 1, 0, 0, 0x3F, 0})
	var in bytes.Buffer
	if err := jpeg.Write(&in, b.segs, []byte("\x12\x34\xFF\xD9\xFF\xD8preview\xFF\xD9")); err != nil {
		t.Fatal(err)
	}
	for _, level := range []Level{LevelNoCamera, LevelClean} {
		out := stripTo(t, in.Bytes(), level)
		if !bytes.HasSuffix(out, []byte("\x12\x34\xFF\xD9")) {
			t.Errorf("level %d: data after the image is still there", level)
		}
		if hasMarker(out, 0xE2) {
			t.Errorf("level %d: the index of the preview is still there", level)
		}
	}
	// no-gps keeps previews, as it keeps the thumbnail.
	if out := stripTo(t, in.Bytes(), LevelNoGPS); !bytes.Equal(out, in.Bytes()) {
		t.Error("no-gps changed a photo without a location")
	}
}

func TestStrip_AllowList(t *testing.T) {
	const icc = "ICC_PROFILE\x00\x01\x01profile"
	const adobe = "Adobe\x00\x64\x00\x00\x00\x00\x01"
	jfif := append(app0()[:12:12], 1, 1, 'R', 'G', 'B') // with a 1 x 1 thumbnail
	info := buildEXIFPayload(t, binary.LittleEndian, nil,
		[]exif.Entry{{Tag: 0x8827, Type: 3, Count: 1, Value: makeU16(400)}}, nil)

	var b jpegBuilder
	b.add(0xE0, jfif)
	b.add(0xE0, []byte("JFXX\x00\x13secret"))
	b.add(0xE0, []byte("II\x1A\x00\x00\x00HEAPJPGMsecret"))
	b.add(0xE1, info)
	b.add(0xE1, []byte("secret of an unknown kind"))
	b.add(0xE2, []byte(icc))
	b.add(0xE2, []byte("FPXR\x00secret"))
	b.add(0xE5, []byte("secret"))
	b.add(0xEE, []byte(adobe+"secret"))
	b.add(0xEE, []byte("secret"))
	b.add(0xFE, []byte("secret"))
	b.add(0xC0, sof0())

	for level, want := range map[Level][]jpeg.Segment{
		LevelNoCamera: {{Marker: 0xE0, Data: app0()}, {Marker: 0xE1, Data: info}, {Marker: 0xE2, Data: []byte(icc)},
			{Marker: 0xEE, Data: []byte(adobe)}, {Marker: 0xC0, Data: sof0()}},
		LevelClean: {{Marker: 0xE0, Data: app0()}, {Marker: 0xEE, Data: []byte(adobe)}, {Marker: 0xC0, Data: sof0()}},
	} {
		got, _, err := jpeg.Parse(bytes.NewReader(stripTo(t, b.bytes(), level)))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("level %d: %d segments, want %d: %q", level, len(got), len(want), got)
		}
		for i := range want {
			if got[i].Marker != want[i].Marker || !bytes.Equal(got[i].Data, want[i].Data) {
				t.Errorf("level %d, segment %d: got %02X %q, want %02X %q", level, i, got[i].Marker, got[i].Data, want[i].Marker, want[i].Data)
			}
		}
	}
}
