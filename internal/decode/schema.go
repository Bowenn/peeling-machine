// Package decode turns the captured bytes of a raw TCP stream into frames
// and fields, following protocol descriptions from a JSON file (see
// docs/protocols.md).
//
// Decoding happens on read: the API decodes an exchange's captured messages
// when a client asks for them (?decode=1), never on the proxy path. So the
// forwarded bytes are untouched, the proxy never waits on a decoder, and an
// edited protocols file re-decodes captures made before the edit. What is
// decoded is bounded by what was captured (--body-cap, --message-cap).
//
// The package knows nothing about connections. ParseFile / Validate check a
// protocols file strictly, Manager holds the active set (hot-reloaded from a
// file, or in memory), and Decode frames an exchange's messages.
package decode

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"path"
	"slices"
	"strings"
)

// Framing types.
const (
	FramingFixed     = "fixed"           // every frame is Length bytes
	FramingLength    = "length-prefixed" // a length field in a header says how long the frame is
	FramingDelimiter = "delimiter"       // frames end with a delimiter
)

// Field types.
const (
	TypeUint8  = "uint8"
	TypeUint16 = "uint16"
	TypeUint32 = "uint32"
	TypeUint64 = "uint64"
	TypeBytes  = "bytes"
	TypeString = "string"
	TypeJSON   = "json"
)

// Byte orders.
const (
	BigEndian    = "big"
	LittleEndian = "little"
)

// Directions a protocol can be limited to (Match.From).
const (
	FromClient = "client"
	FromServer = "server"
)

// Limits.
const (
	MaxProtocols    = 1000
	MaxFields       = 64
	DefaultMaxFrame = 16 << 20 // MaxFrame when it is 0
	MaxMaxFrame     = 64 << 20
	MaxDelimiter    = 64
	MaxAdjust       = 1 << 20
	maxNameLen      = 64
	maxPatternLen   = 1024
)

// File is the protocols file and the body of GET / PUT /api/protocols.
type File struct {
	Protocols []Protocol `json:"protocols"`
}

// Protocol describes one protocol: which streams it applies to, how their
// bytes split into frames and which fields a frame holds. The first enabled
// protocol whose Match matches a stream's direction decodes it.
type Protocol struct {
	// Name identifies the protocol in decoded output. Required, unique.
	Name    string  `json:"name"`
	Enabled bool    `json:"enabled"` // defaults to true when omitted
	Match   Match   `json:"match"`
	Framing Framing `json:"framing"`
	// Endian is the default byte order of the length field and the uint
	// fields: "big" (network order, the default) or "little".
	Endian string `json:"endian,omitempty"`
	// MaxFrame bounds a frame in bytes (0: DefaultMaxFrame). A length
	// prefix asking for more, or no delimiter within it, is a framing error.
	MaxFrame int `json:"max_frame,omitempty"`
	// Fields are read from each frame, in order. None: frames are shown
	// raw (framing only).
	Fields []Field `json:"fields,omitempty"`
}

// Match selects streams. Host is required; From, when set, limits the
// protocol to one direction, so a request / response protocol can use two
// entries for the same host.
type Match struct {
	// Host is a glob on the stream's destination, with the passthrough
	// list's rules (Go path.Match, case-insensitive, '*' spans dots): a glob
	// without a port matches any port ("*.example.com"), one with a port
	// only that port ("game.example.com:7000", "*:7000").
	Host string `json:"host"`
	// From is "client", "server" or empty (both directions).
	From string `json:"from,omitempty"`
}

// Framing says how a direction's bytes split into frames. Which fields
// apply depends on Type; fields foreign to the type are refused.
type Framing struct {
	Type string `json:"type"`

	Length int `json:"length,omitempty"` // fixed: bytes per frame

	// length-prefixed: the length field is Size bytes (1, 2, 4 or 8) at
	// Offset in the frame, in Endian order (default: the protocol's). Its
	// value counts the bytes after the length field, or the whole frame
	// when IncludesHeader is set; Adjust is added to it (say, for a
	// trailer the length leaves out).
	Offset         int    `json:"offset,omitempty"`
	Size           int    `json:"size,omitempty"`
	Endian         string `json:"endian,omitempty"`
	IncludesHeader bool   `json:"includes_header,omitempty"`
	Adjust         int    `json:"adjust,omitempty"`

	// delimiter: frames end with Delimiter (text) or DelimiterHex (bytes
	// as hex); exactly one is set. The delimiter is not part of the frame.
	Delimiter    string `json:"delimiter,omitempty"`
	DelimiterHex string `json:"delimiter_hex,omitempty"`

	set   map[string]bool // keys present in the JSON, for foreign-field checks
	delim []byte          // the delimiter's bytes, after validation
}

// Field is one value read from a frame.
type Field struct {
	Name string `json:"name"` // required, unique within the protocol
	Type string `json:"type"` // uint8 / uint16 / uint32 / uint64 / bytes / string / json
	// Offset is where the field starts in the frame. Omitted: right after
	// the previous field (0 for the first).
	Offset *int `json:"offset,omitempty"`
	// Size is the length of a bytes / string / json field. Omitted (and no
	// SizeField): the field runs to the end of the frame.
	Size int `json:"size,omitempty"`
	// SizeField names an earlier uint field whose value is the length of
	// this bytes / string / json field.
	SizeField string `json:"size_field,omitempty"`
	// Endian overrides the protocol's byte order for a uint field.
	Endian string `json:"endian,omitempty"`

	set map[string]bool
}

// UnmarshalJSON decodes strictly and defaults Enabled to true.
func (p *Protocol) UnmarshalJSON(b []byte) error {
	type plain Protocol
	aux := struct {
		*plain
		Enabled *bool `json:"enabled"`
	}{plain: (*plain)(p)}
	if err := strictDecode(b, &aux); err != nil {
		return err
	}
	p.Enabled = aux.Enabled == nil || *aux.Enabled
	return nil
}

// UnmarshalJSON decodes strictly and remembers which keys were present, so
// a field foreign to the framing type is refused even when it is zero.
func (f *Framing) UnmarshalJSON(b []byte) error {
	type plain Framing
	if err := strictDecode(b, (*plain)(f)); err != nil {
		return err
	}
	set, err := keysOf(b)
	f.set = set
	return err
}

// UnmarshalJSON decodes strictly and remembers which keys were present.
func (f *Field) UnmarshalJSON(b []byte) error {
	type plain Field
	if err := strictDecode(b, (*plain)(f)); err != nil {
		return err
	}
	set, err := keysOf(b)
	f.set = set
	return err
}

// UnmarshalJSON decodes strictly.
func (m *Match) UnmarshalJSON(b []byte) error {
	type plain Match
	return strictDecode(b, (*plain)(m))
}

func strictDecode(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func keysOf(b []byte) (map[string]bool, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(m))
	for k := range m {
		set[k] = true
	}
	return set, nil
}

// ParseFile decodes and validates a protocols file. Nothing partial is ever
// returned: one bad entry fails the whole file.
func ParseFile(raw []byte) ([]Protocol, error) {
	var f File
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("parse protocols: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("parse protocols: trailing data after the JSON object")
	}
	return Validate(f.Protocols)
}

// Validate checks and normalizes protocols (globs lower-cased, endianness
// defaulted, the delimiter decoded) and returns them as a new slice. The
// input is not modified. Errors name the bad entry: "protocol 2 ("x"):
// field 3 ("len"): ...".
func Validate(in []Protocol) ([]Protocol, error) {
	if len(in) > MaxProtocols {
		return nil, fmt.Errorf("too many protocols (%d, max %d)", len(in), MaxProtocols)
	}
	out := make([]Protocol, len(in))
	seen := map[string]bool{}
	for i := range in {
		p := in[i].clone()
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("protocol %d%s: %w", i+1, nameSuffix(in[i].Name), err)
		}
		if seen[p.Name] {
			return nil, fmt.Errorf("protocol %d: duplicate name %q", i+1, p.Name)
		}
		seen[p.Name] = true
		out[i] = p
	}
	return out, nil
}

func nameSuffix(name string) string {
	if name == "" {
		return ""
	}
	return fmt.Sprintf(" (%q)", name)
}

func (p Protocol) clone() Protocol {
	c := p
	c.Framing.set = cloneSet(p.Framing.set)
	c.Framing.delim = append([]byte(nil), p.Framing.delim...)
	c.Fields = make([]Field, len(p.Fields))
	for i, f := range p.Fields {
		if f.Offset != nil {
			o := *f.Offset
			f.Offset = &o
		}
		f.set = cloneSet(f.set)
		c.Fields[i] = f
	}
	if p.Fields == nil {
		c.Fields = nil
	}
	return c
}

func cloneSet(s map[string]bool) map[string]bool { return maps.Clone(s) }

func (p *Protocol) validate() error {
	p.Name = strings.TrimSpace(p.Name)
	switch {
	case p.Name == "":
		return errors.New("name is required")
	case len(p.Name) > maxNameLen:
		return fmt.Errorf("name longer than %d bytes", maxNameLen)
	}
	if err := p.Match.validate(); err != nil {
		return fmt.Errorf("match: %w", err)
	}
	var err error
	if p.Endian, err = checkEndian(p.Endian, BigEndian); err != nil {
		return err
	}
	switch {
	case p.MaxFrame < 0:
		return errors.New("max_frame must not be negative")
	case p.MaxFrame > MaxMaxFrame:
		return fmt.Errorf("max_frame %d is over the limit (%d)", p.MaxFrame, MaxMaxFrame)
	case p.MaxFrame == 0:
		p.MaxFrame = DefaultMaxFrame
	}
	if err := p.Framing.validate(p.Endian, p.MaxFrame); err != nil {
		return fmt.Errorf("framing: %w", err)
	}
	if len(p.Fields) > MaxFields {
		return fmt.Errorf("too many fields (%d, max %d)", len(p.Fields), MaxFields)
	}
	return p.validateFields()
}

func (m *Match) validate() error {
	m.Host = strings.ToLower(strings.TrimSpace(m.Host))
	switch {
	case m.Host == "":
		return errors.New(`host is required ("*" matches every stream)`)
	case len(m.Host) > maxPatternLen:
		return fmt.Errorf("host longer than %d bytes", maxPatternLen)
	}
	if _, err := path.Match(m.Host, ""); err != nil {
		return fmt.Errorf("invalid host glob %q", m.Host)
	}
	switch m.From {
	case "", FromClient, FromServer:
	default:
		return fmt.Errorf(`from must be "client" or "server", not %q`, m.From)
	}
	return nil
}

func checkEndian(e, def string) (string, error) {
	switch e {
	case "":
		return def, nil
	case BigEndian, LittleEndian:
		return e, nil
	}
	return "", fmt.Errorf(`endian must be "big" or "little", not %q`, e)
}

// framingFields lists the keys each framing type accepts besides "type".
var framingFields = map[string][]string{
	FramingFixed:     {"length"},
	FramingLength:    {"offset", "size", "endian", "includes_header", "adjust"},
	FramingDelimiter: {"delimiter", "delimiter_hex"},
}

// present reports which framing keys are set: in the JSON it came from, or
// non-zero when it was built in code.
func (f *Framing) present() map[string]bool {
	p := cloneSet(f.set)
	if p == nil {
		p = map[string]bool{}
	}
	nz := map[string]bool{
		"length": f.Length != 0, "offset": f.Offset != 0, "size": f.Size != 0,
		"endian": f.Endian != "", "includes_header": f.IncludesHeader, "adjust": f.Adjust != 0,
		"delimiter": f.Delimiter != "", "delimiter_hex": f.DelimiterHex != "",
	}
	for k, v := range nz {
		if v {
			p[k] = true
		}
	}
	return p
}

func (f *Framing) validate(defEndian string, maxFrame int) error {
	allowed, ok := framingFields[f.Type]
	if !ok {
		if f.Type == "" {
			return errors.New(`type is required ("fixed", "length-prefixed" or "delimiter")`)
		}
		return fmt.Errorf(`unknown type %q (want "fixed", "length-prefixed" or "delimiter")`, f.Type)
	}
	for k := range f.present() {
		if k != "type" && !slices.Contains(allowed, k) {
			return fmt.Errorf("%q does not apply to %s framing", k, f.Type)
		}
	}
	switch f.Type {
	case FramingFixed:
		switch {
		case f.Length <= 0:
			return errors.New("length must be at least 1")
		case f.Length > maxFrame:
			return fmt.Errorf("length %d is over max_frame (%d)", f.Length, maxFrame)
		}
	case FramingLength:
		switch f.Size {
		case 1, 2, 4, 8:
		case 0:
			return errors.New("size is required (1, 2, 4 or 8)")
		default:
			return fmt.Errorf("size must be 1, 2, 4 or 8, not %d", f.Size)
		}
		if f.Offset < 0 {
			return errors.New("offset must not be negative")
		}
		if f.Offset+f.Size > maxFrame {
			return fmt.Errorf("the length field (offset %d, size %d) ends past max_frame (%d)", f.Offset, f.Size, maxFrame)
		}
		if f.Adjust < -MaxAdjust || f.Adjust > MaxAdjust {
			return fmt.Errorf("adjust must be within ±%d", MaxAdjust)
		}
		var err error
		if f.Endian, err = checkEndian(f.Endian, defEndian); err != nil {
			return err
		}
	case FramingDelimiter:
		switch {
		case f.Delimiter != "" && f.DelimiterHex != "":
			return errors.New("set delimiter or delimiter_hex, not both")
		case f.Delimiter != "":
			f.delim = []byte(f.Delimiter)
		case f.DelimiterHex != "":
			b, err := hex.DecodeString(f.DelimiterHex)
			if err != nil {
				return fmt.Errorf("delimiter_hex: %w", err)
			}
			f.delim = b
		}
		switch {
		case len(f.delim) == 0:
			return errors.New("delimiter (or delimiter_hex) is required")
		case len(f.delim) > MaxDelimiter:
			return fmt.Errorf("delimiter longer than %d bytes", MaxDelimiter)
		}
	}
	return nil
}

// uintWidth is the size in bytes of a uint type, 0 for the others.
func uintWidth(t string) int {
	switch t {
	case TypeUint8:
		return 1
	case TypeUint16:
		return 2
	case TypeUint32:
		return 4
	case TypeUint64:
		return 8
	}
	return 0
}

func knownType(t string) bool {
	switch t {
	case TypeUint8, TypeUint16, TypeUint32, TypeUint64, TypeBytes, TypeString, TypeJSON:
		return true
	}
	return false
}

// validateFields checks each field and where it lands. Positions are
// tracked statically where they can be: a fixed frame's fields must fit
// in it, every static offset in max_frame, and a field placed right after
// one that runs to the end of the frame is refused.
func (p *Protocol) validateFields() error {
	const (
		posKnown   = iota // pos is the static offset
		posDynamic        // depends on a size_field's value
		posAtEnd          // the previous field ran to the end of the frame
	)
	frameLen := 0 // static frame length, fixed framing only
	if p.Framing.Type == FramingFixed {
		frameLen = p.Framing.Length
	}
	names := map[string]string{} // name -> type
	pos, state := 0, posKnown
	for i := range p.Fields {
		f := &p.Fields[i]
		if err := f.validate(p.Endian, names); err != nil {
			return fmt.Errorf("field %d%s: %w", i+1, nameSuffix(f.Name), err)
		}
		if f.Offset != nil {
			pos, state = *f.Offset, posKnown
		} else if state == posAtEnd {
			return fmt.Errorf("field %d (%q): starts after field %q, which runs to the end of the frame; give it an offset",
				i+1, f.Name, p.Fields[i-1].Name)
		}
		size, sized := f.Size, true
		if w := uintWidth(f.Type); w > 0 {
			size = w
		} else if f.SizeField != "" || f.Size == 0 {
			sized = false
		}
		if state == posKnown {
			end := pos
			if sized {
				end += size
			}
			switch {
			case end > p.MaxFrame:
				return fmt.Errorf("field %d (%q): ends at byte %d, past max_frame (%d)", i+1, f.Name, end, p.MaxFrame)
			case frameLen > 0 && end > frameLen:
				return fmt.Errorf("field %d (%q): ends at byte %d, past the %d-byte frame", i+1, f.Name, end, frameLen)
			case frameLen > 0 && pos >= frameLen && !sized:
				return fmt.Errorf("field %d (%q): starts at byte %d, past the %d-byte frame", i+1, f.Name, pos, frameLen)
			}
		}
		switch {
		case sized && state == posKnown:
			pos += size
		case sized:
			// stays dynamic
		case f.SizeField != "":
			state = posDynamic
		default:
			state = posAtEnd
		}
		names[f.Name] = f.Type
	}
	return nil
}

func (f *Field) validate(defEndian string, earlier map[string]string) error {
	f.Name = strings.TrimSpace(f.Name)
	switch {
	case f.Name == "":
		return errors.New("name is required")
	case len(f.Name) > maxNameLen:
		return fmt.Errorf("name longer than %d bytes", maxNameLen)
	}
	if _, dup := earlier[f.Name]; dup {
		return fmt.Errorf("duplicate name %q", f.Name)
	}
	if !knownType(f.Type) {
		if f.Type == "" {
			return errors.New("type is required")
		}
		return fmt.Errorf("unknown type %q (want uint8, uint16, uint32, uint64, bytes, string or json)", f.Type)
	}
	if f.Offset != nil && *f.Offset < 0 {
		return errors.New("offset must not be negative")
	}
	has := func(k string, nonZero bool) bool { return nonZero || f.set[k] }
	if uintWidth(f.Type) > 0 {
		if has("size", f.Size != 0) || has("size_field", f.SizeField != "") {
			return fmt.Errorf("%s has a fixed size; size and size_field do not apply", f.Type)
		}
		def := defEndian
		if f.Type == TypeUint8 {
			def = "" // one byte has no order
		}
		var err error
		f.Endian, err = checkEndian(f.Endian, def)
		return err
	}
	if has("endian", f.Endian != "") {
		return fmt.Errorf("endian does not apply to %s", f.Type)
	}
	if has("size", f.Size != 0) && f.SizeField != "" {
		return errors.New("set size or size_field, not both")
	}
	if has("size", f.Size != 0) && f.Size <= 0 {
		return errors.New("size must be at least 1 (omit it to run to the end of the frame)")
	}
	if has("size_field", false) && f.SizeField == "" {
		return errors.New("size_field must name an earlier uint field")
	}
	if f.SizeField != "" {
		t, ok := earlier[f.SizeField]
		switch {
		case !ok:
			return fmt.Errorf("size_field %q is not an earlier field", f.SizeField)
		case uintWidth(t) == 0:
			return fmt.Errorf("size_field %q is a %s, not a uint field", f.SizeField, t)
		}
	}
	return nil
}

// matchHost reports whether glob matches the stream to authority
// (host:port), like the passthrough list: a glob with a port is compared
// with host:port, one without with the host alone.
func matchHost(glob, authority string) bool {
	host, port, err := net.SplitHostPort(authority)
	if err != nil {
		host = authority
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	target := host
	if _, _, err := net.SplitHostPort(glob); err == nil && port != "" {
		target = net.JoinHostPort(host, port)
	}
	if glob == target {
		return true
	}
	ok, _ := path.Match(glob, target)
	return ok
}
