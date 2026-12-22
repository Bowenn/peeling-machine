// Package i18n holds Peeling Machine's translation catalogs: one JSON file
// per language with a "gui" section (the React app) and a "pages" section
// (the server-rendered pairing and token pages). English is the only source
// of truth; every other catalog records, per key, a short hash of the
// English text it was translated from ("source"), so a reworded English
// string shows up as stale.
//
// The built-in catalogs are embedded (locales/*.json) and also imported by
// the GUI at build time. Values are plain text with {name} placeholders:
// callers render them as text (React text, html/template escaping), never
// as markup.
package i18n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
)

const (
	// MaxFileSize bounds a catalog file.
	MaxFileSize = 1 << 20
	// MaxValueLen bounds each string of a value, in bytes.
	MaxValueLen = 2048
)

// Value is a catalog entry: a string, or plural forms keyed by CLDR
// category (zero one two few many other; other required).
type Value struct {
	Text   string
	Plural map[string]string
}

// MarshalJSON writes a string, or an object for a plural value (keys
// sorted), without HTML escaping: an encoder with SetEscapeHTML(false)
// then writes < > & as they are, like JSON.stringify.
func (v Value) MarshalJSON() ([]byte, error) {
	if v.Plural != nil {
		return pluralJSON(v.Plural), nil
	}
	return jsonString(v.Text), nil
}

// pluralJSON is a plural object's JSON with its keys sorted, no spaces and
// no HTML escaping.
func pluralJSON(m map[string]string) []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(jsonString(k))
		buf.WriteByte(':')
		buf.Write(jsonString(m[k]))
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// UnmarshalJSON reads a string or an object of strings.
func (v *Value) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*v = Value{Text: s}
		return nil
	case len(b) > 0 && b[0] == '{':
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("plural value: %w", err)
		}
		if m == nil {
			m = map[string]string{}
		}
		*v = Value{Plural: m}
		return nil
	}
	return errors.New("a value is a string or an object of plural forms")
}

// strings returns every string of the value.
func (v Value) strings() []string {
	if v.Plural == nil {
		return []string{v.Text}
	}
	out := make([]string, 0, len(v.Plural))
	for _, s := range v.Plural {
		out = append(out, s)
	}
	return out
}

func (v Value) clone() Value {
	if v.Plural == nil {
		return v
	}
	m := make(map[string]string, len(v.Plural))
	for k, s := range v.Plural {
		m[k] = s
	}
	return Value{Plural: m}
}

// Meta describes a catalog's language.
type Meta struct {
	Code        string `json:"code"`
	Name        string `json:"name"`         // in the language itself
	EnglishName string `json:"english_name"` // in English
	Translator  string `json:"translator"`   // "claude" for the built-in translations
}

// Catalog is one language's file.
type Catalog struct {
	Meta  Meta             `json:"meta"`
	GUI   map[string]Value `json:"gui"`
	Pages map[string]Value `json:"pages"`
	// Source maps "<section>.<key>" to Hash of the English value the
	// translation was made from. English has none.
	Source map[string]string `json:"source,omitempty"`
}

// Hash is the first 12 hex characters of the SHA-256 of an English value:
// over the string's UTF-8 bytes, or over a plural object's JSON with its
// keys sorted, no spaces and no HTML escaping (the bytes JSON.stringify
// gives for the same sorted object).
func Hash(v Value) string {
	data := []byte(v.Text)
	if v.Plural != nil {
		data = pluralJSON(v.Plural)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

func jsonString(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// Parse reads a catalog file: at most MaxFileSize, one JSON object with
// only the known top-level fields, and a meta object. Keys and values are
// checked by Validate.
func Parse(data []byte) (*Catalog, error) {
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("catalog is %d bytes, more than %d", len(data), MaxFileSize)
	}
	var raw struct {
		Meta *Meta `json:"meta"`
		Catalog
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("catalog: data after the JSON object")
	}
	if raw.Meta == nil {
		return nil, errors.New("catalog: meta missing")
	}
	c := raw.Catalog
	c.Meta = *raw.Meta
	if c.GUI == nil {
		c.GUI = map[string]Value{}
	}
	if c.Pages == nil {
		c.Pages = map[string]Value{}
	}
	return &c, nil
}
