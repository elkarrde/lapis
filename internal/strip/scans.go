// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"codeberg.org/elkarrde/exifscalpel/jpeg"
)

// jpeg.Parse stops where the image data begins. A progressive JPEG has several scans,
// and any segment can sit between them, so splitScans continues from there. It lists
// the bytes that aren't in a segment as segments too, with markers that have no length
// and so never are a segment's own.
const (
	imageData = 0xD0 // follows an SOS
	strayData = 0xD8 // follows any other segment; decoders skip it
)

// endOfImage is the EOI marker.
var endOfImage = []byte{0xFF, 0xD9}

// splitScans splits tail, what jpeg.Parse returns from the image data on, into the
// image data and the segments between its scans, and rest: the end marker with
// everything after it, such as camera previews or the video of a motion photo.
// writeJPEG puts it together again without a difference.
//
// It finds the end by walking the markers. The last FF D9 in the file can belong to a
// preview, and appended data need not begin like a JPEG. Where the walk meets something
// that can't follow image data, such as the start of another picture, decoders stop
// too, so rest begins there. If there is no such place, rest is empty.
func splitScans(tail []byte) (segs []jpeg.Segment, rest []byte) {
	kind := byte(imageData)
	from := 0 // where the data that isn't in a segment began
	flush := func(to int) {
		if to > from {
			segs = append(segs, jpeg.Segment{Marker: kind, Data: tail[from:to:to]})
		}
	}
	for i := 0; ; {
		n := bytes.IndexByte(tail[i:], 0xFF)
		if n < 0 {
			break
		}
		for i += n; i < len(tail) && tail[i] == 0xFF; i++ { // the last FF is the marker's
		}
		if i == len(tail) {
			break
		}
		start, m := i-1, tail[i]
		i++
		if m < 0xC0 || m >= 0xD0 && m <= 0xD7 {
			continue // a stuffed FF, a restart marker, or damage that decoders skip
		}
		size := 0
		if m != 0xD8 && m != 0xD9 && i+2 <= len(tail) {
			size = int(binary.BigEndian.Uint16(tail[i:]))
		}
		if size < 2 || i+size > len(tail) {
			flush(start)
			return segs, tail[start:]
		}
		flush(start)
		segs = append(segs, jpeg.Segment{Marker: m, Data: tail[i+2 : i+size : i+size]})
		i += size
		from, kind = i, strayData
		if m == 0xDA {
			kind = imageData
		}
	}
	flush(len(tail))
	return segs, nil
}

// writeJPEG returns the JPEG made of segs, which can include what splitScans returns,
// and rest.
func writeJPEG(segs []jpeg.Segment, rest []byte) ([]byte, error) {
	size := 2 + len(rest)
	for _, s := range segs {
		size += 4 + len(s.Data)
	}
	out := append(make([]byte, 0, size), 0xFF, 0xD8)
	for _, s := range segs {
		if s.Marker != imageData && s.Marker != strayData {
			if len(s.Data) > jpeg.MaxSegmentData {
				return nil, fmt.Errorf("segment 0x%02X is too long: %d bytes", s.Marker, len(s.Data))
			}
			out = append(out, 0xFF, s.Marker)
			out = binary.BigEndian.AppendUint16(out, uint16(len(s.Data)+2))
		}
		out = append(out, s.Data...)
	}
	return append(out, rest...), nil
}
