package main

func init() {
	for key, value := range map[string]string{
		"Edit":                   "编辑",
		"Edit saved target":      "编辑目标预设",
		"Edit paused monitor":    "编辑已暂停的监控",
		"Remove saved target?":   "确认移除此目标预设？",
		"Remove paused monitor?": "确认移除此监控？",
		"Only this item will be removed. Saved observations and sessions will remain.":                                     "只移除这一项，已保存的观测记录和会话会保留。",
		"30–3600 s · 100–10000 ms. The monitor will stay paused. Target, past observations and past events are unchanged.": "间隔 30–3600 秒，慢响应阈值 100–10000 毫秒。保存后仍为暂停状态，不更改目标、历史记录和已发生的事件。",
		"Save changes": "保存更改",
		"Pause this monitor before editing or removing it.": "编辑或移除前请先暂停此监控。",
		"Monitor updated and paused":                        "监控已更新，仍为暂停状态",
		"Search monitors":                                   "搜索监控",
		"Search by monitor name or target":                  "搜索监控名称或目标",
		"Monitor limit reached":                             "监控数量已达上限",
		"No matching monitors":                              "没有匹配的监控任务",
		"Back to monitors":                                  "返回监控列表",
		"New monitor…":                                      "新增监控…",
		"Search saved targets":                              "搜索目标预设",
		"Search by name or origin":                          "搜索预设名称或地址",
		"No matching saved targets":                         "没有匹配的目标预设",
		"Target updated":                                    "目标预设已更新",
		"Target removed":                                    "目标预设已移除",
		"invalid target preset":                             "请检查预设名称和参数，名称应为 1–80 字节。",
		"saved item changed, review it again":               "保存的内容已变化，请重新核对。",
		"a preset with this origin, family and deadline already exists": "已存在地址、地址族和超时设置相同的预设。",
		"enter a name (1–80 bytes)":                                     "请输入名称，长度应为 1–80 字节。",
		"interval 30–3600 s; slow threshold 100–10000 ms":               "间隔应为 30–3600 秒，慢响应阈值应为 100–10000 毫秒。",
		"Default":                         "默认",
		"example.com or https://host:443": "例如 example.com 或 https://host:443",
		"independent validation not run":  "未执行独立验证",
	} {
		zh[key] = value
	}
}
