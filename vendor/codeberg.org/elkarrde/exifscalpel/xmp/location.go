// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package xmp

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

// locationFields lists the XMP fields (by their usual prefix) that CleanLocation
// blanks, besides those isLocation recognises by name alone. The Iptc4xmpExt ones
// are the leaves of the Iptc4xmpExt:LocationCreated / LocationShown structures: as
// values are blanked and no element is deleted, a field matches the same at the top
// level and inside a structure, and the containers stay well-formed.
var locationFields = map[string]bool{
	"photoshop:City":             true,
	"photoshop:State":            true,
	"photoshop:Country":          true,
	"Iptc4xmpCore:Location":      true,
	"Iptc4xmpCore:CountryCode":   true,
	"Iptc4xmpExt:City":           true,
	"Iptc4xmpExt:ProvinceState":  true,
	"Iptc4xmpExt:CountryName":    true,
	"Iptc4xmpExt:CountryCode":    true,
	"Iptc4xmpExt:Sublocation":    true,
	"Iptc4xmpExt:WorldRegion":    true,
	"Iptc4xmpExt:LocationName":   true,
	"Iptc4xmpExt:LocationId":     true,
	"drone-dji:AbsoluteAltitude": true,
	"mediapro:Location":          true, // iView MediaPro
	"xmpDM:shotLocation":         true,
	"cell:mcc":                   true, // cell tower, from Sony Ericsson phones
	"cell:mnc":                   true,
	"cell:lac":                   true,
	"cell:cellid":                true,
	"cell:cgi":                   true,
}

// isLocation reports whether the field name (prefix:local) carries location data.
// GPS fields and coordinates count under any prefix: besides exif:GPS*, drones
// write their own, such as drone-dji:GpsLatitude. GPSVersionID says nothing about
// the place, and many files have it without a position.
func isLocation(name string) bool {
	local := name[strings.IndexByte(name, ':')+1:]
	if len(local) >= 3 && strings.EqualFold(local[:3], "GPS") {
		return local != "GPSVersionID"
	}
	return local == "Latitude" || local == "Longitude" || locationFields[name]
}

var (
	// These find where a prefixed attribute's value or element's name starts, no
	// more: a value can be megabytes long, too much to run a pattern over.
	xmpAttr = regexp.MustCompile(`:[\w.-]+(\s*=\s*)["']`)
	xmpElem = regexp.MustCompile(`<[\w.-]+:[\w.-]+`)
)

// blankLocationAttrs empties the attributes that carry location data.
func blankLocationAttrs(xml []byte) []byte {
	var out []byte
	for {
		m := xmpAttr.FindSubmatchIndex(xml)
		if m == nil {
			return append(out, xml...)
		}
		start, value := m[0], m[1]
		for start > 0 && isNameByte(xml[start-1]) {
			start--
		}
		// A value has no "<" in it. Without that check, a quote in some text could
		// pair up with the one that starts the next attribute's value, and hide it.
		end := bytes.IndexAny(xml[value:], string(xml[value-1])+"<")
		if end < 0 {
			end = len(xml) - value
		}
		end += value
		out = append(out, xml[:value]...)
		if isLocation(string(xml[start:m[2]])) {
			xml = xml[end:]
		} else if end < len(xml) && xml[end] != '<' {
			out = append(out, xml[value:end]...)
			xml = xml[end:]
		} else {
			xml = xml[value:]
			continue
		}
		if len(xml) > 0 && xml[0] != '<' { // the closing quote
			out = append(out, xml[0])
			xml = xml[1:]
		}
	}
}

func isNameByte(c byte) bool {
	return c == '_' || c == '-' || c == '.' ||
		c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// blankLocationElements empties the elements that carry location data: everything
// between the tags goes, so also the items of an array or a language alternative.
// An element that isn't closed loses its text up to the next tag.
func blankLocationElements(xml []byte) []byte {
	var out []byte
	unclosed := make(map[string]bool) // no end tag in the rest of xml
	for {
		m := xmpElem.FindIndex(xml)
		if m == nil {
			return append(out, xml...)
		}
		name, content := string(xml[m[0]+1:m[1]]), m[1]
		if isLocation(name) {
			content += tagEnd(xml[m[1]:])
		}
		out = append(out, xml[:content]...)
		selfClosing := xml[content-1] == '>' && xml[content-2] == '/'
		xml = xml[content:]
		if selfClosing || !isLocation(name) {
			continue
		}
		end := -1
		if !unclosed[name] {
			end = bytes.Index(xml, []byte("</"+name))
			unclosed[name] = end < 0
		}
		if end < 0 || bytes.Contains(xml[:end], []byte("<"+name)) {
			if end = bytes.IndexByte(xml, '<'); end < 0 {
				end = len(xml)
			}
		}
		xml = xml[end:]
	}
}

// tagEnd returns the length of the rest of a tag, up to and including its ">".
func tagEnd(xml []byte) int {
	var quote byte
	for i, c := range xml {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i + 1
		}
	}
	return len(xml)
}

// CleanLocation blanks the value of every location and GPS field in a raw XMP
// APP1 payload, preserving the payload's byte length via xpacket whitespace
// padding (the same length-preserving technique as Clean). It is a distinct,
// opt-in entry point: the default Clean targets only Adobe-signature fields and
// is consumed by tidy-exif, so folding location handling into it would silently
// change that behavior.
//
// Both attribute form (name="value") and element form (<name>value</name>) are
// blanked, at every nesting depth, so location data inside the structured
// Iptc4xmpExt:LocationCreated / LocationShown containers is emptied along with
// the flat fields, arrays and language alternatives included. The empty containers
// are left in place; they carry no data.
//
// GPS fields are found under any prefix, the others by the prefix that software
// normally uses. Place names in free text (captions, keywords) are not touched.
//
// If the payload holds no location data (nothing changes), CleanLocation returns
// the original payload unchanged with changed == false.
func CleanLocation(payload []byte) (out []byte, changed bool, err error) {
	if !bytes.HasPrefix(payload, xmpSig) {
		return nil, false, fmt.Errorf("xmp: not an XMP segment")
	}

	xmlPart := append([]byte(nil), payload[len(xmpSig):]...)
	cleaned := blankLocationElements(blankLocationAttrs(xmlPart))
	if bytes.Equal(cleaned, xmlPart) {
		return payload, false, nil
	}

	patched := append(append([]byte(nil), xmpSig...), cleaned...)
	out, err = adjustPadding(patched, len(payload))
	if err != nil {
		return nil, false, err
	}
	return out, !bytes.Equal(out, payload), nil // equal if only padding was removed
}
