// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"encoding/binary"
	"testing"

	"codeberg.org/elkarrde/exifscalpel/exif"
	"codeberg.org/elkarrde/exifscalpel/jpeg"
)

func TestCutTail(t *testing.T) {
	// Two scans with a stuffed FF, a restart marker, fill bytes and tables between them.
	const image = "\x12\xFF\x00\x34\xFF\xD0\x56\xFF\xFF\xC4\x00\x04\xFF\xD9\xFF\xDA\x00\x03\x01\x78\xFF\xD9"
	const preview = "\xFF\xD8\xFF\xDA\x00\x03\x01\x9A\xFF\xD9"
	const open = "\x12\xFF\x00\x34" // no end marker
	for _, tt := range []struct{ name, in, want string }{
		{"nothing after", image, image},
		{"preview", image + "\x00\x00" + preview, image},
		{"Minolta preview", image + "\xE7\x02" + preview[1:], image},
		{"video", image + "\x00\x00\x00\x18ftypmp42", image},
		{"no scan", "\xFF\xD9secret", "\xFF\xD9"},
		{"no end marker", open, open},
		{"no end marker, then a preview", open + preview, open + "\xFF\xD9"},
		{"segment past the end", open + "\xFF\xE1\x40\x00Exif", open + "\xFF\xD9"},
		{"damage in the image data", "\x12\xFF\x05\x34\xFF\xD9secret", "\x12\xFF\x05\x34\xFF\xD9"},
		{"ends in FF", open + "\xFF", open + "\xFF"},
		{"empty", "", ""},
	} {
		in := []byte(tt.in)
		if got := cutTail(in); string(got) != tt.want {
			t.Errorf("%s: got %x, want %x", tt.name, got, tt.want)
		}
		if string(in) != tt.in {
			t.Errorf("%s: the input was changed", tt.name)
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
