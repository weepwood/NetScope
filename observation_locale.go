package main

// Translate application-generated labels at presentation time. Stored
// observations, addresses and copied evidence keep their original values.
func init() {
	for key, value := range map[string]string{
		"Local storage needs attention": "请检查本地存储",
		"ASN %s · Organization %s":      "ASN %s · 所属组织 %s",
		"Direct · HTTP/3 only":          "直连 · 仅 HTTP/3",
		"New connection":                "新建连接",
		"Reused connection":             "复用连接",
		"Client resolves both target and proxy; SOCKS5 receives the first resolved target IP, not its hostname.":             "客户端解析目标和代理，SOCKS5 收到首个解析出的目标 IP 地址。",
		"Client resolves proxy; SOCKS5 receives target hostname (or IP literal). Target resolution delegated, not measured.": "客户端解析代理，SOCKS5 收到目标主机名或 IP 地址。目标解析由代理完成，此处未测量。",
		"Client resolves proxy; target hostname is sent to proxy. Proxy-side DNS/tunnel timing is not directly observable.":  "客户端解析代理并发送目标主机名。无法直接观测代理端 DNS 与隧道耗时。",
		"2xx response; client supplied requested bytes (not remote acknowledgment)":                                          "收到 2xx 响应。客户端已提供指定字节数，对端收到的数量未经确认。",
		"Body interrupted before EOF":                         "正文读取在到达末尾前中断。",
		"Cannot generate echo challenge":                      "无法生成回显验证数据。",
		"Cannot set read deadline":                            "无法设置读取时限。",
		"Canonical name; may equal query name":                "规范名称，可能与查询名称相同。",
		"DNS lookup requires a hostname":                      "DNS 查询需要主机名。",
		"Encoded response not supported; no body consumed":    "不支持该响应编码，未读取正文。",
		"ICMP adapter not verified on this OS":                "此系统的 ICMP 适配尚未验证。",
		"ICMP command failed or packet summary unavailable":   "ICMP 命令执行失败或未返回数据包统计。",
		"ICMP echo reply":                                     "收到 ICMP 回显应答。",
		"ICMP unavailable: tool missing or permission denied": "ICMP 不可用，缺少系统工具或权限。",
		"Native ICMP echo; matched replies only. Intermediate non-response is not forwarding loss.": "原生 ICMP 仅统计匹配的应答。中间节点未应答时无法据此推断转发丢包。",
		"Native ICMP socket unavailable; use system trace explicitly":                               "原生 ICMP 套接字不可用。可在界面中选择系统追踪。",
		"No matching address": "没有匹配的地址。",
		"Observation deadline reached; not proof of a connection failure":            "已达到观测时限，无法据此判断连接失败。",
		"Observation stopped by deadline or cancellation":                            "因达到时限或用户取消，观测结束。",
		"One echo sent; no reply reported":                                           "已发送一次回显，未报告应答。",
		"Payload cap reached; observation stopped":                                   "已达到数据量上限，观测结束。",
		"Probe deadline exceeded; transmission not confirmed":                        "已超过探测时限，发送情况未确认。",
		"Provider did not return HTTP 200":                                           "信息服务未返回 HTTP 200。",
		"Provider did not return a valid IP address":                                 "信息服务未返回有效 IP 地址。",
		"Provider request failed":                                                    "请求信息服务失败。",
		"Provider response exceeds 8 KiB or interrupted":                             "信息服务的响应超过 8 KiB 或已中断。",
		"Provider-reported information; ASN/organization not independently verified": "信息来自服务提供方，ASN 和所属组织未经独立核实。",
		"Request creation failed":                                                    "创建请求失败。",
		"Request failed (DNS, connection, TLS or proxy)":                             "请求失败，可能涉及 DNS、连接、TLS 或代理。",
		"Response EOF":                                              "已读到响应末尾。",
		"Response EOF at payload cap":                               "达到数据量上限时已读到响应末尾。",
		"Server responded before all bytes were supplied":           "客户端提供全部数据前，服务器已返回响应。",
		"Stream ended normally; not a sustained-duration guarantee": "数据流正常结束，持续时长仍取决于服务端。",
		"System traceroute unavailable or permission denied":        "系统路由追踪工具不可用或权限不足。",
		"TCP handshake completed":                                   "TCP 握手完成。",
		"Target resolution failed":                                  "目标解析失败。",
		"Target resolution failed or no matching address":           "目标解析失败或没有匹配的地址。",
		"invalid route interval":                                    "路由观测间隔无效。",
	} {
		zh[key] = value
	}
}
