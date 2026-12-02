[English](README.md) | [简体中文](README.zh-CN.md)

# PDFLoopPlayer

PDFLoopPlayer 是一款面向桌面的本地文档播放工具，可管理并循环播放 PDF、TXT 和常见图片。支持多文件播放列表、定时翻页、页面旋转，以及在当前屏幕或指定显示器全屏播放。源文件保留在原始位置；应用只在本地保存文件路径和播放设置。

作者：[userfhy](https://github.com/userfhy) · [GitHub 仓库](https://github.com/userfhy/PDFLoopPlayer) · [MIT 开源协议](LICENSE)

## 功能

### 文件播放列表

- 使用 Windows 原生文件选择框一次添加多个 PDF、TXT 或图片，也可直接从资源管理器将文件拖入主窗口。支持 PDF、TXT、PNG、JPG/JPEG、WebP、BMP、GIF、SVG 和 AVIF。
- 选择文件夹并扫描其第一层支持的媒体文件（不递归子文件夹）。
- 启用或停用列表项目，调整项目顺序；从列表移除不会删除硬盘上的原始文件。
- 支持两种自动播放计时方式：每页停留指定秒数，或让整个 PDF 或 TXT 在指定时长内播放完毕。
- 查看 PDF、TXT 或图片预览；PDF 和 TXT 可切换页面，三种文件均可在预览时旋转。列表中的旋转角度可保存并应用到播放。
- TXT 最大支持 2 MiB，按固定尺寸在本地分页，换屏或调整窗口大小不会改变页码。支持 UTF-8、带 BOM 的 UTF-16 和 GB18030（兼容 GBK）。

### 全屏播放

- 在当前主屏幕全屏播放。
- 选择系统检测到的显示器，在对应屏幕打开独立播放窗口，适用于第二屏/投影。
- 播放期间可切换页面显示模式：自适应、铺满（可能裁切）、拉伸铺满（可能变形）、适合宽度、适合高度。下次开始播放时恢复上次的全局选择。也可在列表的「显示模式」列为单个文件独立设置，预览同样遵循该文件的设置。
- 列表显示每个文件的已播放次数。完整播放至最后一页或图片倒计时结束时加 1；提前跳过或退出不计。
- 主窗口显示当前文件、页码和倒计时。中途停止播放或退出时，位置保存在 SQLite 中；重新打开程序后，可点 **从上次位置播放**，在所选显示器上接着播放并使用该页剩余时间。普通播放按钮仍从头开始。
- 播放时支持旋转文档页面或图片；鼠标移动可显示播放控制栏。
- 键盘快捷键：`←` / `PageUp` 上一页，`→` / `PageDown` 下一页，`Space` 暂停/继续，`R` 顺时针旋转，`Esc` 退出播放窗口。

## 程序截图

![index](./screenshot/image1.png)

### 系统托盘与窗口

- 主窗口可正常最小化到任务栏。
- 点击窗口关闭按钮时，应用保持运行并隐藏到系统托盘，不会直接退出。
- 点击托盘图标可显示/隐藏主窗口；右键托盘图标可打开菜单。
- 托盘菜单提供“显示主窗口”“开始播放”“最小化窗口”“隐藏到托盘”和“退出 PDFLoopPlayer”。“开始播放”会在主屏启动播放；要结束进程，请选择“退出 PDFLoopPlayer”。

### 外观与本地数据

- 使用主窗口顶部的语言下拉菜单，在简体中文和 English 之间切换。默认使用简体中文，语言选择会在重启后保留。
- 默认使用亮色主题，可在主界面切换主题；主题偏好保存在本地 SQLite 设置中，并同步应用到播放窗口。
- 播放列表和播放参数保存在 SQLite 数据库中。
- 文件均通过本地路径读取，不会上传到网络或复制进应用数据库。

## 技术栈

| 类别 | 技术 | 用途 |
| --- | --- | --- |
| 桌面应用 | Go 1.27、Wails v3.1.0 | Windows 原生应用、窗口与显示器管理、Go 服务 |
| 用户界面 | Vue 3.5、TypeScript 6.0 | 主窗口、播放列表、预览及播放控制 |
| 前端构建 | Vite 8.3、Vite+ 1.8 | 开发服务器、类型检查和生产构建 |
| PDF 渲染 | PDF.js 6.5 | 在本地渲染 PDF 页面 |
| 本地数据库 | SQLite（通过 `modernc.org/sqlite` 1.63） | 播放列表、偏好设置和播放进度 |
| 内嵌网页视图 | Microsoft Edge WebView2 | 在 Windows 桌面应用中显示前端界面 |

## 环境要求

- Windows 10/11 x64
- Go 1.27 或更高版本
- Node.js（建议使用满足当前依赖要求的最新 LTS）和 npm
- Microsoft Edge WebView2 Runtime
- Wails v3 CLI 3.1.0
- Vite+ CLI（项目通过 `vite-plus` 管理 Vite、构建、检查等前端工具）

## 开发环境准备

安装 Wails CLI：

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
wails3 doctor
```

安装 Go 与前端依赖：

```powershell
go mod tidy
cd frontend
npm install
cd ..
```

如本机尚未安装项目使用的 Vite+ CLI，可按 Vite+ 官方安装方式安装。项目依赖已在 `frontend/package.json` 中声明。

## 开发运行

在项目根目录执行：

```powershell
wails3 dev
```

开发模式会启动前端开发服务器、生成 Wails 绑定并构建/运行 Windows 桌面应用。首次运行需要安装 Go/npm 依赖；若 WebView2 Runtime 尚未安装，请先安装运行时。

仅开发前端时：

```powershell
cd frontend
npm run dev
```

## GitHub Actions 发布

程序版本统一记录在仓库根目录的 `VERSION` 文件中，前端页脚会自动显示该版本。发布前先将 `VERSION` 更新为新的稳定三段版本号（例如 `1.2.3`）并提交；工作流会直接读取它，不需要在运行时再次输入版本号。

仓库的 `.github/workflows/release.yml` 仅由 GitHub Actions 页面中的 **Run workflow** 手动触发，不会在 push 或 PR 时自动发布。工作流会构建 Windows x64 NSIS 用户级安装包、生成发布说明，并发布 `vVERSION` 标签对应的 Release（如 `v1.2.3`）。安装包命名为 `pdfloopplayer-版本号-amd64-installer.exe`。

默认情况下，工作流不会覆盖已存在的版本。要替换同一版本，请手动运行工作流时启用 **replace_existing_version**：现有 Release 会先转为草稿，再将版本标签移到本次提交，替换安装包和发布说明，最后重新发布。GitHub 仓库需允许 Actions 使用 `contents: write` 权限发布 Release。

## 构建与检查

在项目根目录构建 Windows 应用：

```powershell
wails3 build
```

开发构建可运行：

```powershell
wails3 build DEV=true
```

检查前端：

```powershell
cd frontend
npm run build
vp check --no-fmt
```

运行 Go 测试：

```powershell
go test ./...
```

Windows 可执行文件通常输出到 `bin/`。最终分发前应在目标 Windows 机器上验证托盘图标、关闭到托盘、退出菜单、PDF 解码以及多显示器行为。

## 项目结构

```text
.
├── main.go                 # Wails 应用、主窗口和系统托盘初始化
├── appservice.go           # PDF 文件、SQLite 设置、显示器与播放窗口服务
├── build/                  # Wails 构建配置、平台资源和应用图标
├── frontend/
│   ├── src/App.vue         # 播放列表与 PDF 预览界面
│   ├── src/Playback.vue    # 全屏/多屏播放界面
│   ├── src/style.css       # 主界面和播放界面样式
│   └── bindings/           # Wails 生成的 TypeScript 绑定
├── Taskfile.yml            # Wails 构建任务入口
├── go.mod                  # Go 模块与依赖
└── README.md
```

## 数据与隐私

Windows 用户配置目录下的数据库：

```text
%APPDATA%\PDFLoopPlayer\pdf-loop-player.db
```

数据库仅保存播放列表记录（包括 PDF 路径、启用状态、排序和时长设置），不会保存 PDF 文件内容。移除列表记录或卸载应用不会删除原始 PDF。若 PDF 被移动或删除，列表记录仍会保留；请重新选择文件或将其从列表移除。

主题偏好保存在本地 SQLite 设置数据库中，与其他应用设置共用；清除 WebView2 网站数据不会重置主题。

## 使用提示与限制

- 文件夹扫描仅扫描所选目录的第一层，不会搜索子目录。
- 相同文件路径不会重复加入播放列表；拖入时仅接受支持的文件格式。
- 第二屏播放依赖 Windows 正确识别显示器；连接或断开显示器后，可在主界面刷新屏幕列表。
- 托盘图标可能被 Windows 收纳在任务栏“隐藏的图标”区域。
- 若选择关闭窗口后退出应用，请通过托盘菜单选择“退出 PDFLoopPlayer”。
- 项目当前目标平台为 Windows 桌面，不包含 Android 或 iOS 版本。

## Windows NSIS 安装包

### 准备 NSIS

项目的 Windows 打包任务会在构建前检查 NSIS 命令行编译器 `makensis`。尚未安装时，可运行 `winget install -e --id NSIS.NSIS`；没有 winget 时，可从 NSIS 官网下载安装。安装后重新打开 PowerShell，运行 `Get-Command makensis -CommandType Application` 检查是否已在 `PATH` 中。

若已安装但仍找不到，可以将 NSIS 目录加到**当前 PowerShell 会话**的 `PATH`，再从同一个窗口打包：

```powershell
$nsis = @("${env:ProgramFiles(x86)}\NSIS", "$env:ProgramFiles\NSIS") |
    Where-Object { Test-Path -LiteralPath (Join-Path $_ 'makensis.exe') } |
    Select-Object -First 1
if (-not $nsis) { throw '找不到 makensis.exe，请确认 NSIS 的实际安装目录。' }
$env:Path = "$nsis;$env:Path"
Get-Command makensis -CommandType Application
```

如果装在自定义位置，把上面的候选目录换成实际安装目录。若要在每次启动终端时都生效，将该目录加入 Windows 用户环境变量 `Path`。

### 生成安装包

在项目根目录运行：

```powershell
wails3 package GOOS=windows
```

默认使用 NSIS，安装包采用 LZMA 固实压缩以减小体积（32 MB 字典）。任务会构建应用、生成 WebView2 安装引导程序，再编译安装包。默认按“当前用户”安装，与 GitHub Actions 的发布包一致，一般不需要管理员权限。安装包输出到 `bin/`，本地构建文件名形如 `pdfloopplayer-amd64-installer.exe`；手动触发 GitHub Actions Release 后，发布文件名包含程序版本号，例如 `pdfloopplayer-0.0.1-amd64-installer.exe`。

如需升级旧的“所有用户”安装，可显式构建管理员安装包：

```powershell
wails3 task windows:package INSTALL_SCOPE=machine
```

首次按当前用户安装时，默认目录是 `%LOCALAPPDATA%\Programs\PDFLoopPlayer`。升级前请先从托盘退出程序；同一安装范围的新版会沿用原目录（包括自定义目录），更新 Windows“已安装的应用”中的同一条记录。如果旧版用了不同的安装范围，请使用同范围的安装包升级，或先在“已安装的应用”中卸载旧版。播放列表和设置数据库保留在 `%APPDATA%\PDFLoopPlayer`。若系统缺少 WebView2 Runtime，安装引导会处理运行时安装。

### 修改 NSIS 安装器

安装脚本位于 `build/windows/nsis/project.nsi`。可在此调整安装界面、快捷方式、默认安装位置或许可页面。产品名称、版本和发行信息由 `build/config.yml` 与 `build/windows/info.json` 提供。修改后再次运行 `wails3 package GOOS=windows`。

## 程序图标

统一图标源为 `build/appicon.svg`。已移除 SVG 元数据并压缩路径数据，源文件约从 1 MB 减至 0.5 MB；配套的 `build/appicon.png` 是 1024×1024 的 8 位 PNG。程序窗口、NSIS 安装器、托盘、界面品牌和 favicon 均使用这套图标；Windows ICO 包含 16–256 像素，托盘会自动选择匹配的尺寸。macOS 与 Linux 的打包图标也由同一源文件生成。

更新 SVG 后，在项目根目录运行：

```powershell
magick -background none build/appicon.svg -resize 1024x1024 -depth 8 -strip -define png:compression-level=9 build/appicon.png
wails3 generate icons -input build/appicon.png -sizes 256,128,64,48,40,32,28,24,20,16 -windowsfilename build/windows/icon.ico -macfilename build/darwin/icons.icns
Copy-Item build/windows/icon.ico build/windows/tray.ico -Force
Copy-Item build/darwin/icons.icns build/darwin/dmg-file-icon.icns -Force
Copy-Item build/appicon.png build/darwin/dmg-file-icon.png -Force
Copy-Item build/appicon.png frontend/public/appicon.png -Force
```

Windows 可执行文件和 NSIS 安装器都使用 `build/windows/icon.ico`。macOS 的 Icon Composer 图层位于 `build/appicon.icon/Assets/wails_icon_vector.svg`，与主 SVG 同步；重新构建时由 Wails 更新 Apple 资源目录。

## 开源协议

本项目以 [MIT License](LICENSE) 开源。下表列出主要技术依赖及其上游协议；每个组件仍分别受其自身协议约束。

| 组件 | 版本 | 协议 |
| --- | --- | --- |
| PDFLoopPlayer | 应用本身 | MIT |
| Go | 1.27 | BSD-3-Clause |
| Wails | 3.1.0 | MIT |
| Vue | 3.5.46 | MIT |
| TypeScript | 6.0.3 | Apache-2.0 |
| Vite / Vite+ | 8.3.8001 / 1.8.0 | MIT |
| PDF.js（`pdfjs-dist`） | 6.5.438 | Apache-2.0 |
| `modernc.org/sqlite` Go 驱动 | 1.63.0 | BSD-3-Clause |
| SQLite 数据库引擎 | 3.54.1（由驱动捆绑） | 公共领域（Public Domain） |

应用还使用了其他直接及传递依赖，其适用的声明和协议条款仍然有效。完整依赖信息请参见 `go.mod`、`go.sum`、`frontend/package.json`、`frontend/package-lock.json` 以及各依赖附带的协议文件。

本项目以 MIT License 开源，详见 [LICENSE](LICENSE)。
