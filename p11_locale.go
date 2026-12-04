package main

func init() {
	for k, v := range map[string]string{
		"QUIC transport evidence": "QUIC 传输证据",
		"Smoothed RTT":            "平滑 RTT", "Minimum RTT": "最小 RTT", "Latest RTT": "最新 RTT", "RTT variation": "RTT 变化估计", "Congestion window": "拥塞窗口", "QUIC bytes sent": "QUIC 发送字节", "QUIC bytes received": "QUIC 接收字节", "Packets sent": "发送包数", "Packets received": "接收包数", "Declared lost packets": "当前判定丢失包数",
		"Snapshot before teardown. QUIC loss declarations can be revised; not IP packet loss or physical link traffic.": "连接关闭前快照；QUIC 丢失判定可能修正，不等同于 IP 丢包率或物理链路流量。",
		"Request DNSSEC evidence (DO)":                                         "请求 DNSSEC 证据（DO）",
		"Cache observation: three queries, 2 s apart":                          "缓存观测：三次查询，间隔 2 秒",
		"Cache observation requires one explicit resolver and one record type": "缓存观测需要一个显式解析器和一种记录类型",
		"DNSSEC evidence requires an explicit resolver":                        "DNSSEC 证据需要显式解析器",
		"Observed minimum answer TTL":                                          "观测到的最小应答 TTL",
		"TTL changes may reflect cache aging, refresh, or changed answers; not proof of a cache hit. Minimum includes the alias chain.": "TTL 变化可能来自缓存老化、刷新或应答变化，不能证明缓存命中；最小值包含别名链。",
		"Reuse saved plan": "复用归档计划",
		"Plan copied from archive; review target path and credentials, then authorize again.": "已从归档复制计划；请检查目标路径和凭据，再重新授权。",
	} {
		zh[k] = v
	}
}
