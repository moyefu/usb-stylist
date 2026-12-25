# U盘美化助手（USB Stylist）

一款专为 **Ventoy / 普通 Windows U 盘** 打造的 **单文件、零依赖** 美化与目录同步工具。采用 Go 静态编译 + 内嵌 Windows 11 Fluent 风格 Web UI，放在 U 盘根目录即可在任意 Windows 电脑上双击运行。

## 核心功能

- **盘符美化（`autorun.inf`）**
  - 实时模拟 Windows「此电脑」盘符卡片预览（图标、别名、可用空间、描述）。
  - 无损编辑 `icon`、`label`（带 32 字符计数）、`action`，自动保留原有 `shell\*` 右键菜单与其他小节。
  - 自动清除只读/系统/隐藏属性后写入，支持切换 **UTF-16 LE (BOM)** 与 **ANSI (GB18030)** 编码，以及 `+S +H` 深度隐藏 / `+H` 普通隐藏。
- **多层级目录美化（`desktop.ini`）**
  - 左侧懒加载目录树，自动保护 `$RECYCLE.BIN`、`System Volume Information`、`FOUND.000`、`ventoy` 等系统目录。
  - 可视化配置目录图标（统一使用根相对路径 `\images\icon\...`，换电脑变盘符依然有效）、显示别名、悬浮提示、删除确认与视图模板。
  - 保存时自动为目录添加 `+S` 系统属性、设置 `desktop.ini` 属性并调用 `SHChangeNotify` 无感刷新。
- **图标工坊**
  - 高速索引并搜索 `\images\icon\` 下海量 `.ico` 图标（支持关键词、分类、前缀筛选与一键应用）。
  - 内置 **图片转 ICO** 工具：支持拖入 PNG / JPG / WEBP / GIF / BMP，提供 Cover/Contain 模式与 0%–50% 圆角实时预览，输出标准 5 帧多尺寸（256/64/48/32/16px）`.ico` 到 `\images\icon\custom\`。
- **README 目录同步**
  - 智能定位并仅替换 `README.txt` 中的 **「▌目录结构说明」** 区块，原封不动保留其余文档内容。
  - 自动检测并延续原文件编码（UTF-16 LE / UTF-8 / GB18030），支持 1~3 级深度、自动复用 `desktop.ini` 别名/提示与旧备注、写入前实时预览与变更对比。
- **零依赖现代界面**
  - 支持浅色 / 深色双主题（默认跟随系统）。
  - 优先使用 Edge/Chrome `--app` 独立应用窗口启动，精简版系统自动回退默认浏览器。

## 快速使用

1. 前往 [Releases](https://github.com/moyefu/usb-stylist/releases) 下载 `U盘美化助手.exe`。
2. 直接将 `U盘美化助手.exe` 放到 U 盘根目录。
3. 双击运行，程序会自动识别自身所在盘符。

## 本地构建

要求：Go 1.26+（当前 `go.mod` 使用 Go 1.27.4）

```powershell
# 运行单元测试
go test -v ./...

# 生成程序图标与 Windows 资源清单（.syso）
go run ./cmd/genicon
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico assets/app.ico -manifest assets/app.manifest -o rsrc_windows_amd64.syso

# 编译单文件无黑框 EXE
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="-H=windowsgui -s -w" -o "dist\U盘美化助手.exe" .
```

## 许可证

[MIT License](LICENSE)
