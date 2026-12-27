# NetScope 开发与验收记录

[P15 逐页回归](#p15-逐页回归) · [P14 跨平台回归](#p14-跨平台回归) · [P13 本地验证](#p13-本地验证) · [Windows 旧版发布流程复查](#windows-发布流程复查与本地修正) · [逐页操作](P15.md) · [本地数据](P13.md)

## P15 逐页回归

v0.15.0 的应用测试和安装验证在 GitHub 托管机器运行。合并检查见 [PR #2](https://github.com/weepwood/NetScope/pull/2/checks)，正式包对应 [v0.15.0 标签工作流](https://github.com/weepwood/NetScope/actions/workflows/regression.yml?query=branch%3Av0.15.0)。下列范围与中间结果便于追溯，最终结论以具体提交的运行日志为准。

### 界面与数据

| 范围 | 复查方法 |
| --- | --- |
| 17 页 | 以 v0.14.0 加截图用例为基准，分别在 [macOS](https://github.com/weepwood/NetScope/actions/runs/52091100349) 与 [Windows](https://github.com/weepwood/NetScope/actions/runs/52091108372) 留样。用 MyGo Tester 逐页核对 800 × 560 和 1050 × 720 的双语、深浅主题标题，并导出紧凑中文浅色、英文深色和常规中文浅色样本。未做像素相等断言 |
| 表单和结果 | 修改条件、无效输入、取消后等待、旧报告提示、F4 锚点及关闭。分别覆盖传输与本机实验、网卡读取与外部查询 |
| 历史与对照 | 23 和 25 小时的自然日、午夜跳变、不存在的日期、闰日和键盘选取。按毫秒校验导出边界。跨页定位与交换 A/B，校验不可计算的原因 |
| 未保存数据 | 保存失败时限制覆盖，重试、放弃、关闭窗口和恢复时检查当前报告。取消不丢失原状态。状态栏能返回设置草稿 |
| 监控 | 组合搜索与状态筛选。定位被隐藏的任务，校验重置筛选不改变启用状态 |
| 跨版本 | 分别以 v0.13.1 和 v0.14.0 的原实现运行六个时区下的建库、双向打开、双向恢复和回读。每组核对 10,000 条观测、100 个会话、16 个监控、32 个预设、保存偏好及保留期 |

### 开发期间的修正

- [Windows](https://github.com/weepwood/NetScope/actions/runs/52092219310) 暴露出界面变化后测试还在点击旧位置。刷新测试视图再核对地址列表，另覆盖只有一次读取、失败保留和关闭后迟到结果。
- [macOS](https://github.com/weepwood/NetScope/actions/runs/52093265560) 暴露出会话代理字段的可访问名称冲突。区分可见标签和输入框名称，继续核对修改时清空旧凭据与同意状态。
- [Windows](https://github.com/weepwood/NetScope/actions/runs/52094429210) 在最小高度下无法直接点击历史详情的删除按钮。将按钮移入详情标题行，保留二次确认。以上三项可在 [macOS](https://github.com/weepwood/NetScope/actions/runs/52095726894) 和 [Windows](https://github.com/weepwood/NetScope/actions/runs/52095719551) 的复验中核对。
- [Windows 常规窗口](https://github.com/weepwood/NetScope/actions/runs/52097257241) 的回归补测 560 至 900 DIP 的九种高度。在默认页面先点击最末项，再回到首项，避免因顺序点击时的自动滚动而漏检。首页和逐页指南的五张图取自该次运行的中文样本。

### 交付边界

完整流程在 PR 转为待合并和标签发布时检查原生窗口、安装与卸载、macOS 竞态与中断恢复、两平台各 6 分钟的满容量存储操作，以及四个安装包的 SHA-256。PR 阶段跳过上传。发布流程只向匹配标签的草稿附加文件。

自动化用例使用临时目录、合成数据和本机回环服务。界面样本不能替代原生窗口启动检查。Intel 版本使用 Apple 芯片上的 Rosetta 检查。真实用户网络、物理 Intel Mac、文件选择器全流程、下载后的系统信任提示、强制退出和断电仍需独立验证。

## P14 跨平台回归

v0.14.0 的回归使用 GitHub 托管的 macOS 和 Windows runner。以下数据记录开发过程中指定提交的结果。合并前的最终检查见 [PR #1](https://github.com/weepwood/NetScope/pull/1/checks)，发行包对应标签的构建见 [Desktop regression](https://github.com/weepwood/NetScope/actions/workflows/regression.yml)。P13 及更早的本地记录保留各自的运行提交和当时的限制。

### 发现与复验

- [Windows 小窗口测试](https://github.com/weepwood/NetScope/actions/runs/52072634287) 在 800 × 560 英文环境发现底部“关于”入口被裁切。同一阶段 [macOS 检查](https://github.com/weepwood/NetScope/actions/runs/52072637703) 已通过。调整紧凑侧栏后，[Windows](https://github.com/weepwood/NetScope/actions/runs/52073122194) 和 [macOS](https://github.com/weepwood/NetScope/actions/runs/52073127580) 都能访问全部入口。
- [macOS 调度用例](https://github.com/weepwood/NetScope/actions/runs/52076264237) 和 [Windows 调度用例](https://github.com/weepwood/NetScope/actions/runs/52076259312) 暴露出测试夹具错误，初始载入完成后没有待刷新记录。改为实际入队写入，再核对唤醒和刷新结果。[macOS](https://github.com/weepwood/NetScope/actions/runs/52076588832) 和 [Windows](https://github.com/weepwood/NetScope/actions/runs/52076585985) 复验通过。
- [macOS](https://github.com/weepwood/NetScope/actions/runs/52077458670) 和 [Windows](https://github.com/weepwood/NetScope/actions/runs/52077455230) 在同一提交上复验了双语结果跳转、跨页滚动位置和保存重试。界面检查采用 MyGo Tester 和合成数据。抽查截图与真实窗口启动分开进行。

### 首次完整组包回归

[运行 52078130297](https://github.com/weepwood/NetScope/actions/runs/52078130297) 在 PR 头提交 `c9c3ca1` 上通过。随后补充了时间轴动态翻译与启动目录故障提示，需以对应提交的检查结果为准。

| 范围 | 验证内容与结果 |
| --- | --- |
| macOS | 模块、格式、Go 和 MyGo 静态检查、乱序全量测试、竞态检查、恢复中断和容量不足测试通过。与 v0.13.1 在六个时区互读满容量 SQLite 数据与逻辑备份 |
| 原生应用 | 临时用户目录检查首启、重复实例、退出和重新启动。macOS 另检查过期清理、较新版本和不可读数据库。异常库原始字节保留 |
| macOS 包 | ARM64 和通用 DMG 均只读挂载并启动映像内应用。通用 ZIP 解包后复核可执行文件、图标、版本、架构和 ad-hoc 签名 |
| Windows 包 | 原生测试通过。校验 PE 架构和运行时依赖，静默安装到临时目录，核对安装前后哈希，移除工具链路径后两次启动，验证主窗口、重复实例、正常退出和卸载 |
| 满容量存储 | 两端各 6 分钟。初始 10,000 条观测、100 个归档会话。各写入 73 次、检查 7 次、恢复 2 次，轮换三种格式的明细与纯统计导出。任务队列峰值均为 2 / 32 |
| 合并校验清单 | Ubuntu 作业只读取同一次运行的安装包，核对平台文件清单，重新计算四个二进制文件的 SHA-256 并校验合并结果。PR 跳过发布上传 |

采集通用 DMG 和 Windows 已安装进程启动稳定后的短时空闲样本。macOS 在 32.04 秒内累计消耗 0.070 秒 CPU，RSS 从 88.3 MiB 到 85.9 MiB。Windows 在 32.01 秒内测得 CPU 时间增量为 0.000 秒，工作集两次均为 62.3 MiB。小于采样精度的消耗可能未被记录。两平台的内存统计口径不同。这些数据只描述当次空闲窗口，不能推断所有硬件上的表现或长期内存变化。

### Intel 启动与 Windows 覆盖复查

[运行 52080674321](https://github.com/weepwood/NetScope/actions/runs/52080674321) 在 PR 头提交 `d670b4a` 上完成四个安装包的复核。Apple 芯片的托管机器还通过 Rosetta 启动了通用应用的 x86_64 版本，并核对运行进程的架构和窗口。该检查无法覆盖物理 Intel Mac 的驱动和系统差异。

按顶层测试计数，macOS 常规测试通过 344 项，竞态测试通过 346 项，Windows 通过 341 项。两次独立的 6 分钟存储测试均通过，未计入上述数字。Windows 另有 3 项测试仍按旧平台列表直接跳过。后续已将 Windows 加入这三项回环检查，仅使用 `127.0.0.1` 和 `::1`，覆盖本机回显、两轮结果和中途取消。Windows 回显耗时只有上界时，验证结果明确标记缺少精确值。实际通过与环境跳过数量以各次运行的日志为准。

### 发布复核

1. 将 PR 转为待审，确认 macOS、竞态、Windows 和组包检查全部成功。草稿 PR 只运行 macOS 基础回归。单独验证 Windows 时保留 `verify_only` 默认值。
2. 合并后核对提交树、`mygo.json` 和 `internal/buildinfo/version.go`。只有得到发布授权后才创建版本标签和空的 Release 草稿。
3. 从版本标签手动运行 `Desktop regression`，按需勾选 `attach_to_draft`。通过全部回归后才会检查标签与提交、草稿状态和资产数量。仅向同名空草稿上传，上传后逐项核对 GitHub 返回的文件摘要。
4. 复核四个安装包、`SHA256SUMS.txt` 和版本说明后单独发布。构建作业不会自动发布草稿。

系统文件选择器的人工操作、首次下载后的 Gatekeeper 或 SmartScreen 提示、物理 Intel Mac、非 CI 系统版本和真实网络条件不在本轮自动验收范围内。未用用户数据库、个人目标或公网服务进行诊断回归。

## P13 本地验证

2026-12-27 在 Apple M4、macOS ARM64、Go 1.27.4、MyGo v0.11.1 上验证。基线为 v0.13.1 的 `22fa631`，本次应用及一小时耐久测试代码为 `a358632`。随后增加了独立验收脚本、恢复故障测试和文档。临时数据库、合成数据和回环服务均与个人数据隔离。未进行公网测量、发行签名、打包、发布或部署。

### 回归和平台

| 检查 | 结果 |
| --- | --- |
| macOS ARM64 | 普通全量和全量竞态检测各通过 297 个顶层测试，9 个含测试的包，无跳过用例。`internal/quicdial` 没有独立测试文件 |
| 单核与乱序 | `GOMAXPROCS=1`、种子 20261227 通过 297 项，语句覆盖率 83.2%。种子 41023 重复两轮通过 594 项 |
| 异步界面时序 | 监控添加、搜索清理、隐私设置、备份恢复 4 项各重复 40 次。旧版单核实验 160 次中 148 次未通过，本次 160 次均通过。旧测试包含未等待后台操作完成的断言，这一比例不能推算用户遇到故障的概率 |
| macOS Intel | 交叉编译 x86_64 二进制后通过 Rosetta 运行全量 297 项。未使用物理 Intel Mac |
| 原生窗口 | 两个架构分别覆盖首次启动、重启后保留新数据并移除过期记录、较新结构、无效文件。各次均验证窗口、重复实例和正常退出。较新数据库和损坏文件保持原字节，正常库通过完整性和权限检查 |
| 离屏界面 | MyGo Tester 输出 201 张图片。抽查中英文、浅深色、最小窗口的历史、分析、会话、备份和恢复场景，没有逐张做人工验收 |
| Windows x64 | LLVM-MinGW 交叉编译启用 SQLite CGO 的 GUI 程序和 9 个测试程序。PE 导入表未见额外 MinGW 运行时。24 项离线工作流用例和 9 个外部命令的非零退出测试通过。仍需 Windows 原生回归、安装和卸载，见[流程复查](#windows-发布流程复查与本地修正) |
| 静态检查 | `go mod verify`、`go vet ./...`、`go vet -tags endurance ./...`、`go tool mygo vet`、`actionlint`、改动文件格式与差异空白检查通过 |

### 数据正确性

- 通过 `bash scripts/test-backup-compat.sh` 让 v0.13.1 与当前实现双向打开数据库、恢复备份并往返恢复。6 个时区下，10,000 条观测、100 个会话、16 个任务、32 个预设和偏好在统一时间表示后逐字段一致。另在隔离副本修改恢复后的主题值，确认记录条数不变时仍能发现偏差。
- 覆盖 v1 至 v4 逻辑备份的兼容规则，以及恢复预览、旧版未包含的数据、重复或未知字段、过大文件、确认后文件变化、恢复前安全备份、失败回滚和监控默认暂停。
- 在清理会话时注入 SQLite 失败，前一步对历史的删除也会回滚。截止时刻的记录保留，早 1 毫秒的记录删除。定时清理、写入触发的清理和手动缩短期限都按实际删除的会话编号更新界面。
- `56dfccc` 增加两项独立的恢复故障测试。限制临时数据库页数触发 `SQLITE_FULL` 后，校验原有数据和安全备份，再解除限制并成功重试。另让子进程在恢复事务向最后一张表写入时直接退出，确认回滚日志存在。重开后通过快速检查，历史、会话、偏好、任务与预设和恢复前的安全备份一致。两项在 ARM64 单核竞态检测中各通过 10 次，在 Rosetta 下各通过 3 次。未填满真实磁盘或模拟设备断电。
- 合并执行 `go test -race -tags endurance -skip '^TestStorageEndurance$' -count=1 -timeout 15m ./...` 通过常规 297 项和恢复故障 2 项，共 299 项。单独的一小时存储测试不计入该数字。
- 纯统计导出覆盖 3 种格式和 3 个范围，检验地址、时间、备注、编号、查询条件和自由文本类别不会进入统计正文。导出、清理、恢复均验证预览后内容变化的情形。

### 性能复测

对照使用相同的 `internal/journal/large_bench_test.go` 和 Go 版本。核对基线 109 个 Go 源码及模块文件后，只额外加入基准测试文件。两版交替顺序各运行 7 轮，每轮每项 5 次，表内取中位数。编码测试输出到 `io.Discard`，不计磁盘写入。备份、读取与恢复使用临时 SQLite 和实际文件，恢复包含生成安全备份。

| 单次操作 | 基线 B/op | 本次 B/op | 分配减少 | 基线 ms | 本次 ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| 编码 1,000 条 Markdown | 81,441,132 | 36,472 | 99.96% | 28.854 | 0.704 |
| 编码 1,000 条 JSON | 2,912,123 | 10,052 | 99.65% | 2.599 | 1.535 |
| 编码 1,000 条 CSV | 214,764 | 38,860 | 81.91% | 0.849 | 0.758 |
| 备份 10,000 条 | 42,580,387 | 6,866,374 | 83.87% | 66.625 | 66.293 |
| 读取 10,000 条备份 | 18,795,721 | 12,526,033 | 33.36% | 65.244 | 50.656 |
| 恢复 10,000 条 | 77,386,840 | 26,994,582 | 65.12% | 264.098 | 207.271 |

`B/op` 是每次操作累计分配的 Go 内存字节数，无法据此推算进程峰值、常驻内存或文件大小。运行时间受机器负载和缓存影响，备份耗时基本持平。另对 10,000 条同主机观测执行 5 轮、每轮 25 次，在偏移量 5,000 处取 20 条记录和首尾两个对照项。建立索引并读取的中位数为 7.955 ms，复用索引读取为 0.087 ms。该测试未包含窗口绘制。

### 存储耐久测试

复验方法见 [P13](P13.md#如何复验)。该测试持续驱动应用服务循环与 SQLite 队列，不覆盖公网监控、多日运行、系统休眠、突然断电或真实窗口长时间渲染。

以下为三个独立进程各运行一小时的结果。运行时段有重叠，每轮均以 10,000 条合成观测开始，约每 5 秒追加一条。首次检查、每分钟检查和最终检查共 61 次。每五次及结束时恢复并核对安全备份。每次检查后队列都能排空，三轮均通过。

| 提交和测试范围 | 写入 | 检查 | 恢复 | 队列峰值 | 峰值常驻内存 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `de53465`　历史分页、明细导出、备份和恢复 | 721 | 61 | 13 | 2 / 32 | 29.4 MiB |
| `e9f7318`　另含 100 个会话、关联证据与只读检查，启用竞态检测 | 721 | 61 | 13 | 2 / 32 | 103.2 MiB |
| `a358632`　另含统计导出和清理期间的详情保持，启用竞态检测 | 721 | 61 | 13 | 2 / 32 | 102.6 MiB |

最新版的 61 次检查轮换三种格式，共 31 次明细导出、30 次纯统计导出。统计文件中未检出夹具地址和备注。最后一次垃圾回收后 Go 堆分配量为 896 KiB，61 次检查完成时均有 4 个 Go 协程。峰值常驻内存由 macOS `/usr/bin/time -l` 记录，包含运行时与原生库。竞态检测有额外开销，三个进程的功能范围也不同，不能直接比较这一列来判断内存回归。

另在临时测试副本压缩等待间隔，应用代码保持不变。加速实验完成 2,161 次写入、181 次检查、90 次纯统计导出和 37 次恢复。通过 `go tool pprof` 比较第 5、60、120、181 次检查的 Go 堆快照。第 120 和 181 次检查在垃圾回收后分别为 907 和 914 KiB，均有 4 个 Go 协程。该实验不能推断原生内存或多日运行表现。

## P0 验收记录

设备：macOS arm64 / Go 1.27.4 / MyGo v0.11.1。

- 8 项诊断内核测试通过：输入解析、HTTP、TLS、取消与超时、地址族及拒绝连接、localhost 解析、不重定向及报告不含查询参数、响应头大小限制。
- 2 项 Native UI 离屏测试通过：初始状态、输入校验、导航、报告回看、历史清除、最小窗口和深色模式。
- go vet ./... 通过，go build 成功，本地二进制 netscope 约 17 MB。
- 浅色/深色 UI 离屏截图位于 build/qa/netscope-light.png 和 build/qa/netscope-dark.png；使用固定的测试数据，不是真实公网探测结果。
- 开发版进程已启动，尚未进行屏幕录制权限下的真实窗口逐项人工交互验收。
- go mod tidy 首轮被慢速的第三方测试资源下载阻塞，改用 go test -mod=mod / go vet -mod=mod / go build -mod=mod 完成当前运行依赖验证。正式打包和 CLI 全量依赖整理尚未验收。
- 未执行公网性能测试、Windows/Linux 实机测试、签名、打包、远程推送或发布。

复验：PATH="$PWD/.tools/go/bin:$PATH" go test ./...；NETSCOPE_CAPTURE="$PWD/build/qa" go test -count=1 ./...。

## P1 验收 · v0.2.0

- 26 个顶层测试通过（P0 8 项诊断测试 + 5 项 Native UI 测试 + 13 项探针/DNS 测试），另有 ICMP IPv4、IPv6 两个子测试通过，无跳过。
- 真实本地 TCP IPv4/IPv6 双栈交替采样、本地 IPv4/IPv6 ICMP Echo 及系统 localhost 查询；测试 DNS 服务使用实际 UDP/TCP socket 验证记录类型、截断回退、错误 ID、NXDOMAIN、别名及无关记录过滤、取消和超时。
- Native UI 入口/表单校验、跨页取消、历史导航、DNS 查询、图表/主题与 800×560 窄窗口通过；离屏截图目录 build/qa（p1-connectivity-light、dark、narrow；p1-dns-light、dark）。图表使用固定夹具，不是公网测量。
- go test -count=1 ./...、go vet ./...、go test -race ./...、go build -o netscope . 均通过。macOS ARM64 本地开发产物。
- 不进行公网基准测试、Windows/Linux 实机或签名打包；未完成真实窗口的逐项人工交互测试。Linux ICMP 代码未实测；Windows ICMP 明确返回 Unavailable。
- 未推送、未发布、不创建远程仓库。

## P2 验收 · v0.3.0

- 43 个顶层测试通过（P0/P1 26 项 + P2 12 项协议内核、5 项 Native UI/任务状态测试）；不依赖公网。
- 本地 HTTP/HTTPS 测试服务、HTTP/2 协商及实际连接复用、TLS 正常验证和证书失败、重定向禁用、正文限额、超时及取消；HTTP CONNECT、HTTPS 代理、SOCKS5 认证及域名型/数值 IP 型目标请求使用本地协议夹具。
- SSE 完整事件解析、CR/LF、多 data 字段、限额、实时回调、异常 Content-Type、取消；WebSocket 实际升级、回显、关闭、拒绝。
- UI 表单校验、跨页取消和互斥、代理密码清除、报告结果选择、五页浅色/深色、800×560 窗口离屏验收。截图位于 build/qa/p2-page-{5,6,7,8,9}-{light,dark}.png，另有 5/7 页 narrow；截图指标使用固定夹具，并非公网实测结果。
- go test -count=1 ./...、go vet ./...、go test -race -count=1 ./...、go build -o netscope . 通过。
- 未访问真实公网代理、未完成真实窗口逐项人工操作或 Windows/Linux 实机验证，不进行打包、签名、推送和发布。

## P3 验收 · v0.4.0

- 58 个顶层测试通过（P0–P2 43 项 + SQLite 8 项 + Monitor 4 项 + UI/统一历史 3 项），另有既有子测试。
- SQLite：重启恢复、权限、事务回滚、可空延迟、字面筛选、分页、保留、容量上限、异常规则、三格式导出与转义、拒绝未来 schema。
- Monitor：真实本地 TCP 成功/拒绝、HTTP 200/503、目标校验、显式启用、手动任务互斥、退避、取消。
- 真实 P0/P1 DNS/P2 HTTP 结果统一入库，查询参数不写入。UI 添加暂停任务、趋势、搜索、详情、JSON 导出、清空确认；Monitor/History 浅色、深色及 800×560 窄窗口离屏截图见 build/qa/p3-*.png。图表为测试夹具，不是公网观测。
- go test -count=1 ./...、go vet ./...、go test -race -count=1 ./...、go build -o netscope . 均通过（macOS ARM64，约 22 MB）。
- 未启动真实外部监控、未验证真实窗口逐项操作、长时间运行/休眠/多实例调度、Windows/Linux 实机、签名打包或发布。未推送。

## P4 验收 · v0.5.0

- 73 个顶层测试通过（P0–P3 58 项 + P4 内核 11 项 + UI/历史 4 项），另有实际 IPv4/IPv6 回环路由子测试通过。
- 真实本地 macOS traceroute/traceroute6、逐跳解析/聚合、不可达标记、取消；有限下载、EOF、重定向禁用、压缩响应拒绝、上传大小/提前响应、流读取间隔/取消、HTTP 代理及地址族对照；IP 提供者与本地网卡。
- UI：授权绑定参数、预算变化使授权失效、真实任务与 SQLite 历史集成、跨页取消、互斥、本地 IP 及路由操作，三页深浅色和 800×560 窄窗口离屏截图。截图使用测试数据，不是公网观测。
- go test -count=1 ./...、go vet ./...、go test -race -count=1 ./...、go build -o netscope . 均通过（macOS ARM64，约 23 MB）。
- 未执行实际 VPS/公网性能或多跳压测、真实 HTTPS/SOCKS5 性能代理实测、真实窗口逐项操作、长时运行、Windows/Linux 实机、签名打包或发布。未推送。

## P5 验收 · v0.6.0

- 88 个顶层测试（原 73 项 + 本轮 15 项：6 项 UI/生命周期/导航、7 项存储治理、2 项 P0 安全测试），另有既有子测试。
- 真实原生窗口启动 1050×720 与跨进程独占锁（隔离 HOME）；测试进程退出，旧进程未关闭。未访问正式历史数据库或启动公网任务。
- 中文 15 页标题与导航、设置持久化、历史隐私、原生主题、备份恢复确认；截图 build/qa/p5-*.png。备份事务回滚、重复 ID 拒绝、历史保护、锁释放、特殊 SQLite 路径、Unicode CSV 防护、TLS 验证与 HTTP 原文脱敏、无渲染调度及关闭收集。
- Apple M4 临时 SQLite 基准：单条写入 0.28534 ms/op，10000 条搜索最近 50 条 0.06550 ms/op（100 次）；原生启动后单次 RSS 116816 KiB，CPU 0.6%，不代表长期性能。
- 待验收：真实窗口逐项人工交互、最小化/休眠、异常断电恢复、慢盘/长时间性能、Windows/Linux、正式包/签名及发布。

## P6 验收 · v0.7.0

- 99 个顶层测试（88 + 11），新增存储任务互斥、确认绑定、读取失败退避、DNS 取消历史、图表操作及导航、备份字段/数量/目标/写入边界。
- 15 页 × 2 语言 × 2 主题 × 2 窗口尺寸 = 120 组离屏渲染检查；32 张 P6 截图，包含 30 张页面截图及 2 张采样检查器截图。
- go test -count=1 ./...、go vet ./...、go test -race -count=1 ./...、go build -o netscope .、git diff --check 通过。
- 隔离原生进程 17 秒空闲短测，RSS 123632 → 115696 KiB，后三次 ps CPU 0.1%；同目录第二实例拒绝，测试进程结束。不是长期泄漏或性能对比结论。
- 未操作正式历史、未公网压测、未推送、未打包、未发布。详见 [P6](P6.md)。

## P7 验收 · v0.8.0

- 108 个顶层测试（99 + 9），新增命令导航与目标复用边界、双语搜索、范围投影、速度/监控缩放、协议选中保持、页面矩阵及减少动效/高对比度、窄窗口跨页任务操作。
- 15 页 × 2 语言 × 2 主题 × 2 窗口尺寸 = 120 组离屏布局检查，35 张 P7 截图，代表截图已检查。
- go test -count=1 ./...、go vet ./...、go test -race -count=1 ./...、go build -o netscope .、git diff --check 通过。
- 隔离 HOME 启动真实窗口 1050×720，第二实例拒绝，测试进程结束；约 3 秒 RSS 119488 KiB、ps CPU 0.0% 单次采样。
- 未操作正式历史、未主动公网压测、未推送、未打包、未发布；实机逐控件、滑块手势、完整无障碍及跨平台等边界见 [P7](P7.md)。

## P8 验收 · v0.9.0

- 126 个顶层测试（108 + 18）；新增目标预设验证、容量/去重、v1 schema 迁移和 v1/v2 备份、精确主机关联、A/B 可比性、上一轮隐私、流间隔、真实回环 HTTP/SSE/代理读取、样本上限和页面矩阵。
- 16 页 × 2 语言 × 2 主题 × 2 窗口尺寸 = 128 组离屏布局检查；40 张 p8-*.png，含 8 张专项图。代理 UI 对照使用固定夹具，真实代理时序由独立回环测试验证。
- go test -count=1 ./...、go vet ./...、go test -race -count=1 ./...、go build -o netscope .、git diff --check 通过（macOS ARM64，约 23 MiB）。
- 隔离 HOME 启动真实窗口 1050×720，第二实例拒绝，测试进程结束；约 3 秒 RSS 118160 KiB、ps CPU 1.8% 单次采样。
- 未操作正式历史、未主动公网测试、未推送/打包/发布。schema 2 的旧版回退需升级前数据副本。详细设计与未验收边界见 [P8](P8.md)。

- P8 补充审查：目标预设不继承代理或旧请求选项、奇偶事件间隔中位数、复制证据完整性 3 项回归；重新执行全量测试、vet、race、编译均通过。

## P9 验收 · v0.10.0

- 以 d9c18b4 为基线隔离 P9 修改，142 个顶层测试（126 + 16），全量 go test、go vet、go test -race、go build 通过。
- 新增实际回环 HTTP/SSE/代理、TCP 恢复、三轮路由、取消、会话归档容量、迁移及备份、证据规则、授权、隐私与原生 UI 检查。
- 12 张 P9 专项截图；新会话页 8 组语言/主题/窗口尺寸检查，既有全页矩阵继续覆盖新增页。
- 隔离 HOME 启动 1050×720 原生窗口，第二实例拒绝；RSS 113600 KiB、CPU 0.0% 单次采样；build/p9/netscope 为隔离 P9 编译产物。
- 并行 DoH/DoT 修改不纳入 P9；未操作正式历史、未公网压测、未推送/打包/发布。详细边界见 [P9](P9.md)。

### P9 补充内核验收（合并后的本地工作区）

- 155 个顶层测试（P8 126 + P9 主体 16 + 补充 13）；go test -count=1 -timeout 120s ./...、go vet ./...、go test -race -count=1 -timeout 120s ./...、go build -o netscope .、git diff --check 全部通过。
- 新增真实回环 DoH/HTTP2、DoT、证书/响应/取消校验、地址对照、TCP Hold 单连接被动观察及历史、十轮节奏路由预算与真实回环取消测试；修复旧 DNS 双协议端口竞争夹具。
- 14 张 p9-*.png；检查会话、路由矩阵、DNS 对照、TCP Hold 代表截图。根目录 macOS ARM64 本地编译产物约 23M。
- 主体提交已有隔离真实窗口验收；补充代码未再次启动真实窗口，未访问正式历史或公网，未推送、未打包、未发布。原生 MTR 和 QUIC/HTTP3 仍未实现。


## P10 验收 · v0.11.0

- 171 个顶层测试（155 + 16），全量 go test、go vet、go test -race、go build、git diff --check 通过。
- 实际回环 IPv4/IPv6 ICMP、两轮取消、引用回包关联；真实 HTTP/3 QUIC、证书失败、重定向拦截与无 TCP fallback；DoQ framing、AD 声明；TCP Echo 匹配/不匹配/超时；计划授权及 schema 3→4 与备份兼容。
- 4 张 p10-*.png，已复查标题同步、原生模式和 Echo 授权按钮；既有 17 页渲染矩阵继续回归。
- 隔离 HOME 启动真实原生窗口 1050×720、schema 4、同目录第二实例拒绝；测试进程结束。RSS 116160 KiB、CPU 3.5% 单次采样；本地 arm64 产物约 26 MiB。
- 未访问正式历史或主动公网测试，未推送、打包、发布。多跳实网、并发持续 MTR、DNSSEC 独立验证与 Windows/Linux 实机仍待完成。详见 [P10](P10.md)。

## P11 验收 · v0.12.0

- 180 个顶层测试（171 + 9）；全量普通、vet、race、本地编译、diff 检查通过。
- DNS CNAME 环路/冲突、DO 请求、错误 RCODE 证据、TTL 观测与显式端点约束、HTTP/3 部分正文停顿和 30 次连接、TCP 重置、历史计划复用授权及 UI 专项均通过。
- 30 次 QUIC 循环 goroutine baseline=13/final=13（短时专项）；两张 P11 离屏截图（构造数据），已有全页矩阵继续回归。
- 隔离 HOME 真实原生窗口 1050×720；schema 4、第二实例拒绝、退出通过。启动 3–28s 六次采样 RSS 95.2–112.6 MiB（按 KiB 数据换算），CPU 0.0–0.9%。本地 ARM64 约 26 MiB。
- 未推送、未打包、未发布。完整 DNSSEC 信任链、真实多跳/受控丢包、独立命名模板及小时级耐久仍未完成。

## P12 验收 · v0.13.0

- 本地 DNSSEC 根→父区→子区信任链签名夹具、DS mismatch、过期签名、缺失签名、CNAME 签名链、DO/CD、根锚过期与 NXDOMAIN Indeterminate 回归通过。
- Loopback UDP relay 延迟/抖动/丢包/队列/包预算测试，HTTP/3/QUIC 通过 relay 的端到端本地测试；拒绝非 loopback 和超预算配置。
- Happy Eyeballs 地址去重、双栈 stagger、晚到 socket 关闭、取消及实际连接族报告通过。
- SQLite worker 队列上限、串行 FIFO、UI 线程回调、写入计数、活动任务取消、关闭时不启动排队任务通过。
- 210 个顶层测试；全量 go test、go vet、go test -race、go build、git diff --check 逐项通过。miekg/dns 已整理为直接依赖。
- 三张 P12 专项离屏截图：p12-network-lab、p12-network-lab-small、p12-dnssec-validation。最小窗口 800×560 保持滚动可达；DNSSEC UI 明确展示 Secure 与 IANA KSK-2024 信任锚；中英文状态和故障实验室文案回归通过。截图使用固定夹具，不代表公网测量。
- 隔离 HOME 真实原生窗口 1050×720；SQLite Schema v4；第二实例被拒绝；正常退出。6 次 4–29s 空闲采样 RSS 110.1–111.6 MiB、CPU 0.0–0.1%。本地 ARM64 产物约 28 MiB。
- shutdown 新增 storage job 完成等待及 SQLite 写入最多 10 秒排空；回归验证数据库 worker 不会在 storage job 仍持有 store 时关闭。
- 所有网络实验限 loopback；DNSSEC 仅本地签名测试区，不访问公共递归器；未操作正式数据库；未推送、打包或发布。NSEC/NSEC3 否定证明、RFC 5011 自动锚更新、跨平台实机与长时耐久仍未完成。


## v0.13.0 macOS 发布包验收

- MyGo v0.11.1，`CGO_ENABLED=1`；分别构建 `darwin/arm64` 和 `darwin/universal`。Universal Mach-O 同时包含 arm64 与 x86_64。
- Info.plist：`dev.weepwood.netscope`，版本 `0.13.0`，最低 macOS `12.0`。
- 按无 Apple Developer ID 身份的方式发布：App 仅 ad-hoc 签名（TeamIdentifier 不存在），DMG 和 ZIP 不做身份签名；未进行 Apple notarization。
- 曾尝试移除 App 的 ad-hoc 签名。当前 macOS 主机直接运行该完全无签名的 Mach-O 会被系统以 SIGKILL 终止，因此最终保留 ad-hoc 签名以确保应用可执行。它不代表可信开发者签名，也不代表公证通过。
- Universal 与 arm64 DMG 均通过 `hdiutil verify`；只读挂载 Universal DMG，确认包含 NetScope.app 和 Applications 快捷入口。Universal app ZIP 通过 `unzip -t`；三个二进制发行资产均生成 SHA-256 清单。
- 从最终 Universal .app 的实际可执行文件启动：隔离 HOME、SQLite Schema v4、1050×720 原生窗口、第二实例互斥和正常退出均通过。
- 未签名身份/未公证分发可能触发 Gatekeeper 提示。下载者应先校验 SHA-256；如系统阻止打开，可在 Finder 中对 App 使用“按住 Control 键点按 → 打开”，并确认来源可信后再继续。
- 发布资产位于被 `.gitignore` 排除的 `build/release/assets/`，不会混入源代码提交。具体清单见 [v0.13.0 发布记录](RELEASE-v0.13.0.md)。


## v0.13.1 品牌与 Windows 平台适配验收

- 新增 1024 × 1024 NetScope 品牌图标、SVG 图形标志/字标、品牌规范与可重复生成脚本；MyGo 从同一 PNG 生成 macOS ICNS 与 Windows 多尺寸 ICO。
- 新增 Windows `ping.exe` 参数适配与英文/简体中文响应解析测试；Windows `<1 ms` 结果不伪装为精确 RTT。
- 新增 Windows `tracert.exe` 命令参数、三探针逐跳解析、超时/本地化输出测试；`<1 ms` 以 1ms 上界记录。Windows 原生 Raw Socket 路由追踪在 UI 禁用。
- 新增手动触发的 Windows x64 Release 工作流：Windows runner + MinGW-w64 CGO + MyGo/NSIS，构建和测试后将安装器上传至指定 GitHub Release，并合并 SHA-256 清单。
- `go test -count=1 ./...`、`go test -race -count=1 ./...`、`go vet ./...`、`go tool mygo vet` 全部通过。首次全量测试曾出现一次 `TestMonitorUIAddPausedAndTrend` 的 UI tester 瞬时失败；单测连续三次通过，后续全量测试与 race 测试均通过，仍需关注 Windows runner 上的 UI 测试稳定性。
- macOS ARM64 与 Universal 均由 MyGo 重新构建；Universal Mach-O 同时包含 arm64/x86_64，ARM64 包为 arm64。两套 App 均生成 `AppIcon.icns`，本机 ad-hoc 签名验证通过；两个 DMG `hdiutil verify`、Universal ZIP `unzip -t` 与 SHA-256 校验通过。
- Universal 与 ARM64 App 分别实际启动验收：隔离 HOME、SQLite Schema v4、1050×720 原生窗口、第二实例拒绝和正常退出均通过。
- macOS 上额外进行 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` 静态编译和 MyGo Windows 资源预构建，生成 GUI PE32+ AMD64 可执行文件并复制品牌资源。该步骤仅验证 Windows 目标编译与图标资源管线，不代表可发布构建；SQLite CGO 与 NSIS 安装器仍由 Windows runner 工作流进行真实构建。
- 发布后的复查见下节。Windows 实机交互、SmartScreen 真实提示和长期运行仍需后续验收。

## Windows 发布流程复查与本地修正

2026-12-27 复查 [v0.13.1 工作流日志](https://github.com/weepwood/NetScope/actions/runs/47392551911)。旧版安装包完成了构建、PE 检查与 NSIS 静默安装和卸载。工作流显示成功，但 `go test` 有 11 项失败，涉及主程序 6 项、journal 4 项和 network 1 项。旧脚本在失败后仍继续执行并上传了资产。该次运行不能作为 Windows 全量测试通过的依据。

- 手动工作流默认勾选 `verify_only`。留空 `release_tag` 会检出本次选中的提交，适合在打标签前验证开发分支。填写标签会检出对应标签的源码，旧标签不会包含本地修复。两种验证方式都跳过上传。
- 仅当明确取消勾选 `verify_only` 并填写与源码版本一致的发布标签，且依赖、测试、静态检查、构建、PE、安装前后程序 SHA-256 一致性、卸载全部通过时，才执行上传。每条原生命令都检查退出码。
- 在仓库根目录运行 `pwsh -NoProfile -File scripts/test-windows-workflow.ps1` 可以离线复查 24 个流程用例。它读取工作流中的两段 PowerShell，使用模拟命令、临时文件和合成 PE 数据，覆盖异常退出、分支与标签选择、安装文件差异、上传禁用、校验和合并。它不会运行编译器、安装器或访问 GitHub。另用 `actionlint .github/workflows/windows-release.yml` 检查工作流语法。
- 在 macOS ARM64 逐一给构建阶段的 9 个外部命令注入非零退出码，每次都在失败处停止。另验证了空导入表、额外 MinGW 运行时、正常 PE 和错误标签这四种情形。已通过 actionlint 与 PowerShell 语法解析，未调用 GitHub 发布接口。
- 11 项相关测试和 3 项补充测试在 macOS 单核条件下各通过 12 次。使用 LLVM-MinGW 交叉编译 Windows x64 GUI 主程序及 9 个测试二进制，启用 SQLite CGO。该验证没有运行 Windows 二进制，修订后的 Windows 原生测试、安装和卸载仍待验证。
- POSIX 环境验证数据库、备份和导出为常规文件且权限为 `0600`。Windows 验证常规文件及当前用户的读写能力。Windows 文件的实际访问权限由目录及文件 ACL 决定，Go 的权限位无法证明其他账户不可读。
