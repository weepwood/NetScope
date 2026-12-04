# NetScope v0.13.0 发布候选记录

## 版本与代码

- 应用版本：`0.13.0`
- 预期 Git tag：`v0.13.0`
- 功能实现提交：`0564ec5`（完善 NetScope DNSSEC 与本地网络实验能力）
- 平台：macOS 12.0+

## 发布资产

本机资产目录：`build/release/assets/`（已被 `.gitignore` 排除）。

| 文件 | 目标 | 说明 |
|---|---|---|
| `NetScope-0.13.0-macOS-universal.dmg` | Intel + Apple Silicon | 推荐安装包 |
| `NetScope-0.13.0-macOS-arm64.dmg` | Apple Silicon | 较小的专用包 |
| `NetScope-0.13.0-macOS-universal.zip` | Intel + Apple Silicon | NetScope.app ZIP |
| `SHA256SUMS.txt` | — | 三个二进制资产的 SHA-256 |
| `RELEASE_NOTES.md` | — | 面向发布页的版本说明 |

构建命令：

```sh
CGO_ENABLED=1 go tool mygo build -platform darwin/arm64 -o build/release -version 0.13.0 -sign -
CGO_ENABLED=1 go tool mygo build -platform darwin/universal -o build/release -version 0.13.0 -sign -
```

## 验收

- arm64 和 universal 编译成功；Universal Mach-O 同时包含 `arm64` 与 `x86_64`。
- Info.plist：`dev.weepwood.netscope`，版本 `0.13.0`，最低 macOS `12.0`。
- App bundle ad-hoc signature 通过 `codesign --verify --deep --strict`。
- 两个 DMG 通过 `hdiutil verify`；Universal DMG 已挂载检查 App 与 Applications 快捷入口。
- Universal app ZIP 通过 `unzip -t`。
- Universal .app 实际启动 smoke test：隔离 HOME、SQLite schema v4、1050×720 原生窗口、第二实例互斥和正常退出均通过。

## 尚未完成的正式发布门禁

1. Git 仓库没有配置 `origin`，尚未确定 GitHub 目标仓库；GitHub 账号仓库列表和仓库搜索没有找到 NetScope 对应仓库。不得猜测目标或擅自创建新仓库。
2. 构建机器没有有效 Developer ID Application 身份，当前为 ad-hoc 签名；没有完成 Apple notarization。`spctl` 不接受此包作为已公证的网络下载应用。
3. 未配置自动更新签名密钥、更新端点或 GitHub Release 上传目标。
4. 尚未生成 Windows/Linux 安装包，也未完成这些平台实机验收。
5. 当前构建没有自定义品牌图标资源；后续正式发布前应补齐图标资产并重新构建。

因此，本记录描述的是本地可验证的 macOS 发布候选包，不代表 GitHub Release 已发布，也不代表 macOS 公证分发已就绪。
