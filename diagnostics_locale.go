package main

func init() {
	for k, v := range map[string]string{
		"Received": "已收到响应",
		"HTTP %d · Headers received, body not read.":  "HTTP %d · 已收到响应头，未读取正文。",
		"IP literal; no DNS lookup":                   "输入为 IP 地址，无需查询 DNS。",
		"Plain HTTP; no TLS":                          "使用普通 HTTP，无需 TLS 握手。",
		"HTTP exchange failed (raw response omitted)": "HTTP 交互失败，已省略原始响应。",
		"context canceled":                            "已取消",
		"context deadline exceeded":                   "已超过时间限制",
		"Task timed out":                              "任务超时",
		"Finished with warnings":                      "任务结束，有警告",
		earlierReport:                                 "输入已更改。下方仍为上一次诊断的结果。",
		historicalReport:                              "正在查看历史结果。上方输入保持不变。",
		"Name resolution":                             "域名解析",
		"Open connection":                             "建立连接",
		"Certificate check":                           "验证证书",
		"Skipped for IPs":                             "IP 地址无需解析",
		"Skipped for HTTP":                            "HTTP 无需握手",
		"Direct connection · No redirects":            "直接连接 · 不跟随重定向",
		"Use an authorized host or URL. Reports omit paths and queries.": "请仅输入获授权的主机或网址。报告会省略路径和查询参数。",
		"Review history":       "查看历史",
		"Previous results":     "回顾以往诊断结果",
		"Reuse a preset":       "使用已保存的预设",
		"Backups and recovery": "管理备份与恢复",
		"Stopped at %s. See the stage details below.":                "在 %s 阶段失败，可查看下方详情。",
		"%s timed out. Later stages did not run.":                    "%s 阶段超时，后续步骤未执行。",
		"Canceled during %s.":                                        "诊断在 %s 阶段取消。",
		"Connected. The server returned HTTP %d, an error response.": "已建立连接，服务器返回 HTTP %d 错误响应。",
		"Received HTTP %d. Redirects are not followed.":              "收到 HTTP %d 响应，诊断不会跟随重定向。",
		"Received HTTP %d. Only response headers were checked.":      "收到 HTTP %d 响应，仅读取了响应头。",
		"No HTTP response was recorded.":                             "未记录到 HTTP 响应。",
		" · connected %s":                                            " · 已连接 %s",
		"Close report":                                               "关闭报告",
		"Hide this report without deleting any history.":             "隐藏当前报告，保留已有历史。",
		"%.1f%% of total time":                                       "占总耗时的 %.1f%%",
	} {
		zh[k] = v
	}
}
