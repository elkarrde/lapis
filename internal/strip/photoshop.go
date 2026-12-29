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
	"time"
)

// Photoshop resources that hold a copy of other metadata.
const (
	resIPTC  = 0x0404 // IPTC-IIM datasets
	resEXIF  = 0x0422 // a TIFF block, as in APP1 but without "Exif\0\0"
	resEXIF3 = 0x0423 // "EXIF data 3" in Adobe's list; the format isn't documented
	resXMP   = 0x0424 // an XMP packet
)

// cleanPhotoshopResources removes the location from IPTC, EXIF and XMP stored as
// resources in payload, an APP13 payload that iptc.Parse accepts. Every other
// resource is copied as it is. exifTime works as in Strip.
func cleanPhotoshopResources(payload []byte, exifTime *time.Time) ([]byte, error) {
	out := []byte(photoshopSig)
	p := payload[len(photoshopSig):]
	for bytes.HasPrefix(p, []byte("8BIM")) {
		// Signature, ID, name (length byte and text, padded to even), data size.
		sizeAt := 4 + 2 + (1+int(p[6])+1)&^1
		size := int(binary.BigEndian.Uint32(p[sizeAt:]))
		header, data := p[:sizeAt], p[sizeAt+4:][:size]
		p = p[sizeAt+4+size:]
		if size%2 != 0 && len(p) > 0 {
			p = p[1:]
		}

		var err error
		switch binary.BigEndian.Uint16(header[4:]) {
		case resIPTC:
			data = bytes.Clone(data)
			err = cleanIIM(data, exifTime)
		case resEXIF, resEXIF3:
			data, err = cleanEXIFResource(data, exifTime)
		case resXMP:
			data, _, err = cleanXMP(data, exifTime)
		}
		if err != nil {
			return nil, err
		}

		out = append(out, header...)
		out = binary.BigEndian.AppendUint32(out, uint32(len(data)))
		out = append(out, data...)
		if len(data)%2 != 0 {
			out = append(out, 0)
		}
	}
	return append(out, p...), nil
}

func cleanEXIFResource(data []byte, exifTime *time.Time) ([]byte, error) {
	const sig = "Exif\x00\x00"
	out, err := processNoGPSEXIF(append([]byte(sig), data...), exifTime)
	if err != nil {
		if errors.Is(err, ErrUnreadable) || mayHold(data, exifTime) {
			return nil, unreadable("the EXIF data in the Photoshop block", err)
		}
		return data, nil
	}
	return out[len(sig):], nil
}
