package main

func init() {
	for key, value := range map[string]string{
		"Saving local changes…":                         "正在保存本地更改…",
		"Loading backups…":                              "正在读取备份列表…",
		"Reloading local workspace…":                    "正在重新载入本地工作区…",
		"Restore completed; reloading local workspace…": "恢复已完成，正在重新载入本地工作区…",
		"Restored, but settings could not be loaded. History is off. Safety backup": "数据已恢复，但未能载入设置。历史保存已关闭。安全备份",
		"Monitors paused because an observation could not be saved":                 "观测记录写入失败，已暂停所有监控",
	} {
		zh[key] = value
	}
}
