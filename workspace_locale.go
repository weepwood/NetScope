package main

func init() {
	for k, v := range map[string]string{
		"Go to local lab":                    "前往本地实验",
		"Back to transfers":                  "返回传输设置",
		"Close local report":                 "关闭实验报告",
		"Transfer results":                   "传输结果",
		"Required proxy":                     "代理地址（必填）",
		"Total %s":                           "总耗时 %s",
		"Local interface enumeration failed": "无法读取本机接口，请稍后重试。",
		"Hide addresses":                     "隐藏地址",
		"Reading local addresses…":           "正在读取本机地址…",
		"Refresh failed. Showing the previous local addresses.":   "刷新失败，当前仍显示上次读取的本机地址。",
		"No active local addresses found.":                        "未发现活动的本机地址。",
		"Run DNSSEC validation separately from cache observation": "DNSSEC 校验和缓存观测需要分别进行。",
		"EXPLICIT RESOLVER (required)":                            "指定解析器（必填）",
		"PROXY (required)":                                        "代理地址（必填）",
		"PROXY (optional)":                                        "代理地址（可选）",
		"Offer only HTTP/1.1 via ALPN":                            "ALPN 仅提供 HTTP/1.1",
		"HTTP exchange":                                           "请求与响应",
		"Compare phase durations, connection reuse and the returned status. A response can still indicate an application error.": "查看各阶段耗时、连接是否复用及响应状态码。已收到响应时，服务也可能返回错误。",
		"Handshake and certificate": "握手与证书",
		"Review the negotiated protocol, verification result and certificate validity. No web page is downloaded.": "查看协商协议、校验结果和证书有效期。此处只检查握手，不下载网页。",
		"Connection routes": "线路对照",
		"The direct and proxy results are listed separately when comparison is selected. Timings describe this observation only.": "勾选对照后，直连与代理结果会分开列出。各项耗时只反映本次观测。",
		"Event timeline": "事件时间轴",
		"A read may contain part of an event or several events. Compare read times with complete events. Content is not kept.": "一次读取可能只包含事件片段，也可能包含多个事件。可对照读取时间与完整事件的到达时间，内容不会保存。",
		"Message timeline": "消息时间轴",
		"Review the HTTP upgrade, message timing and how the connection closed. Sent and received text is excluded from reports.": "查看 HTTP 升级结果、消息到达间隔和连接关闭情况。报告不含收发的文本。",
		"Check your input":        "请检查上方输入",
		"Enter a target to begin": "请先填写目标地址",
		"Proxy address required":  "请填写代理地址",
	} {
		zh[k] = v
	}
}
