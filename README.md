<p align="center"><img src="docs/images/logo.png" width="100" height="100" alt="Script Launcher"></p>
<h1 align="center">Script Launcher</h1>
<p align="center"><strong>把常用命令变成卡片，把一串操作变成一个快捷键。</strong><br>Local-first script launcher for macOS and Windows.</p>
<p align="center">
  <a href="https://lemon-codehub.github.io/ScriptLauncher/">官网</a> ·
  <a href="https://github.com/lemon-codehub/ScriptLauncher/releases/latest">下载最新版</a> ·
  <a href="CHANGELOG.md">更新日志</a> ·
  <a href="#快速上手">快速上手</a> ·
  <a href="https://github.com/lemon-codehub/ScriptLauncher/issues">反馈问题</a>
</p>

<a href="docs/images/mygo-desktop.png">
  <picture>
    <source media="(max-width: 600px)" srcset="docs/images/mygo-desktop-small.webp">
    <img src="docs/images/mygo-desktop.webp" alt="Script Launcher 彩色卡片与并行开发环境日志">
  </picture>
</a>

每天开工，点一下「启动开发环境」，前端和接口服务同时启动。准备发预览时，按一个快捷键，让测试、构建和部署依次执行。离开电脑，也能在手机上查看允许远程执行的任务。

**v0.0.5** 支持在手机上记住设备，用 Tailscale HTTPS 将控制台添加到主屏幕，随时在电脑上撤销授权。[查看更新日志](CHANGELOG.md)

桌面端使用 MyGo 原生界面。无需注册，脚本在本机运行，配置保存在本地 SQLite。喜欢这个项目，可以在 [GitHub 仓库](https://github.com/lemon-codehub/ScriptLauncher) 右上角点亮 **Star**。

## 下载与安装

| 系统 | 下载 v0.0.5 | 安装方式 |
| --- | --- | --- |
| macOS 13+ · Apple 芯片（M 系列） | [Apple Silicon DMG](https://github.com/lemon-codehub/ScriptLauncher/releases/download/v0.0.5/ScriptLauncher-0.0.5-macos-arm64.dmg) | 打开后将应用拖入「应用程序」 |
| macOS 13+ · Intel | [Intel DMG](https://github.com/lemon-codehub/ScriptLauncher/releases/download/v0.0.5/ScriptLauncher-0.0.5-macos-amd64.dmg) | 打开后将应用拖入「应用程序」 |
| Windows 10 / 11 · x64 | [安装版 EXE](https://github.com/lemon-codehub/ScriptLauncher/releases/download/v0.0.5/ScriptLauncher-0.0.5-windows-amd64-setup.exe) · [便携版 EXE](https://github.com/lemon-codehub/ScriptLauncher/releases/download/v0.0.5/ScriptLauncher-0.0.5-windows-amd64.exe) | 按向导安装，或直接运行便携版 |

文件均来自 [GitHub Release](https://github.com/lemon-codehub/ScriptLauncher/releases/tag/v0.0.5)。升级前请先停止运行中的任务并退出旧版，建议备份配置。macOS 包使用 ad-hoc 签名，未经 Apple 公证。Windows 包没有 Authenticode 签名。请核对来源和 [SHA-256 校验值](https://github.com/lemon-codehub/ScriptLauncher/releases/download/v0.0.5/SHA256SUMS.txt)。

## 快速上手

1. **建个入口**。把脚本拖进窗口，或点「新增入口」填写命令、工作目录和参数。临时命令可直接写在「内联脚本片段」，例如 `echo "Hello, Script Launcher"`。
2. **点卡片运行**。在底部切换日志标签，选中需要的输出按 Cmd/Ctrl + C 复制。后台任务可直接停止，也可以从菜单栏或系统托盘管理。
3. **组合多个入口**。选择「新增入口 → 组合工作流」，添加步骤并调整顺序。串行默认遇到错误即停止，也可选择继续。并行适合同时启动多个服务。
4. **绑定全局快捷键**。在入口编辑页录制组合键。应用运行期间，在其他软件中按下也能执行，任务已在运行时会打开对应日志。

## 实际界面

截图来自应用的真实界面，使用独立的演示数据。点击图片可查看原图。

<table>
<tr><td width="50%"><strong>串行工作流</strong><br>先测试，再构建，最后部署。各步骤复用现有入口。<br><a href="docs/images/mygo-editor.png"><img src="docs/images/mygo-editor.webp" alt="工作流步骤编排及全局快捷键"></a></td>
<td width="50%"><strong>深色列表与多标签日志</strong><br>一眼看清命令、运行状态和退出码，随时切换任务。<br><a href="docs/images/mygo-dark.png"><img src="docs/images/mygo-dark.webp" alt="深色列表与测试结果"></a></td></tr>
</table>

<a href="docs/images/remote.png"><img align="right" width="218" src="docs/images/remote.webp" alt="手机远程控制台"></a>

### 手机也能控制电脑上的任务

选择允许远程执行的入口，在设置里开启远程控制台。手机通过局域网或 Tailscale 扫码连接，就能按分组浏览、运行脚本、查看输出或停止任务。远程访问默认关闭。

### 更多用法

- **管理脚本库**。卡片和列表自由切换，支持拖拽排序、分组、复制入口、使用频率排序和搜索。可选 10 种配色、Lucide 图标、Emoji 或自定义图片。
- **按项目设置环境**。同一条命令可以搭配不同的工作目录、参数和环境变量。支持 Shell、Python、Node.js、PowerShell、批处理、EXE 和 macOS App。
- **保持后台运行**。开启菜单栏或托盘驻留，关闭窗口后任务继续运行。可选登录启动，在后台完成任务时接收系统通知。
- **接入自动化**。内置 CLI 提供 JSON 和流式输出，可配合 [Agent Skill](skills/script-launcher-add/SKILL.md) 管理入口。
- **迁移配置**。导出 JSON，换电脑后合并导入。外部脚本文件需单独复制。

<br clear="both">

[后续功能规划](docs/ROADMAP.md)

## 使用指南

### 设置

从左下角「设置」或按 Cmd/Ctrl + 逗号打开。更改自动保存到本机。

- **通用**：切换外观、小 / 中 / 大卡片，分别控制卡片使用次数和侧栏入口数量的显示。隐藏数字不影响统计、按使用频率排序或运行状态。远程控制台也在这里配置。
- **系统**：开启菜单栏驻留（Windows 为系统托盘）后，关闭窗口仅隐藏，运行中的任务及已开启的远程控制台会继续工作。从菜单可直接快速启动常用入口、按分组运行、停止单个或全部运行中任务，以及显示主窗口、进入设置或彻底退出。开启「开机启动」后在登录时启动，若同时驻留则后台启动；不会自动开启远程访问。macOS 请从安装后的 .app 设置，必要时在系统设置的登录项中批准。
- **全局快捷键**：在「系统」里可录制唤起主窗口的全局快捷键；同时每个入口（含脚本、内联命令和组合工作流）的编辑页也支持录制独立的触发快捷键，随时在任意应用中一键执行。录制时按 Esc 取消、Delete 清除，默认不占用快捷键。
- **配置备份**：导出或导入本地 JSON（最多 64 MiB）。包含分组、入口、图标、统计及显示设置，不含脚本文件、访问码、远程授权或系统集成。导入需确认，会应用显示设置、合并同名分组，保留现有入口并跳过同组中名称、命令、工作目录、参数和终端模式都相同的入口。新入口不自动运行，默认禁止远程执行。内联脚本、参数和环境变量以明文保存，请妥善保管备份，只导入可信文件。
- **关于**：查看版本、系统架构、开源仓库和最新版本页面。

### 远程控制台

1. 在桌面端编辑入口并开启「允许远程执行」。系统终端模式和 macOS `.app` 入口不支持此功能。
2. 打开左下角「设置」，点击「远程控制台」旁的「配置…」，选择 Tailscale IPv4 地址、局域网 IPv4 地址，或同时选择两种。选择 Tailscale 后，默认勾选 HTTPS（端口 `8788`），可另勾选 HTTP（端口 `8787`）或只启用 HTTP。局域网使用 HTTP，与 Tailscale HTTP 共用端口设置。
3. 点击「开启远程控制台」。桌面端优先展示 HTTPS，每个地址都有访问码和二维码（默认可扫码自动填入访问码，也可取消勾选仅编码地址）。连接后即可运行任务、查看日志和停止任务。

同一 Tailscale 地址的两个协议需要不同端口，范围为 `1024–65535`。证书获取或任一端口绑定失败时，本次启动整体取消。

控制台默认关闭，应用退出后需要重新开启。默认使用固定访问码，Tailscale 和局域网分别在首次开启时生成并保存在本机，重启后继续使用。Tailscale 的 HTTP 与 HTTPS 共用一份访问码，浏览器授权按协议、地址和端口分别保存。关闭控制台后可切换到随机模式，每次开启都会生成新码。关闭控制台会撤销网页访问，已启动的任务可在桌面端停止。网页保留本次应用会话最近 24 次远程运行的记录，每次保留最近 64 KiB 输出。

Tailscale 模式仅监听所选的 Tailscale IP，HTTP 通过 IP 访问，HTTPS 通过设备域名访问，可用 Tailnet 规则限制能访问所选端口的设备。局域网 HTTP 会明文传输访问码和日志，请只在可信网络启用。脚本以桌面应用当前用户的权限运行。

#### 记住设备与安装到主屏幕

- **记住此设备**。登录时默认选择「长期记住」，扫码自动连接后可点「记住设备」。长期授权每次使用自动续期，连续 180 天未使用或首次授权满 365 天后需重新验证，后台轮询不会续期。也可选择固定的 30 天、90 天，或在共用设备上选择「仅本次」。旧版的 30 天授权保留原期限，退出后重新登录即可切换时长。
- **自动连接**。使用固定访问码，在相同协议、地址、端口及浏览器中打开。随机模式每次重开控制台后需重新授权。隐私浏览、清除网站数据或切换到独立的主屏幕应用也可能需要重新登录。仅在个人设备和可信网络上长期记住，优先使用 HTTPS。
- **已授权设备**。电脑端进入「设置 → 远程控制台 → 已授权设备」，查看浏览器、设备类型、首次授权、最近使用和到期时间，按需单独撤销。每个浏览器或独立的 PWA 授权分别列出。网页点击「退出」会忘记当前授权。若访问码或含码二维码泄露，请停止控制台并点「重置访问码…」使旧码、快捷链接和全部授权失效。
- **安装 PWA**。普通局域网和 Tailscale 的 HTTP 地址可用作网页或书签。完整 PWA 需要浏览器信任的 HTTPS。电脑安装 Tailscale CLI，按 [Tailscale 说明](https://tailscale.com/docs/how-to/set-up-https-certificates) 启用 MagicDNS 和 HTTPS 证书。选择 Tailscale 地址，勾选「Tailscale HTTPS」后开启。此操作会调用 `tailscale cert`，签发证书会将设备完整域名写入公开的证书透明度日志。证书在开启时加载，过期后请重新开启控制台。若同时选择局域网地址，该地址仍使用 HTTP。
- **手机端**。手机连入同一 Tailnet，用系统浏览器打开桌面端显示的 HTTPS 地址（默认 `https://…ts.net:8788`）。Android Chrome 菜单选择「添加到主屏幕」或「安装应用」，iPhone Safari 分享菜单选择「添加到主屏幕」。从新图标首次打开后再记住设备。离线仅缓存界面资源，查看日志和执行任务仍需连接电脑。

### 让 AI 管理与运行脚本入口（CLI）

Codex、Claude Code 等能运行本地命令的 AI 或自动化脚本可以直接调用应用内置的 CLI。macOS 使用应用包里的二进制路径。Windows 可通过 `cmd.exe` 调用 `scriptlauncher.exe`，或在 PowerShell 中用 `Start-Process -Wait` 和 `-RedirectStandardOutput` 读取 JSON，因为发行版 EXE 使用图形子系统。

```bash
launcher='/Applications/Script Launcher.app/Contents/MacOS/scriptlauncher'
"$launcher" groups
"$launcher" list --group '开发' --query '构建'
"$launcher" add --name '构建项目' --group '开发' --cwd '/path/to/project' --env 'NODE_ENV=production' -- pnpm build
"$launcher" add --name '查看监听端口' --group '开发' --inline -- 'lsof -iTCP -sTCP:LISTEN | head -n 20'
"$launcher" run --name '构建项目' --group '开发'
"$launcher" run --name '构建项目' --group '开发' --stream
```

- `groups` / `list`：查询分组与入口列表（支持 `--group`、`--group-id`、`--query` 筛选）。
- `add`：新增入口，省略分组时使用「AI 添加」（首次自动创建）。支持 `--env KEY=VALUE`（可重复）、`--color`、`--icon`、`--cwd`、`--terminal` 和 `--inline`（内联脚本片段）。`--` 后依次传入脚本/命令（或内联脚本文本）及其参数。重复提交相同配置会返回已有入口及 `created: false`。CLI 新增入口默认关闭远程执行。
- `add --workflow`：使用 `--workflow-mode sequential` 或 `parallel` 选择模式，多次传入 `--step ID` 指定步骤。可用 `--shortcut` 设置快捷键。
- `update` / `duplicate` / `delete`：按 `--id`（`delete` 也支持 `--name`）修改、复制或删除入口。
- `run`：执行指定入口（支持 `--id` 或 `--name`），默认返回 JSON `ExecutionResult`；传入 `--stream` 时直接流式输出 stdout/stderr 并以脚本退出码退出。

除 `run --stream` 外，所有命令均将 JSON 写到标准输出。应用已打开时，点击顶部「刷新入口」或重新聚焦窗口即可看到变更。

### 执行行为与边界

- Python、Node.js、PowerShell 等解释器需自行安装，并能通过 PATH 找到。
- 参数按命令行参数解析，含空格的单个参数请加引号；管道、重定向等逻辑建议放入脚本。
- 支持的 Unix 脚本优先使用 shebang；macOS 会补充用户交互式 Shell 的 PATH。
- 未指定工作目录时，本地脚本使用脚本所在目录；PATH 命令继承应用工作目录。
- **在终端中显示**：任务交给系统终端后即返回，此时“成功”只表示启动成功。后续输出和停止操作请在终端处理，应用内的“终止”不适用于此模式。
- 系统通知仅在应用窗口不在前台时发送；macOS 首次发送通知时会请求权限，可在系统设置中调整。系统终端模式启动成功不发送“任务完成”通知，手动终止也不发送成功/失败通知。macOS 通知需从带有应用标识并签名的 `.app` 中运行；直接执行裸二进制时仍可正常使用启动器和应用内提示。
- macOS App 通过系统 `open` 启动，状态表示启动请求结果，不跟踪 GUI 应用的整个生命周期。
- 后台终止针对当前进程组（Windows 为进程树）；自行脱离进程组或交给其他服务管理的任务不保证能被结束。
- 桌面按入口保留最近一次运行的约 64 KiB 输出，最多保留 32 个近期入口和仍在运行的任务；后端结果摘要保留最近 12 KiB。日志不是持久化审计记录。
- 脚本拥有当前用户的权限，应用不提供脚本沙箱。请勿运行不可信的脚本或命令。

## 本地开发

桌面端使用 MyGo 原生 UI，执行服务、CLI、SQLite 和远程 HTTP/HTTPS 控制台共用 Go 代码。构建使用 Go 1.27.3，版本见 `go.mod`。不需要 Node、Wails CLI 或额外的前端构建步骤。macOS 打包需要 Xcode Command Line Tools。发版脚本还需 Python 3 和 shasum。

```bash
go mod download
go test ./...
go vet ./...
go build -o bin/scriptlauncher .
# 使用隔离目录试用，不读写日常配置（macOS）
SCRIPT_LAUNCHER_DATA_DIR="$(mktemp -d)" bin/scriptlauncher
```

启动时不传参数打开原生窗口，带参数则走 CLI。桌面快捷键：Cmd/Ctrl + F 搜索，+ N 新增，+ R 刷新，+ J 收起或展开日志。窗口重新获得焦点也会刷新 CLI 添加的入口。已有 SQLite 数据库、图标格式和固定访问码兼容；旧 WebView 本地存储中的外观、排序、日志高度将使用新默认值，之后保存到 SQLite。

原有 `frontend/` 仅作迁移参考和图标数据源，未打进桌面程序。图标源变化时才需要安装其中的锁定依赖，再运行 `node scripts/export-icons.cjs lucide` 和 `node scripts/export-icons.cjs emoji`，将标准输出分别保存到 `internal/icons/lucide.tsv` 和 `internal/desktop/assets/emoji.tsv`。远程页面独立嵌入，未开启监听时不对外提供服务。

## 本地发版

macOS 上安装 NSIS（`brew install nsis`）后可以一条命令打包全部四个文件。

```bash
./scripts/package-release.sh 0.0.5 --installer

# 只生成一个 macOS 架构
./scripts/package-release.sh 0.0.5 --target mac --mac-arch arm64

# 合并为可选的 Universal 包（默认是分架构包）
./scripts/package-release.sh 0.0.5 --target mac --mac-arch universal

# Windows 独立 EXE；在 macOS 上使用 Go 交叉编译
./scripts/package-release.sh 0.0.5 --target windows --no-installer
```

产物位于 `release/v0.0.5/`，包含两个架构的 macOS DMG、Windows x64 安装版和便携版。另附许可证文件（DMG 内及发行目录）与用于校验应用文件的 `SHA256SUMS.txt`；再分发 EXE 时请一并提供许可证文件。脚本会运行测试、构建并恢复临时修改的版本元数据。`--skip-tests` 仅跳过 Go 测试和静态检查。

无需 Windows 安装器时可传入 `--no-installer`。GitHub Actions 默认只生成 Windows 便携版。

在下载了全部发行文件的目录中校验：

```bash
cd release/v0.0.5
shasum -a 256 -c SHA256SUMS.txt
```

## GitHub Actions

仓库包含两个工作流，第三方 Action 固定到提交 SHA：

- **CI**：推送 `main` 或提交 PR 时，运行 Go 测试、竞态检测和静态检查，并验证 Windows x64 交叉编译。
- **Package Release**：在 macOS runner 上分别构建 Mac arm64、Mac x86_64、Windows x64；每个平台直接上传单个 DMG / EXE，使用 `archive: false`，下载时不再套 ZIP，也不再上传多平台合集。另提供 `SHA256SUMS.txt`，许可证文件保留在仓库及 GitHub Release 附件中。

### 手动打包

在 **Actions → Package Release → Run workflow** 填入版本号（如 `0.0.5`），也可以使用 GitHub CLI：

```bash
gh workflow run release.yml --ref main -f version=0.0.5
gh run list --workflow release.yml
gh run watch <run-id>
gh run download <run-id> -p 'ScriptLauncher-0.0.5-*' -D release/v0.0.5
```

手动运行只生成构建产物，不会创建标签或公开发布新版本。

### 创建 Release 草稿

```bash
git tag v0.0.5
git push origin v0.0.5
```

推送新版本标签会触发打包并创建发布草稿。已公开的版本和已有附件的草稿会被保留。示例中的 v0.0.5 已发布，请在下次发版时改用新的版本号。

## 数据位置

数据库名为 `scriptlauncher.db`：

- macOS：`~/Library/Application Support/ScriptLauncher/`
- Windows：`%AppData%\ScriptLauncher\`
- Linux（开发支持）：`~/.config/ScriptLauncher/`

可用 `SCRIPT_LAUNCHER_DATA_DIR` 指定独立数据目录。备份时建议先退出应用，再复制整个目录。卸载/替换应用程序前请按需备份数据。

## 项目结构

```text
.
├── main.go                         # GUI / CLI 分发与生命周期
├── internal/launcher/              # SQLite、任务执行、CLI、远程授权与 HTTP/HTTPS
│   └── remoteweb/                  # 手机和浏览器使用的独立页面
├── internal/desktop/               # MyGo 窗口、原生对话框、日志与通知
├── internal/winresources/          # Windows 资源生成工具
├── build/                          # 平台图标、清单与版本资源
├── scripts/package-release.sh      # 可复用的本地打包脚本
└── .github/workflows/              # CI 与 GitHub Actions 打包
```

官网由 GitHub Pages 从 `main` 分支的 `docs/` 发布。请勿提交私人部署脚本、个人配置、数据库、安装包或凭据。

## 参与贡献

欢迎提交问题、建议和 Pull Request。开始前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私密报告，不要把本地日志中的凭据或个人路径直接公开。

## 许可证与致谢

项目采用 [MIT License](LICENSE)。第三方依赖和字体保留各自许可证，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

感谢 MyGo、Wails 和各开源项目提供的基础能力。
