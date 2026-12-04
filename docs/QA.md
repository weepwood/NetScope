# P0 验收记录

设备：macOS arm64 / Go 1.27.4 / MyGo v0.11.1。

- 8 项诊断内核测试通过：输入解析、HTTP、TLS、取消与超时、地址族及拒绝连接、localhost 解析、不重定向及报告不含查询参数、响应头大小限制。
- 2 项 Native UI 离屏测试通过：初始状态、输入校验、导航、报告回看、历史清除、最小窗口和深色模式。
- go vet ./... 通过，go build 成功，本地二进制 netscope 约 17 MB。
- 浅色/深色 UI 离屏截图位于 build/qa/netscope-light.png 和 build/qa/netscope-dark.png；使用固定的测试数据，不是真实公网探测结果。
- 开发版进程已启动，尚未进行屏幕录制权限下的真实窗口逐项人工交互验收。
- go mod tidy 首轮被慢速的第三方测试资源下载阻塞，改用 go test -mod=mod / go vet -mod=mod / go build -mod=mod 完成当前运行依赖验证。正式打包和 CLI 全量依赖整理尚未验收。
- 未执行公网性能测试、Windows/Linux 实机测试、签名、打包、远程推送或发布。

复验：PATH="$PWD/.tools/go/bin:$PATH" go test ./...；NETSCOPE_CAPTURE="$PWD/build/qa" go test -count=1 ./...。
