# NetScope v0.15.0

这一版让你能从历史记录中直接比较两次观测，分清新输入和上次结果，在退出或恢复前处理未保存的内容。沿用 v0.14.0 和 v0.13.1 的 SQLite v4 与逻辑备份 JSON v4。

## 主要变化

- 按本机日历选择起止日，翻页、统计和导出使用同一时间范围。在历史详情“设为 A”，选另一条同主机记录进行对照，支持交换顺序和跨页定位。条件不满足时会说明原因。
- 修改输入后，旧报告保留醒目提示。按 F4 跳转到结果，关闭报告不删除历史。区分取消中与实际结束，区分传输测试与本机实验。
- 监控能按状态筛选，并提示筛选外仍启用的数量。IP 检查在后台读取本机地址，可手动隐藏。
- 保存失败的会话可重试或确认放弃。未应用设置可从状态栏找回。普通退出前可返回检查，恢复前会提示安全备份遗漏的内存报告。请先保留重要内容，强制结束进程无法保证弹出提示。
- 快速导航可直达“归档”“日期”“对比”“备份”等区域。关于页能复制版本和运行平台。内置日历跟随已应用语言，日期格式也受系统地区设置影响。

## 选择安装包

从 [GitHub Release](https://github.com/weepwood/NetScope/releases/tag/v0.15.0) 下载适合本机的一个安装包和 [SHA256SUMS.txt](https://github.com/weepwood/NetScope/releases/download/v0.15.0/SHA256SUMS.txt)。

| 设备 | 文件 |
| --- | --- |
| Apple 芯片，macOS 12 及以上 | `NetScope-0.15.0-macOS-arm64.dmg` |
| Intel 或 Apple 芯片，macOS 12 及以上 | `NetScope-0.15.0-macOS-universal.dmg` 或 `NetScope-0.15.0-macOS-universal.zip` |
| Windows x64 | `netscope-setup-0.15.0-amd64.exe` |

## 升级与校验

1. **保留独立备份。** 在原版本的设置中创建备份，将文件另存后退出应用。启动新版会按保留策略清理过期数据。数据库、备份和导出文件均未加密，可能含主机名、地址和备注，请妥善保管。
2. **核对 SHA-256。** 在下载目录执行下面一条适合本机的命令。更换包时将命令里的文件名改为实际文件名。对照清单中同名文件的 64 位十六进制摘要，字母大小写可忽略。如有差异，请停止安装。
3. **安装并复核。** macOS 打开 DMG，或解压 ZIP，将 NetScope.app 拖入“应用程序”。Windows 运行当前用户安装程序。打开“关于”核对 v0.15.0，再到“设置”检查保存偏好。正常升级无需手工恢复备份。

macOS 终端示例

```sh
shasum -a 256 ./NetScope-0.15.0-macOS-universal.dmg
```

Windows PowerShell 示例

```powershell
Get-FileHash -LiteralPath .\netscope-setup-0.15.0-amd64.exe -Algorithm SHA256
```

macOS 应用仅使用 ad-hoc 签名，未经 Apple Developer ID 签名和公证。Windows 安装程序未使用 Authenticode 签名。Gatekeeper 或 SmartScreen 可能提示无法验证开发者。摘要用于核对文件完整性，无法代替发布者身份认证。

## 兼容与验收范围

- v1 至 v4 的 NetScope 逻辑备份可以预览。旧备份缺少的预设或会话按版本保留本地数据。历史导出的 JSON 不能用于恢复。恢复会按备份保留期限清理过期记录。
- 自动回归使用隔离目录、合成数据和回环服务。macOS 包校验包括架构、签名和映像内启动，Windows 包检查包括安装、启动、单实例、退出和卸载。自动验证未覆盖所有系统版本、物理 Intel Mac、系统文件选择器的人工作业和下载后的系统信任提示。

[逐页操作指南](https://github.com/weepwood/NetScope/blob/v0.15.0/docs/P15.md) · [数据管理与兼容说明](https://github.com/weepwood/NetScope/blob/v0.15.0/docs/P13.md) · [验收记录](https://github.com/weepwood/NetScope/blob/v0.15.0/docs/QA.md) · [全部变更](https://github.com/weepwood/NetScope/compare/v0.14.0...v0.15.0)
