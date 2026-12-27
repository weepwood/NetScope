# NetScope v0.13.1 发布记录

## 本次更新

- 新增统一品牌图形：同心雷达环、扫描扇区、方向刻度与三节点网络路径。
- 增加可编辑 SVG 标志、横向字标和 Pillow 图标生成脚本；同一张 1024px PNG 作为所有桌面平台的图标源。
- macOS 安装包自动生成 `.icns`；Windows PE 和 NSIS 安装器自动生成多尺寸 `.ico`。
- 新增 Windows x64 原生构建与 NSIS 用户级安装包工作流。
- Windows 连通性检测接入系统 `ping.exe`，兼容英文和简体中文输出；`<1 ms` 不伪装成精确 RTT。
- Windows 系统路由追踪接入 `tracert.exe`，解析每跳三个探测结果、超时和 IPv4/IPv6 地址。
- Windows 原生 Raw Socket 路由追踪选项禁用，不尝试提权；Windows traceroute 的探测预算和实际三探针行为明确显示。

## 下载资产

- `NetScope-0.13.1-macOS-universal.dmg`：Intel + Apple Silicon。
- `NetScope-0.13.1-macOS-arm64.dmg`：Apple Silicon。
- `netscope-setup-0.13.1-amd64.exe`：Windows x64 NSIS 安装程序。
- `SHA256SUMS.txt`：所有已发布二进制文件的 SHA-256。

Windows 安装程序按用户安装至 `%LOCALAPPDATA%\Programs\NetScope`，不要求管理员权限；提供开始菜单入口、可选桌面快捷方式和系统卸载入口。

## 签名状态

- macOS：不使用 Apple Developer ID，不进行公证；App 保留 ad-hoc 签名，DMG/ZIP 不进行开发者身份签名。Gatekeeper 可能提示无法验证开发者。
- Windows：当前没有 Authenticode 代码签名证书，安装程序和主程序未签名。SmartScreen 可能显示未知发布者警告。请从本仓库 Release 下载并先校验 SHA-256。

## Windows 平台边界

> 后续复查发现 [该版本的 Windows 构建日志](https://github.com/weepwood/NetScope/actions/runs/47392551911) 中有 11 项测试失败。工作流仍完成了构建和安装检查并上传资产。详见 [验收记录](QA.md#windows-发布流程复查与本地修正)。

- ICMP Echo 使用 Windows 系统 `ping.exe`，按系统语言解析结果；低于 1ms 的显示仅作为上界，不记录为精确 RTT。
- 系统路由追踪使用 `tracert.exe`。Windows 系统工具固定每跳三个探测，当前每个探测超时为 500ms；普通模式总时限 60 秒，10 轮模式总时限 120 秒，慢路径可能无法完成全部轮次。这与 macOS/Linux 的单探测逐跳模式不同。
- Native ICMP Raw Socket 路由追踪在 Windows UI 中禁用，不请求管理员权限。
- Windows x64 原生 CGO 构建、自动化测试与 NSIS 安装器由本仓库的 Windows runner 工作流执行；多版本 Windows 实机、休眠恢复、SmartScreen 真实交互及长期运行仍需后续验收。

## 品牌资源

- `resources/icon.png`：1024 × 1024 应用图标母版。
- `resources/brand/netscope-mark.svg`：可编辑图形标志。
- `resources/brand/netscope-wordmark.svg`：横向字标。
- `docs/BRAND.md`：品牌色、标志和使用规范。
- `scripts/generate-icon.py`：重建 PNG 图标。
