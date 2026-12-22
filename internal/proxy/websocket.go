package proxy

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bowen/peeling-machine/internal/capture"
)

// WebSocket frames (RFC 6455) are recorded as the messages of a ws
// exchange: the 101 handshake exchange stays open until the socket closes.
// The proxy still splices raw bytes both ways, untouched and streaming; a
// copy of each read is fed to a parser per direction, which reassembles
// fragmented messages, unmasks them and inflates permessage-deflate
// (RFC 7692). Parsing never affects what is forwarded: a stream that turns
// out not to be WebSocket framing just stops being parsed.

// isWebSocketUpgrade reports whether a 101 switched to WebSocket.
func isWebSocketUpgrade(h http.Header) bool {
	for _, v := range h.Values("Upgrade") {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "websocket") {
				return true
			}
		}
	}
	return false
}

// wsDeflate is what the handshake negotiated for permessage-deflate.
type wsDeflate struct {
	on bool
	// noTakeover[from]: that sender resets its compression context per
	// message (client_no_context_takeover / server_no_context_takeover).
	clientNoTakeover, serverNoTakeover bool
}

// parseWSDeflate reads the extension the server accepted in its 101.
func parseWSDeflate(h http.Header) wsDeflate {
	for _, v := range h.Values("Sec-WebSocket-Extensions") {
		for _, ext := range strings.Split(v, ",") {
			params := strings.Split(ext, ";")
			if !strings.EqualFold(strings.TrimSpace(params[0]), "permessage-deflate") {
				continue
			}
			d := wsDeflate{on: true}
			for _, p := range params[1:] {
				name, _, _ := strings.Cut(strings.TrimSpace(p), "=")
				switch strings.ToLower(strings.TrimSpace(name)) {
				case "client_no_context_takeover":
					d.clientNoTakeover = true
				case "server_no_context_takeover":
					d.serverNoTakeover = true
				}
			}
			return d
		}
	}
	return wsDeflate{}
}

// upgradeCapture records a 101 on ex. A WebSocket becomes an open ws
// exchange (the caller finishes it once spliceWS returns); any other
// protocol is finished here and spliced uncaptured. It reports which.
func (s *Server) upgradeCapture(ex *capture.Exchange, resp *http.Response) bool {
	if !isWebSocketUpgrade(resp.Header) {
		s.finishCapture(ex, resp.StatusCode, resp.Header.Clone(), nil, nil)
		return false
	}
	s.Store.SetResponse(ex, &http.Response{StatusCode: resp.StatusCode, Header: resp.Header.Clone()}, nil, s.BodyCap)
	s.Store.OpenStream(ex, capture.KindWS)
	return true
}

// spliceWS is splice for a WebSocket: bytes go both ways untouched while
// the parsers record frames on ex. Either side ending ends both; an
// upstream read failure resets the client and is ex's error. It closes
// both sides.
func (s *Server) spliceWS(ex *capture.Exchange, client net.Conn, clientR io.Reader, upstream io.ReadWriteCloser, hdr http.Header) {
	lim := s.messageLimit()
	budget := &wsBudget{lim: lim}
	ext := parseWSDeflate(hdr)
	var torn atomic.Bool
	var once sync.Once
	// teardown ends both sides once (see pipe).
	teardown := func(why error, resetClient bool) {
		once.Do(func() {
			torn.Store(true)
			if why != nil {
				s.Store.SetError(ex, why)
			}
			if resetClient {
				abortConn(client)
			} else {
				client.Close()
			}
			upstream.Close()
		})
	}
	idle := newIdleWatch(s.StreamIdleTimeout, func() { teardown(idleErr(s.StreamIdleTimeout), false) })
	defer idle.stop()
	relay := func(dst io.Writer, src io.Reader, p *wsParser) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				idle.touch()
				// Record first, so a reply is never recorded before the
				// message it answers (see pipe).
				s.Store.AddStreamData(ex, p.from, n, p.feed(buf[:n]), lim)
				if _, werr := dst.Write(buf[:n]); werr != nil {
					teardown(nil, false)
					return
				}
				idle.touch()
			}
			if err != nil {
				if err != io.EOF && p.from == capture.FromServer && !torn.Load() {
					teardown(err, true)
				} else {
					teardown(nil, false)
				}
				return
			}
		}
	}
	cp := newWSParser(capture.FromClient, ext.on, ext.clientNoTakeover, budget)
	sp := newWSParser(capture.FromServer, ext.on, ext.serverNoTakeover, budget)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); relay(upstream, clientR, cp) }()
	go func() { defer wg.Done(); relay(client, upstream, sp) }()
	wg.Wait()
}

// wsBudget is shared by an exchange's two parsers: once the messages they
// produced would no longer be kept (MessageLimit), they stop buffering and
// inflating payloads and only count messages.
type wsBudget struct {
	lim   capture.MessageLimit
	msgs  atomic.Int64
	bytes atomic.Int64
}

func (b *wsBudget) full() bool {
	count := b.lim.Count
	if count <= 0 {
		count = capture.DefaultMaxMessages
	}
	return b.msgs.Load() >= int64(count) || b.lim.Bytes > 0 && b.bytes.Load() >= b.lim.Bytes
}

const (
	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA

	// wsWindow is the largest LZ77 window permessage-deflate allows.
	wsWindow = 32 << 10
)

func wsOpName(op byte) string {
	switch op {
	case wsOpText:
		return "text"
	case wsOpBinary:
		return "binary"
	case wsOpClose:
		return "close"
	case wsOpPing:
		return "ping"
	case wsOpPong:
		return "pong"
	}
	return fmt.Sprintf("opcode-%d", op)
}

// wsParser turns one direction's bytes, fed as they are read, into
// messages. It keeps at most the capture cap of one message (plus a 32 KiB
// inflate window) however large the messages are.
type wsParser struct {
	from       string
	deflate    bool
	noTakeover bool
	budget     *wsBudget
	limit      int // payload bytes kept per message

	broken bool // not WebSocket framing: stop parsing

	// current frame
	hdr     []byte
	inFrame bool
	left    uint64
	fin     bool
	op      byte
	mask    [4]byte
	masked  bool
	maskPos int

	// message being assembled (data frames) / control frame
	inMsg    bool
	msgOp    byte
	msgComp  bool
	msgBuf   []byte
	msgSize  uint64
	msgSkip  bool // over budget when it started: count only
	ctrlBuf  []byte
	ctrlSize uint64

	window   []byte // last wsWindow bytes inflated (context takeover)
	inflated bool   // window is valid
}

func newWSParser(from string, deflate, noTakeover bool, budget *wsBudget) *wsParser {
	limit := 1 << 20
	if budget.lim.Bytes > 0 && budget.lim.Bytes < int64(limit) {
		limit = int(budget.lim.Bytes)
	}
	return &wsParser{from: from, deflate: deflate, noTakeover: noTakeover, budget: budget, limit: limit, inflated: true}
}

// feed parses b (the parser keeps no reference to it) and returns the
// messages it completed.
func (p *wsParser) feed(b []byte) []capture.Message {
	var out []capture.Message
	for len(b) > 0 && !p.broken {
		if !p.inFrame {
			b = p.readHeader(b)
			if p.broken {
				out = append(out, capture.Message{Error: "not WebSocket framing: the rest of this direction is not recorded"})
				break
			}
			if !p.inFrame {
				break // header incomplete
			}
			if p.left == 0 {
				out = p.endFrame(out)
			}
			continue
		}
		k := len(b)
		if uint64(k) > p.left {
			k = int(p.left)
		}
		p.payload(b[:k])
		b = b[k:]
		p.left -= uint64(k)
		if p.left == 0 {
			out = p.endFrame(out)
		}
	}
	return out
}

// readHeader consumes header bytes from b; once a whole header is in, it
// starts the frame (inFrame). It returns what is left of b.
func (p *wsParser) readHeader(b []byte) []byte {
	need := 2
	for {
		if len(p.hdr) >= 2 {
			need = 2
			switch p.hdr[1] & 0x7F {
			case 126:
				need += 2
			case 127:
				need += 8
			}
			if p.hdr[1]&0x80 != 0 {
				need += 4
			}
		}
		if len(p.hdr) >= need {
			break
		}
		if len(b) == 0 {
			return b
		}
		p.hdr = append(p.hdr, b[0])
		b = b[1:]
	}
	h := p.hdr
	p.hdr = p.hdr[:0]
	p.fin = h[0]&0x80 != 0
	rsv1 := h[0]&0x40 != 0
	p.op = h[0] & 0x0F
	if h[0]&0x30 != 0 || rsv1 && !p.deflate {
		p.broken = true
		return b
	}
	n := uint64(h[1] & 0x7F)
	i := 2
	switch n {
	case 126:
		n = uint64(binary.BigEndian.Uint16(h[2:4]))
		i = 4
	case 127:
		n = binary.BigEndian.Uint64(h[2:10])
		i = 10
	}
	p.masked = h[1]&0x80 != 0
	if p.masked {
		copy(p.mask[:], h[i:i+4])
	}
	p.maskPos = 0
	p.left = n
	p.inFrame = true

	if p.op >= 0x8 { // control
		if !p.fin || n > 125 {
			p.broken = true
			return b
		}
		// Fresh buffers per message: one feed can complete several, and the
		// store copies them only after feed returns.
		p.ctrlBuf, p.ctrlSize = nil, 0
		return b
	}
	if p.op != wsOpContinuation || !p.inMsg {
		// A new message (a stray continuation starts one too).
		p.inMsg = true
		p.msgOp = p.op
		if p.op == wsOpContinuation {
			p.msgOp = wsOpBinary
		}
		p.msgComp = rsv1
		p.msgBuf, p.msgSize = nil, 0
		p.msgSkip = p.budget.full()
	}
	return b
}

// payload takes the next payload bytes of the current frame.
func (p *wsParser) payload(b []byte) {
	if p.op >= 0x8 {
		p.ctrlBuf = p.appendUnmasked(p.ctrlBuf, b, 125)
		p.ctrlSize += uint64(len(b))
		return
	}
	// A compressed payload is cut at the cap like any other; it is then
	// shown as sent (see inflate).
	if !p.msgSkip {
		p.msgBuf = p.appendUnmasked(p.msgBuf, b, p.limit)
	}
	p.maskAdvance(len(b))
	p.msgSize += uint64(len(b))
}

// appendUnmasked appends b unmasked to dst, up to limit bytes in dst, and
// advances the mask position for control frames (data frames advance in
// payload).
func (p *wsParser) appendUnmasked(dst, b []byte, limit int) []byte {
	room := limit - len(dst)
	keep := b
	if len(keep) > room {
		keep = keep[:max(room, 0)]
	}
	start := len(dst)
	dst = append(dst, keep...)
	if p.masked {
		for i := range keep {
			dst[start+i] ^= p.mask[(p.maskPos+i)&3]
		}
	}
	if p.op >= 0x8 {
		p.maskAdvance(len(b))
	}
	return dst
}

func (p *wsParser) maskAdvance(n int) { p.maskPos = (p.maskPos + n) & 3 }

// endFrame completes the current frame, emitting a message for a control
// frame or the final frame of a data message.
func (p *wsParser) endFrame(out []capture.Message) []capture.Message {
	p.inFrame = false
	if p.op >= 0x8 {
		return p.emit(out, capture.Message{Type: wsOpName(p.op), Size: int(p.ctrlSize), Data: p.ctrlBuf})
	}
	if !p.fin {
		return out
	}
	p.inMsg = false
	m := capture.Message{Type: wsOpName(p.msgOp), Size: int(p.msgSize), Data: p.msgBuf}
	if p.msgComp {
		m.Compressed = true
		m = p.inflate(m)
	}
	return p.emit(out, m)
}

func (p *wsParser) emit(out []capture.Message, m capture.Message) []capture.Message {
	p.budget.msgs.Add(1)
	p.budget.bytes.Add(int64(len(m.Data)))
	return append(out, m)
}

// inflate decompresses a permessage-deflate message in place of its
// payload. With context takeover the sender's window carries over from the
// previous message, so the inflater is primed with the last 32 KiB this
// direction inflated; once a message could not be inflated whole (cut by
// the cap, or skipped over budget) that window is lost, and later messages
// are shown as sent.
func (p *wsParser) inflate(m capture.Message) capture.Message {
	if p.noTakeover {
		p.window, p.inflated = nil, true
	}
	switch {
	case p.msgSkip:
		p.inflated = false
		return m
	case !p.inflated:
		m.Error = "not inflated: an earlier compressed message was not captured whole"
		return m
	case uint64(len(m.Data)) < p.msgSize:
		p.inflated = false
		m.Error = "not inflated: the compressed message is larger than the capture cap"
		return m
	}
	// The tail is an empty stored block (the sync marker the sender
	// stripped) and a final empty block, so the inflater ends with EOF.
	src := io.MultiReader(bytes.NewReader(m.Data), strings.NewReader("\x00\x00\xff\xff\x01\x00\x00\xff\xff"))
	r := flate.NewReaderDict(src, p.window)
	defer r.Close()
	// Inflating stops at the capture cap: a small payload can expand a
	// thousandfold, and this runs on the forwarding goroutine. What is
	// past the cap is never inflated, so its size is unknown and (with
	// context takeover) the window for later messages is lost.
	var kept []byte
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf[:min(len(buf), p.limit+1-len(kept))])
		kept = append(kept, buf[:n]...)
		p.window = append(p.window, buf[:n]...)
		if len(p.window) > 2*wsWindow {
			p.window = append(p.window[:0], p.window[len(p.window)-wsWindow:]...)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			p.inflated = false
			m.Error = "inflate: " + err.Error()
			return m
		}
		if len(kept) > p.limit {
			p.inflated = false
			m.Data, m.Size = kept[:p.limit], len(kept)
			m.Truncated = true
			m.Error = "inflated only up to the capture cap; its full size is unknown"
			return m
		}
	}
	if len(p.window) > wsWindow {
		p.window = append(p.window[:0], p.window[len(p.window)-wsWindow:]...)
	}
	m.Data, m.Size = kept, len(kept)
	return m
}
