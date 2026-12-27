package main

type pageSpec struct {
	label, title, description string
	icon                      int
	topics                    string // Static search terms only. Do not index targets or saved input.
}

var pages = [...]pageSpec{
	{"Diagnostics", "Connection diagnostics", "Inspect a real connection, layer by layer.", 0, "connection connect 连接诊断"},
	{"History", "History", "Search and export local diagnostic summaries.", 1, "f6 export csv markdown json summary retention cleanup 导出 统计 保留 清理"},
	{"About", "About NetScope", "A local-first native network toolkit.", 2, "version 版本"},
	{"Connectivity", "Connectivity", "Measure TCP and ICMP latency, including IPv4 / IPv6.", 3, "ping tcp icmp hold latency 延迟 丢包 保活"},
	{"DNS Inspector", "DNS Inspector", "Compare system and explicit DNS resolvers.", 4, "doh dot dnssec cache resolver dns 解析 缓存"},
	{"HTTP Trace", "HTTP Trace", "Inspect request phases, body transfer and connection reuse.", 5, "headers timing phases 响应头 时序"},
	{"TLS Inspector", "TLS Inspector", "Inspect a verified TLS handshake and peer certificates.", 6, "certificate 证书"},
	{"Proxy Inspector", "Proxy Inspector", "Compare direct and explicit proxy connections.", 7, "socks5 代理"},
	{"SSE Inspector", "SSE Inspector", "Observe event arrival and gaps without retaining payloads.", 8, "stream events 事件流"},
	{"WebSocket", "WebSocket Inspector", "Inspect upgrade, message timing and peer closure.", 9, "ws wss sockets 消息"},
	{"Monitor", "Monitor", "Schedule authorized TCP and HTTP observations.", 11, "f7 schedule pause trend 暂停 定时 趋势"},
	{"Route Trace", "Route Trace", "Inspect observed route hops and repeated replies.", 12, "traceroute tracert 路由"},
	{"Performance", "Performance", "Bounded download, upload and stream stability tests.", 13, "speed download upload throughput 下载 上传 测速"},
	{"IP Inspector", "IP Inspector", "Inspect local interfaces and explicit IP information providers.", 14, "interface 网卡 接口"},
	{"Settings", "Settings", "Appearance, defaults, privacy and recovery.", 10, "f8 backup restore recovery storage sqlite privacy theme language 备份 恢复 存储 隐私 外观 主题 语言"},
	{"Analysis", "Evidence workspace", "Saved targets, related observations and explicit comparisons.", 15, "presets targets compare a/b 预设 对照 对比 证据"},
	{"Sessions", "Diagnostic sessions", "Run bounded diagnostics and inspect correlated evidence.", 16, "archive saved timeline 归档 已保存 时间线"},
}
var navigation = []struct {
	title string
	pages []int
}{
	{"WORKSPACE", []int{0, 16, 3, 4, 15}},
	{"PROTOCOLS", []int{5, 6, 7, 8, 9}},
	{"NETWORK", []int{11, 12, 13}},
	{"LIBRARY", []int{10, 1, 14, 2}},
}
