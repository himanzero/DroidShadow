# DroidShadow

<p align="center">
  <a href="README.md">English</a> ·
  <strong>简体中文</strong> ·
  <a href="README.ja.md">日本語</a> ·
  <a href="README.fr.md">Français</a>
</p>

[![Release](https://img.shields.io/github/v/release/himanzero/DroidShadow)](https://github.com/himanzero/DroidShadow/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/himanzero/DroidShadow/total)](https://github.com/himanzero/DroidShadow/releases)
[![Stars](https://img.shields.io/github/stars/himanzero/DroidShadow?style=flat)](https://github.com/himanzero/DroidShadow/stargazers)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android-blue.svg)](#release-%E5%8E%8B%E7%BC%A9%E5%8C%85%E9%87%8C%E9%83%BD%E6%9C%89%E4%BB%80%E4%B9%88)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

![DroidShadow Social Preview](docs/assets/social-preview.png)

**DroidShadow** 是一款免费、开源、**无需 Root** 的 Android 手机本地加密备份工具。你可以把它看作存放在自己电脑（**macOS / Linux / Windows**）或移动硬盘里的私有“时间机器”：

- **不上云、不 Root**：照片、视频、文件、通讯录、短信、通话记录和日历全部加密保存在本地保险库中，只有你的口令才能解开。
- **增量去重，省空间、速度快**：相同的文件和数据块只存一份，后续每次备份只传新增和修改的内容。
- **浏览器 + 手机端双端体验**：在电脑浏览器里就能浏览历史快照、直接预览照片/视频/PDF、导出通讯录（`.vcf` / `.csv`）或恢复文件；配合手机端 App 还能实现纯无线定时自动备份。

---

## Release 压缩包里都有什么？

请前往 [**GitHub Releases**](https://github.com/himanzero/DroidShadow/releases/latest) 下载对应电脑系统的压缩包。所有安装包均为**开箱即用**——官方 `adb` 工具和手机端 APK 都已经内置其中，**无需单独配置开发环境，也不用手动往手机里传 APK**。

| 平台 | 下载文件 | 包内包含什么 | 你实际需要打开谁 |
| :--- | :--- | :--- | :--- |
| **macOS** | `DroidShadow-v*-macos-*.zip` | `DroidShadow.app`（已内置服务端、Web 界面、`adb` 和手机端 APK）、`ADB_NOTICE.txt` | **双击运行 `DroidShadow.app`**（常驻顶部菜单栏，并自动在浏览器打开操作界面）。 |
| **Windows** | `DroidShadow-v*-windows-amd64.zip` | `droidshadow.exe`、`adb.exe`、`AdbWinApi.dll`、`AdbWinUsbApi.dll`、`DroidShadow-*.apk`、`ADB_NOTICE.txt` | **双击运行 `droidshadow.exe`**。请保留同目录下的 `adb.exe` 和 `.dll` 文件，主程序会自动调用。 |
| **Linux** | `DroidShadow-v*-linux-amd64.tar.gz` | `droidshadow`、`adb`、`DroidShadow-*.apk`、`ADB_NOTICE.txt` | **运行 `./droidshadow`**。请保留同目录下的 `adb` 文件。 |
| **Android（独立安装包）** | `DroidShadow-v*.apk` | 手机端配套 App 安装包 | 仅在你想不连电脑、直接安装或升级手机端时才需要单独下载。 |

> **小提示**：你不需要手动把 `DroidShadow-*.apk` 拷到手机里。启动电脑端并连上手机后，直接在网页界面点击 **安装手机端 (Install Phone App)** 即可一键自动安装。

---

## 3 步快速上手

1. **启动电脑端**
   - 解压下载好的压缩包，打开 `DroidShadow.app`（macOS）、`droidshadow.exe`（Windows）或 `./droidshadow`（Linux）。
   - 默认浏览器会自动打开操作界面。（macOS 用户随时可以点击顶部菜单栏图标打开界面、在 Finder 中查看保险库或安全退出。）
2. **创建或解锁加密保险库（Vault）**
   - 选择一个存放备份的目录（默认 `~/DroidShadowVault`，也可以选移动硬盘），并设置一个保险库密码。
   - 密码仅在内存中用于解密，绝不会以任何形式写入硬盘。
3. **连接你的手机**
   - **方式 1（USB 数据线）**：在手机开启「USB 调试」（可点击网页右上角的盾牌图标或 USB 状态栏查看图文引导），插上线并点允许调试。
   - **方式 2（Wi-Fi ADB 无线调试）**：Android 11+ 手机开启「无线调试」后，在网页端点击 **Wi-Fi ADB**，输入 6 位配对码即可无线连接。
   - **方式 3（纯无线免 USB 配对）**：安装手机端 App 后，扫描网页端的 **mTLS QR** 二维码配对——日常备份完全不需要数据线或开发者选项。

---

## 怎么用最合适？（只用 PC 端 vs 装了手机端）

### 1. 只用 PC 端（手机上不装任何 App）

如果你不想在手机上安装 App，只用电脑端通过 USB 或 Wi-Fi ADB 也能完成大部分核心备份与管理工作：

- **能备份什么**：
  - **手机共享存储（`/sdcard`）**：所有照片、视频、下载目录、文档、音乐以及微信/QQ 等导出的文件。
  - **已安装应用清单**：记录手机装了哪些 App、版本号和安装来源（只存清单不存体积庞大的 APK 安装包，节省空间）。
  - **设备硬件/系统信息**，以及可选的**桌面布局**。
- **还能在 PC 端做什么**：
  - 按时间线浏览历史快照，在网页里直接预览照片、视频、音频、PDF 和文本，或打包下载 `.zip`。
  - 将文件恢复回手机（支持**安全沙盒模式**，先恢复到 `/sdcard/DroidShadow_TestRestore/` 目录供检查，绝不覆盖现有文件）。
  - 在内存中校验备份完整性，确保历史快照随时可用。
- **局限性**：由于未 Root 的 Android 系统禁止 `adb` 读取系统隐私数据库，**只用 PC 端无法备份通讯录、短信、通话记录和日历**。

### 2. 装了手机端 App 后：3 种备份方式有什么区别？

在手机上安装 **DroidShadow** 配套 App 后，除了能备份通讯录、短信、通话记录和日历外，还多了两种在手机上发起备份的入口。三种方式的区别如下：

| 对比维度 | PC 端发起备份<br>*（在电脑网页点备份）* | 手机端发起「无线备份 (`mTLS`)」<br>*（在手机 App 点备份）* | 手机端发起「触发 PC ADB 备份」<br>*（在手机 App 点远程触发）* |
| :--- | :--- | :--- | :--- |
| **原理是什么** | 电脑通过 USB（100% 纯有线）或 Wi-Fi ADB 拉取数据；若已配对局域网 `mTLS`，**智能混合无线同步**会自动先走高速局域网 `mTLS` 传 `/sdcard` 与个人数据，再仅对 `Android/data`、`obb`、应用清单和桌面布局走定向 Wi-Fi ADB，合并为单条原子快照。 | 手机 App 自己扫描文件并加密，通过 Wi-Fi 直传给电脑。 | **用手机当遥控器**，通知电脑执行一次完整（或智能混合）ADB 备份。 |
| **需要数据线/开发者选项吗** | 需要（USB 调试或无线调试）。 | **不需要**（扫一次 **mTLS QR** 配对即可）。 | 需要（手机和电脑必须已连好 USB 或无线 ADB）。 |
| **共享存储 (`/sdcard`)** | ✅ 支持 | ✅ 支持（排除规则与电脑端双向同步） | ✅ 支持 |
| **通讯录 / 短信 / 通话 / 日历** | ⚠️ 需在手机端或网页 **个人数据** 页触发同步 | ✅ **支持（自动一并备份）** | ⚠️ 需配合手机端个人数据同步 |
| **`Android/data`、`obb` 与应用清单** | ✅ 支持 *（受系统版本限制）* | ❌ 受 Android 沙盒限制无法读取<br>*（但服务端会自动保留上次 ADB 快照的基线记录）* | ✅ 支持 *（受系统版本限制）* |
| **抓取桌面布局** | ✅ 可选 | ❌ 不支持 | ✅ 可选 *（触发按钮下方可直接勾选）* |
| **后台定时自动备份** | ❌ 需手动或命令行定时任务 | ✅ **支持**（`6h` / `12h` / `24h`，仅限 Wi-Fi，可选仅充电时） | ❌ 单次手动触发 |
| **最适合的场景** | 首次全量备份、插线传大视频、需要完整应用清单。 | **日常无感自动备份**（晚上插电连 Wi-Fi 自动备照片+短信通讯录）。 | 电脑开着且连着无线 ADB，人坐在沙发上想在手机上顺手触发一次完整 ADB 备份。 |

![DroidShadow Android Companion App](docs/assets/android-companion.png)

### 3. 如何恢复数据？

- **文件与文件夹**：支持恢复到电脑本地目录、导出 `.zip`，或直接推送回手机 `/sdcard`（可选跳过已有文件、覆盖，或先放到**安全沙盒** `/sdcard/DroidShadow_TestRestore/` 并支持一键清理）。
- **通讯录、短信、通话记录、日历**：可在手机端 **恢复 (Restore)** 标签页或电脑端 **个人数据 (Personal Data)** 标签页一键恢复到手机（自动去重，不重复写入）；也可导出为 `.vcf`（vCard 3.0）或 `.csv`，方便导入任何 Android 或 iPhone。

---

## 界面预览

内置 8 种语言（简体中文、繁體中文（香港 / 台灣）、English、日本語、한국어、Français、Español）与 **10 套精选浅色 / 深色艺术主题**（**Prism Pearl**、**Bauhaus Gallery**、**Monet Waterlily**、**Kyoto Matcha**、**Terracotta Sun**、**Prism Twilight**、**Nordic Fjord**、**Tokyo Cyber**、**Velvet Rose**、**Espresso Gold**）：

| Prism Twilight（深色） | Prism Pearl（浅色） |
| :---: | :---: |
| ![Web UI Prism Twilight](docs/assets/webui-twilight.png) | ![Web UI Prism Pearl](docs/assets/webui-pearl.png) |

---

## 常见问题（FAQ）

- **多台手机可以备份到同一个保险库吗？**
  可以。每次快照都会记录设备标识，你也可以在手机端设置里绑定由电脑验证的硬件 `device_id`，即使两台手机型号完全相同，快照也不会混在一起。
- **为什么部分 5G 消息/RCS 或银行验证码短信没有备份下来？**
  在未 Root 的 Android 上，第三方 App 只能读取标准的 `content://sms` 短信数据库。运营商 5G 消息（RCS）以及部分厂商系统加密保护的验证码短信处于系统隔离沙盒中，无法被普通应用读取。
- **为什么手机端无线备份（`mTLS`）不包含 `Android/data` 和 `Android/obb`？**
  Android 系统禁止普通 App 在无 Root/ADB 权限下访问这两个目录。不过不用担心，当你使用无线备份时，服务端会自动沿用上一次 ADB 快照里的 `Android/data` 与 `Android/obb` 基线记录，不会弄丢历史数据。
- **忘记保险库密码怎么办？**
  **没有任何后门或找回方式**。你的密码只在内存中派生密钥，从未保存在磁盘上，请务必妥善保存在密码管理器中。

---

## 极客与开发者专区

<details>
<summary><strong>命令行用法（CLI 启动服务 / 脚本 / 定时任务）</strong></summary>

```bash
# 0. 通过命令行启动本地服务（Web UI + HTTP API + /mcp + 局域网 mTLS :8766）
./droidshadow desktop                                     # 启动并自动打开浏览器（单实例复用）
./droidshadow serve                                       # 前台启动 127.0.0.1:8765（在浏览器解锁金库）
./droidshadow serve --addr 127.0.0.1:8765 --no-ui         # 仅 API 与 /mcp（可按需加 --token <密钥> 或 --tls-addr off）

# 1. 查询运行中服务状态与设备（支持 --json，适合脚本与 AI Agent）
./droidshadow status --json
./droidshadow devices --json
./droidshadow snapshots --json                            # 自动连接运行中且已解锁的桌面服务（无需传密码）

# 2. 初始化加密保险库
export DROIDSHADOW_PASSWORD="your-strong-passphrase"
./droidshadow init --repo ~/Backups/MyPhone.shadowrepo

# 3. 执行首次全量或后续增量 USB/Wi-Fi ADB 备份
./droidshadow backup-adb --repo ~/Backups/MyPhone.shadowrepo

# 4. 将电脑上的任意目录也备份进同一个加密保险库
./droidshadow backup-dir --repo ~/Backups/MyPhone.shadowrepo --src ~/Documents/Notes

# 5. 直接读取磁盘仓库查看快照列表与去重统计
./droidshadow snapshots --repo ~/Backups/MyPhone.shadowrepo --json

# 6. 导出已安装应用清单或设备信息为 JSON
./droidshadow export-structured --repo ~/Backups/MyPhone.shadowrepo --kind installed_apps

# 7. 启动服务并预解锁指定保险库
./droidshadow serve --repo ~/Backups/MyPhone.shadowrepo --addr 127.0.0.1:8765

# 8. 恢复最新快照到本地目录
./droidshadow restore --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --dest ~/RestoredPhone

# 9. 在内存中校验保险库或快照完整性（零磁盘写入）
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --json

# 10. 清理旧快照并回收未引用的数据块
./droidshadow gc --repo ~/Backups/MyPhone.shadowrepo --keep-last 5
```

在 Windows PowerShell 中，将 `./droidshadow` 替换为 `.\droidshadow.exe`，环境变量使用 `$env:DROIDSHADOW_PASSWORD = "your-strong-passphrase"`。

</details>

<details>
<summary><strong>AI Agent 接入（内置 MCP HTTP / Stdio 服务器与 JSON CLI）</strong></summary>

DroidShadow 内置零依赖纯 Go **Model Context Protocol (MCP)** 服务器，同时支持**仅限回环的 Streamable HTTP（`http://127.0.0.1:8765/mcp`，推荐且与安装目录无关）**和 **stdio（`droidshadow mcp`）**，以及自动连接桌面守护进程的 JSON CLI（`droidshadow status --json`、`droidshadow devices --json`、`droidshadow snapshots --json`），让 **Claude Desktop、Claude Code、Cursor、Windsurf、Antigravity、Codex** 等主流 AI Agent 在本地安全操控备份。

- **一键配置**：打开 DroidShadow **设置 → 接入本地 AI Agent**，一键复制 **MCP HTTP**、**MCP Stdio** 或 **Claude Code CLI** 配置。针对 stdio 客户端，DroidShadow 会在应用私有配置目录自动维护固定软链（`os.UserConfigDir()/DroidShadow/bin/droidshadow`，不污染系统 `PATH`），App 搬家后不断链；关闭 AI Agent 总开关时自动清理该软链。
- **L0–L3 四级隐私与安全防护**：
  - **L0 只读诊断**：查看服务/金库状态、已连 ADB 与已配对 mTLS 设备、快照统计、文件路径检索、零落盘完整性校验、只读 GC 试运行预览（零个人隐私泄露）。
  - **L1 安全操作**：发起增量 ADB 备份、触发手机端同步、无线 ADB 重连/重启、管理排除规则、非破坏性导出到本地目录（强制 `skip` 不覆盖且禁止写入系统/密钥目录）或手机安全沙盒（`/sdcard/DroidShadow_TestRestore/`）。
  - **L2 个人数据（默认关闭）**：需在设置页按分类显式开启（`contacts` / `sms` / `call_logs` / `calendar`，单次最多 50 条），短信验证码（OTP）强制脱敏且不允许大模型关闭。
  - **L3 仅限人工**：金库解锁（主密码）、删除快照、真实 GC 清理、覆盖手机真实 `/sdcard` 与吊销配对设备永不暴露给 AI Agent。
- **便携 Agent Skill**：见 [integrations/agent-skill/SKILL.md](integrations/agent-skill/SKILL.md)。

</details>

<details>
<summary><strong>从源码构建（Go / React Web UI / macOS App / Android APK）</strong></summary>

**环境要求**：Go 1.27+、Node.js 22+（仅修改 `web/` 时需要）、Android Platform Tools (`adb`)，以及 JDK 17+ / Android SDK Platform 36（仅编译 `android/` 时需要）。

- **构建 Web UI**：
  ```bash
  cd web && npm install && npm run build
  ```
- **构建服务端二进制**：
  ```bash
  cd server && go build -o ./bin/droidshadow ./cmd/droidshadow
  ./bin/droidshadow
  ```
- **构建 macOS 菜单栏 `.app`**（需 Xcode Command Line Tools）：
  ```bash
  ./scripts/build_macos_app.sh [--adb /path/to/adb]
  open build/DroidShadow.app
  ```
- **构建 Android 手机端 APK**：
  ```bash
  ./scripts/build_android_apk.sh --debug             # 构建 Debug APK
  ./scripts/build_android_apk.sh --debug --install   # 构建并通过 adb 安装
  ./scripts/build_android_apk.sh --init-keystore     # 生成签名密钥库（仅需一次）
  ./scripts/build_android_apk.sh --release           # 构建签名 Release APK
  ```

</details>

<details>
<summary><strong>仓库结构与技术文档</strong></summary>

```text
DroidShadow/
├── android/               # Android 配套 App（Kotlin + Jetpack Compose）
├── integrations/          # 便携 AI Agent Skill（SKILL.md）
├── docs/
│   ├── ARCHITECTURE.md         # 系统架构总览与模块边界
│   ├── ROADMAP.md              # 当前焦点、阶段清单与下一步行动
│   ├── SECURITY_BOUNDARIES.md  # 信任边界、加密、权限与恢复演练约束
│   ├── PROTOCOL.md             # HTTP/mTLS v1 端到电脑同步协议规范
│   └── VERIFICATION.md         # 测试、多语言校验与恢复演练门禁
├── key_decisions/              # 模块级架构决策记录（见 key_decisions/INDEX.md）
├── dev_logs/                   # 按日期记录的里程碑开发日志
├── macos/                      # 原生 macOS 菜单栏宿主（Swift / AppKit）
├── scripts/                    # 打包脚本（macOS .app 与 Android APK）
├── server/                     # Go 服务端（FastCDC 仓库、ADB 传输、HTTP API、内嵌 Web UI）
└── web/                        # React 19 + TypeScript + Vite Web 界面
```

- [系统架构总览 (英文)](docs/ARCHITECTURE.md)
- [当前路线图 (英文)](docs/ROADMAP.md)
- [安全与风险边界 (英文)](docs/SECURITY_BOUNDARIES.md)
- [HTTP v1 同步协议规范 (英文)](docs/PROTOCOL.md)
- [验证与演练矩阵 (英文)](docs/VERIFICATION.md)
- [架构决策索引 ADR (英文)](key_decisions/INDEX.md)

</details>

---

## 后续规划

- 可选的 Shizuku 集成（支持读取 `Android/data` 与 `Android/obb`），以及原生的 Windows / Linux 系统托盘封装（阶段验收标准见 [docs/ROADMAP.md](docs/ROADMAP.md)）。

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
