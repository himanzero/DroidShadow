# DriodShadow 系统架构设计

## 1. 设计目标

1. **无需 Root**：适配现代 Android（Android 11–15+，如 ColorOS / HyperOS / 原生 Android），不破坏系统完整性与保修。
2. **真增量与多版本快照**：首次全量之后，日常备份仅扫描增量元数据并传输变化的数据块（FastCDC）；支持类似 Time Machine 的多版本快照回溯。
3. **数据可读性与可迁移性**：结构化数据（联系人、短信、通话记录、日历、App 清单）以开放格式（JSON / vCard / ICS）落盘快照，既可在 PC Web UI 中直接检索浏览，也能跨品牌恢复到新手机。
4. **零依赖部署**：PC 端编译为单个 Go 二进制文件（内嵌 Web UI 静态资源）。

---

## 2. 总体架构

```text
+-----------------------------------+           USB (adb forward)           +-----------------------------------------+
|        Android 伴侣 App           | <=====================================> |          DriodShadow PC Server          |
|           (Kotlin)                |         或 Wi-Fi (mDNS + TLS)           |                 (Go)                    |
|                                   |                                         |                                         |
|  - 存储扫描器 (/sdcard)           |                                         |  - 传输网关 (USB ADB / TLS Server)      |
|  - 结构化导出 (SMS/联系人/通话)   |                                         |  - FastCDC 分块 + Zstd + 加密存储引擎   |
|  - App 清单收集 (PackageManager)  |                                         |  - 快照索引与 GC (BoltDB / SQLite)      |
|  - 增量状态对比 (本地指纹缓存)    |                                         |  - 本地 Web UI (Embed TypeScript/React) |
|  - [可选] Shizuku 扩展模块        |                                         |  - [可选] PC 外部目录归档 Hook          |
+-----------------------------------+                                         +-----------------------------------------+
```

---

## 3. 核心模块职责

### 3.1 Android 伴侣 App (`android/`)

- **权限模型**：
  - `MANAGE_EXTERNAL_STORAGE`：全盘读取 `/sdcard`（照片、视频、文档、下载、`Android/media`）。
  - `READ_CONTACTS`、`READ_SMS`、`READ_CALL_LOG`、`READ_CALENDAR`：通过 `ContentResolver` 读取结构化数据。
  - `QUERY_ALL_PACKAGES`：获取已安装应用列表元数据（包名、名称、版本、安装来源）。
  - **可选 Shizuku 集成**：若用户授权 Shizuku，通过 `adb shell`（UID 2000）特权代理读取 `Android/data` 与 `Android/obb`。
- **本地增量指纹库（Room / SQLite）**：
  - 记录上次成功备份时的 `(path, size, mtime_ns, fast_hash)`。
  - 定期备份时，先对比 `size` 与 `mtime_ns`；未变化的文件直接跳过上传，仅在快照中复用旧块引用。
- **后台调度（WorkManager）**：
  - 支持用户配置触发条件：例如 **仅限特定 Wi-Fi SSID + 充电中 + 电量 >= 40%** 时自动唤醒执行增量同步。

### 3.2 PC 服务端 (`server/`)

- **传输与设备管理**：
  - **有线模式**：调用/管理 `adb forward tcp:<port> tcp:<port>`，将手机端或 PC 端端口映射到本机回环地址，实现高速 USB 3.x 传输。
  - **无线模式**：通过 mDNS (`_driodshadow._tcp.local`) 在局域网广播服务端地址；首次扫码配对后下发设备证书与会话密钥，后续全程 **mTLS 加密通信**。
- **内容寻址存储引擎（CAS + FastCDC）**：
  - **分块**：对上传的文件流使用 **FastCDC**（最小 512KB、平均 1MB、最大 4MB）切分为可变长数据块，计算 `BLAKE3` 哈希作为 Chunk ID。
  - **去重**：上传前由 PC 端返回已存在的 Chunk ID 集合（或流式查询），相同数据块（哪怕文件被重命名或移动）永不重复传输与存储。
  - **压缩与加密**：每个新数据块经 `Zstd` 压缩后，使用仓库主密钥派生密钥进行 `AES-256-GCM`（或 `XChaCha20-Poly1305`）加密，落盘为 Pack 文件。
  - **快照（Snapshot）**：每次备份结束生成一条不可变的 `Snapshot` 记录（包含时间戳、设备信息、备份模式、目录树 Merkle Root、结构化数据索引）。
- **PC 端联动目录（External Hooks）**：
  - 允许用户在配置文件中指定额外的本机目录（如电脑版微信备份目录），在手机快照完成后或按独立计划一并纳入同一份加密仓库。

### 3.3 Web 管理界面 (`web/`)

- 使用 **TypeScript + Vite + React** 构建，编译后通过 Go `embed.FS` 打入服务端二进制。
- 提供以下核心视图：
  - **设备与配对**：二维码无线配对、USB 连接状态、历史备份任务进度。
  - **时间机器浏览**：按快照时间点浏览手机目录树，预览照片、检索短信与通话记录、查看已安装 App 清单。
  - **恢复中心**：下载单文件/文件夹到电脑，或推送还原包回手机。

---

## 4. 仓库目录布局（PC 端存储格式）

```text
<BackupRepoRoot>/
├── config.json            # 仓库配置（分块参数、加密算法、KDF 盐值）
├── keys/                  # 加密主密钥封装（由用户密码派生 Key 解锁）
├── index/                 # 本地索引数据库（Chunk ID -> Pack 文件偏移）
├── data/                  # 加密压缩后的 Pack 数据块文件（按前缀分桶）
└── snapshots/             # 每次备份的不可变快照清单（树结构 + 元数据）
```
