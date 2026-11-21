# DriodShadow

**DriodShadow** 是一个面向 **免 Root Android 设备** 的开源全量增量备份系统，支持将手机数据高效、加密、定期地增量备份到个人电脑（macOS / Windows / Linux）或局域网主机，并提供多版本快照回溯与本地 Web 管理界面。

## 核心特性

- **免 Root 全量覆盖**：
  - `/sdcard` 全盘文件（DCIM 照片视频、文档、下载、`Android/media` 等）
  - 结构化个人数据：联系人（vCard/JSON）、短信、通话记录、日历（ICS/JSON）
  - 已安装应用清单（包名、应用名、版本号、安装来源，不冗余备份 APK）
  - 可选扩展：支持通过 **Shizuku**（免 Root）额外备份 `Android/data` 与 `Android/obb`，以及通过 PC 端联动目录纳入电脑版微信等外部备份。
- **FastCDC 内容定义分块 + 增量去重**：
  - 仅传输和存储发生变化的数据块，结合 **Zstd** 压缩与 **AES-GCM / ChaCha20-Poly1305** 端到端加密。
  - 每次备份生成不可变快照，支持按时间点浏览与单文件/整机恢复。
- **双通道传输**：
  - **有线高速全量**：通过 USB (`adb forward`) 直连，跑满 USB 3.x 带宽。
  - **无线定期增量**：手机在连接指定家庭 Wi-Fi 且充电时自动通过 mDNS 发现 PC 服务端，TLS 加密静默增量同步。
- **单二进制跨平台**：
  - PC 端采用 **Go** 构建，并将 **TypeScript + Vite** 编写的 Web UI 内嵌至单个可执行文件中，零运行时依赖。

## 仓库结构

```text
DriodShadow/
├── docs/
│   ├── ARCHITECTURE.md    # 系统架构、存储引擎与增量同步设计
│   └── PROTOCOL.md        # 手机端与 PC 端通信协议规范
├── macos/                 # macOS 原生菜单栏常驻宿主（Swift / AppKit）
├── scripts/               # 跨平台打包脚本（build_macos_app.sh）
├── server/                # Go 服务端（FastCDC 存储引擎、ADB/TLS 传输、HTTP API）
├── web/                   # TypeScript + Vite 前端管理界面
└── android/               # Android Kotlin 伴侣 App
```

## 快速开始（零配置桌面启动，推荐）

最简单的方式是**不带任何参数直接启动**，或打包为可双击运行的 macOS `.app`：

### 方式 A：双击运行的 macOS `.app`（菜单栏常驻，推荐）

```bash
./scripts/build_macos_app.sh
open build/DriodShadow.app
```

双击 `DriodShadow.app` 后会在 macOS 顶部**菜单栏**常驻图标（不占 Dock 栏），自动拉起本地服务端并弹出浏览器；点开菜单栏图标可随时查看保险库与手机 USB 状态、**打开管理界面**、**在 Finder 中打开备份目录**、**查看日志**或**安全退出**（网页右上角同样提供跨平台「退出」按钮）。

### 方式 B：单二进制零参数启动（macOS / Linux / Windows）

```bash
cd server
go build -o ./bin/driodshadow ./cmd/driodshadow
./bin/driodshadow
```

直接运行 `./bin/driodshadow`（无需 `--repo` 和密码）会自动打开默认浏览器，在网页引导页完成创建、解锁或切换仓库，用完点击网页右上角 **退出** 即可优雅停止服务。

---

## 命令行高阶用法（脚本 / 定时任务 / 无界面）

手机开启“开发者选项 -> USB 调试”并通过数据线连接电脑后，也可纯命令行操作：

```bash
cd server
go build -o ./bin/driodshadow ./cmd/driodshadow

# 1. 查看已连接的手机
./bin/driodshadow devices

# 2. 初始化加密备份仓库
export DRIODSHADOW_PASSWORD="your-strong-passphrase"
./bin/driodshadow init --repo ~/Backups/FindX6Pro.shadowrepo

# 3. 执行首次全量 / 后续定期增量备份（自动跳过未变更文件并记录已安装 App 清单）
./bin/driodshadow backup-adb --repo ~/Backups/FindX6Pro.shadowrepo

# 4. 查看历史快照与节省空间统计
./bin/driodshadow snapshots --repo ~/Backups/FindX6Pro.shadowrepo

# 5. 导出已安装应用清单或设备信息 JSON
./bin/driodshadow export-structured --repo ~/Backups/FindX6Pro.shadowrepo --kind installed_apps

# 6. 显式启动 Web UI 与 API 服务（--repo 与密码均为可选）
./bin/driodshadow serve --repo ~/Backups/FindX6Pro.shadowrepo --addr 127.0.0.1:8765

# 7. 还原最新快照到指定目录
./bin/driodshadow restore --repo ~/Backups/FindX6Pro.shadowrepo --snapshot latest --dest ~/RestoredPhone
```

### Web UI 前端开发模式

如果需要修改 `web/` 源码并热更新调试：

```bash
cd web
npm install
npm run dev      # 开发调试（自动代理 /api 到 127.0.0.1:8765）
npm run build    # 构建生产资源并自动输出至 server/internal/webui/dist/
```

## 文档

- [系统架构设计](docs/ARCHITECTURE.md)
- [通信协议规范](docs/PROTOCOL.md)
