[English](README.md) | [简体中文](README.zh-CN.md)

# PDFLoopPlayer

PDFLoopPlayer is a lightweight Windows desktop app for managing and presenting local PDFs, TXT files, and common image files. Build a playlist, configure automatic playback, rotate pages, and present full-screen on your main display or another connected screen. Your source files stay where they are; the app stores only local paths and playback settings.

[Author: userfhy](https://github.com/userfhy) · [GitHub repository](https://github.com/userfhy/PDFLoopPlayer) · [MIT License](LICENSE)

## Features

### Playlist and previews

- Add multiple files with the native Windows picker, or drag files from File Explorer into the main window.
- Supported formats: PDF, TXT, PNG, JPG/JPEG, WebP, BMP, GIF, SVG, and AVIF.
- Scan the top level of a selected folder for supported media files (subfolders are not scanned).
- Enable or disable playlist items, drag to reorder, and remove entries without deleting the original files.
- Preview PDFs, TXT files, and images. Navigate PDF and TXT pages and rotate any supported file.
- TXT files (up to 2 MiB) are paginated locally at a fixed page size, so resizing or switching displays does not change page numbers. UTF-8, UTF-16 with a BOM, and GB18030 (including GBK) are supported.
- Save a rotation setting for each playlist item.

### Full-screen playback

- Start full-screen playback on the primary display or open a separate playback window on a selected display, including a second monitor or projector.
- Choose a display mode: fit, fill (may crop), stretch to fill (may distort), fit width, or fit height. The last global selection is restored the next time you start playback. Each playlist entry can override it in the Display mode column; previews use the same mode.
- The playlist shows completed plays per file. A play counts when the final page or image finishes its timer; skipping past it or exiting early does not count.
- The main window shows the current file, page, and countdown. When playback stops before finishing, the last position is saved in SQLite. After reopening the app, use **Resume from last position** to continue on the selected display with the remaining time. The regular playback buttons still start from the beginning.
- Configure automatic playback by setting a duration per page or a total duration for each PDF or TXT file.
- Rotate pages during playback. Move the mouse to reveal the playback controls.
- Keyboard shortcuts: `Left` / `PageUp` for previous page, `Right` / `PageDown` for next page, `Space` to pause or resume, `R` to rotate clockwise, and `Esc` to close the playback window.

## Screenshot

![index](./screenshot/image1.png)

### Window and system tray

- Minimize the main window to the taskbar. Closing it hides the app in the system tray instead of exiting.
- Click the tray icon to show or hide the main window; right-click it to open the tray menu.
- Tray menu options include **Show Main Window**, **Start Playback** (on the primary display), **Minimize Window**, **Hide to Tray**, and **Quit PDFLoopPlayer**. Choose **Quit PDFLoopPlayer** to exit the app.

### Appearance and local storage

- Use the language selector at the top of the main window to switch between Simplified Chinese and English. Simplified Chinese is the default, and your choice is saved across restarts.
- Light theme is enabled by default; the selected theme is saved in the local SQLite settings database and shared with the playback window.
- Playlist entries and playback settings are stored in a local SQLite database.
- Media files are read from their original local paths. They are not uploaded or copied into the app database.

## Technology stack

| Area | Technology | Use |
| --- | --- | --- |
| Desktop application | Go 1.27, Wails v3.1.0 | Native Windows application, windows, display selection, and Go services |
| User interface | Vue 3.5, TypeScript 6.0 | Main window, playlist, previews, and playback controls |
| Frontend build | Vite 8.3, Vite+ 1.8 | Development server, type checks, and production bundles |
| PDF rendering | PDF.js 6.5 | Local PDF page rendering |
| Local database | SQLite via `modernc.org/sqlite` 1.63 | Playlist, preferences, and playback bookmarks |
| Embedded web view | Microsoft Edge WebView2 | Renders the frontend in the Windows desktop app |

## Requirements

- Windows 10/11, x64
- Go 1.27 or later
- Node.js and npm (use a version compatible with the frontend dependencies)
- Microsoft Edge WebView2 Runtime
- Wails v3 CLI 3.1.0
- Vite+ CLI; frontend tooling is managed by the `vite-plus` package

## Development setup

Install the Wails CLI and check the development environment:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
wails3 doctor
```

Install Go and frontend dependencies from the repository root:

```powershell
go mod tidy
cd frontend
npm install
cd ..
```

If Vite+ is not available on your machine, install it using the official Vite+ instructions. The project declares its frontend dependencies in `frontend/package.json`.

## Run in development

From the repository root:

```powershell
wails3 dev
```

Development mode starts the frontend development server, generates Wails bindings, and builds/runs the Windows desktop app. Install the WebView2 Runtime if it is not already present.

To run only the frontend:

```powershell
cd frontend
npm run dev
```

## Build and checks

Build the Windows application from the repository root:

```powershell
wails3 build
```

For a development build:

```powershell
wails3 build DEV=true
```

Build and check the frontend:

```powershell
cd frontend
npm run build
vp check --no-fmt
```

Run Go tests:

```powershell
go test ./...
```

Windows executables are typically written to `bin/`. Before distributing a build, verify the tray icon, hide-to-tray behavior, quit action, PDF rendering, and multi-monitor playback on a Windows machine.

## GitHub Actions release

The application version is stored in the root `VERSION` file and is also shown in the app footer. Before releasing, update `VERSION` to the desired stable three-part version (for example, `1.2.3`) and commit the change. The workflow reads the version automatically; no version input is required when starting the run.

The workflow at `.github/workflows/release.yml` is triggered manually with **Run workflow** in GitHub Actions. It does not publish on pushes or pull requests. It builds a Windows x64 per-user NSIS installer, generates release notes, and publishes `v<version>` with an installer named `pdfloopplayer-<version>-amd64-installer.exe`.

By default, the workflow refuses to overwrite an existing version. To replace one, enable **replace_existing_version** when manually starting the workflow. The existing release is converted to a draft, its version tag is moved to the selected commit, and the installer and release notes are replaced before the release is published again. The repository must allow GitHub Actions to write contents (`contents: write`).

## Data and privacy

The SQLite database is stored under the current Windows user's application data directory:

```text
%APPDATA%\PDFLoopPlayer\pdf-loop-player.db
```

It stores playlist metadata, such as file paths, enabled state, sort order, and timing settings—not the contents of the source files. Removing an item or uninstalling the app does not delete the original file. If a source file is moved or deleted, its playlist entry remains until you select the file again or remove the entry.

The theme preference is stored in the local SQLite settings database alongside the other app settings. Clearing WebView2 site data does not reset it.

## Usage notes and limitations

- Folder scans cover only the selected folder's top level; subfolders are not searched.
- The same file path is not added to the playlist more than once. Drag-and-drop accepts only the supported file formats.
- Secondary-display playback depends on Windows detecting the displays correctly. Refresh the display list after connecting or disconnecting a monitor.
- Windows may place the tray icon in the taskbar's hidden-icons area.
- Use **Quit PDFLoopPlayer** in the tray menu to exit the app; closing the main window only hides it.
- The current target is Windows desktop. Android and iOS are not supported.

## Windows NSIS installer

### Install NSIS

The Windows packaging task checks for the NSIS command-line compiler, `makensis`. If it is not installed, use:

```powershell
winget install -e --id NSIS.NSIS
```

Alternatively, install NSIS from its official website. Reopen PowerShell and verify that `makensis` is on `PATH`:

```powershell
Get-Command makensis -CommandType Application
```

If NSIS is installed but not on `PATH`, add its installation folder to the current PowerShell session:

```powershell
$nsis = @("${env:ProgramFiles(x86)}\NSIS", "$env:ProgramFiles\NSIS") |
    Where-Object { Test-Path -LiteralPath (Join-Path $_ 'makensis.exe') } |
    Select-Object -First 1
if (-not $nsis) { throw 'Could not find makensis.exe. Check the NSIS installation folder.' }
$env:Path = "$nsis;$env:Path"
Get-Command makensis -CommandType Application
```

If NSIS is installed in a custom location, replace the candidate paths above. To make the change permanent, add the installation folder to the Windows user `Path` environment variable.

### Build an installer

From the repository root:

```powershell
wails3 package GOOS=windows
```

The package task builds the app, generates the WebView2 bootstrapper, and compiles the NSIS installer. The installer uses solid LZMA compression with a 32 MB dictionary to reduce its size. The default scope is per-user, matching the GitHub Actions release. The local output is written to `bin/` as `pdfloopplayer-amd64-installer.exe`.

To build an all-users installer, for example to upgrade an older per-machine installation:

```powershell
wails3 task windows:package INSTALL_SCOPE=machine
```

A fresh per-user installation defaults to `%LOCALAPPDATA%\Programs\PDFLoopPlayer`. An upgrade in the same scope reuses the existing directory, including any custom location, and updates the same **Installed apps** entry. Quit PDFLoopPlayer from the tray before upgrading. If an older copy was installed in the other scope, use a matching installer or uninstall that copy in **Installed apps** first. The playlist and settings database stays in `%APPDATA%\PDFLoopPlayer`. If the WebView2 Runtime is missing, the bootstrapper handles its installation.

The NSIS script is `build/windows/nsis/project.nsi`. Product metadata and build information are configured in `build/config.yml` and `build/windows/info.json`.

## Application icons

The shared icon source is `build/appicon.svg`; the matching `build/appicon.png` is a 1024 × 1024 8-bit PNG. The window, NSIS installer, tray, in-app branding, and favicon use the same icon family. The Windows ICO contains sizes from 16 to 256 pixels, allowing the tray to select an appropriate size.

After editing the SVG, regenerate the icon assets from the repository root:

```powershell
magick -background none build/appicon.svg -resize 1024x1024 -depth 8 -strip -define png:compression-level=9 build/appicon.png
wails3 generate icons -input build/appicon.png -sizes 256,128,64,48,40,32,28,24,20,16 -windowsfilename build/windows/icon.ico -macfilename build/darwin/icons.icns
Copy-Item build/windows/icon.ico build/windows/tray.ico -Force
Copy-Item build/darwin/icons.icns build/darwin/dmg-file-icon.icns -Force
Copy-Item build/appicon.png build/darwin/dmg-file-icon.png -Force
Copy-Item build/appicon.png frontend/public/appicon.png -Force
```

The macOS Icon Composer layer is at `build/appicon.icon/Assets/wails_icon_vector.svg`. macOS and Linux packaging assets are also generated from the shared icon source.

## Open-source licenses

This project is licensed under the [MIT License](LICENSE). Core technologies and their upstream licenses are listed below; each component remains under its own license.

| Component | Version | License |
| --- | --- | --- |
| PDFLoopPlayer | Application | MIT |
| Go | 1.27 | BSD-3-Clause |
| Wails | 3.1.0 | MIT |
| Vue | 3.5.46 | MIT |
| TypeScript | 6.0.3 | Apache-2.0 |
| Vite / Vite+ | 8.3.8001 / 1.8.0 | MIT |
| PDF.js (`pdfjs-dist`) | 6.5.438 | Apache-2.0 |
| `modernc.org/sqlite` Go driver | 1.63.0 | BSD-3-Clause |
| SQLite engine | 3.54.1 (bundled by the driver) | Public domain |

The application also uses other direct and transitive dependencies. Their applicable notices and license terms continue to apply; see `go.mod`, `go.sum`, `frontend/package.json`, and `frontend/package-lock.json` together with the license files supplied by each dependency.
