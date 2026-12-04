# NetScope

<p><img src="resources/brand/netscope-wordmark.svg" alt="NetScope — Local-first network diagnostics" width="360"></p>

本地优先的原生网络诊断工作台。MyGo v0.11.1 / Go 1.27.3+，原生 UI，不依赖 Electron 或浏览器运行时。

当前版本 **v0.13.1**。提供 macOS Universal、macOS ARM64 和 Windows x64 安装包。下载：[GitHub Release v0.13.1](https://github.com/weepwood/NetScope/releases/tag/v0.13.1)。

- [macOS Universal DMG](https://github.com/weepwood/NetScope/releases/download/v0.13.1/NetScope-0.13.1-macOS-universal.dmg)
- [macOS ARM64 DMG](https://github.com/weepwood/NetScope/releases/download/v0.13.1/NetScope-0.13.1-macOS-arm64.dmg)
- [Windows x64 安装程序](https://github.com/weepwood/NetScope/releases/download/v0.13.1/netscope-setup-0.13.1-amd64.exe)

- macOS 不使用 Apple Developer ID 签名、不进行公证；App 仅保留无身份的 ad-hoc 签名。Gatekeeper 可能提示无法验证开发者。
- Windows 安装程序未进行 Authenticode 签名，SmartScreen 可能显示未知发布者提示。下载后请先校验 Release 中的 SHA-256。
- 安装包、平台差异与限制见 [v0.13.1 发布记录](docs/RELEASE-v0.13.1.md)；图标与视觉规范见 [品牌规范](docs/BRAND.md)。

## 开发

在本机项目目录执行（若已安装 Go，则直接使用 go）：

```sh
export PATH="$PWD/.tools/go/bin:$PATH"
# P3 SQLite driver requires CGO and a C compiler.
go test ./...
go build -o netscope .
./netscope
# 或 go tool mygo dev
```

## P0 连接诊断

- HTTP(S) 目标，自动 / IPv4 / IPv6；显式用户触发，取消、15 秒总超时。
- DNS、TCP、TLS、HTTP/1.1 分层诊断，真实网络测量，证书校验。
- HTTP 状态码只表明收到响应，不代表业务健康；不跟随重定向、不下载正文。
- 最多 30 条会话内历史，复制纯文本报告，不落盘、不发送遥测。
- 原生主题、窗口布局、键盘输入；支持简体中文与 English，首次启动默认简体中文。

产品与技术方案见 [docs/PRODUCT.md](docs/PRODUCT.md)。

应用图标母版位于 `resources/icon.png`，SVG 标志和字标位于 `resources/brand/`。执行 `python3 -m pip install -r scripts/requirements-icon.txt` 后，再运行 `python3 scripts/generate-icon.py` 可重建统一图标。

## P1 基础网络工具

- Connectivity：TCP Ping / ICMP Ping、IPv4 / IPv6 / Compare、5/10/20 次重复采样、实时 Native 曲线、失败率/确认的 Echo 丢包率、P50/P95/P99 和相邻 RTT 变化。
- DNS Inspector：系统与最多两个指定 DNS 解析器对照、A/AAAA/CNAME、TTL（指定 DNS）、UDP 截断后的 TCP 回退。
- macOS ICMP 双栈已验证；Windows 使用系统 `ping.exe`，支持英文/简体中文输出解析，仍待 Windows 实机验收；Linux 适配待实机验证。
- P1 结果在内存中，各页保留最近一次运行；P0 会话历史保持原语义。

详见 [P1 设计与边界](docs/P1.md) 及 [验收](docs/QA.md)。

## P2 高级协议诊断

- HTTP Trace：真实 DNS / TCP / TLS / 首字节 / 响应头 / 正文时间轴，HTTP/2 协商及重复请求复用观测。
- TLS Inspector：验证状态、ALPN、SNI、证书链和证书指纹。
- Proxy Inspector：显式 HTTP / HTTPS / SOCKS5，直连对照、代理认证、CONNECT 状态、SOCKS5 本地或代理侧目标解析。
- SSE / WebSocket：实时事件或消息元数据、间隔、关闭与取消；有界读取，不保留正文和消息内容。
- 代理凭据不持久化，密码在启动后清除；报告不含 URL 查询、用户密码或消息内容。

详见 [P2 设计与边界](docs/P2.md) 及 [验收](docs/QA.md)。


## P3 监控与历史

- TCP/HTTP 周期监控（默认暂停）、串行调度、取消、失败退避和异常事件。
- SQLite 本地摘要历史、搜索筛选、分页、趋势、JSON/CSV/Markdown 导出。
- 默认 30 天保留、最多 10000 条，导出文件单独保留。
- 本地 SQLite 未加密；监控定义可能包含路径，避免输入敏感数据。监控依赖应用 UI 事件循环，不提供后台守护服务。

详见 [P3 设计与边界](docs/P3.md) 和 [验收记录](docs/QA.md)。


## P4 路由与性能

- Route Trace：IPv4/IPv6 系统路由追踪，有限重复检测，逐跳统计与单轮详情；Windows 使用 `tracert.exe`（每跳三个探测、每探测 500ms 超时；总时限 60/120 秒），原生 Raw Socket 模式禁用。
- Performance：有限下载/上传/HTTP 流观察，真实应用层速率，双栈或直连/代理顺序对照。
- IP Inspector：本地网卡和用户指定 IP 信息服务，无默认外部查询。
- 每次性能任务需确认当前目标和流量预算；应用层字节上限不是线上流量上限。
- 统一历史保存摘要，不保存网络正文、原始逐跳 IP 或外部 IP 查询结果。

详见 [P4 设计与边界](docs/P4.md) 和 [验收记录](docs/QA.md)。

## P5 产品与工程治理

- 简体中文/English、系统/浅色/深色主题、诊断默认参数、历史隐私设置。
- 独立于渲染的主线程调度、关闭取消与限时收集、同一数据目录单实例锁。
- 版本化 JSON 逻辑备份及事务恢复；恢复前自动生成安全备份。
- 首次启动默认简体中文。启动新版前请关闭旧版窗口；旧版本不遵循新的实例锁。
- 数据与备份仍为未加密本地文件。平台实机、长期监控与正式打包验收待独立完成。

详见 [P5 设计与边界](docs/P5.md)。

## P6 深度审查与产品精修

- 危险操作确认与目标绑定，导航离开清除过期授权。
- 备份、恢复与导出后台执行，统一存储任务互斥和备份校验。
- 连通性、监控和性能图表采样检查器，动态刻度及状态标记。
- F6 历史、F7 监控、F8 设置；中文/英文、深浅色和窄窗口矩阵测试。
- 仍为本地开发版，详见 [P6](docs/P6.md) 与待验收边界。

## P7 专业 UI 与交互体验

- 应用内品牌、紧凑原生导航、固定任务状态栏、统一详情与复制反馈。
- Cmd/Ctrl+K 双语快速导航；显式复用脱敏目标，不自动发起网络任务。
- 监控趋势与吞吐量图表原生 2×/4× 缩放、滑块平移、重置及采样检查。
- 原生短时动效，遵循系统减少动态效果与高对比度偏好。
- 仍为本地开发版，详见 [P7](docs/P7.md) 与验收边界。

## P8 专业诊断工作流与数据分析

- 新增证据工作台：32 个显式目标预设、最近目标、同主机历史关联、A/B 观测对照；最近 1000 条记录范围可见，不推断旧 session。
- HTTP/SSE Read 元数据与 SSE/WS 事件节奏分离；原生字节/间隔时间轴、范围缩放、采样检查。
- 同轮直连/代理证据对照、上一轮内存报告对照；缺失阶段不编造数据，不推断因果。
- SQLite schema 2，v1/v2 备份恢复兼容；旧版不能直接打开升级后的数据库，回退应使用升级前的独立数据副本。预设与备份仍为未加密本地数据。
- 详见 [P8](docs/P8.md) 与 [验收](docs/QA.md)。

## P9 网络故障分析与诊断能力深化

- 新增组合诊断会话：显式授权、有界顺序流程、跨页取消、TCP 连续观测、可选三轮路由与代理/SSE。
- 独立会话 ID、最多 100 项结构化归档，证据规则、阶段时间轴、TCP 采样和路由矩阵；不虚构故障归因。
- SQLite schema 3 与 v1/v2/v3 备份兼容，旧版回退须使用升级前独立数据副本；证据含观测 IP，仍为未加密本地存储。
- 详见 [P9](docs/P9.md) 与 [验收](docs/QA.md)。

P9 补充：DNS Inspector 支持显式 DoH/DoT 与地址集合对照；Connectivity 新增 30/60/120 秒 TCP Hold；Route Trace 新增十轮有节奏的有限系统路由模式。真正原生 MTR 与 HTTP/3 仍待开发。

## P10 网络内核与专业诊断能力补全

- 原生 ICMP IPv4/IPv6 路由，有限顺序探测，不自动提权；保留系统 traceroute。
- QUIC/HTTP3、DoQ 加密 DNS；正常证书验证，无自动降级；DNS AD 只表示解析器声明。
- TCP Hold 主动 Echo（仅授权回显端点）；组合诊断支持选择阶段和采样规模。
- SQLite schema v4 / 逻辑备份 v4；支持旧备份，回退须使用升级前独立数据副本。
- 详见 [P10](docs/P10.md)。真正持续并发 MTR、独立 DNSSEC 验证、实网多跳和跨平台验收仍待推进。

## P11 专业诊断准确性与可靠性

- QUIC 连接统计快照、DNSSEC DO 证据与有界 TTL 多轮观测、DNS CNAME 链严格校验。
- 归档计划复用（重新授权）、受控 HTTP/3 停顿和 TCP 重置验收、QUIC 重复连接资源检查。
- 详见 [P11](docs/P11.md)。独立 DNSSEC 验证、完整多跳与长时测试仍待完成；数据 schema 保持 v4。

## P12 深度工程审查

- DNSSEC 正向答案本地信任链验证、loopback QUIC 故障实验、Happy Eyeballs 双栈连接、SQLite 后台 worker 与有界关闭排空。
- 详见 [P12](docs/P12.md)。NSEC/NSEC3 否定证明与 RFC 5011 自动根锚更新仍未实现。
