// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"time"

	"codeberg.org/elkarrde/exifscalpel/jpeg"
)

// XMP too big for one segment continues in extended XMP: APP1 segments that each
// hold a chunk of one more XML document. After the signature come the document's
// GUID (its MD5 in hex, which the main XMP repeats in xmpNote:HasExtendedXMP), its
// full size, and the chunk's offset in it.
const (
	xmpSig            = "http://ns.adobe.com/xap/1.0/\x00"
	extendedXMPSig    = "http://ns.adobe.com/xmp/extension/\x00"
	extendedXMPSizeAt = len(extendedXMPSig) + 2*md5.Size
	extendedXMPHeader = extendedXMPSizeAt + 4 + 4
)

func isExtendedXMP(s jpeg.Segment) bool {
	return s.Marker == 0xE1 && bytes.HasPrefix(s.Data, []byte(extendedXMPSig))
}

func extendedGUID(xml []byte) string {
	return fmt.Sprintf("%X", md5.Sum(xml))
}

// cleanExtendedXMP does what cleanXMP does for the extended XMP among segs, and
// updates the GUIDs to match. No segment changes length. It returns ErrUnreadable
// when a document isn't complete.
func cleanExtendedXMP(segs []jpeg.Segment, exifTime *time.Time) error {
	docs := make(map[string][]int) // GUID → indexes into segs
	for i, s := range segs {
		if !isExtendedXMP(s) {
			continue
		}
		if len(s.Data) < extendedXMPHeader {
			return fmt.Errorf("the extended XMP %w: segment too short", ErrUnreadable)
		}
		guid := string(s.Data[len(extendedXMPSig):extendedXMPSizeAt])
		docs[guid] = append(docs[guid], i)
	}
	for guid, chunks := range docs {
		if err := cleanExtendedDoc(segs, guid, chunks, exifTime); err != nil {
			return err
		}
	}
	return nil
}

func cleanExtendedDoc(segs []jpeg.Segment, guid string, chunks []int, exifTime *time.Time) error {
	size := func(i int) uint32 { return binary.BigEndian.Uint32(segs[i].Data[extendedXMPSizeAt:]) }
	offset := func(i int) uint32 { return binary.BigEndian.Uint32(segs[i].Data[extendedXMPSizeAt+4:]) }
	sort.Slice(chunks, func(a, b int) bool { return offset(chunks[a]) < offset(chunks[b]) })

	var doc []byte
	for _, i := range chunks {
		if size(i) != size(chunks[0]) || uint64(offset(i)) != uint64(len(doc)) {
			return fmt.Errorf("the extended XMP %w: %w", ErrUnreadable, errIncomplete)
		}
		doc = append(doc, segs[i].Data[extendedXMPHeader:]...)
	}
	if uint64(len(doc)) != uint64(size(chunks[0])) {
		return fmt.Errorf("the extended XMP %w: %w", ErrUnreadable, errIncomplete)
	}

	xml, changed, err := cleanXMP(doc, exifTime)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	newGUID := extendedGUID(xml)
	for _, i := range chunks {
		data := bytes.Clone(segs[i].Data)
		copy(data[len(extendedXMPSig):], newGUID)
		copy(data[extendedXMPHeader:], xml[offset(i):])
		segs[i].Data = data
	}
	for i, s := range segs {
		if holdsXMP(s) {
			segs[i].Data = bytes.ReplaceAll(s.Data, []byte(guid), []byte(newGUID))
		}
	}
	return nil
}

var errIncomplete = errors.New("its parts are incomplete or don't fit together")
