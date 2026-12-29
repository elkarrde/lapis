// SPDX-License-Identifier: MPL-2.0
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package strip

import (
	"bytes"
	"regexp"
	"time"
)

// Rewriting dates in XMP and IPTC, for --time at the no-gps level (exif.go does
// EXIF's own). Only digits change, so every value keeps its length, precision,
// fraction of a second and time zone.

var (
	// xmpDate matches a value that is a date as a whole, in any property: ISO 8601
	// as XMP wants it, or EXIF's form, which some software writes.
	xmpDate = regexp.MustCompile(`["'>]\s*(\d{4}[-:]\d\d[-:]\d\d(?:[T ]\d\d:\d\d(?::\d\d)?)?)(?:\.\d+)?\s?(?:Z|[-+]\d\d:?\d\d)?\s*["'<]`)
	// xmpPartialDate matches a year, or year and month. XMP allows those, but they
	// look like any number, so only the known date properties count.
	xmpPartialDate = regexp.MustCompile(`:(?:DateCreated|CreateDate|ModifyDate|MetadataDate|DateTime|DateTimeOriginal|DateTimeDigitized)(?:\s*=\s*["']|\s*>)\s*(\d{4}(?:-\d\d)?)\s*["'<]`)

	exifDate = regexp.MustCompile(`\d{4}:\d\d:\d\d \d\d:\d\d:\d\d`)
)

const (
	allDigits  = "20060102150405"
	timeDigits = "150405"
)

// setDigits replaces the digits in v, in order, by those in digits.
func setDigits(v []byte, digits string) {
	for i := 0; i < len(v) && digits != ""; i++ {
		if v[i] >= '0' && v[i] <= '9' {
			v[i], digits = digits[0], digits[1:]
		}
	}
}

// setXMPDates rewrites the dates in XMP to t, in place.
func setXMPDates(data []byte, t time.Time) {
	for _, re := range []*regexp.Regexp{xmpDate, xmpPartialDate} {
		for _, m := range re.FindAllSubmatchIndex(data, -1) {
			setDigits(data[m[2]:m[3]], t.Format(allDigits))
		}
	}
}

// iptcDates are the IPTC-IIM datasets that hold a date, or a time of day.
var iptcDates = []struct {
	record, number uint8
	time           bool
}{
	{1, 70, false}, {1, 80, true}, // sent
	{2, 30, false}, {2, 35, true}, // release
	{2, 37, false}, {2, 38, true}, // expiration
	{2, 47, false},                // reference
	{2, 55, false}, {2, 60, true}, // created
	{2, 62, false}, {2, 63, true}, // digitized
}

// setIPTCDate rewrites value to t, in place, if the dataset holds a date or time.
func setIPTCDate(record, number uint8, value []byte, t time.Time) {
	for _, ds := range iptcDates {
		if ds.record != record || ds.number != number {
			continue
		}
		if !ds.time {
			setDigits(value, t.Format(allDigits))
			return
		}
		if zone := bytes.IndexAny(value, "+-"); zone >= 0 {
			value = value[:zone]
		}
		setDigits(value, t.Format(timeDigits))
		return
	}
}

// mayHoldDate reports whether b, data that can't be parsed, has anything like an
// IPTC, XMP or EXIF date anywhere.
func mayHoldDate(b []byte) bool {
	for _, ds := range iptcDates {
		if bytes.Contains(b, []byte{0x1C, ds.record, ds.number}) {
			return true
		}
	}
	return xmpDate.Match(b) || xmpPartialDate.Match(b) || exifDate.Match(b)
}
