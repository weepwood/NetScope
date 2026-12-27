package main

func init() {
	for k, v := range map[string]string{
		"Native ICMP route": "原生 ICMP 路由",
		"Native ICMP routes are unavailable on Windows.":                                "Windows 不支持原生 ICMP 路由。",
		"Plan copied without the unsupported native route. Review and authorize again.": "已复制计划并移除本机不支持的原生路由步骤，请检查并重新授权。",
		"Native raw-socket route tracing is disabled on Windows; use system tracert.":   "Windows 已禁用原生路由追踪，请使用系统 tracert。",
		"Windows uses tracert.exe: three probes per hop, 500 ms per-probe timeout, 60 s overall (120 s for 10-round mode). Slow routes may finish fewer rounds; native raw-socket tracing is disabled.": "Windows 使用系统 tracert.exe，每跳探测 3 次，单次超时 500 毫秒。总时限 60 秒，10 轮模式为 120 秒。慢速路由可能无法完成所有轮次，原生路由追踪已禁用。",
		"Native ICMP: up to 100 hop probes, 120 s overall; no privilege escalation.": "原生 ICMP：最多 100 个逐跳探测，总时限 120 秒；不自动提权。",
		"HTTP/3 only (QUIC)": "仅 HTTP/3（QUIC）",
		"Direct HTTPS over QUIC only; no TCP fallback, proxy or 0-RTT.":       "仅直连 HTTPS over QUIC；不回退 TCP，不使用代理或 0-RTT。",
		"HTTP/3 requires direct HTTPS, no proxy, repeat or HTTP/1.1 override": "HTTP/3 需要直连 HTTPS，不支持代理、重复请求或 HTTP/1.1 覆盖。",
		"QUIC handshake": "QUIC 握手",
		"Active binary echo (authorized echo service only)":                           "主动二进制回显（仅限已授权回显服务）",
		"I authorize this exact echo endpoint":                                        "我授权此明确的回显端点",
		"Authorize the exact echo endpoint first":                                     "请先授权此明确的回显端点",
		"16 bytes per challenge · at most 60 · 2 s response deadline · no reconnect.": "每次挑战 16 字节，最多 60 次，响应时限 2 秒，不自动重连。",
		"Echo: %d/%d matched · %d bytes sent":                                         "回显：%d/%d 匹配 · 已发送 %d 字节",
		"TCP echo response mismatch":                                                  "TCP 回显内容不匹配",
		"TCP echo response timed out":                                                 "TCP 回显超时",
		"TCP echo write failed":                                                       "TCP 回显写入失败",
		"Skip TCP samples":                                                            "跳过 TCP 采样",
		"TCP samples":                                                                 "TCP 采样次数",
		"Sequential: connection → optional TCP → optional route → optional HTTP/SSE/HTTP3. Up to 180 s; protocol uses system address selection.": "顺序执行：连接 → 可选 TCP → 可选路由 → 可选 HTTP/SSE/HTTP3。最多 180 秒；协议阶段使用系统地址选择。",
		"HTTP/3 response headers absent": "未观测到 HTTP/3 响应头",
		"System lookup may use hosts files and caches. Enter IP[:port], HTTPS DoH URL tls://host[:port] for DoT or quic://host[:port] for DoQ. Encrypted queries verify TLS; no proxy or cleartext fallback. Endpoint hostnames may require system DNS.": "系统解析可能使用 hosts 和缓存。支持 IP[:端口]、HTTPS DoH、tls://主机[:端口] DoT、quic://主机[:端口] DoQ。加密查询验证 TLS，不使用代理或明文回退；端点主机名仍可能需要系统解析。",
	} {
		zh[k] = v
	}
}
