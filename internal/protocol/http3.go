package protocol

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"time"

	"netscope/internal/buildinfo"
	"netscope/internal/quicdial"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func (e Engine) http3Request(parent context.Context, p prepared) (r Report) {
	t := newRecorder()
	defer t.snapshot(&r)
	r = Report{Mode: HTTP, Target: origin(p.target), Route: "Direct · HTTP/3 only", DNSPosition: "Local resolver (or IP literal); no proxy", Request: 1, State: "Complete"}
	ctx, cancel := context.WithTimeout(parent, p.config.Timeout)
	defer cancel()
	cfg := e.tlsConfig()
	cfg.MinVersion = tls.VersionTLS13
	cfg.MaxVersion = 0
	cfg.NextProtos = []string{"h3"}
	cfg.ServerName = p.target.Hostname()
	cfg.ClientSessionCache = nil
	port := p.target.Port()
	if port == "" {
		port = "443"
	}
	t.begin("quic", "QUIC handshake", "DNS + UDP + TLS 1.3, no 0-RTT")
	conn, closeConn, err := quicdial.Dial(ctx, p.target.Hostname(), port, cfg, &quic.Config{HandshakeIdleTimeout: 5 * time.Second, MaxIdleTimeout: 10 * time.Second, MaxIncomingStreams: 1, MaxIncomingUniStreams: 8, InitialStreamReceiveWindow: 64 << 10, MaxStreamReceiveWindow: 128 << 10, InitialConnectionReceiveWindow: 128 << 10, MaxConnectionReceiveWindow: 256 << 10})
	if err != nil {
		t.end("quic", "Failed", classify(err))
		endError(ctx, &r, err)
		return
	}
	defer closeConn()
	st := conn.ConnectionState()
	defer func() {
		v := conn.ConnectionStats()
		r.QUIC = &QUICStats{Version: st.Version.String(), MinRTT: v.MinRTT, LatestRTT: v.LatestRTT, SmoothedRTT: v.SmoothedRTT, MeanDeviation: v.MeanDeviation, CongestionWindow: v.CongestionWindow, BytesSent: v.BytesSent, BytesReceived: v.BytesReceived, PacketsSent: v.PacketsSent, PacketsReceived: v.PacketsReceived, BytesLost: v.BytesLost, PacketsLost: v.PacketsLost}
	}()
	t.end("quic", "OK", fmt.Sprintf("QUIC %s · %s", st.Version, st.TLS.NegotiatedProtocol))
	t.remote = conn.RemoteAddr().String()
	r.TLS = certInfo(st.TLS, nil)
	if st.TLS.NegotiatedProtocol != "h3" || st.Used0RTT {
		endError(ctx, &r, errProtocol)
		return
	}
	tr := &http3.Transport{DisableCompression: true, MaxResponseHeaderBytes: 32 << 10}
	// One fresh connection and one request; no RoundTrip retry, redirect or fallback.
	client := tr.NewClientConn(conn)
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace(t)), http.MethodGet, p.target.String(), nil)
	if err != nil {
		endError(ctx, &r, err)
		return
	}
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.RoundTrip(req)
	if err != nil {
		endError(ctx, &r, err)
		return
	}
	defer resp.Body.Close()
	fillResponse(&r, resp, t)
	if resp.ProtoMajor != 3 {
		endError(ctx, &r, errProtocol)
		return
	}
	t.begin("body", "Response body", "Up to 1 MiB")
	start := time.Now()
	reader := &timingReader{r: io.LimitReader(resp.Body, maxBody+1), start: t.start}
	r.Bytes, err = io.Copy(io.Discard, reader)
	r.Reads = reader.finish()
	r.HasBody = true
	r.BodyTime = time.Since(start)
	if err != nil {
		endError(ctx, &r, err)
		t.end("body", r.State, r.Error)
		return
	}
	if r.Bytes > maxBody {
		r.State = "Limited"
		r.Limit = "Body cap reached; not a full transfer"
		t.end("body", "Limited", r.Limit)
	} else {
		r.BodyComplete = true
		t.end("body", "OK", "EOF reached")
	}
	return
}
