package config

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	ProxyAddr  string
	APIAddr    string
	CADir      string
	BufferSize int
	BodyCap    int64
	// MessageCap caps the messages kept per stream exchange (ws, tcp,
	// udp); their bytes are capped by BodyCap.
	MessageCap     int
	UpstreamHTTP   string
	UpstreamSOCKS5 string
	ProxiesConfig  string
	HoldTimeout    time.Duration
	// KeepAliveTimeout closes an HTTP connection (plain, or a tunnel
	// serving HTTP) waiting this long for its next request;
	// StreamIdleTimeout closes a raw TCP, TLS passthrough or upgraded
	// connection after this long with no bytes either way. 0 turns one
	// off.
	KeepAliveTimeout  time.Duration
	StreamIdleTimeout time.Duration
	// MaxUDPAssociations caps concurrent SOCKS5 UDP associations; 0: no
	// limit.
	MaxUDPAssociations int
	// TLSPassthrough is a comma-separated list of host globs whose TLS is
	// tunneled undecrypted; TLSPassthroughFile adds the globs in a file
	// (one per line), reloaded when it changes.
	TLSPassthrough     string
	TLSPassthroughFile string
	// Rewrites is the rewrite rules file (docs/rewrites.md); empty keeps
	// rules in memory only.
	Rewrites string
	// Protocols is the protocol decoders file (docs/protocols.md); empty
	// keeps them in memory only.
	Protocols string
	// Locales is the folder of outside language files (docs/i18n.md);
	// empty means LocalesDir's default, locales in CADir.
	Locales string

	// Store is "ring" (in memory, BufferSize exchanges) or "sqlite"
	// (StorePath, kept across restarts).
	Store string
	// StorePath is the SQLite database; empty means captures.db in CADir.
	StorePath string
	// StoreMaxRows and StoreMaxAge are the SQLite retention limits; 0
	// turns one off.
	StoreMaxRows int
	StoreMaxAge  time.Duration
}

// StoreFile is the SQLite capture database: StorePath, or captures.db in
// the CA directory.
func (c Config) StoreFile() string {
	if c.StorePath != "" {
		return c.StorePath
	}
	return filepath.Join(c.CADir, "captures.db")
}

// LocalesDir is the folder of outside language files: Locales, or locales
// in the CA directory. explicit says Locales named it (a missing folder is
// then worth a warning; the default one needn't exist).
func (c Config) LocalesDir() (dir string, explicit bool) {
	if strings.TrimSpace(c.Locales) != "" {
		return c.Locales, true
	}
	return filepath.Join(c.CADir, "locales"), false
}

func Default() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, err
	}
	return Config{
		// Loopback only by default: the proxy is unauthenticated and the API
		// holds decrypted traffic. Other interfaces are an explicit opt-in.
		ProxyAddr:  "127.0.0.1:8080",
		APIAddr:    "127.0.0.1:9090",
		CADir:      filepath.Join(home, ".peeling-machine"),
		BufferSize: 1000,
		BodyCap:    1 << 20,
		MessageCap: 10000,
		// A breakpoint hold nobody decides is released after this long.
		HoldTimeout: 2 * time.Minute,
		// The proxy's defaults (proxy.DefaultKeepAliveTimeout, …; see
		// internal/proxy/idle.go and udp.go for why).
		KeepAliveTimeout:   5 * time.Minute,
		StreamIdleTimeout:  time.Hour,
		MaxUDPAssociations: 32,
		Store:              "ring",
		// The database holds decrypted traffic: keep a week by default.
		StoreMaxRows: 100000,
		StoreMaxAge:  7 * 24 * time.Hour,
	}, nil
}

// IsLoopbackAddr reports whether a listen address ("host:port") binds only
// to the loopback interface. An empty host, 0.0.0.0 or :: binds every
// interface and is not loopback. Hostnames other than "localhost" are
// treated as non-loopback, since they may resolve to a LAN address.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
