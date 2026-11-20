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
├── server/                # Go 服务端（FastCDC 存储引擎、ADB/TLS 传输、HTTP API）
├── web/                   # TypeScript + Vite 前端管理界面
└── android/               # Android Kotlin 伴侣 App
```

## 快速开始（USB ADB 有线全量/增量备份）

手机开启“开发者选项 -> USB 调试”并通过数据线连接电脑后，可直接在 `server/` 目录下编译运行：

```bash
cd server
go build -o driodshadow ./cmd/driodshadow

# 1. 查看已连接的手机
./driodshadow devices

# 2. 初始化加密备份仓库
export DRIODSHADOW_PASSWORD="your-strong-passphrase"
./driodshadow init --repo ~/Backups/FindX6Pro.shadowrepo

# 3. 执行首次全量 / 后续定期增量备份（自动跳过未变更文件并记录已安装 App 清单）
./driodshadow backup-adb --repo ~/Backups/FindX6Pro.shadowrepo

# 4. 查看历史快照与节省空间统计
./driodshadow snapshots --repo ~/Backups/FindX6Pro.shadowrepo

# 5. 导出已安装应用清单或设备信息 JSON
./driodshadow export-structured --repo ~/Backups/FindX6Pro.shadowrepo --kind installed_apps

# 6. 启动本地 Web UI 与 API 服务（单二进制内嵌多巴胺仪表盘）
./driodshadow serve --repo ~/Backups/FindX6Pro.shadowrepo --addr 127.0.0.1:8765
# 浏览器打开 http://127.0.0.1:8765/ 即可浏览快照、预览照片、查看去重战报或一键触发 USB 备份

# 7. 还原最新快照到指定目录
./driodshadow restore --repo ~/Backups/FindX6Pro.shadowrepo --snapshot latest --dest ~/RestoredPhone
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
