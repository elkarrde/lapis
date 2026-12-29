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
	"strings"
	"testing"
	"time"

	"codeberg.org/elkarrde/exifscalpel/iptc"
	"codeberg.org/elkarrde/exifscalpel/jpeg"
)

var testTime = time.Date(2021, 3, 4, 9, 8, 7, 0, time.UTC)

func TestSetXMPDates(t *testing.T) {
	for in, want := range map[string]string{
		`xmp:CreateDate="2019-07-01T12:30:45"`:                       `xmp:CreateDate="2021-03-04T09:08:07"`,
		`xmp:CreateDate='2019-07-01T12:30:45.678+02:00'`:             `xmp:CreateDate='2021-03-04T09:08:07.678+02:00'`,
		`<xmp:ModifyDate>2019-07-01T12:30Z</xmp:ModifyDate>`:         `<xmp:ModifyDate>2021-03-04T09:08Z</xmp:ModifyDate>`,
		`x:Date="2019-07-01T12:30+02:00"`:                            `x:Date="2021-03-04T09:08+02:00"`,
		"<rdf:li>\n 2019-07-01\n</rdf:li>":                           "<rdf:li>\n 2021-03-04\n</rdf:li>",
		`a:b="2019:07:01 12:30:45"`:                                  `a:b="2021:03:04 09:08:07"`,
		`<li stEvt:when="2019-07-01"/><li stEvt:when="2018-06-02"/>`: `<li stEvt:when="2021-03-04"/><li stEvt:when="2021-03-04"/>`,
		`photoshop:DateCreated="2019"`:                               `photoshop:DateCreated="2021"`,
		`<photoshop:DateCreated>2019-07</photoshop:DateCreated>`:     `<photoshop:DateCreated>2021-03</photoshop:DateCreated>`,
		// Not dates, or not only a date.
		`exif:PixelXDimension="2019"`:         `exif:PixelXDimension="2019"`,
		`dc:title="Taken 2019-07-01 at noon"`: `dc:title="Taken 2019-07-01 at noon"`,
		`x:serial="2019-07-01-12"`:            `x:serial="2019-07-01-12"`,
	} {
		b := []byte(in)
		setXMPDates(b, testTime)
		if string(b) != want {
			t.Errorf("%s\n got %s\nwant %s", in, b, want)
		}
	}
}

// TestTime_RewritesXMPAndIPTCDates runs Strip over every place that holds dates.
func TestTime_RewritesXMPAndIPTCDates(t *testing.T) {
	const xml = `<rdf:RDF xmp:CreateDate="2019-07-01T12:30:45"/>`
	var b jpegBuilder
	b.segs = extendedXMP(xml, 30)
	b.add(0xE1, []byte(xmpSig+xml))
	b.add(0xED, resource(photoshopAPP13(
		iimDataset(1, 70, "20190701"), iimDataset(2, 55, "20190701"), iimDataset(2, 60, "123045+0200"),
		iimDataset(2, 62, "2019-07-01"), iimDataset(2, 63, "123045"), iimDataset(2, 120, "20190701"),
	), resXMP, []byte(xml)))
	b.add(0xC0, sof0())

	if in := b.bytes(); !bytes.Equal(stripTo(t, in, LevelNoGPS), in) {
		t.Error("dates changed without --time")
	}

	out := stripToTime(t, b.bytes(), LevelNoGPS, &testTime)
	if n := bytes.Count(out, []byte("2021-03-04T09:08:07")); n != 2 {
		t.Errorf("%d dates rewritten in whole XMP packets, want 2", n)
	}
	segs, _, err := jpeg.Parse(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	ext := string(segs[1].Data[extendedXMPHeader:]) + string(segs[2].Data[extendedXMPHeader:])
	if want := strings.Replace(xml, "2019-07-01T12:30:45", "2021-03-04T09:08:07", 1); ext != want {
		t.Errorf("extended XMP = %q, want %q", ext, want)
	}
	if !bytes.Contains(segs[0].Data, []byte(extendedGUID([]byte(ext)))) {
		t.Error("the main XMP doesn't carry the new checksum")
	}

	d, err := iptc.Parse(findSegment(out, 0xED))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"20210304", "20210304", "090807+0200", "2021-03-04", "090807", "20190701"} // the caption stays
	for i, ds := range d.Datasets() {
		if string(ds.Value) != want[i] {
			t.Errorf("dataset %d:%d = %q, want %q", ds.Record, ds.Number, ds.Value, want[i])
		}
	}
}

// embeddedEXIF returns an EXIF payload with one entry in IFD0: tag, holding value.
func embeddedEXIF(bo binary.AppendByteOrder, tag, typ uint16, value []byte) []byte {
	b := []byte("Exif\x00\x00II")
	if bo.String() == "BigEndian" {
		copy(b[6:], "MM")
	}
	count := len(value)
	if typ == 4 {
		count /= 4
	}
	b = bo.AppendUint32(bo.AppendUint16(b, 42), 8)
	b = bo.AppendUint16(bo.AppendUint16(bo.AppendUint16(b, 1), tag), typ)
	b = bo.AppendUint32(bo.AppendUint32(b, uint32(count)), 26)
	return append(bo.AppendUint32(b, 0), value...)
}

func TestNoGPS_MetadataInsideEXIF(t *testing.T) {
	const xml = `<rdf:RDF photoshop:City="Berlin" photoshop:Credit="Jane" xmp:CreateDate="2019-07-01"/>`
	const newXML = `<rdf:RDF photoshop:City="" photoshop:Credit="Jane" xmp:CreateDate="2021-03-04"/>      `
	iim := func(city, date string) []byte {
		b := append(iimDataset(2, 90, city), iimDataset(2, 80, "Jane")...)
		return append(append(b, iimDataset(2, 55, date)...), make([]byte, 4)...) // zeros at the end, as some software writes
	}
	swap := func(b []byte) []byte { swap32(b); return b }
	block := func(city, date, xml string) []byte {
		return resource(photoshopAPP13(iimDataset(2, 90, city), iimDataset(2, 55, date)), resXMP, []byte(xml))[len(photoshopSig):]
	}
	if len(iim("Berlin", "20190701"))%4 != 1 {
		t.Fatal("fixture: size changed, adjust the padding")
	}
	pad := func(b []byte) []byte { return append(b, 0, 0, 0) }

	eachByteOrder(t, func(t *testing.T, bo binary.AppendByteOrder) {
		for name, c := range map[string]struct {
			tag, typ uint16
			in, want []byte
		}{
			"XMP":               {tagXMP, 1, []byte(xml), []byte(newXML)},
			"IPTC":              {tagIPTC, 7, iim("Berlin", "20190701"), iim("      ", "20210304")},
			"IPTC as LONG":      {tagIPTC, 4, pad(iim("Berlin", "20190701")), pad(iim("      ", "20210304"))},
			"IPTC byte-swapped": {tagIPTC, 4, swap(pad(iim("Berlin", "20190701"))), swap(pad(iim("      ", "20210304")))},
			"Photoshop":         {tagPhotoshop, 1, block("Berlin", "20190701", xml), block("      ", "20210304", newXML)},
		} {
			t.Run(name, func(t *testing.T) {
				var b jpegBuilder
				b.add(0xE1, embeddedEXIF(bo, c.tag, c.typ, c.in))
				b.add(0xC0, sof0())
				got := findSegment(stripToTime(t, b.bytes(), LevelNoGPS, &testTime), 0xE1)
				if want := embeddedEXIF(bo, c.tag, c.typ, c.want); !bytes.Equal(got, want) {
					t.Errorf("got  %q\nwant %q", got, want)
				}
			})
		}

		damaged := iim("Berlin", "20190701")[:18] // inside the second dataset
		for name, c := range map[string]struct {
			tag   uint16
			value []byte
		}{
			"IPTC":      {tagIPTC, damaged},
			"Photoshop": {tagPhotoshop, append(block("Berlin", "20190701", xml), "junk"...)},
		} {
			var b jpegBuilder
			b.add(0xE1, embeddedEXIF(bo, c.tag, 7, c.value))
			b.add(0xC0, sof0())
			var out bytes.Buffer
			err := Strip(bytes.NewReader(b.bytes()), &out, LevelNoGPS, nil)
			if !errors.Is(err, ErrUnreadable) || out.Len() != 0 {
				t.Errorf("damaged %s: error = %v with %d bytes written, want ErrUnreadable and none", name, err, out.Len())
			}
		}
	})
}

// Unreadable data with a date but no location is refused only with --time.
func TestTime_UnreadableDate(t *testing.T) {
	var b jpegBuilder
	b.add(0xED, append(photoshopAPP13(iimDataset(2, 55, "20190701")), "junk"...))
	b.add(0xC0, sof0())
	if in := b.bytes(); !bytes.Equal(stripTo(t, in, LevelNoGPS), in) {
		t.Error("changed without --time")
	}
	err := Strip(bytes.NewReader(b.bytes()), &bytes.Buffer{}, LevelNoGPS, &testTime)
	if !errors.Is(err, ErrUnreadable) {
		t.Errorf("with --time: error = %v, want ErrUnreadable", err)
	}
}
