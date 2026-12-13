package capture

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// DecodedBody is a captured body with its Content-Encoding undone, for
// display only. The forwarded bytes and the stored capture are never touched.
type DecodedBody struct {
	Encoding  string `json:"encoding"`            // the Content-Encoding that was undone, e.g. "gzip" or "gzip, br"
	Body      []byte `json:"body,omitempty"`      // decoded bytes (base64 in JSON, like every body)
	Truncated bool   `json:"truncated,omitempty"` // output stopped at the decode cap
	Error     string `json:"error,omitempty"`     // decoding failed part-way; Body holds what was recovered
}

// ErrUnsupportedEncoding is returned for a content coding DecodeBody does not know.
var ErrUnsupportedEncoding = errors.New("unsupported content encoding")

// zstdMaxMemory bounds the window a zstd frame may ask the decoder to allocate.
const zstdMaxMemory = 64 << 20

// DecodeBody undoes the codings in a Content-Encoding header value (applied
// left to right, so undone right to left) and returns at most max bytes of
// output. Supported: gzip / x-gzip, deflate (zlib-wrapped or raw), br, zstd;
// identity is skipped. A capture cut short by BodyCap decodes to the bytes
// recovered so far plus an error (typically io.ErrUnexpectedEOF), so callers
// should show out even when err != nil.
func DecodeBody(contentEncoding string, body []byte, max int64) (out []byte, truncated bool, err error) {
	codings := parseCodings(contentEncoding)
	var r io.Reader = bytes.NewReader(body)
	var closers []func()
	defer func() {
		for _, c := range closers {
			c()
		}
	}()
	for i := len(codings) - 1; i >= 0; i-- {
		switch codings[i] {
		case "gzip", "x-gzip":
			zr, err := gzip.NewReader(r)
			if err != nil {
				return nil, false, fmt.Errorf("gzip: %w", err)
			}
			r = zr
		case "deflate":
			r = deflateReader(r)
		case "br":
			r = brotli.NewReader(r)
		case "zstd":
			zr, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(zstdMaxMemory))
			if err != nil {
				return nil, false, fmt.Errorf("zstd: %w", err)
			}
			closers = append(closers, zr.Close)
			r = zr
		default:
			return nil, false, fmt.Errorf("%w: %q", ErrUnsupportedEncoding, codings[i])
		}
	}
	if max <= 0 {
		max = 1
	}
	out, err = io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(out)) > max {
		return out[:max], true, nil
	}
	return out, false, err
}

// Values returns every value of the named header, case-insensitively, in order.
func (h Header) Values(name string) []string {
	var out []string
	for _, kv := range h {
		if strings.EqualFold(kv[0], name) {
			out = append(out, kv[1])
		}
	}
	return out
}

// HasContentCoding reports whether a Content-Encoding value names any coding
// other than identity, i.e. whether DecodeBody has work to do.
func HasContentCoding(contentEncoding string) bool {
	return len(parseCodings(contentEncoding)) > 0
}

func parseCodings(v string) []string {
	var out []string
	for c := range strings.SplitSeq(v, ",") {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" && c != "identity" {
			out = append(out, c)
		}
	}
	return out
}

// deflateReader handles both readings of "deflate": RFC 9110 says zlib
// (RFC 1950), but some servers send raw RFC 1951 data. A valid zlib header
// is CM=8 with (CMF<<8|FLG) divisible by 31.
func deflateReader(r io.Reader) io.Reader {
	br := bufio.NewReader(r)
	if h, err := br.Peek(2); err == nil && h[0]&0x0f == 8 && (uint16(h[0])<<8|uint16(h[1]))%31 == 0 {
		if zr, err := zlib.NewReader(br); err == nil {
			return zr
		}
	}
	return flate.NewReader(br)
}
