package main

import (
	"fmt"
	"strconv"
	"strings"

	"netscope/internal/protocol"
)

// Only match the recorder's numeric messages in full. Never replace text
// inside a host, certificate, URL, user input, or copied diagnostic report.
var protocolNumbers = [...]string{
	"%s address(es)", "%s addresses", "%s bytes",
	"WebSocket close code %s", "Peer closed normally (%s)",
	"SSE requires HTTP 200; received %s", "WebSocket upgrade failed (HTTP %s)",
}

func (a *workspace) protocolMessage(s string) string {
	if a.prefs.Language != 1 {
		return s
	}
	if translated, ok := zh[s]; ok {
		return translated
	}
	for _, pattern := range protocolNumbers {
		start, end, _ := strings.Cut(pattern, "%s")
		n, ok := strings.CutPrefix(s, start)
		if !ok {
			continue
		}
		n, ok = strings.CutSuffix(n, end)
		if !ok {
			continue
		}
		if _, err := strconv.ParseUint(n, 10, 64); err == nil {
			return fmt.Sprintf(a.tr(pattern), n)
		}
	}
	return s
}

func (a *workspace) spanDetail(span protocol.Span) string {
	detail := strings.TrimSuffix(span.Detail, " · ")
	if a.prefs.Language != 1 {
		return detail
	}
	const sep = " · "
	switch span.Name {
	case "Client DNS", "Target DNS (local)", "Acquire connection", "TCP connect", "SOCKS5 connection":
		// For these spans the first field is the observed host or endpoint.
		host, rest, ok := strings.Cut(detail, sep)
		if !ok {
			return detail
		}
		info, failure, hasFailure := strings.Cut(rest, sep)
		text := host + sep + a.protocolMessage(info)
		if hasFailure {
			text += sep + a.protocolMessage(failure)
		}
		return text
	case "Response body", "WebSocket observation", "SSE observation", "QUIC handshake":
		start, result, ok := strings.Cut(detail, sep)
		if ok {
			return a.tr(start) + sep + a.protocolMessage(result)
		}
	case "Response headers":
		return detail
	}
	return a.protocolMessage(detail)
}

func init() {
	for key, value := range map[string]string{
		"HTTP %d is an error response.": "收到 HTTP %d 错误响应。",
		"Handshake %d":                  "第 %d 次握手",
		"enter a valid target URL":      "请输入有效的目标网址。",
		"invalid URL; no embedded credentials, fragment or zone ID": "网址无效。请移除登录信息、片段或区域标识。",
		"expected http / https URL":                                 "请输入以 http:// 或 https:// 开头的网址。",
		"expected ws / wss URL":                                     "请输入以 ws:// 或 wss:// 开头的网址。",
		"expected https URL":                                        "请输入 HTTPS 网址。",
		"invalid port":                                              "端口无效。",
		"TLS target must be a host or host:port":                    "请输入主机名或主机名和端口。",
		"invalid mode":                                              "所选模式无效。",
		"invalid proxy credentials":                                 "代理登录信息无效。",
		"WebSocket message exceeds 4096 bytes":                      "WebSocket 消息超过 4096 字节。",
		"standalone TLS inspection is direct only":                  "单独检查 TLS 时只支持直连。",
		"proxy must be http://, https:// or socks5:// host:port (no credentials in URL)": "请输入带协议和端口的 HTTP、HTTPS 或 SOCKS5 代理地址，地址中不能包含登录信息。",
		"proxy requires an explicit port and no path/query":                              "请指定代理端口，并移除路径和查询参数。",
		"proxy username is required":                                                     "请输入代理用户名。",
		"local target DNS is supported only with SOCKS5":                                 "只有 SOCKS5 支持在本地解析目标。",
		"HTTP proxy username cannot contain a colon":                                     "HTTP 代理用户名不能包含冒号。",
		"enter a proxy endpoint first":                                                   "请先输入代理地址。",
		"deadline must be 50 ms to 60 s":                                                 "时限应在 50 毫秒至 60 秒之间。",
		"Deadline exceeded":                                                              "已超过时限",
		"Connection refused":                                                             "连接被拒绝",
		"Connection reset":                                                               "连接被重置",
		"Network or host unreachable":                                                    "网络或主机不可达",
		"Unexpected EOF":                                                                 "数据流提前结束",
		"Peer closed connection":                                                         "对端已关闭连接",
		"TLS certificate hostname mismatch":                                              "TLS 证书与主机名不匹配",
		"TLS certificate authority not trusted":                                          "TLS 证书颁发机构不受信任",
		"TLS certificate expired or not yet valid":                                       "TLS 证书已过期或尚未生效",
		"TLS certificate invalid":                                                        "TLS 证书无效",
		"TLS certificate verification failed":                                            "TLS 证书验证失败",
		"DNS name not found":                                                             "未找到该域名",
		"DNS timeout":                                                                    "DNS 解析超时",
		"DNS lookup failed":                                                              "DNS 解析失败",
		"Network timeout":                                                                "网络超时",
		"Protocol or connection error (raw upstream text omitted)":                       "协议或连接错误，已省略上游原文",
		"%s address(es)":                                                                 "%s 个地址",
		"%s addresses":                                                                   "%s 个地址",
		"%s bytes":                                                                       "%s 字节",
		"Up to 1 MiB":                                                                    "最多 1 MiB",
		"EOF reached":                                                                    "已读取至末尾",
		"Body cap reached; not a full transfer":                                          "正文达到读取上限，未完整传输",
		"DNS + UDP + TLS 1.3, no 0-RTT":                                                  "DNS + UDP + TLS 1.3，未使用 0-RTT",
		"20 events / 1 MiB":                                                              "20 个事件 / 1 MiB",
		"20 messages / 1 MiB":                                                            "20 条消息 / 1 MiB",
		"SSE requires HTTP 200; received %s":                                             "SSE 需要 HTTP 200，实际收到 %s",
		"SSE requires text/event-stream":                                                 "SSE 要求响应类型为 text/event-stream",
		"Compressed SSE is not decoded in this inspector":                                "此工具不解码压缩的 SSE 数据",
		"SSE byte limit reached":                                                         "已达到 SSE 数据量上限",
		"Event count reached":                                                            "已达到事件数量上限",
		"SSE line exceeds 32 KiB":                                                        "单行 SSE 数据超过 32 KiB",
		"Stream ended at EOF":                                                            "数据流已结束",
		"Stream ended before a complete data event":                                      "数据流结束时尚未收到完整的数据事件",
		"WebSocket upgrade failed (HTTP %s)":                                             "WebSocket 升级失败（HTTP %s）",
		"WebSocket close code %s":                                                        "WebSocket 关闭码 %s",
		"Peer closed normally (%s)":                                                      "对端正常关闭（%s）",
		"WebSocket byte limit reached":                                                   "已达到 WebSocket 数据量上限",
		"Message count reached":                                                          "已达到消息数量上限",
	} {
		zh[key] = value
	}
}
