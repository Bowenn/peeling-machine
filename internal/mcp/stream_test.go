package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/bowen/peeling-machine/internal/capture"
)

func wsDetail() *Detail {
	return &Detail{Exchange: capture.Exchange{
		ID: 7, Kind: capture.KindWS, Scheme: "https", Method: "GET", Host: "chat.example", Path: "/socket",
		StartedAt: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC), State: capture.StateDone, Status: 101,
		ReqHeaders:  capture.Header{{"Authorization", "Bearer sekrit"}, {"Upgrade", "websocket"}},
		RespHeaders: capture.Header{{"Upgrade", "websocket"}},
		Messages: []capture.Message{
			{From: capture.FromClient, TUS: 1500, Type: "text", Size: 12, Data: []byte(`{"op":"hi"}` + "\n")},
			{From: capture.FromServer, TUS: 2500, Type: "binary", Size: 4, Data: []byte{0, 1, 2, 3}},
			{From: capture.FromServer, TUS: 3000, Type: "text", Size: 900, Data: []byte("abc"), Truncated: true, Compressed: true},
		},
		MessagesTruncated: true,
		Stream:            capture.StreamInfo{ClientBytes: 18, ServerBytes: 40, ClientMessages: 1, ServerMessages: 5},
	}}
}

func TestRenderWebSocket(t *testing.T) {
	out := renderDetail(wsDetail(), renderOptions{part: "both", maxBody: DefaultMaxBodyBytes, redactor: NewRedactor(nil)})
	for _, want := range []string{
		"Exchange 7: WebSocket GET https://chat.example/socket",
		"Authorization: Bearer [redacted]", // the handshake's headers are redacted as always
		"=== Messages ===",
		"client → server: 1 messages, 18 bytes | server → client: 5 messages, 40 bytes",
		"only the first messages",
		"#1 +1.500 ms client → server text, 12 bytes",
		`"op": "hi"`, // JSON payloads are pretty-printed like bodies
		"#2 +2.500 ms server → client binary, 4 bytes",
		"00 01 02 03",
		"#3 +3.000 ms server → client text, 900 bytes, inflated, 3 bytes captured",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "sekrit") {
		t.Fatal("secret shown")
	}
	// body=request shows only the client's messages; none shows none.
	req := renderDetail(wsDetail(), renderOptions{part: "request", maxBody: DefaultMaxBodyBytes})
	if !strings.Contains(req, "#1 ") || strings.Contains(req, "#2 ") {
		t.Fatalf("request only:\n%s", req)
	}
	if none := renderDetail(wsDetail(), renderOptions{part: "none", maxBody: DefaultMaxBodyBytes}); strings.Contains(none, "#1 ") {
		t.Fatalf("none:\n%s", none)
	}
	// A small budget stops the list with a note.
	small := renderDetail(wsDetail(), renderOptions{part: "both", maxBody: 5})
	if !strings.Contains(small, "more captured messages not shown") {
		t.Fatalf("budget:\n%s", small)
	}
}

// The "not shown" note counts only the messages body would have listed.
func TestRenderMessagesNotShownCountsTheDirection(t *testing.T) {
	d := wsDetail()
	d.Messages = []capture.Message{
		{From: capture.FromClient, Size: 8, Data: []byte("client-1")},
		{From: capture.FromClient, Size: 8, Data: []byte("client-2")},
		{From: capture.FromServer, Size: 8, Data: []byte("server-1")},
		{From: capture.FromServer, Size: 8, Data: []byte("server-2")},
		{From: capture.FromClient, Size: 8, Data: []byte("client-3")},
	}
	for part, want := range map[string]string{"request": "[2 more", "response": "[1 more", "both": "[4 more"} {
		out := renderDetail(d, renderOptions{part: part, maxBody: 5})
		if !strings.Contains(out, want+" captured messages not shown") {
			t.Errorf("%s: want %q in:\n%s", part, want, out)
		}
	}
}

func TestRenderTCPAndPassthrough(t *testing.T) {
	tcp := &Detail{Exchange: capture.Exchange{
		ID: 9, Kind: capture.KindTCP, Scheme: "tcp", Host: "db.internal:5432", State: capture.StateDone,
		Error:    "read: connection reset by peer",
		Messages: []capture.Message{{From: capture.FromServer, Size: 6, Data: []byte("220 ok")}},
		Stream:   capture.StreamInfo{ServerBytes: 6, ServerMessages: 1},
	}}
	out := renderDetail(tcp, renderOptions{part: "both", maxBody: DefaultMaxBodyBytes})
	for _, want := range []string{"Exchange 9: TCP stream to db.internal:5432", "Error: read: connection reset", "220 ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "headers") {
		t.Errorf("a tcp stream rendered HTTP sections:\n%s", out)
	}
	pass := &Detail{Exchange: capture.Exchange{
		ID: 10, Kind: capture.KindTCP, Host: "bank.example:443", State: capture.StateDone,
		Stream: capture.StreamInfo{ClientBytes: 517, ServerBytes: 4000, SNI: "bank.example", Passthrough: true},
	}}
	out = renderDetail(pass, renderOptions{part: "both", maxBody: DefaultMaxBodyBytes})
	if !strings.Contains(out, "TLS passthrough") || !strings.Contains(out, "SNI: bank.example") || !strings.Contains(out, "517 bytes") {
		t.Errorf("passthrough:\n%s", out)
	}

	s := summarize(&pass.Exchange)
	if s.Kind != "tcp" || !s.Passthrough || s.StreamBytes != 4517 {
		t.Fatalf("summary %+v", s)
	}
	st := computeStats([]Exchange{pass.Exchange, wsDetail().Exchange}, 10)
	if st.ByKind["tcp"] != 1 || st.ByKind["ws"] != 1 || st.ByMethod[""] != 0 {
		t.Fatalf("stats %+v", st)
	}
}
