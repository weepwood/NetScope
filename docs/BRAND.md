# NetScope 品牌规范

## 品牌定位

NetScope 是本地优先的原生网络诊断工作台。品牌表达应偏向精密、可信、克制和工程化，不使用夸张的速度火焰、盾牌、地球或云端图案。

**核心语义：** Network visibility · Evidence · Local-first

**英文描述：** Local-first network diagnostics.

## 标志

- `resources/icon.png`：1024 × 1024 应用图标母版，供 MyGo 自动生成 macOS ICNS 和 Windows ICO/PE 图标。
- `resources/brand/netscope-mark.svg`：图形标志的可编辑 SVG 源文件。
- `resources/brand/netscope-wordmark.svg`：图形标志与 NetScope 字标组合。
- `scripts/generate-icon.py`：从固定几何与品牌色重新生成 PNG，依赖 Pillow。

图形由同心雷达环、方向刻度、扫描扇区和三节点路径组成，分别表达测量范围、方向/定位、主动观测和网络拓扑。应用图标使用完整方形画布，不预先裁圆角；由操作系统负责应用图标蒙版。

## 品牌色

| Token | HEX | 用途 |
|---|---|---|
| Midnight | `#07162F` | 图标与深色品牌底色 |
| Deep Blue | `#0D2C50` | 深色层次与辅助表面 |
| Signal Blue | `#168BFF` | 图标中的主信号蓝 |
| Light Accent | `#0D6FD0` | 浅色主题的强调色，保证白色前景对比度 |
| Dark Accent | `#35B8F6` | 深色主题的强调色，搭配深海军蓝前景 |
| Radar Cyan | `#35DCE6` | 雷达环、节点和高亮 |
| Signal Teal | `#27D7B8` | 扫描扇区、活动态 |
| Cloud White | `#F4F8FF` | 深色背景上的主要文字 |
| Steel | `#819BB9` | 次级文字与辅助说明 |

## 使用规则

- 应用名固定为 `NetScope`，文件 slug 固定为 `netscope`，反向域名标识为 `dev.weepwood.netscope`。
- 图形标志不添加文字、水印或额外外框；字标使用 `NetScope`，N、S 大写。
- 图标优先用于应用、安装器、开始菜单、Dock 和 README。小尺寸下保留同心环与核心点，不额外叠加复杂细节。
- 浅色 UI 使用现有主题系统，不将深色图标背景强行带入所有控件；品牌蓝/青只用于标志、强调和状态，不替代语义成功/警告/错误色。
- 不使用未经授权的 Apple、Windows 或网络设备厂商品牌标志。

## 构建

```sh
python3 -m pip install -r scripts/requirements-icon.txt
python3 scripts/generate-icon.py
```

MyGo 从 `resources/icon.png` 自动生成 macOS `.icns`，并为 Windows PE 与 NSIS 安装器生成多尺寸 `.ico`。不要分别手工维护不同平台的图标副本。
