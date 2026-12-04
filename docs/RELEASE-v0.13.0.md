# NetScope v0.13.0 发布记录

## 版本

- 应用版本：`0.13.0`
- Git tag：`v0.13.0`
- 功能实现提交：`0564ec5`（完善 NetScope DNSSEC 与本地网络实验能力）
- 发布平台：macOS 12.0+

## macOS 发行资产

本机资产目录：`build/release/assets/`（已被 `.gitignore` 排除）。

| 文件 | 目标 | 说明 |
|---|---|---|
| `NetScope-0.13.0-macOS-universal.dmg` | Intel + Apple Silicon | 推荐安装包 |
| `NetScope-0.13.0-macOS-arm64.dmg` | Apple Silicon | 专用安装包 |
| `NetScope-0.13.0-macOS-universal.zip` | Intel + Apple Silicon | NetScope.app ZIP |
| `SHA256SUMS.txt` | — | 二进制资产 SHA-256 |
| `RELEASE_NOTES.md` | — | GitHub Release 正文 |

## 签名与 Gatekeeper

- 不使用 Apple Developer ID Application 证书，不进行 Apple notarization。
- App bundle 保留 ad-hoc 签名（`codesign --sign -`，没有 Team ID），仅用于满足 macOS 本机代码执行/完整性要求；这不是可信开发者签名。
- DMG 与 ZIP 不做开发者身份签名。
- 完全移除 App 的 ad-hoc 签名后，本机 macOS 会将进程以 SIGKILL 终止。因此最终安装包保留 ad-hoc 签名，而不是发布无法在目标系统运行的完全未签名 App。
- 下载者应先校验 SHA-256。Gatekeeper 可能提示无法验证开发者；如系统允许，可在 Finder 中 Control-单击 App 并选择“打开”，确认来源可信后继续。

## 构建与验证

```sh
CGO_ENABLED=1 go tool mygo build -platform darwin/arm64 -o build/release -version 0.13.0 -sign -
CGO_ENABLED=1 go tool mygo build -platform darwin/universal -o build/release -version 0.13.0 -sign -
```

- arm64 与 universal 构建成功；Universal Mach-O 同时包含 `arm64` 与 `x86_64`。
- Info.plist：`dev.weepwood.netscope` / `0.13.0` / macOS `12.0`。
- App 的 ad-hoc code signature 本地验证通过；不含 Developer ID TeamIdentifier。
- 两个 DMG 通过 `hdiutil verify`，Universal DMG 只读挂载检查 App 和 Applications 快捷入口。
- Universal ZIP 通过 `unzip -t`；三个发行二进制资产均生成 SHA-256。
- 最终 Universal App 实际启动 smoke test：隔离 HOME、SQLite Schema v4、1050×720 原生窗口、第二实例拒绝和正常退出均通过。

## 本版本范围与限制

- 本次仅发布 macOS Universal 与 Apple Silicon 包；没有生成 Windows/Linux 安装包。
- 未配置自动更新签名密钥或更新端点。
- 本地构建没有自定义品牌图标资产；如后续补齐图标，应在下一版本重新构建，不要替换已发布 v0.13.0 的二进制资产。
- P12 后续仍有 NSEC/NSEC3 否定证明、RFC 5011 自动锚更新、跨平台实机与长时耐久等未完成事项，见 [QA.md](QA.md)。
