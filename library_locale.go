package main

func init() {
	for key, value := range map[string]string{
		"Saving local changes…":                         "正在保存本地更改…",
		"Loading backups…":                              "正在读取备份列表…",
		"Reloading local workspace…":                    "正在重新载入本地工作区…",
		"Restore completed; reloading local workspace…": "恢复已完成，正在重新载入本地工作区…",
		"Restored, but settings could not be loaded. History is off. Safety backup": "数据已恢复，但未能载入设置。历史保存已关闭。安全备份",
		"Monitors paused because an observation could not be saved":                 "观测记录写入失败，已暂停所有监控",

		"Checking backup…": "正在校验备份…",
		"Preview restore":  "预览恢复",
		"Review restore":   "恢复预览",
		"Backup v%d":       "备份格式 v%d",
		"Local data":       "本地数据",
		"Current":          "当前",
		"After restore":    "恢复后",
		"Keep local":       "保留本地",
		"%d-day retention · %s · Monitors paused":                                      "保留 %d 天 · %s · 监控保持暂停",
		"Expired items removed · Observations %d · Sessions %d":                        "按保留期限将移除 %d 条过期记录和 %d 个过期会话。",
		"A safety backup will be created before replacing local data and preferences.": "将先创建安全备份，再替换本地数据和偏好设置。",
		"Cancel operation":            "取消操作",
		"Export canceled":             "导出已取消",
		"Storage operation canceled":  "本地数据操作已取消",
		"Storage operation timed out": "本地数据操作超时",
		"Safety backup":               "安全备份",
		"Backup or restore impact changed. Review the backup again.": "备份内容或恢复范围已变化，请重新预览并确认。",
		"Backup validation failed. Nothing was restored.":            "备份校验失败，未执行恢复。",
	} {
		zh[key] = value
	}
}
