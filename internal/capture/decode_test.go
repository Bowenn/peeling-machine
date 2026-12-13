package capture

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func gzipBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write(p)
	w.Close()
	return b.Bytes()
}

func zlibBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(p)
	w.Close()
	return b.Bytes()
}

func rawDeflateBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, flate.DefaultCompression)
	w.Write(p)
	w.Close()
	return b.Bytes()
}

func brotliBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := brotli.NewWriter(&b)
	w.Write(p)
	w.Close()
	return b.Bytes()
}

func zstdBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	return enc.EncodeAll(p, nil)
}

func TestDecodeBodyCodings(t *testing.T) {
	plain := []byte(strings.Repeat(`{"hello":"world"}`, 50))
	cases := []struct {
		enc  string
		body []byte
	}{
		{"gzip", gzipBytes(t, plain)},
		{"x-gzip", gzipBytes(t, plain)},
		{"deflate", zlibBytes(t, plain)},
		{"deflate", rawDeflateBytes(t, plain)},
		{"br", brotliBytes(t, plain)},
		{"zstd", zstdBytes(t, plain)},
		{"GZIP", gzipBytes(t, plain)},
		{"identity, gzip", gzipBytes(t, plain)},
		// Codings are applied left to right, so "gzip, br" is br(gzip(x)).
		{"gzip, br", brotliBytes(t, gzipBytes(t, plain))},
	}
	for _, c := range cases {
		out, trunc, err := DecodeBody(c.enc, c.body, 1<<20)
		if err != nil || trunc || !bytes.Equal(out, plain) {
			t.Errorf("%s: err=%v trunc=%v equal=%v", c.enc, err, trunc, bytes.Equal(out, plain))
		}
	}
}

func TestDecodeBodyCapsOutput(t *testing.T) {
	// A small compressed body that expands a lot must stop at max.
	plain := bytes.Repeat([]byte{'a'}, 1<<20)
	out, trunc, err := DecodeBody("gzip", gzipBytes(t, plain), 1000)
	if err != nil || !trunc || len(out) != 1000 {
		t.Fatalf("err=%v trunc=%v len=%d", err, trunc, len(out))
	}
}

func TestDecodeBodyTruncatedCapture(t *testing.T) {
	// The capture was cut by BodyCap: recover the prefix and report the error.
	plain := []byte(strings.Repeat("line of text that compresses poorly? 0123456789\n", 2000))
	full := gzipBytes(t, plain)
	out, trunc, err := DecodeBody("gzip", full[:len(full)/2], 1<<20)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("want unexpected EOF, got %v", err)
	}
	if trunc || len(out) == 0 || !bytes.HasPrefix(plain, out) {
		t.Fatalf("want a non-empty prefix of the plain body, got %d bytes (trunc=%v)", len(out), trunc)
	}
}

func TestDecodeBodyErrors(t *testing.T) {
	if _, _, err := DecodeBody("compress", []byte("x"), 100); !errors.Is(err, ErrUnsupportedEncoding) {
		t.Fatalf("unknown coding: %v", err)
	}
	if _, _, err := DecodeBody("gzip", []byte("not gzip"), 100); err == nil {
		t.Fatal("garbage gzip should fail")
	}
}

func TestDecodeBodyStackLimits(t *testing.T) {
	if _, _, err := DecodeBody("gzip, gzip, gzip, gzip", []byte("x"), 100); !errors.Is(err, ErrUnsupportedEncoding) {
		t.Fatalf("too many codings: %v", err)
	}
	// An intermediate layer may not emit more than layerBudget*max bytes,
	// even when the final layer turns it into almost no output: here the
	// intermediate stream is ~2 MiB of empty gzip members.
	intermediate := bytes.Repeat(gzipBytes(t, nil), 100000)
	out, _, err := DecodeBody("gzip, gzip", gzipBytes(t, intermediate), 1000)
	if !errors.Is(err, errLayerBudget) || len(out) != 0 {
		t.Fatalf("want errLayerBudget, got %v (%d bytes)", err, len(out))
	}
}

func TestHasContentCoding(t *testing.T) {
	for v, want := range map[string]bool{"": false, "identity": false, " gzip ": true, "identity, br": true} {
		if got := HasContentCoding(v); got != want {
			t.Errorf("%q: got %v", v, got)
		}
	}
}
