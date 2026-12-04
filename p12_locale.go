package main

func init() {
	for k, v := range map[string]string{
		"DNSSEC evidence":      "DNSSEC 证据",
		"DNSSEC Secure":        "DNSSEC 验证通过",
		"DNSSEC Bogus":         "DNSSEC 验证失败",
		"DNSSEC Indeterminate": "DNSSEC 无法判定",
		"local validation":     "本地验证",
		"Trust anchor":         "信任锚",
		"Validated zone":       "已验证区域",
		"RRsets verified":      "个 RRset 已验证",
		"Validation detail":    "验证详情",
		"queried answer RRset, CNAME chain, and DNSKEY/DS chain verified locally":           "查询应答 RRset、CNAME 链及 DNSKEY/DS 信任链均已本地验证",
		"NXDOMAIN requires independently validated NSEC/NSEC3 denial proofs; not validated": "NXDOMAIN 需要独立验证 NSEC/NSEC3 否定证明，目前未验证",
		"resolver returned SERVFAIL; no authenticated DNSSEC conclusion can be drawn":       "解析器返回 SERVFAIL，无法得出经过认证的 DNSSEC 结论",
		"DNS response was not suitable for independent positive-answer validation":          "DNS 响应不适用于独立正向应答验证",
		"Local QUIC fault lab": "本机 QUIC 故障实验室",
		"LOOPBACK ONLY":        "仅限回环地址",
		"Starts a temporary HTTP/3 server and sends one request through a local UDP relay. No public endpoint, system route, firewall or proxy settings are touched.": "启动临时 HTTP/3 服务，并通过本机 UDP 中继发送请求。不访问公网端点，不修改系统路由、防火墙或代理设置。",
		"Packet loss": "丢包率",
		"Added delay": "附加延迟",
		"Jitter":      "抖动",
		"Fixed seed · maximum 4,096 UDP packets · 8 MiB · 5 s request deadline · 20% loss ceiling. Packet reordering, TCP stream corruption and operating-system packet shaping are not simulated.": "固定随机种子 · 最多 4,096 个 UDP 包 · 8 MiB · 请求超时 5 秒 · 丢包上限 20%。不模拟包乱序、TCP 流损坏或操作系统级流量整形。",
		"Run local QUIC test":                                         "运行本机 QUIC 测试",
		"Running isolated QUIC fault test…":                           "正在运行隔离 QUIC 故障测试…",
		"Client → server: %d forwarded · %d dropped · %d B":           "客户端 → 服务端：转发 %d · 丢弃 %d · %d B",
		"Server → client: %d forwarded · %d dropped · %d B":           "服务端 → 客户端：转发 %d · 丢弃 %d · %d B",
		"Applied: %.0f%% loss · %d ms delay · %d ms jitter · seed %d": "已应用：丢包 %.0f%% · 延迟 %d ms · 抖动 %d ms · 随机种子 %d",
		"Relay counters include injected loss and queue/budget drops; QUIC loss counters are independent protocol observations.": "中继计数包含注入丢包、队列丢弃及预算丢弃；QUIC 丢包计数是独立的协议层观测。",
	} {
		zh[k] = v
	}
}
