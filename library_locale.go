package main

func init() {
	for key, value := range map[string]string{
		"Settings could not be saved. Your changes are still here.": "未能保存设置。修改已保留，可重试或放弃。",
		"Go to backups":   "前往备份",
		"Unsaved changes": "尚未应用",
		"Discard changes": "放弃修改",
		"Applying these changes will enable history for future diagnostics.":       "应用后将开始保存新的诊断历史。",
		"Apply or discard your settings before restoring or reopening local data.": "恢复或重开本地数据库前，请先应用设置或放弃修改。",
		"Saving local changes…":                         "正在保存本地更改…",
		"Loading backups…":                              "正在读取备份列表…",
		"Reloading local workspace…":                    "正在重新载入本地工作区…",
		"Restore completed; reloading local workspace…": "恢复已完成，正在重新载入本地工作区…",
		"Restored, but settings could not be loaded. History is off. Safety backup": "数据已恢复，但未能载入设置。历史保存已关闭。安全备份",
		"Monitors paused because an observation could not be saved":                 "观测记录写入失败，已暂停所有监控",

		"Checking backup…": "正在校验备份…",
		"Import backup…":   "导入备份…",
		"Import backup":    "导入备份",
		"Import copy":      "导入副本",
		"Imported copy":    "导入的副本",
		"Validate a JSON file and save a local copy without restoring.":                                "校验 JSON 文件并保存本地副本，不会直接恢复数据。",
		"Could not select a backup file. Try again.":                                                   "无法选择备份文件，请重试。",
		"Local data is busy. Import the backup again when idle.":                                       "本地数据正在使用中，请在空闲后重新导入。",
		"Backup imported. Review the copy before restoring. Local data is unchanged.":                  "已导入备份副本。现有数据未变更，恢复前请先预览。",
		"Import failed. Choose a readable NetScope JSON backup of up to 128 MiB and check free space.": "导入失败。请选择不超过 128 MiB 的可读 NetScope JSON 备份，并检查可用磁盘空间。",
		"Preview restore": "预览恢复",
		"Review restore":  "恢复预览",
		"Backup v%d":      "备份格式 v%d",
		"Local data":      "本地数据",
		"Current":         "当前",
		"After restore":   "恢复后",
		"Keep local":      "保留本地",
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
