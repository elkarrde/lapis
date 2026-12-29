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
	"time"

	"codeberg.org/elkarrde/exifscalpel/exif"
	"codeberg.org/elkarrde/exifscalpel/iptc"
)

// EXIF tags that hold other metadata. They are usual in TIFF and rare in a JPEG's
// EXIF, but ExifTool reads them there too.
const (
	tagXMP       = 0x02BC
	tagIPTC      = 0x83BB // bare IPTC-IIM datasets
	tagPhotoshop = 0x8649 // resource blocks, without the APP13 signature
)

// cleanEmbedded blanks the location in XMP, IPTC and Photoshop data stored inside
// an EXIF payload, and rewrites their dates if exifTime isn't nil. It returns a
// new payload in which nothing has moved. Like patchEXIFDateTimes it finds entries
// by their raw bytes, so it also reaches IFDs that exif doesn't parse.
func cleanEmbedded(payload []byte, exifTime *time.Time) ([]byte, error) {
	const tiff = 6 // after "Exif\0\0"; value offsets count from here
	d, err := exif.Parse(payload)
	if err != nil {
		return nil, err
	}
	out := bytes.Clone(payload)
	for e := tiff + 8; e+12 <= len(out); e++ {
		tag := d.ByteOrder.Uint16(out[e:])
		if tag != tagXMP && tag != tagIPTC && tag != tagPhotoshop {
			continue
		}
		var size uint64
		switch d.ByteOrder.Uint16(out[e+2:]) {
		case 1, 2, 6, 7:
			size = 1
		case 3, 8:
			size = 2
		case 4, 9, 13:
			size = 4
		}
		size *= uint64(d.ByteOrder.Uint32(out[e+4:]))
		start := tiff + uint64(d.ByteOrder.Uint32(out[e+8:]))
		if size <= 4 || start+size > uint64(len(out)) {
			continue
		}
		value := out[start:][:size:size]

		var cleaned []byte
		switch tag {
		case tagXMP:
			cleaned, _, err = cleanXMP(value, exifTime)
		case tagIPTC:
			cleaned, err = cleanIPTCTag(value, exifTime)
		case tagPhotoshop:
			cleaned, err = cleanPhotoshopTag(value, exifTime)
		}
		if err != nil {
			return nil, err
		}
		clear(value[copy(value, cleaned):])
	}
	return out, nil
}

func cleanIPTCTag(value []byte, exifTime *time.Time) ([]byte, error) {
	// Some software byte-swaps the data, as if it were numbers. ExifTool undoes that.
	swapped := value[0] != 0x1C && value[3] == 0x1C
	if value[0] != 0x1C && !swapped {
		return value, nil
	}
	data := bytes.Clone(value)
	if swapped {
		swap32(data)
	}
	if err := cleanIIM(data, exifTime); err != nil {
		return nil, err
	}
	if swapped {
		swap32(data)
	}
	return data, nil
}

func swap32(b []byte) {
	for ; len(b) >= 4; b = b[4:] {
		binary.BigEndian.PutUint32(b, binary.LittleEndian.Uint32(b))
	}
}

func cleanPhotoshopTag(value []byte, exifTime *time.Time) ([]byte, error) {
	if !bytes.HasPrefix(value, []byte("8BIM")) {
		return value, nil
	}
	payload := append([]byte(photoshopSig), value...)
	if _, err := iptc.Parse(payload); err != nil {
		if mayHold(payload, exifTime) {
			return nil, unreadable("the Photoshop data inside the EXIF", err)
		}
		return value, nil
	}
	out, err := cleanPhotoshopResources(payload, exifTime)
	if err != nil {
		return nil, err
	}
	out = out[len(photoshopSig):]
	if len(out) > len(value) {
		return nil, unreadable("the Photoshop data inside the EXIF", errors.New("no room to rewrite it"))
	}
	return out, nil
}

// cleanIIM overwrites the location in IPTC-IIM datasets with spaces, in place, and
// rewrites their dates if exifTime isn't nil.
func cleanIIM(data []byte, exifTime *time.Time) error {
	original := bytes.Clone(data)
	complete := eachDataset(data, func(record, number uint8, value []byte) {
		for _, ds := range noGPSLocationDatasets {
			if ds.record == record && ds.number == number {
				copy(value, bytes.Repeat([]byte{' '}, len(value)))
			}
		}
		if exifTime != nil {
			setIPTCDate(record, number, value, *exifTime)
		}
	})
	if !complete {
		copy(data, original)
		if mayHold(data, exifTime) {
			return unreadable("the IPTC data", errors.New("damaged dataset"))
		}
	}
	return nil
}

// eachDataset calls f with each IPTC-IIM dataset in data. It reports whether data
// holds nothing else, apart from zeros at the end.
func eachDataset(data []byte, f func(record, number uint8, value []byte)) bool {
	for len(data) >= 5 && data[0] == 0x1C {
		record, number := data[1], data[2]
		size := uint64(binary.BigEndian.Uint16(data[3:]))
		data = data[5:]
		if size&0x8000 != 0 { // extended: the size of the size, then the size
			n := size &^ 0x8000
			if n > 4 || n > uint64(len(data)) {
				return false
			}
			size = 0
			for _, c := range data[:n] {
				size = size<<8 | uint64(c)
			}
			data = data[n:]
		}
		if size > uint64(len(data)) {
			return false
		}
		f(record, number, data[:size])
		data = data[size:]
	}
	return len(bytes.Trim(data, "\x00")) == 0
}

// unreadable wraps ErrUnreadable, unless err already does.
func unreadable(what string, err error) error {
	if errors.Is(err, ErrUnreadable) {
		return err
	}
	return fmt.Errorf("%s %w: %w", what, ErrUnreadable, err)
}
