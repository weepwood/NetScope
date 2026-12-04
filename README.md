# NetScope

本地优先的网络诊断工作台。MyGo v0.11.1 / Go 1.27.3+，首版纯 Native UI。
当前为开发版本，不发布、不推送。

## 开发

在本机项目目录执行（若已安装 Go，则直接使用 go）：

```sh
export PATH="$PWD/.tools/go/bin:$PATH"
go mod tidy
go test ./...
go build -o netscope .
./netscope
# 或 go tool mygo dev
```

## 首版范围

- HTTP(S) 目标，自动 / IPv4 / IPv6；显式用户触发，取消、15 秒总超时。
- DNS、TCP、TLS、HTTP/1.1 分层诊断，真实网络测量，证书校验。
- HTTP 状态码只表明收到响应，不代表业务健康；不跟随重定向、不下载正文。
- 最多 30 条会话内历史，复制纯文本报告，不落盘、不发送遥测。
- 原生主题、窗口布局、键盘输入。当前默认英文 UI，中文本地化列入后续。

产品与技术方案见 [docs/PRODUCT.md](docs/PRODUCT.md)。
