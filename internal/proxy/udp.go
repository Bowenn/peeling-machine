package proxy

import (
	"context"
	"net"
)

func (s *Server) serveUDPAssociate(ctx context.Context, c net.Conn) {
	_ = writeSOCKSReply(c, socksRepCmdUnsupported, nil)
}
