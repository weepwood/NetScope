package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const maxDNSWire = 65535

func encryptedResolver(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u == nil || len(raw) > 512 || u.User != nil || u.Opaque != "" || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid encrypted DNS endpoint")
	}
	if u.Scheme != "https" && u.Scheme != "tls" && u.Scheme != "quic" {
		return "", errors.New("use HTTPS for DoH, tls:// for DoT or quic:// for DoQ")
	}
	host, e := Host(strings.ToLower(u.Hostname()))
	if e != nil {
		return "", errors.New("invalid DNS endpoint host")
	}
	port := u.Port()
	if port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid DNS endpoint port")
		}
		port = strconv.Itoa(n)
	}
	if u.Scheme == "tls" || u.Scheme == "quic" {
		if u.Path != "" && u.Path != "/" {
			return "", errors.New("DoT/DoQ endpoint must not contain a path")
		}
		if port == "" {
			port = "853"
		}
		u.Path = ""
		u.RawPath = ""
	} else if port == "443" {
		port = ""
	}
	if u.Scheme == "https" && u.Path == "" {
		u.Path = "/dns-query"
	}
	u.Host = host
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	}
	return u.String(), nil
}
func resolverLabel(raw string) string {
	if !strings.Contains(raw, "://") {
		return raw
	}
	u, e := url.Parse(raw)
	if e != nil {
		return "Encrypted DNS"
	}
	return u.Scheme + "://" + u.Host
}
func encryptedExchange(ctx context.Context, server string, wire []byte, trust *tls.Config) ([]byte, string, error) {
	u, e := url.Parse(server)
	if e != nil {
		return nil, "", errors.New("invalid encrypted DNS endpoint")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if trust != nil {
		cfg.RootCAs = trust.RootCAs
	}
	if u.Scheme == "quic" {
		return doqExchange(ctx, u, wire, cfg)
	}
	if u.Scheme == "https" {
		tr := &http.Transport{TLSClientConfig: cfg, ForceAttemptHTTP2: true, DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 16 << 10}
		defer tr.CloseIdleConnections()
		c := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, server, bytes.NewReader(wire))
		if e != nil {
			return nil, "DoH", errors.New("invalid DoH request")
		}
		// No request replay, credentials, environment proxy, redirects or cleartext fallback.
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/dns-message")
		req.Header.Set("Accept", "application/dns-message")
		req.Header.Set("Accept-Encoding", "identity")
		resp, e := c.Do(req)
		if e != nil {
			return nil, "DoH", encryptedError(ctx, e)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, "DoH", fmt.Errorf("DoH HTTP status %d", resp.StatusCode)
		}
		media, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if e != nil || media != "application/dns-message" || resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity" {
			return nil, "DoH", errors.New("invalid DoH response media type or encoding")
		}
		data, e := io.ReadAll(io.LimitReader(resp.Body, maxDNSWire+1))
		if e != nil {
			return nil, "DoH", encryptedError(ctx, e)
		}
		if len(data) > maxDNSWire {
			return nil, "DoH", errors.New("DoH response exceeds 65535 bytes")
		}
		return data, "DoH · " + resp.Proto, nil
	}
	cfg.ServerName = u.Hostname()
	conn, e := (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", u.Host)
	if e != nil {
		return nil, "DoT", encryptedError(ctx, e)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	data := binary.BigEndian.AppendUint16(nil, uint16(len(wire)))
	data = append(data, wire...)
	if n, e := conn.Write(data); e != nil || n != len(data) {
		return nil, "DoT", encryptedError(ctx, e)
	}
	var header [2]byte
	if _, e = io.ReadFull(conn, header[:]); e != nil {
		return nil, "DoT", encryptedError(ctx, e)
	}
	reply := make([]byte, int(binary.BigEndian.Uint16(header[:])))
	if _, e = io.ReadFull(conn, reply); e != nil {
		return nil, "DoT", encryptedError(ctx, e)
	}
	return reply, "DoT", nil
}
func encryptedError(ctx context.Context, e error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ne net.Error
	if errors.As(e, &ne) && ne.Timeout() {
		return context.DeadlineExceeded
	}
	return errors.New("encrypted DNS exchange failed (TLS verification or transport)")
}
