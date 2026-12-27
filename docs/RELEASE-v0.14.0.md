# NetScope v0.14.0

本版集中改进桌面操作、历史记录和数据恢复。与 v0.13.1 沿用相同的 SQLite v4 和 JSON v4 数据格式。

## 主要变化

- **更容易找到工具和结果。** 中英文搜索可按操作词定位页面。按 F1 查看快捷键，按 F4 在输入和长报告之间跳转。可以前进、后退，切换工具后继续阅读。小窗口能找到全部 17 个页面入口。
- **区分连接、服务响应和保存结果。** 连接诊断显示各阶段的耗时和 HTTP 错误状态。输入更改后保留原报告标识。跨页可以查看任务进度、取消或返回结果。会话保存失败可单独重试。
- **更方便管理本地记录。** 搜索和编辑目标预设或已暂停的监控。浏览最多 10,000 条历史、100 个会话，跨页选择两条观测对比。可独立筛选 HTTP 响应码，如 `503`、`5xx` 或 `400-599`。支持单条或本页多选删除，按页、最近 1,000 条或全部匹配项导出明细或纯统计。
- **恢复前先看影响范围。** 可从其他位置导入备份副本。预览恢复内容和过期数量，确认时重新校验并先创建安全备份。恢复后监控保持暂停。
- **减少空闲时的唤醒。** 按下一项工作调度刷新，合并重复唤醒。配置目录不可访问时提供重试入口。数据库或保存偏好不可读时默认停用历史记录。

## 选择安装包

从 [GitHub Release](https://github.com/weepwood/NetScope/releases/tag/v0.14.0) 下载适合本机的一个安装包和 [SHA256SUMS.txt](https://github.com/weepwood/NetScope/releases/download/v0.14.0/SHA256SUMS.txt)。

| 设备 | 文件 |
| --- | --- |
| Apple 芯片，macOS 12 及以上 | `NetScope-0.14.0-macOS-arm64.dmg` |
| Intel 或 Apple 芯片，macOS 12 及以上 | `NetScope-0.14.0-macOS-universal.dmg` 或 `NetScope-0.14.0-macOS-universal.zip` |
| Windows x64 | `netscope-setup-0.14.0-amd64.exe` |

## 升级与校验

1. **保留独立备份。** 在原版本的设置中创建备份，将文件另存后退出应用。启动新版会按保留策略清理过期数据。数据库、备份和导出文件均未加密，可能含主机名、地址和备注，请妥善保管。
2. **核对 SHA-256。** 在下载目录执行下面一条适合本机的命令。更换包时将命令里的文件名改为实际文件名。对照清单中同名文件的 64 位十六进制摘要，字母大小写可忽略。如有差异，请停止安装。
3. **安装并复核。** macOS 打开 DMG，或解压 ZIP，将 NetScope.app 拖入“应用程序”。Windows 运行当前用户安装程序。打开“关于”核对 v0.14.0，再到“设置”检查保存偏好。正常升级无需手工恢复备份。

macOS 终端示例

```sh
shasum -a 256 ./NetScope-0.14.0-macOS-universal.dmg
```

Windows PowerShell 示例

```powershell
Get-FileHash -LiteralPath .\netscope-setup-0.14.0-amd64.exe -Algorithm SHA256
```

macOS 应用仅使用 ad-hoc 签名，未经 Apple Developer ID 签名和公证。Windows 安装程序未使用 Authenticode 签名。Gatekeeper 或 SmartScreen 可能提示无法验证开发者。摘要用于核对文件完整性，无法代替发布者身份认证。

## 兼容与验收范围

- v1 至 v4 的 NetScope 逻辑备份可以预览。旧备份缺少的预设或会话按版本保留本地数据。历史导出的 JSON 不能用于恢复。恢复会按备份保留期限清理过期记录。
- 自动回归使用隔离目录、合成数据和回环服务。macOS 包校验包括架构、签名和映像内启动，Windows 包检查包括安装、启动、单实例、退出和卸载。自动验证未覆盖所有系统版本、物理 Intel Mac、系统文件选择器的人工作业和下载后的系统信任提示。

[工作台操作指南](https://github.com/weepwood/NetScope/blob/v0.14.0/docs/P14.md) · [数据管理与兼容说明](https://github.com/weepwood/NetScope/blob/v0.14.0/docs/P13.md) · [验收记录](https://github.com/weepwood/NetScope/blob/v0.14.0/docs/QA.md) · [全部变更](https://github.com/weepwood/NetScope/compare/v0.13.1...v0.14.0)
