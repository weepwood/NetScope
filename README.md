# NetScope

本地优先的网络诊断工作台。MyGo v0.11.1 / Go 1.27.3+，首版纯 Native UI。
当前为开发版本 v0.7.0，不发布、不推送。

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
- 原生主题、窗口布局、键盘输入。当前默认英文 UI，中文本地化列入后续。

产品与技术方案见 [docs/PRODUCT.md](docs/PRODUCT.md)。

## P1 基础网络工具

- Connectivity：TCP Ping / ICMP Ping、IPv4 / IPv6 / Compare、5/10/20 次重复采样、实时 Native 曲线、失败率/确认的 Echo 丢包率、P50/P95/P99 和相邻 RTT 变化。
- DNS Inspector：系统与最多两个指定 DNS 解析器对照、A/AAAA/CNAME、TTL（指定 DNS）、UDP 截断后的 TCP 回退。
- 当前 ICMP macOS 双栈已验证，Linux 适配待实机验证，Windows 暂不支持 ICMP（显示 Unavailable）。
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

- Route Trace：IPv4/IPv6 系统 traceroute，有限重复检测，逐跳统计与单轮详情。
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
