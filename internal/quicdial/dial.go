// Package quicdial shares bounded direct QUIC connection establishment.
package quicdial

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"strconv"

	"github.com/quic-go/quic-go"
)

func Dial(ctx context.Context, host, port string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, func(), error) {
	n, e := strconv.Atoi(port)
	if e != nil || n < 1 || n > 65535 {
		return nil, nil, errors.New("invalid QUIC port")
	}
	if e = ctx.Err(); e != nil {
		return nil, nil, e
	}
	var ips []netip.Addr
	if ip, e := netip.ParseAddr(host); e == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, e = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if e != nil {
			return nil, nil, e
		}
	}
	// Explicitly use one resolved unicast destination; no retries or family fallback.
	var chosen netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.IsValid() && ip.Zone() == "" && !ip.IsUnspecified() && !ip.IsMulticast() && ip.String() != "255.255.255.255" {
			chosen = ip
			break
		}
	}
	if !chosen.IsValid() {
		return nil, nil, errors.New("no usable QUIC address")
	}
	if e = ctx.Err(); e != nil {
		return nil, nil, e
	}
	network, bind := "udp4", net.IPv4zero
	if chosen.Is6() {
		network, bind = "udp6", net.IPv6unspecified
	}
	socket, e := net.ListenUDP(network, &net.UDPAddr{IP: bind})
	if e != nil {
		return nil, nil, e
	}
	tr := &quic.Transport{Conn: socket}
	closeAll := func() { tr.Close(); socket.Close() }
	c, e := tr.Dial(ctx, &net.UDPAddr{IP: net.IP(chosen.AsSlice()), Port: n}, tlsCfg, cfg)
	if e != nil {
		closeAll()
		return nil, nil, e
	}
	return c, func() { c.CloseWithError(0, ""); closeAll() }, nil
}
