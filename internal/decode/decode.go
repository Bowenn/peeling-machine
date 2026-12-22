package decode

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/bowen/peeling-machine/internal/capture"
)

// MaxFrames bounds the frames one exchange decodes into, over both
// directions; past it Result.Truncated is set.
const MaxFrames = 10000

// Result is an exchange's decoded frames: the "decoded" object of
// GET /api/exchanges/{id}?decode=1.
type Result struct {
	// Client and Server name the protocol that decoded each direction;
	// empty when none matched it (its bytes are only in messages).
	Client string `json:"client,omitempty"`
	Server string `json:"server,omitempty"`
	// Frames from both directions, in the order they were completed.
	Frames []Frame `json:"frames"`
	// Truncated: MaxFrames was reached and later frames are left out.
	Truncated bool `json:"frames_truncated,omitempty"`
}

// Frame is one frame of a direction.
type Frame struct {
	From string `json:"from"` // client | server
	// Message is the index (in the exchange's messages) of the message
	// holding the frame's last byte, and TUS that message's time.
	Message int   `json:"message"`
	TUS     int64 `json:"t_us"`
	// Offset is where the frame starts in its direction's byte stream;
	// Size its length (a delimiter is not counted).
	Offset int64  `json:"offset"`
	Size   int    `json:"size"`
	Data   []byte `json:"data,omitempty"` // the frame's bytes (base64 in JSON)
	// Fields read from the frame, in the protocol's order. On an error,
	// the ones read before it.
	Fields []FieldValue `json:"fields,omitempty"`
	// Error says why the frame is not (fully) decoded; Data is then the
	// raw bytes. With Incomplete the bytes end before the frame does.
	Error      string `json:"error,omitempty"`
	Incomplete bool   `json:"incomplete,omitempty"`
}

// FieldValue is one decoded field.
type FieldValue struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Offset int    `json:"offset"` // in the frame
	Size   int    `json:"size"`
	// Value: a number for uint8 / 16 / 32, a decimal string for uint64 (it
	// may not fit a JavaScript number), base64 for bytes, text for string
	// (trailing NUL bytes dropped), the JSON value itself for json.
	Value any `json:"value"`
}

// stream is one direction's captured bytes, contiguous from the start of
// the stream, with where each message's bytes begin.
type stream struct {
	from   string
	buf    []byte
	starts []int   // starts[k]: offset in buf of chunk k
	msgIdx []int   // msgIdx[k]: index in Exchange.Messages of chunk k
	tus    []int64 // tus[k]: that message's time
	cut    bool    // the capture stopped before the stream did
	live   bool    // the exchange is still open
}

// collect gathers one direction's captured bytes. Messages are cut only at
// the tail (the byte cap cuts one message and leaves the later ones
// without data; the count cap stops the list), so the captured bytes are
// the stream's first bytes, up to the first cut.
func collect(ex *capture.Exchange, from string) *stream {
	s := &stream{from: from, live: ex.State != capture.StateDone}
	total := ex.Stream.ClientBytes
	if from == capture.FromServer {
		total = ex.Stream.ServerBytes
	}
	for i, m := range ex.Messages {
		if m.From != from {
			continue
		}
		if len(m.Data) > 0 {
			s.starts = append(s.starts, len(s.buf))
			s.msgIdx = append(s.msgIdx, i)
			s.tus = append(s.tus, m.TUS)
			s.buf = append(s.buf, m.Data...)
		}
		if m.Truncated || len(m.Data) < m.Size {
			s.cut = true
			break
		}
	}
	if int64(len(s.buf)) < total {
		s.cut = true
	}
	return s
}

// at returns the message index and time of the chunk holding byte off.
func (s *stream) at(off int) (int, int64) {
	k := sort.Search(len(s.starts), func(k int) bool { return s.starts[k] > off }) - 1
	if k < 0 {
		k = 0
	}
	return s.msgIdx[k], s.tus[k]
}

// Decode frames the exchange's captured messages with the protocols that
// match it. It returns nil when nothing matches, or for anything but a
// non-passthrough tcp exchange. ex is only read.
func Decode(protocols []Protocol, ex *capture.Exchange) *Result {
	if ex == nil || capture.KindOf(ex) != capture.KindTCP || ex.Stream.Passthrough {
		return nil
	}
	client := lookup(protocols, ex.Host, FromClient)
	server := lookup(protocols, ex.Host, FromServer)
	if client == nil && server == nil {
		return nil
	}
	res := &Result{Frames: []Frame{}}
	budget := MaxFrames
	var frames []Frame
	if client != nil {
		res.Client = client.Name
		f, trunc := client.frame(collect(ex, capture.FromClient), budget)
		frames = append(frames, f...)
		budget -= len(f)
		res.Truncated = res.Truncated || trunc
	}
	if server != nil {
		res.Server = server.Name
		f, trunc := server.frame(collect(ex, capture.FromServer), budget)
		frames = append(frames, f...)
		res.Truncated = res.Truncated || trunc
	}
	// Interleave by the message that completed each frame; within a
	// direction frames stay in stream order.
	sort.SliceStable(frames, func(i, j int) bool { return frames[i].Message < frames[j].Message })
	res.Frames = append(res.Frames, frames...)
	return res
}

// lookup returns the first enabled protocol matching host for direction
// from.
func lookup(protocols []Protocol, host, from string) *Protocol {
	for i := range protocols {
		p := &protocols[i]
		if !p.Enabled || (p.Match.From != "" && p.Match.From != from) {
			continue
		}
		if matchHost(p.Match.Host, host) {
			return p
		}
	}
	return nil
}

// frame splits s into frames (at most budget) and decodes each. A framing
// error (a bad length, no delimiter within max_frame) ends the direction:
// the rest of its bytes become one raw frame with the error, since the
// frame boundaries after it are unknown.
func (p *Protocol) frame(s *stream, budget int) ([]Frame, bool) {
	var out []Frame
	pos := 0
	for pos < len(s.buf) {
		if len(out) >= budget {
			return out, true
		}
		size, skip, err := p.next(s.buf[pos:])
		if err != nil {
			out = append(out, s.raw(pos, len(s.buf), err.Error(), false))
			return out, false
		}
		if size < 0 { // the frame's end is not in the captured bytes
			out = append(out, s.raw(pos, len(s.buf), s.incompleteReason(), true))
			return out, false
		}
		f := s.frameAt(pos, size, pos+size+skip)
		p.fields(&f)
		out = append(out, f)
		pos += size + skip
	}
	return out, false
}

func (s *stream) incompleteReason() string {
	switch {
	case s.cut:
		return "capture cut (--body-cap, --message-cap): the rest of the frame was not captured"
	case s.live:
		return "incomplete frame: the rest has not arrived yet"
	}
	return "incomplete frame: the stream ended inside it"
}

// frameAt builds a frame of size bytes at pos; end is the offset just past
// it (and its delimiter), which dates it.
func (s *stream) frameAt(pos, size, end int) Frame {
	msg, tus := s.at(max(end-1, pos))
	f := Frame{From: s.from, Message: msg, TUS: tus, Offset: int64(pos), Size: size}
	if size > 0 {
		f.Data = s.buf[pos : pos+size : pos+size]
	}
	return f
}

func (s *stream) raw(pos, end int, why string, incomplete bool) Frame {
	f := s.frameAt(pos, end-pos, end)
	f.Error, f.Incomplete = why, incomplete
	return f
}

// next finds the frame at the start of b: its size and the bytes after it
// that belong to no frame (the delimiter). size < 0 means b ends before the
// frame does.
func (p *Protocol) next(b []byte) (size, skip int, err error) {
	fr := &p.Framing
	switch fr.Type {
	case FramingFixed:
		if len(b) < fr.Length {
			return -1, 0, nil
		}
		return fr.Length, 0, nil
	case FramingLength:
		hdr := fr.Offset + fr.Size
		if len(b) < hdr {
			return -1, 0, nil
		}
		v := readUint(b[fr.Offset:hdr], fr.Endian)
		if v > MaxMaxFrame*2 {
			return 0, 0, fmt.Errorf("framing: length %d is over max_frame (%d)", v, p.MaxFrame)
		}
		total := int64(v) + int64(fr.Adjust)
		if !fr.IncludesHeader {
			total += int64(hdr)
		}
		switch {
		case total < int64(hdr):
			return 0, 0, fmt.Errorf("framing: length %d makes a %d-byte frame, shorter than its %d-byte header", v, total, hdr)
		case total > int64(p.MaxFrame):
			return 0, 0, fmt.Errorf("framing: length %d makes a %d-byte frame, over max_frame (%d)", v, total, p.MaxFrame)
		case int64(len(b)) < total:
			return -1, 0, nil
		}
		return int(total), 0, nil
	case FramingDelimiter:
		d := fr.delim
		limit := min(len(b), p.MaxFrame+len(d))
		if i := bytes.Index(b[:limit], d); i >= 0 {
			return i, len(d), nil
		}
		if len(b) > p.MaxFrame {
			return 0, 0, fmt.Errorf("framing: no delimiter within max_frame (%d bytes)", p.MaxFrame)
		}
		return -1, 0, nil
	}
	return 0, 0, fmt.Errorf("framing: unknown type %q", fr.Type)
}

func readUint(b []byte, endian string) uint64 {
	switch len(b) {
	case 1:
		return uint64(b[0])
	case 2:
		if endian == LittleEndian {
			return uint64(binary.LittleEndian.Uint16(b))
		}
		return uint64(binary.BigEndian.Uint16(b))
	case 4:
		if endian == LittleEndian {
			return uint64(binary.LittleEndian.Uint32(b))
		}
		return uint64(binary.BigEndian.Uint32(b))
	case 8:
		if endian == LittleEndian {
			return binary.LittleEndian.Uint64(b)
		}
		return binary.BigEndian.Uint64(b)
	}
	return 0
}

// fields decodes f's fields. The first one that fails stops it: f keeps
// the fields read so far, gets the error, and shows its bytes raw.
func (p *Protocol) fields(f *Frame) {
	if len(p.Fields) == 0 {
		return
	}
	data := f.Data
	uints := make(map[string]uint64, len(p.Fields))
	pos := 0
	for _, fd := range p.Fields {
		if fd.Offset != nil {
			pos = *fd.Offset
		}
		v, size, err := fd.read(data, pos, uints)
		if err != nil {
			f.Error = fmt.Sprintf("field %q: %v", fd.Name, err)
			return
		}
		f.Fields = append(f.Fields, FieldValue{Name: fd.Name, Type: fd.Type, Offset: pos, Size: size, Value: v})
		pos += size
	}
}

// read decodes the field at pos in data.
func (fd *Field) read(data []byte, pos int, uints map[string]uint64) (any, int, error) {
	if pos > len(data) {
		return nil, 0, fmt.Errorf("starts at byte %d, past the end of the %d-byte frame", pos, len(data))
	}
	left := len(data) - pos
	if w := uintWidth(fd.Type); w > 0 {
		if left < w {
			return nil, 0, fmt.Errorf("needs %d bytes at byte %d, the frame has %d", w, pos, left)
		}
		v := readUint(data[pos:pos+w], fd.Endian)
		uints[fd.Name] = v
		if fd.Type == TypeUint64 {
			return strconv.FormatUint(v, 10), w, nil
		}
		return v, w, nil
	}
	size := left
	switch {
	case fd.SizeField != "":
		v := uints[fd.SizeField]
		if v > uint64(left) {
			return nil, 0, fmt.Errorf("size %d (from %q) runs past the end of the frame (%d bytes left)", v, fd.SizeField, left)
		}
		size = int(v)
	case fd.Size > 0:
		if fd.Size > left {
			return nil, 0, fmt.Errorf("needs %d bytes at byte %d, the frame has %d", fd.Size, pos, left)
		}
		size = fd.Size
	}
	b := data[pos : pos+size : pos+size]
	switch fd.Type {
	case TypeString:
		t := bytes.TrimRight(b, "\x00")
		if !utf8.Valid(t) {
			return nil, 0, fmt.Errorf("not valid UTF-8")
		}
		return string(t), size, nil
	case TypeJSON:
		if !json.Valid(b) {
			return nil, 0, fmt.Errorf("not valid JSON")
		}
		return json.RawMessage(b), size, nil
	}
	if b == nil {
		b = []byte{}
	}
	return b, size, nil
}
