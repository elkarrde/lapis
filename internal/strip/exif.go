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

	"codeberg.org/elkarrde/exifscalpel/exif"
)

// This file holds lapis's EXIF stripping *policy* — which tags each level keeps
// or removes. The TIFF/IFD engine lives in codeberg.org/elkarrde/exifscalpel/exif.
//
// no-camera parses into exif.Data, filters the IFDs, and lets exif.Data.Build
// reserialize (it reconciles the sub-IFD pointer entries). no-gps promises to
// keep everything but the location, so it edits in place: a rebuild moves the
// data that MakerNotes point at and drops the thumbnail.

// filterKeep returns only the entries whose tag is in keep.
func filterKeep(entries []exif.Entry, keep map[uint16]bool) []exif.Entry {
	out := entries[:0:0]
	for _, e := range entries {
		if keep[e.Tag] {
			out = append(out, e)
		}
	}
	return out
}

// filterRemove returns the entries whose tag is not in remove.
func filterRemove(entries []exif.Entry, remove map[uint16]bool) []exif.Entry {
	out := entries[:0:0]
	for _, e := range entries {
		if !remove[e.Tag] {
			out = append(out, e)
		}
	}
	return out
}

// EXIF DateTime tags. All are ASCII (Type 2), holding "YYYY:MM:DD HH:MM:SS\0".
const (
	tagDateTime          uint16 = 0x0132 // IFD0
	tagDateTimeOriginal  uint16 = 0x9003 // Exif sub-IFD
	tagDateTimeDigitized uint16 = 0x9004 // Exif sub-IFD
)

// exifDateTimeLayout is Go's reference time in EXIF's "YYYY:MM:DD HH:MM:SS" form.
const exifDateTimeLayout = "2006:01:02 15:04:05"

// setEXIFDateTimes rewrites the surviving EXIF DateTime fields to t. It only
// overwrites fields that are already present (those the level chose to keep) and
// never adds a timestamp the source did not carry — so it cannot reintroduce a
// field a level just stripped. The value is the standard EXIF ASCII form with a
// trailing NUL (Type 2, Count 20).
func setEXIFDateTimes(d *exif.Data, t time.Time) {
	val := append([]byte(t.Format(exifDateTimeLayout)), 0)
	overwrite := func(id exif.IFDID, tag uint16) {
		if e, ok := d.Find(id, tag); ok {
			e.Type = 2
			e.Count = uint32(len(val))
			e.Value = append([]byte(nil), val...)
		}
	}
	overwrite(exif.IFD0, tagDateTime)
	overwrite(exif.ExifIFD, tagDateTimeOriginal)
	overwrite(exif.ExifIFD, tagDateTimeDigitized)
}

// ---- Level-specific EXIF processors ----

// no-camera: keep only shooting data, nothing identifying.
var noCameraIFD0Keep = map[uint16]bool{
	0x0100: true, // ImageWidth
	0x0101: true, // ImageLength
	// ExifIFD pointer (0x8769) is reconciled by Build when the sub-IFD survives.
}

var noCameraExifSubKeep = map[uint16]bool{
	0x829A: true, // ExposureTime
	0x829D: true, // FNumber
	0x8827: true, // ISOSpeedRatings
	0x9003: true, // DateTimeOriginal
	0x9202: true, // ApertureValue
	0x9204: true, // ExposureBiasValue
	0x9205: true, // MaxApertureValue
	0x9209: true, // Flash
	0x920A: true, // FocalLength
	0xA001: true, // ColorSpace
	0xA405: true, // FocalLengthIn35mmFilm
}

func processNoCameraEXIF(data []byte, exifTime *time.Time) ([]byte, error) {
	d, err := exif.Parse(data)
	if err != nil {
		return nil, err
	}

	d.IFD0 = filterKeep(d.IFD0, noCameraIFD0Keep)
	d.ExifSub = filterKeep(d.ExifSub, noCameraExifSubKeep)
	d.GPSSub = nil // drop all GPS data

	if exifTime != nil {
		setEXIFDateTimes(d, *exifTime)
	}

	return d.Build()
}

// processNoGPSEXIF removes the GPS IFD and keeps everything else. It edits in
// place when it can, and otherwise rebuilds the block: that can damage MakerNotes
// and drops the thumbnail, but no-gps must never leave the location in.
func processNoGPSEXIF(data []byte, exifTime *time.Time) ([]byte, error) {
	data, err := cleanEmbedded(data, exifTime)
	if err != nil {
		return nil, err
	}
	if out, ok := noGPSInPlace(data, exifTime); ok {
		return out, nil
	}
	return rebuildNoGPSEXIF(data, exifTime)
}

// noGPSInPlace removes the GPS IFD without moving any other byte. ok is false
// when that isn't possible or wouldn't be enough: the GPS data overlaps other
// data, another GPS pointer remains (in IFD1, or in the thumbnail's own EXIF), or
// a date couldn't be rewritten.
func noGPSInPlace(data []byte, exifTime *time.Time) (out []byte, ok bool) {
	out, err := exif.DetachIFD(data, exif.GPSIFD)
	if errors.Is(err, exif.ErrIFDAbsent) {
		out = bytes.Clone(data)
	} else if err != nil {
		return nil, false
	}
	if hasGPSPointer(out) {
		return nil, false
	}
	if exifTime != nil && !patchEXIFDateTimes(out, *exifTime) {
		return nil, false
	}
	return out, true
}

// hasGPSPointer reports whether a GPS IFD pointer entry (tag 0x8825, type LONG
// or IFD, count 1) is anywhere in b, in either byte order. It looks at raw bytes
// rather than walking the IFDs, so it also sees places exif doesn't parse. A
// chance match only costs a rebuild.
func hasGPSPointer(b []byte) bool {
	for _, typ := range []uint16{4, 13} {
		for _, bo := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
			entry := bo.AppendUint32(bo.AppendUint16(bo.AppendUint16(nil, exif.GPSIFDPointer), typ), 1)
			if bytes.Contains(b, entry) {
				return true
			}
		}
	}
	return false
}

// patchEXIFDateTimes is setEXIFDateTimes for the in-place path: it overwrites the
// 19 date characters where they are. It finds DateTime entries by their raw bytes,
// so it also reaches the thumbnail's (IFD1), which exif doesn't parse. It reports
// false when a date may be left as it was, and the caller must then rebuild.
func patchEXIFDateTimes(payload []byte, t time.Time) bool {
	const tiff = 6 // after "Exif\0\0"; value offsets count from here
	if bytes.Contains(payload[tiff:], payload[:tiff]) {
		return false // an image inside has EXIF of its own
	}
	d, err := exif.Parse(payload)
	if err != nil {
		return false
	}
	want := []byte(t.Format(exifDateTimeLayout))
	for _, tag := range []uint16{tagDateTime, tagDateTimeOriginal, tagDateTimeDigitized} {
		for e := tiff + 8; e+12 <= len(payload); e++ {
			if d.ByteOrder.Uint16(payload[e:]) != tag || d.ByteOrder.Uint16(payload[e+2:]) != 2 {
				continue
			}
			start := tiff + int64(d.ByteOrder.Uint32(payload[e+8:]))
			end := start + int64(len(want))
			if int64(d.ByteOrder.Uint32(payload[e+4:])) < int64(len(want)) || end > int64(len(payload)) {
				continue
			}
			if v := payload[start:end]; isEXIFDate(v) {
				copy(v, want)
			}
		}
	}

	// Check the result rather than trust the search.
	if d, err = exif.Parse(payload); err != nil {
		return false
	}
	for _, f := range []struct {
		id  exif.IFDID
		tag uint16
	}{
		{exif.IFD0, tagDateTime},
		{exif.ExifIFD, tagDateTimeOriginal},
		{exif.ExifIFD, tagDateTimeDigitized},
	} {
		if e, ok := d.Find(f.id, f.tag); ok && !bytes.Equal(bytes.TrimRight(e.Value, "\x00"), want) {
			return false
		}
	}
	return true
}

// isEXIFDate reports whether v has the shape "YYYY:MM:DD HH:MM:SS". Spaces may
// stand for digits: EXIF writes an unknown date that way.
func isEXIFDate(v []byte) bool {
	for i, c := range v {
		switch i {
		case 4, 7, 13, 16:
			if c != ':' {
				return false
			}
		case 10:
			if c != ' ' {
				return false
			}
		default:
			if c != ' ' && (c < '0' || c > '9') {
				return false
			}
		}
	}
	return len(v) == len(exifDateTimeLayout)
}

// noGPSIFD0Remove lists what the rebuild drops from IFD0: the GPS pointer, and
// pointers Build cannot rewrite.
var noGPSIFD0Remove = map[uint16]bool{
	0x8825: true, // GPSIFD pointer — drops all GPS data
	0xA005: true, // Interoperability IFD — pointer cannot be safely rewritten
	0x014A: true, // SubIFDs — same
}

func rebuildNoGPSEXIF(data []byte, exifTime *time.Time) ([]byte, error) {
	d, err := exif.Parse(data)
	if err != nil {
		return nil, err
	}

	d.IFD0 = filterRemove(d.IFD0, noGPSIFD0Remove)
	d.GPSSub = nil // ensure Build does not re-add the GPS pointer
	// ExifSub is preserved as-is.

	if exifTime != nil {
		setEXIFDateTimes(d, *exifTime)
	}

	return d.Build()
}
