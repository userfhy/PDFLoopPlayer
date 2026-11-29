# PDFLoopPlayer

Windows 本地 PDF 播放列表管理器，技术栈：

- Wails 3.1.0
- Go 1.27+
- Vue 3 + TypeScript + Vite
- PDF.js
- SQLite（modernc.org/sqlite，纯 Go SQLite 驱动）

## 当前功能

- 原生文件选择框：多选 PDF
- 选择目录，扫描目录第一层 PDF（不递归）
- SQLite 持久化播放列表
- 启用/禁用 PDF
- 每页停留时间、整个 PDF 播放时长两种配置模式
- 播放列表上移/下移
- 删除播放列表记录（不会删除磁盘原文件）
- PDF.js 页面预览与翻页

第一阶段仅实现管理和预览，不含自动播放调度、全屏第二屏。

## 环境要求

- Windows 10/11 x64
- Go 1.27+
- Node.js LTS + npm
- WebView2 Runtime（Windows 11 通常已安装）
- Wails 3 CLI

## 创建 / 准备项目

先安装 Wails CLI：

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
wails3 doctor
```

如需从官方 Vue 模板创建全新项目，可先执行：

```powershell
wails3 init -n PDFLoopPlayer -t vue
```

然后用本项目文件覆盖模板同名文件，并确认 `go.mod` 的 module 为：

```text
github.com/userfhy/PDFLoopPlayer
```

## 安装依赖

在项目根目录：

```powershell
go mod tidy
cd frontend
npm install
cd ..
```

## 生成 Wails TypeScript Bindings

在项目根目录执行：

```powershell
wails3 generate bindings -ts
```

`AppService` 位于 Go `main` 包，module path 为 `github.com/userfhy/PDFLoopPlayer`。生成文件应出现在：

```text
frontend/bindings/github.com/userfhy/PDFLoopPlayer/appservice.ts
```

如果你的 Wails CLI 生成目录与此不同，以实际生成目录为准，并同步修改 `frontend/src/App.vue` 中的 import 路径。

## 开发运行

在项目根目录运行（命令末尾不要加反斜杠）。Wails 会自动生成 TypeScript bindings，并调用前端的 `build:dev` 脚本。

```powershell
wails3 dev
```

## 构建 Windows 可执行文件

```powershell
wails3 build
```

输出通常位于 `bin` 目录。

## 数据库位置

SQLite 数据库位于：

```text
%APPDATA%\PDFLoopPlayer\pdf-loop-player.db
```

删除应用不会自动删除原始 PDF。数据库中保存的是 PDF 路径和播放设置，不会复制或修改原始文件。

## 说明

1. 当前扫描目录只扫描第一层，不递归子目录。
2. 相同绝对路径不会重复加入。
3. 文件被移动或删除后，记录仍保留；预览时会提示读取失败，可从列表移除后重新导入。
4. PDF.js 首次安装需要 npm 下载依赖。正式构建后，PDF.js worker 会随前端资源打包。
5. 本项目代码是第一阶段起始实现；请在目标 Windows 开发机执行 `go mod tidy`、`npm install`、`wails3 generate bindings -ts` 后编译验证。
