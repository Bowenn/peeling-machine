package proxy

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/bowen/peeling-machine/internal/transport"
)

// Inbound SOCKS5 (RFC 1928), sniffed on the proxy port (see listener.go).
// Only "no authentication" is offered: the proxy port is unauthenticated
// for HTTP too, and loopback-only unless the user opts in.
//
//   - CONNECT: the success reply goes out at once, as for an HTTP CONNECT,
//     and the tunnel is routed by what the client sends first (tunnel):
//     TLS is intercepted (or passed through), HTTP goes through the HTTP
//     loop, anything else is a raw TCP stream. Upstream failures show up
//     inside the tunnel (a 502, or a reset raw connection).
//   - UDP ASSOCIATE: datagrams are relayed and recorded (udp.go).
//   - BIND is not supported.
//
// Every destination goes through the upstream seam (s.Upstream, wrapped in
// transport.GuardSelf by main) with the client's address in the context,
// so a SOCKS5 client can neither reach our own ports nor, from another
// machine, this machine's loopback.

const (
	socksCmdConnect      = 0x01
	socksCmdBind         = 0x02
	socksCmdUDPAssociate = 0x03

	socksAtypIPv4   = 0x01
	socksAtypDomain = 0x03
	socksAtypIPv6   = 0x04

	socksRepSuccess         = 0x00
	socksRepFailure         = 0x01
	socksRepCmdUnsupported  = 0x07
	socksRepAtypUnsupported = 0x08

	socksMethodNone         = 0x00
	socksMethodNoAcceptable = 0xFF
)

// socksHandshakeTimeout bounds the greeting and the request.
const socksHandshakeTimeout = 30 * time.Second

func (s *Server) serveSOCKS(c net.Conn) {
	defer c.Close()
	t := s.conns.track(c)
	if t == nil {
		return // shutting down
	}
	defer t.release()
	ctx := withTracked(transport.WithClientAddr(context.Background(), c.RemoteAddr().String()), t)
	_ = c.SetDeadline(time.Now().Add(socksHandshakeTimeout))
	cmd, dest, err := socksHandshake(c)
	if err != nil {
		s.Logger.Debug("socks5 handshake", "client", c.RemoteAddr(), "err", err)
		return
	}
	_ = c.SetDeadline(time.Time{})
	switch cmd {
	case socksCmdConnect:
		if err := writeSOCKSReply(c, socksRepSuccess, nil); err != nil {
			return
		}
		s.tunnel(ctx, c, dest)
	case socksCmdUDPAssociate:
		s.serveUDPAssociate(ctx, c)
	default:
		_ = writeSOCKSReply(c, socksRepCmdUnsupported, nil)
	}
}

// errSOCKSReplied marks a handshake failure already answered on the wire.
var errSOCKSReplied = errors.New("socks5: refused")

// socksHandshake reads the greeting (choosing no authentication) and the
// request, and returns the command and its destination as host:port.
func socksHandshake(rw io.ReadWriter) (byte, string, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(rw, hdr[:]); err != nil {
		return 0, "", err
	}
	if hdr[0] != socksVersion {
		return 0, "", fmt.Errorf("socks version %d", hdr[0])
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(rw, methods); err != nil {
		return 0, "", err
	}
	if !containsByte(methods, socksMethodNone) {
		_, _ = rw.Write([]byte{socksVersion, socksMethodNoAcceptable})
		return 0, "", fmt.Errorf("client offers no supported auth method (%x): only no-auth is supported", methods)
	}
	if _, err := rw.Write([]byte{socksVersion, socksMethodNone}); err != nil {
		return 0, "", err
	}

	var req [4]byte
	if _, err := io.ReadFull(rw, req[:]); err != nil {
		return 0, "", err
	}
	if req[0] != socksVersion {
		return 0, "", fmt.Errorf("socks request version %d", req[0])
	}
	host, err := readSOCKSAddr(rw, req[3])
	if err != nil {
		if errors.Is(err, errAtyp) {
			_ = writeSOCKSReply(rw, socksRepAtypUnsupported, nil)
			return 0, "", errSOCKSReplied
		}
		return 0, "", err
	}
	var port [2]byte
	if _, err := io.ReadFull(rw, port[:]); err != nil {
		return 0, "", err
	}
	return req[1], net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port[:])))), nil
}

var errAtyp = errors.New("socks5: unsupported address type")

// readSOCKSAddr reads DST.ADDR of type atyp.
func readSOCKSAddr(r io.Reader, atyp byte) (string, error) {
	switch atyp {
	case socksAtypIPv4, socksAtypIPv6:
		n := 4
		if atyp == socksAtypIPv6 {
			n = 16
		}
		ip := make(net.IP, n)
		if _, err := io.ReadFull(r, ip); err != nil {
			return "", err
		}
		return ip.String(), nil
	case socksAtypDomain:
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return "", err
		}
		name := make([]byte, l[0])
		if _, err := io.ReadFull(r, name); err != nil {
			return "", err
		}
		if len(name) == 0 {
			return "", errors.New("socks5: empty domain name")
		}
		return string(name), nil
	}
	return "", errAtyp
}

// appendSOCKSAddr appends ATYP, ADDR and PORT for addr (nil: 0.0.0.0:0).
func appendSOCKSAddr(b []byte, addr net.Addr) []byte {
	var ip net.IP
	port := 0
	switch a := addr.(type) {
	case *net.TCPAddr:
		ip, port = a.IP, a.Port
	case *net.UDPAddr:
		ip, port = a.IP, a.Port
	}
	if ip4 := ip.To4(); ip4 != nil || ip == nil {
		if ip4 == nil {
			ip4 = net.IPv4zero.To4()
		}
		b = append(b, socksAtypIPv4)
		b = append(b, ip4...)
	} else {
		b = append(b, socksAtypIPv6)
		b = append(b, ip.To16()...)
	}
	return binary.BigEndian.AppendUint16(b, uint16(port))
}

func writeSOCKSReply(w io.Writer, rep byte, bound net.Addr) error {
	_, err := w.Write(appendSOCKSAddr([]byte{socksVersion, rep, 0}, bound))
	return err
}

func containsByte(b []byte, v byte) bool {
	for _, x := range b {
		if x == v {
			return true
		}
	}
	return false
}
