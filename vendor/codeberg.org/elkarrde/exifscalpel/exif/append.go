// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package exif

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// ---- Append mode: add or replace entries without moving any existing byte ----

// InteropIFDPointer is the Exif sub-IFD tag pointing at the Interoperability IFD.
const InteropIFDPointer uint16 = 0xA005

// ErrIFDAbsent is returned by AppendSet, DetachIFD and ValueRange when the
// payload has no IFD of the requested kind.
var ErrIFDAbsent = errors.New("IFD not present")

// AppendSet adds or replaces entries in one IFD of an EXIF APP1 payload and
// returns the new payload, leaving every byte of the input where it was.
//
// It is the editing mode for files whose metadata holds offsets this package
// cannot see. A MakerNote is the common case: Minolta, Sony and many others
// point inside the TIFF block by offsets relative to the TIFF header, so a
// rebuild (Build) that re-lays the block corrupts them, and Build also drops
// IFD1. AppendSet instead copies the IFD's existing 12-byte entries verbatim —
// their value offsets stay valid because nothing they point at has moved —
// merges in the given entries (sorted by tag, as TIFF requires), writes the
// result and its new external values word-aligned after the end of the
// payload, and repoints the one pointer to that IFD: the TIFF header for IFD0,
// the IFD0 entry for ExifIFD or GPSIFD. The old IFD, and the old value of a
// replaced entry, stay behind as unreferenced bytes.
//
// So the output is the input, unchanged except for that 4-byte pointer, with
// the new IFD appended. It grows by the IFD (2 + 12·n + 4 bytes) plus the new
// external values plus up to 1 alignment byte per item. The caller enforces
// the container's limit: an APP1 segment holds at most 65533 payload bytes,
// and jpeg.Write refuses a larger one.
//
// Each entry's Value must hold exactly Count values of its Type. Entries that
// would point at other structures (the ExifIFD, GPS and Interop pointers) are
// refused, as are duplicate tags and unknown types. It returns ErrIFDAbsent
// (wrapped) when the requested sub-IFD does not exist; creating one would need
// a new pointer entry in IFD0, which a caller can do with a first AppendSet on
// IFD0 only once it knows the sub-IFD's offset, so it is not done here. The
// input slice is never modified.
func AppendSet(payload []byte, id IFDID, entries []Entry) ([]byte, error) {
	bo, ifd0Abs, ok := tiffIFD0(payload)
	if !ok {
		return nil, fmt.Errorf("not parseable EXIF")
	}
	const tiff = 6 // len(exifSig): TIFF offsets are relative to payload[6]

	ifdAbs, ptrAbs, err := locateIFD(payload, bo, ifd0Abs, id)
	if err != nil {
		return nil, err
	}
	n := int(bo.Uint16(payload[ifdAbs:]))
	nextAbs := ifdAbs + 2 + 12*n
	if nextAbs+4 > len(payload) {
		return nil, fmt.Errorf("IFD runs past end of payload")
	}

	// The new entries, validated and keyed by tag.
	type record struct {
		raw   [12]byte // tag, type, count, value-or-offset, as in the file
		value []byte   // external value to append (nil when inline or copied)
	}
	adds := make(map[uint16]record, len(entries))
	for _, e := range entries {
		switch e.Tag {
		case ExifIFDPointer, GPSIFDPointer, InteropIFDPointer:
			return nil, fmt.Errorf("tag 0x%04X points at another IFD; AppendSet will not set it", e.Tag)
		}
		if _, dup := adds[e.Tag]; dup {
			return nil, fmt.Errorf("tag 0x%04X given twice", e.Tag)
		}
		sz := typeSize(e.Type)
		if sz == 0 {
			return nil, fmt.Errorf("tag 0x%04X has unknown type %d", e.Tag, e.Type)
		}
		if uint64(len(e.Value)) != uint64(e.Count)*uint64(sz) {
			return nil, fmt.Errorf("tag 0x%04X: %d value bytes for %d × %d-byte type %d",
				e.Tag, len(e.Value), e.Count, sz, e.Type)
		}
		var r record
		bo.PutUint16(r.raw[0:], e.Tag)
		bo.PutUint16(r.raw[2:], e.Type)
		bo.PutUint32(r.raw[4:], e.Count)
		if len(e.Value) <= 4 {
			copy(r.raw[8:], e.Value)
		} else {
			r.value = e.Value
		}
		adds[e.Tag] = r
	}

	// Existing entries verbatim, minus the replaced ones, plus the new ones.
	merged := make([]record, 0, n+len(adds))
	for i := 0; i < n; i++ {
		var r record
		copy(r.raw[:], payload[ifdAbs+2+12*i:])
		if _, replaced := adds[bo.Uint16(r.raw[0:])]; replaced {
			continue
		}
		merged = append(merged, r)
	}
	for _, r := range adds {
		merged = append(merged, r)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return bo.Uint16(merged[i].raw[0:]) < bo.Uint16(merged[j].raw[0:])
	})

	// Lay out: [pad to even] IFD [values, each word-aligned].
	out := make([]byte, len(payload), len(payload)+1+2+12*len(merged)+4+64)
	copy(out, payload)
	if (len(out)-tiff)%2 == 1 {
		out = append(out, 0)
	}
	newIFD := len(out) - tiff
	valueAt := newIFD + 2 + 12*len(merged) + 4
	for i := range merged {
		if merged[i].value == nil {
			continue
		}
		bo.PutUint32(merged[i].raw[8:], uint32(valueAt))
		valueAt += len(merged[i].value) + len(merged[i].value)%2
	}
	if uint64(valueAt) > 0xFFFFFFFF {
		return nil, fmt.Errorf("TIFF block would exceed 4 GiB")
	}

	out = appendU16(out, bo, uint16(len(merged)))
	for _, r := range merged {
		out = append(out, r.raw[:]...)
	}
	out = append(out, payload[nextAbs:nextAbs+4]...) // the IFD's next-IFD link, unchanged
	for _, r := range merged {
		if r.value == nil {
			continue
		}
		out = append(out, r.value...)
		if len(r.value)%2 == 1 {
			out = append(out, 0)
		}
	}
	putU32(out[ptrAbs:], bo, uint32(newIFD))
	return out, nil
}

// locateIFD returns the payload offsets of IFD id and of the 4 bytes pointing
// at it (the TIFF header's IFD0 offset, or the IFD0 pointer entry's value).
func locateIFD(payload []byte, bo binary.ByteOrder, ifd0Abs int, id IFDID) (ifdAbs, ptrAbs int, err error) {
	const tiff = 6
	switch id {
	case IFD0:
		ifdAbs, ptrAbs = ifd0Abs, tiff+4
	case ExifIFD, GPSIFD:
		want := ExifIFDPointer
		if id == GPSIFD {
			want = GPSIFDPointer
		}
		ptrAbs = -1
		n := int(bo.Uint16(payload[ifd0Abs:]))
		for i := 0; i < n; i++ {
			e := ifd0Abs + 2 + 12*i
			if e+12 > len(payload) {
				return 0, 0, fmt.Errorf("IFD0 entry %d out of range", i)
			}
			if bo.Uint16(payload[e:]) == want {
				ptrAbs = e + 8
				ifdAbs = tiff + int(bo.Uint32(payload[ptrAbs:]))
				break
			}
		}
		if ptrAbs < 0 {
			return 0, 0, fmt.Errorf("IFD %d: %w", id, ErrIFDAbsent)
		}
	default:
		return 0, 0, fmt.Errorf("unknown IFD %d", id)
	}
	if ifdAbs < tiff || ifdAbs+2 > len(payload) {
		return 0, 0, fmt.Errorf("IFD %d offset out of range", id)
	}
	return ifdAbs, ptrAbs, nil
}
