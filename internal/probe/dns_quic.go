package probe

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"github.com/quic-go/quic-go"
	"io"
	"net/url"
	"netscope/internal/quicdial"
	"time"
)

func doqExchange(ctx context.Context, u *url.URL, wire []byte, cfg *tls.Config) ([]byte, string, error) {
	cfg.MinVersion = tls.VersionTLS13
	cfg.ServerName = u.Hostname()
	cfg.NextProtos = []string{"doq"}
	cfg.ClientSessionCache = nil
	conn, closeConn, e := quicdial.Dial(ctx, u.Hostname(), u.Port(), cfg, &quic.Config{HandshakeIdleTimeout: 3 * time.Second, MaxIdleTimeout: 4 * time.Second, MaxIncomingStreams: 1, MaxIncomingUniStreams: 1, InitialStreamReceiveWindow: 64 << 10, MaxStreamReceiveWindow: 128 << 10, InitialConnectionReceiveWindow: 128 << 10, MaxConnectionReceiveWindow: 256 << 10})
	if e != nil {
		return nil, "DoQ", encryptedError(ctx, e)
	}
	defer closeConn()
	st := conn.ConnectionState()
	if st.TLS.NegotiatedProtocol != "doq" || st.Used0RTT {
		return nil, "DoQ", errors.New("DoQ negotiation failed")
	}
	stream, e := conn.OpenStreamSync(ctx)
	if e != nil {
		return nil, "DoQ", encryptedError(ctx, e)
	}
	stop := context.AfterFunc(ctx, func() { stream.CancelRead(0); stream.CancelWrite(0) })
	defer stop()
	if d, ok := ctx.Deadline(); ok {
		stream.SetDeadline(d)
	}
	data := append(binary.BigEndian.AppendUint16(nil, uint16(len(wire))), wire...)
	if n, e := stream.Write(data); e != nil || n != len(data) {
		return nil, "DoQ", encryptedError(ctx, e)
	}
	if e = stream.Close(); e != nil {
		return nil, "DoQ", encryptedError(ctx, e)
	}
	var h [2]byte
	if _, e = io.ReadFull(stream, h[:]); e != nil {
		return nil, "DoQ", encryptedError(ctx, e)
	}
	reply := make([]byte, int(binary.BigEndian.Uint16(h[:])))
	if _, e = io.ReadFull(stream, reply); e != nil {
		return nil, "DoQ", encryptedError(ctx, e)
	}
	// Exactly one message per stream and FIN required; no trailing data.
	var extra [1]byte
	if n, e := io.ReadFull(stream, extra[:]); n != 0 || e != io.EOF {
		return nil, "DoQ", errors.New("DoQ response has trailing data or missing FIN")
	}
	return reply, "DoQ · " + st.Version.String(), nil
}
