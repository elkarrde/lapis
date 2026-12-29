// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package xmp

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	nsX   = "adobe:ns:meta/"
	nsXML = "http://www.w3.org/XML/1998/namespace"

	// maxDepth bounds element nesting. Real packets stay below about ten levels.
	maxDepth = 200
)

// Kind says what form a Node's value takes.
type Kind int

const (
	Simple Kind = iota // text, in Node.Value
	Struct             // named fields, in Node.Children
	Bag                // unordered array: items in Node.Children
	Seq                // ordered array: items in Node.Children
	Alt                // alternatives, usually one per language: items in Node.Children
)

func (k Kind) String() string {
	switch k {
	case Simple:
		return "simple"
	case Struct:
		return "struct"
	case Bag:
		return "bag"
	case Seq:
		return "seq"
	case Alt:
		return "alt"
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// Node is one XMP property, structure field or array item, as ReadAll returns it.
type Node struct {
	// Property identifies the property or field. It is empty for an array item.
	Property
	// Prefix is the namespace prefix the packet uses ("dc"), for display only: the
	// stable identifier is Property.Namespace.
	Prefix string
	Kind   Kind
	// Value is the text of a Simple node, exactly as stored (entities decoded, no
	// trimming). It is empty for the other kinds.
	Value string
	// Lang is the xml:lang qualifier, e.g. "x-default" on the items of dc:title.
	Lang string
	// Qualifiers holds any other qualifiers of the value. They are rare.
	Qualifiers []Node
	// Children holds the fields of a Struct, or the items of a Bag, Seq or Alt.
	Children []Node
}

// Packet is the content of an XMP packet.
type Packet struct {
	Toolkit    string // x:xmptk, the library that wrote the packet; "" if not given
	Properties []Node // every top-level property, in file order
}

// ReadAll returns every property in an XMP packet, including arrays and nested
// structures, in file order. Properties are reported as they are stored: a property
// that occurs twice is listed twice, and an empty one is listed with an empty value.
// To look up a few simple properties by name, use ReadProperties.
//
// data is either an XMP APP1 payload (as jpeg.Segment.Data holds it, beginning with
// the Adobe xap signature) or a bare UTF-8 packet, as found in TIFF tag 0x02BC and in
// .xmp sidecars. Extended XMP is not followed; a reassembled extended packet can be
// passed on its own.
//
// Unlike ReadProperties, ReadAll reports damage. If the packet is malformed or cut
// short it returns an error together with everything it could still read, and the last
// property listed may then be incomplete. Text where RDF allows none is reported the
// same way, since it has no place in the result. The returned Packet is never nil.
func ReadAll(data []byte) (*Packet, error) {
	data = bytes.TrimPrefix(data, xmpSig)
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))

	root, toolkit, err := readRDF(data, true)
	if err != nil {
		// Read again leniently to get past what can be repaired, such as a wrong
		// end tag, but keep the first error: the packet is still damaged.
		root, toolkit, _ = readRDF(data, false)
	}

	p := &Packet{Toolkit: toolkit}
	if root != nil {
		for _, d := range root.children {
			p.Properties = append(p.Properties, d.fields()...)
		}
		if name, text, found := root.strayText(); found && err == nil {
			err = fmt.Errorf("stray text %.40q in element %s", text, name)
		}
	}
	if err != nil {
		return p, fmt.Errorf("xmp: %w", err)
	}
	return p, nil
}

// element is a plain XML element. Attribute and element names carry namespace URIs.
type element struct {
	name     xml.Name
	prefix   string
	attrs    []attr
	children []*element
	text     strings.Builder
}

// strayText finds the first text that stands beside child elements, where node and
// fields don't look for a value.
func (e *element) strayText() (name, text string, found bool) {
	if len(e.children) == 0 {
		return "", "", false
	}
	if t := strings.TrimSpace(e.text.String()); t != "" {
		return e.name.Local, t, true
	}
	for _, c := range e.children {
		if name, text, found = c.strayText(); found {
			return name, text, true
		}
	}
	return "", "", false
}

type attr struct {
	name   xml.Name
	prefix string
	value  string
}

// readRDF reads the first rdf:RDF element into a tree. It stops at its end tag, so
// padding and stray bytes after it don't matter. On an error it returns the tree read
// so far, or nil if it never reached rdf:RDF.
func readRDF(data []byte, strict bool) (root *element, toolkit string, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = strict

	// The decoder resolves prefixes to URIs and drops them, so remember which prefix
	// was last declared for each URI.
	prefixes := map[string]string{nsXML: "xml"}
	var open []*element

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return root, toolkit, errors.New("no rdf:RDF element")
		}
		if err != nil {
			return root, toolkit, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" {
					prefixes[a.Value] = a.Name.Local
				}
			}
			if root == nil && !(t.Name.Space == nsRDF && t.Name.Local == "RDF") {
				if t.Name.Space == nsX {
					for _, a := range t.Attr {
						if a.Name.Space == nsX && a.Name.Local == "xmptk" {
							toolkit = a.Value
						}
					}
				}
				continue
			}
			if len(open) >= maxDepth {
				return root, toolkit, fmt.Errorf("elements nested more than %d deep", maxDepth)
			}
			e := &element{name: t.Name, prefix: prefixes[t.Name.Space]}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" {
					continue
				}
				e.attrs = append(e.attrs, attr{a.Name, prefixes[a.Name.Space], a.Value})
			}
			if root == nil {
				root = e
			} else {
				parent := open[len(open)-1]
				parent.children = append(parent.children, e)
			}
			open = append(open, e)

		case xml.EndElement:
			if len(open) == 0 {
				continue
			}
			open = open[:len(open)-1]
			if len(open) == 0 {
				return root, toolkit, nil
			}

		case xml.CharData:
			if len(open) > 0 {
				open[len(open)-1].text.Write(t)
			}
		}
	}
}

// isRDF reports whether n is the RDF syntax name local. Some writers leave the prefix
// off RDF attributes (about="", resource="…"), which RDF once allowed.
func isRDF(n xml.Name, local string) bool {
	return n.Local == local && (n.Space == nsRDF || n.Space == "")
}

// fields returns the properties of a node element such as rdf:Description: those
// written as attributes, then those written as child elements.
func (e *element) fields() []Node {
	out := e.attrNodes()
	for _, c := range e.children {
		out = append(out, c.node())
	}
	return out
}

// attrNodes returns the properties written as attributes of e.
func (e *element) attrNodes() []Node {
	var out []Node
	for _, a := range e.attrs {
		if n, ok := a.node(); ok {
			out = append(out, n)
		}
	}
	return out
}

// node returns the property an attribute stands for. RDF syntax (rdf:about,
// rdf:parseType, …) and xml:lang are not properties, but rdf:value is kept. So is an
// attribute without a namespace: XMP allows none, but it is there.
func (a attr) node() (Node, bool) {
	switch a.name.Space {
	case nsXML:
		return Node{}, false
	case nsRDF:
		if a.name.Local != "value" {
			return Node{}, false
		}
	case "":
		switch a.name.Local {
		case "about", "ID", "nodeID", "datatype", "parseType", "resource":
			return Node{}, false
		}
	}
	return Node{Property: Property{a.name.Space, a.name.Local}, Prefix: a.prefix, Value: a.value}, true
}

// node converts a property element, or an rdf:li, to a Node.
func (e *element) node() Node {
	n := Node{Property: Property{e.name.Space, e.name.Local}, Prefix: e.prefix}
	if e.name.Space == nsRDF && e.name.Local == "li" {
		n.Property, n.Prefix = Property{}, ""
	}

	resource, hasResource, isStruct := "", false, false
	for _, a := range e.attrs {
		switch {
		case a.name.Space == nsXML && a.name.Local == "lang":
			n.Lang = a.value
		case isRDF(a.name, "resource"):
			resource, hasResource = a.value, true
		case isRDF(a.name, "parseType") && a.value == "Resource":
			isStruct = true
		}
	}

	// The value wrapped in one RDF element: an array or an rdf:Description. RDF allows
	// no other attributes on the outer element then; if there are any, list them as
	// qualifiers rather than hide them.
	if len(e.children) == 1 && e.children[0].name.Space == nsRDF && !isStruct {
		c := e.children[0]
		switch c.name.Local {
		case "Bag", "Seq", "Alt":
			n.Kind = map[string]Kind{"Bag": Bag, "Seq": Seq, "Alt": Alt}[c.name.Local]
			for _, item := range c.children {
				n.Children = append(n.Children, item.node())
			}
			n.Qualifiers = e.attrNodes()
			return n
		case "Description":
			for _, a := range c.attrs {
				if a.name.Space == nsXML && a.name.Local == "lang" && n.Lang == "" {
					n.Lang = a.value
				}
			}
			n.setFields(c.fields())
			n.Qualifiers = append(n.Qualifiers, e.attrNodes()...)
			return n
		}
	}

	fields := e.fields()
	switch {
	case hasResource:
		// <p rdf:resource="uri"/>: the URI is the value, other attributes qualify it.
		n.Value, n.Qualifiers = resource, fields
	case !isStruct && len(e.children) == 0 && strings.TrimSpace(e.text.String()) != "":
		// Text; RDF allows no other attributes here, so they are qualifiers too.
		n.Value, n.Qualifiers = e.text.String(), fields
	case isStruct || len(fields) > 0:
		n.setFields(fields)
	default:
		n.Value = e.text.String()
	}
	return n
}

// setFields makes n a structure with the given fields. If one of them is rdf:value, n
// is that value instead and the other fields are its qualifiers.
func (n *Node) setFields(fields []Node) {
	for i, f := range fields {
		if f.Namespace == nsRDF && f.Name == "value" {
			n.Kind, n.Value, n.Children = f.Kind, f.Value, f.Children
			n.Qualifiers = append(append([]Node{}, fields[:i]...), fields[i+1:]...)
			return
		}
	}
	n.Kind, n.Children = Struct, fields
}
