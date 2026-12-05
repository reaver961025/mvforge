// Package loc extracts translatable text from RPG Maker MV data files into
// CSV catalogs and injects translations back into a copy of the project
// (inspired by rpg_locale's extract/apply assistant). IDs are stable
// JSON-pointer paths per file, so catalogs survive re-extraction and can be
// merged as the game evolves.
//
// Re-serialization is byte-faithful for MV-style files: the tree keeps key
// order and number literals, and strings are encoded the way JSON.stringify
// does (raw UTF-8, no HTML escaping). Files without applied translations are
// never rewritten.
package loc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Kind classifies a JSON value.
type Kind uint8

const (
	KindString Kind = iota
	KindNumber
	KindBool
	KindNull
	KindArray
	KindObject
)

// Node is an order-preserving JSON value tree.
type Node struct {
	Kind Kind
	Str  string // KindString
	Raw  string // KindNumber/KindBool literal, "null" for KindNull
	Arr  []*Node
	Keys []string // KindObject, insertion order
	Obj  map[string]*Node
}

// Decode parses JSON preserving object key order and number literals.
func Decode(data []byte) (*Node, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := decodeValue(dec)
	if err != nil {
		return nil, fmt.Errorf("loc: json: %w", err)
	}
	return n, nil
}

func decodeValue(dec *json.Decoder) (*Node, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return decodeFromToken(dec, t)
}

func decodeFromToken(dec *json.Decoder, t json.Token) (*Node, error) {
	switch v := t.(type) {
	case json.Delim:
		switch v {
		case '{':
			n := &Node{Kind: KindObject, Obj: map[string]*Node{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("loc: clave no string: %v", kt)
				}
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := n.Obj[key]; !dup {
					n.Keys = append(n.Keys, key)
				}
				n.Obj[key] = val
			}
			if _, err := dec.Token(); err != nil { // closing '}'
				return nil, err
			}
			return n, nil
		case '[':
			n := &Node{Kind: KindArray}
			for dec.More() {
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				n.Arr = append(n.Arr, val)
			}
			if _, err := dec.Token(); err != nil { // closing ']'
				return nil, err
			}
			return n, nil
		default:
			return nil, fmt.Errorf("loc: delimitador inesperado %v", v)
		}
	case string:
		return &Node{Kind: KindString, Str: v}, nil
	case json.Number:
		return &Node{Kind: KindNumber, Raw: v.String()}, nil
	case bool:
		return &Node{Kind: KindBool, Raw: strconv.FormatBool(v)}, nil
	case nil:
		return &Node{Kind: KindNull, Raw: "null"}, nil
	default:
		return nil, fmt.Errorf("loc: token inesperado %T", t)
	}
}

// Encode serializes compactly (JSON.stringify style: raw UTF-8, no HTML
// escaping), preserving key order and number literals.
func (n *Node) Encode() ([]byte, error) {
	var buf bytes.Buffer
	if err := n.encode(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (n *Node) encode(buf *bytes.Buffer) error {
	switch n.Kind {
	case KindString:
		s, err := encodeString(n.Str)
		if err != nil {
			return err
		}
		buf.WriteString(s)
	case KindNumber, KindBool, KindNull:
		buf.WriteString(n.Raw)
	case KindArray:
		buf.WriteByte('[')
		for i, e := range n.Arr {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := e.encode(buf); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case KindObject:
		buf.WriteByte('{')
		for i, k := range n.Keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			ks, err := encodeString(k)
			if err != nil {
				return err
			}
			buf.WriteString(ks)
			buf.WriteByte(':')
			if err := n.Obj[k].encode(buf); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("loc: nodo sin valor")
	}
	return nil
}

// encodeString quotes a string the way JSON.stringify does.
func encodeString(s string) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// Lookup walks a pointer path ("/events/0/pages/1/list/2/parameters/0") and
// returns the node, or ok=false if any segment is missing.
func (n *Node) Lookup(pointer string) (*Node, bool) {
	cur := n
	for _, seg := range splitPointer(pointer) {
		switch cur.Kind {
		case KindObject:
			next, ok := cur.Obj[seg]
			if !ok {
				return nil, false
			}
			cur = next
		case KindArray:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(cur.Arr) {
				return nil, false
			}
			cur = cur.Arr[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// splitPointer turns "/a/0/b" into ["a","0","b"].
func splitPointer(p string) []string {
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}
