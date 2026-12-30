// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"encoding/binary"
)

// cutTail returns tail, what jpeg.Parse returns from the image data on, without
// anything after the end of the image: camera previews, the video of a motion photo,
// and whatever else was appended.
//
// It finds the end by walking the markers. The last FF D9 in the file can belong to a
// preview, and appended data need not begin like a JPEG. Where the walk meets something
// that can't follow image data, such as the start of another picture, decoders stop
// too, so the image ends there and gets the end marker it lacks. Without any marker, all
// of tail counts as image data.
func cutTail(tail []byte) []byte {
	for i := 0; ; {
		n := bytes.IndexByte(tail[i:], 0xFF)
		if n < 0 {
			return tail
		}
		start := i + n
		for i = start; i < len(tail) && tail[i] == 0xFF; i++ {
		}
		if i == len(tail) {
			return tail
		}
		m := tail[i]
		i++
		switch {
		case m == 0xD9:
			return tail[:i]
		case m < 0xC0, m >= 0xD0 && m <= 0xD7:
			continue // a stuffed FF, a restart marker, or damage that decoders skip
		}
		// Another scan, or a segment before it. 0xD8 has no length, and can't be here.
		if m != 0xD8 && i+2 <= len(tail) {
			if size := int(binary.BigEndian.Uint16(tail[i:])); size >= 2 && i+size <= len(tail) {
				i += size
				continue
			}
		}
		return append(bytes.Clone(tail[:start]), 0xFF, 0xD9)
	}
}
