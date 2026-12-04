package main

func init() {
	zh["Use up to two comma-separated DNS endpoints"] = "最多输入两个以逗号分隔的 DNS 端点"
	zh["Skip system DNS lookup"] = "跳过系统 DNS 查询"
	zh["Enter at least one explicit DNS endpoint"] = "请输入至少一个指定 DNS 端点"
	zh["System lookup may use hosts files and caches. Enter IP[:port], HTTPS DoH URL or tls://host[:port] for DoT. Encrypted queries verify TLS; no proxy or cleartext fallback. Endpoint hostnames may require system DNS."] = "系统解析可能使用 hosts 和缓存。支持 IP[:端口]、HTTPS DoH 地址或 tls://主机[:端口]。加密查询验证 TLS，不使用代理或明文回退；端点主机名仍可能需要系统 DNS 解析。"
	zh["Different observed address sets"] = "观测地址集合不同"
	zh["Matching observed address sets"] = "观测地址集合一致"
	zh["Address comparison ignores TTL and order; resolver differences are not proof of DNS manipulation."] = "地址对照忽略 TTL 和顺序；解析器结果差异不能证明 DNS 被篡改。"
}

func init() {
	for k, v := range map[string]string{"TCP Hold": "TCP 长连接观察", "TCP connection observation": "TCP 连接观测", "No connection observation yet": "暂无连接观测", "One authorized TCP connection; no application writes or keepalive. Receive cap 64 KiB. Silence does not prove the path is healthy.": "仅建立一条已授权 TCP 连接，不发送应用数据、不启用保活；接收上限 64 KiB。静默不能证明线路健康。", "Peer closure can be normal for an application. An observation deadline is not a guarantee of ongoing connectivity.": "对端关闭可能是正常应用行为；达到观察时限不能保证连接始终可用。", "Peer closed the connection": "对端关闭连接", "Observation deadline reached": "达到观察时限", "TCP read failed": "TCP 读取失败", "Receive byte cap reached": "达到接收字节上限", "TCP handshake failed": "TCP 握手失败", "TCP handshake timed out": "TCP 握手超时", "Observation canceled": "观测已取消", "External deadline reached": "外部截止时限已到达", "TCP hold requires one address family": "TCP 长连接观察仅支持单个地址族"} {
		zh[k] = v
	}
}

func init() {
	zh["Paced route: 10 rounds × 10 hops, 1 s between rounds, 120 s overall. System traceroute, not native MTR."] = "节奏路由：10 轮 × 10 跳，轮间隔 1 秒，总时限 120 秒。使用系统 traceroute，并非原生 MTR。"
}
