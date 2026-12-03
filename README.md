<p align="center">
  <img src="internal/desktop/assets/mini-piano.png" alt="迷你钢琴应用图标" width="96">
</p>

<h1 align="center">迷你钢琴 · Mini Piano</h1>

<p align="center">迷你钢琴是一款用 Go 和 Viva 构建的桌面钢琴。用鼠标或电脑键盘弹奏 88 个琴键，导入 MIDI 试听，或跟着下落音符练习。软件在本机运行，不需要联网。</p>

## 功能

- **自由弹奏**：支持鼠标滑奏、键盘和弦和延音踏板，可切换三角钢琴、明亮钢琴和电钢琴音色。
- **曲目试听**：内置《小星星》和《夜间巡航》，可导入 `.mid`、`.midi` 和本项目格式的 `.json` 谱面。支持暂停、跳转和变速。
- **跟弹练习**：左右手音符用不同颜色区分，根据按键时机判定，支持和弦、长音和连击。
- **悬浮琴面**：无标题栏，支持透明背景、窗口置顶和调整大小。

## 运行截图

<p align="center">
  <img src="public/readme-assets/mini-piano-screenshot.png" alt="迷你钢琴自由弹奏界面，显示完整的 88 键琴面">
</p>

## 快速开始

目前以 **Windows x64** 为主要使用平台。

打开[最新发布页](https://github.com/Github-newbee/mini-piano/releases/latest)，在 **Assets** 中选择 Windows x64 下载：

- **安装版**：下载 `mini-piano-<版本>-windows-amd64-setup.exe`，双击安装，然后在开始菜单打开「迷你钢琴」。
- **便携版**：下载 `mini-piano-<版本>-windows-amd64.zip`，解压后双击 `mini-piano.exe`。

两种版本均无需安装 Go 或 Viva CLI。

从源码运行需要 [Go 1.26 或更新版本](https://go.dev/dl/)。在仓库根目录执行：

```powershell
go run ./cmd/piano
```

也可以在启动时打开本地曲目：

```powershell
go run ./cmd/piano -open "D:\Music\example.mid"
```

## 使用指南

### 弹第一段旋律

1. 选择「自由弹奏」，点击音域按钮，将「88 键」切换为「1 个八度」。
2. 点一下琴面，让它获得键盘焦点。`A S D F G H J` 依次对应简谱 `1 2 3 4 5 6 7`（`1=C`），`K` 是高音 `1`。
3. 试弹《小星星》开头：`A A G G H H G`。

| 操作                 | 键位                                                          |
| -------------------- | ------------------------------------------------------------- |
| 弹黑键（局部音域）   | `W E T Y U`                                                   |
| 切换八度（局部音域） | `←` / `→`，或在琴面滚动鼠标滚轮                               |
| 弹奏全音域           | 按琴面上的键位标记；带短横线或 `⇧` 的标记需要同时按住 `Shift` |
| 延音                 | 按住 `Space`，或点击「延音踏板」锁定                          |
| 显示操作条           | 鼠标移入窗口，或按 `Tab`                                      |
| 移动 / 缩放窗口      | 拖动顶部握柄，或按住鼠标中键拖动琴面；拖右下角可缩放          |

### 试听与跟弹

在「曲目试听」中选择内置曲目，或点「导入曲目」、将文件拖进窗口，再点「播放」。曲库记录的是原文件路径；移除曲库条目不会删除原文件，移动原文件后需重新导入。

在「跟弹练习」中点「开始跟弹」，等音符底端到达判定线时按键。金色是左手，绿色是右手；长音要按到尾端，练习不会替你弹奏。窗口失焦时自动暂停，跳转进度会重置分数。

窗口、音量、音色和曲库等设置在退出时保存到 `%AppData%\MiniPiano\settings.json`。如果没有声音，先检查 Windows 的声音输出设备和应用音量。

## 开发

首次构建需要下载 Go 依赖。单元测试不需要音频设备。

各模块的职责、输入与音频处理流程见[架构说明](docs/ARCHITECTURE.md)。

```powershell
go test ./...
go vet ./...
```

### 构建 Windows 下载包

Viva CLI 由 [`go.mod`](go.mod) 锁定。在 Windows x64 的 PowerShell 中，从仓库根目录运行：

```powershell
.\scripts\package-windows.ps1
```

产物位于 `build/`，版本号由 [`viva.toml`](viva.toml) 的 `[app].version` 设置。

如需同时生成安装程序，请安装 [NSIS](https://nsis.sourceforge.io/Download)，将 `makensis.exe` 所在目录加入 PATH，然后运行 `.\scripts\package-windows.ps1 -Installer`。

### 发布到 GitHub

分支推送和拉取请求会在 Windows 上运行测试、`go vet` 并构建安装程序和便携 ZIP。发布正式版时，先提交目标版本的 `viva.toml`，再为同一提交打上匹配的 `vX.Y.Z` 标签并推送。例如，发布 `0.1.1` 时运行：

```powershell
git tag -a v0.1.1 -m "Mini Piano 0.1.1"
git push origin main
git push origin v0.1.1
```

标签构建通过后，GitHub Actions 会创建 Release，生成更新说明，并将 Windows 安装程序和便携 ZIP 附在 **Assets** 下。

## 音色与许可

应用源码采用 [MIT 许可证](LICENSE)。内置音色来自 Fluid (R3) SoundFont 3.1 的钢琴子集。再分发时须保留[音色许可证与署名](internal/audio/FluidR3-Pianos.LICENSE.txt)。便携包中的 `THIRD_PARTY_NOTICES.txt` 收录 Go 标准库和程序依赖的许可声明。
