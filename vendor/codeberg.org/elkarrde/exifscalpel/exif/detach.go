// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package exif

import (
	"encoding/binary"
	"fmt"
)

// ---- Detach mode: remove a sub-IFD without moving anything else ----

// DetachIFD removes the GPS or the Exif sub-IFD from an EXIF APP1 payload and
// returns the new payload, which has the same length: no value, IFD or
// MakerNote moves, so every offset into the TIFF block stays valid.
//
// It is the way to remove GPS data from a camera file. RemoveIFD followed by
// Build re-lays the block, which corrupts a MakerNote that holds TIFF-relative
// offsets (Sony, Minolta and others) and drops IFD1. DetachIFD instead zeroes
// the sub-IFD's entries and the values they point at, and takes the pointer
// entry out of IFD0: the entries after it and the next-IFD link move up 12
// bytes, and the 12 bytes that frees are zeroed.
//
// Only that IFD and its values are wiped. Structures nested in it (the
// Interoperability IFD, or whatever a MakerNote points at) are not followed,
// nor are copies elsewhere: a GPS IFD that an earlier AppendSet replaced,
// MakerNotes, XMP, IPTC, embedded previews.
//
// It returns ErrIFDAbsent (wrapped) when there is no such sub-IFD. It refuses,
// rather than wipe too much or too little, when IFD0 points at the sub-IFD
// twice, when an entry has an unknown type or a value outside the payload, and
// when the bytes to wipe are also used by the TIFF header or another IFD. The
// input slice is never modified. IFD0 itself cannot be detached.
func DetachIFD(payload []byte, id IFDID) ([]byte, error) {
	bo, ifd0Abs, ok := tiffIFD0(payload)
	if !ok {
		return nil, fmt.Errorf("not parseable EXIF")
	}
	if id == IFD0 {
		return nil, fmt.Errorf("IFD0 cannot be detached")
	}
	ifdAbs, ptrAbs, err := locateIFD(payload, bo, ifd0Abs, id)
	if err != nil {
		return nil, err
	}
	ptrTag := bo.Uint16(payload[ptrAbs-8:])
	n := int(bo.Uint16(payload[ifd0Abs:]))
	tableEnd := ifd0Abs + 2 + 12*n + 4 // including the next-IFD link
	if tableEnd > len(payload) {
		return nil, fmt.Errorf("IFD0 runs past end of payload")
	}
	for e := ptrAbs + 4; e < tableEnd-4; e += 12 {
		if bo.Uint16(payload[e:]) == ptrTag {
			return nil, fmt.Errorf("IFD0 has more than one pointer 0x%04X", ptrTag)
		}
	}

	wipe, err := ifdSpans(payload, bo, ifdAbs, true)
	if err != nil {
		return nil, fmt.Errorf("IFD %d: %w", id, err)
	}
	for _, used := range usedSpans(payload, bo, ifd0Abs, ptrTag) {
		for _, w := range wipe {
			if w.start < used.end && used.start < w.end {
				return nil, fmt.Errorf("IFD %d shares bytes %d..%d with other EXIF data",
					id, max(w.start, used.start), min(w.end, used.end)-1)
			}
		}
	}

	out := make([]byte, len(payload))
	copy(out, payload)
	for _, w := range wipe {
		clear(out[w.start:w.end])
	}
	entry := ptrAbs - 8
	copy(out[entry:], out[entry+12:tableEnd])
	clear(out[tableEnd-12 : tableEnd])
	putU16(out[ifd0Abs:], bo, uint16(n-1))
	return out, nil
}

// span is a byte range [start,end) within a payload.
type span struct{ start, end int }

// ifdSpans returns the bytes the IFD at ifdAbs occupies: its count and entries
// (not the next-IFD link, which some writers omit from sub-IFDs), then each
// external value. An entry whose value can't be located is an error when
// strict, and skipped otherwise.
func ifdSpans(payload []byte, bo binary.ByteOrder, ifdAbs int, strict bool) ([]span, error) {
	end := ifdAbs + 2 + 12*int(bo.Uint16(payload[ifdAbs:]))
	if end > len(payload) {
		if strict {
			return nil, fmt.Errorf("entries run past end of payload")
		}
		end = len(payload)
	}
	spans := []span{{ifdAbs, end}}
	for e := ifdAbs + 2; e+12 <= end; e += 12 {
		sz := uint64(typeSize(bo.Uint16(payload[e+2:])))
		if sz == 0 {
			if strict {
				return nil, fmt.Errorf("tag 0x%04X has unknown type %d", bo.Uint16(payload[e:]), bo.Uint16(payload[e+2:]))
			}
			continue
		}
		length := sz * uint64(bo.Uint32(payload[e+4:]))
		if length <= 4 {
			continue // inline
		}
		start := uint64(len(exifSig)) + uint64(bo.Uint32(payload[e+8:]))
		if start+length > uint64(len(payload)) {
			if strict {
				return nil, fmt.Errorf("tag 0x%04X value out of range", bo.Uint16(payload[e:]))
			}
			continue
		}
		spans = append(spans, span{int(start), int(start + length)})
	}
	return spans, nil
}

// usedSpans returns the bytes in use by everything this package can see apart
// from the sub-IFD that skip points at: the TIFF header, IFD0, the other
// sub-IFD with its Interoperability IFD, and IFD1 with its thumbnail.
func usedSpans(payload []byte, bo binary.ByteOrder, ifd0Abs int, skip uint16) []span {
	tiff := len(exifSig)
	used := []span{{tiff, tiff + 8}}
	// add records an IFD and returns its entries' offsets by tag.
	add := func(ifdAbs int) map[uint16]int {
		if ifdAbs < tiff || ifdAbs+2 > len(payload) {
			return nil
		}
		spans, _ := ifdSpans(payload, bo, ifdAbs, false)
		used = append(used, spans...)
		at := make(map[uint16]int)
		for e := spans[0].start + 2; e+12 <= spans[0].end; e += 12 {
			at[bo.Uint16(payload[e:])] = e
		}
		return at
	}
	// long reads an entry's inline LONG as a payload offset.
	long := func(e int) int { return tiff + int(bo.Uint32(payload[e+8:])) }

	ifd0 := add(ifd0Abs)
	link := ifd0Abs + 2 + 12*int(bo.Uint16(payload[ifd0Abs:]))
	used = append(used, span{link, link + 4})
	for _, tag := range []uint16{ExifIFDPointer, GPSIFDPointer} {
		if e, ok := ifd0[tag]; ok && tag != skip {
			sub := add(long(e))
			if e, ok := sub[InteropIFDPointer]; ok {
				add(long(e))
			}
		}
	}
	if next := bo.Uint32(payload[link:]); next != 0 {
		ifd1 := add(tiff + int(next))
		off, okOff := ifd1[0x0201]  // JPEGInterchangeFormat
		size, okLen := ifd1[0x0202] // JPEGInterchangeFormatLength
		if okOff && okLen {
			used = append(used, span{long(off), long(off) + int(bo.Uint32(payload[size+8:]))})
		}
	}
	return used
}
