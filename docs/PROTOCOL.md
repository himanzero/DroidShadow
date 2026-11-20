# DriodShadow 通信协议规范（草案）

## 1. 传输通道与安全

- **有线通道（USB ADB）**：
  - PC 端执行 `adb forward tcp:<local_port> tcp:<device_port>`（或反向 `adb reverse` 让手机直连 PC 的回环端口），物理层走 USB，免去局域网密码暴露风险。
- **无线通道（Wi-Fi）**：
  - PC 端通过 mDNS 广播服务 `_driodshadow._tcp.local`。
  - 首次配对：PC Web UI 生成包含 `IP:Port`、服务端证书指纹（SHA-256）及一次性配对 Token 的二维码；手机扫码后完成双向 TLS（mTLS）证书签发与信任绑定。
  - 后续通信：强制校验 mTLS 客户端/服务端证书，未授权设备直接断开。

---

## 2. 备份会话生命周期（Backup Session）

一次完整的增量备份按以下 5 个阶段推进（基于 HTTP/2 或 gRPC / 二进制流式帧）：

### 阶段 1：握手与能力协商 (`POST /api/v1/sessions/start`)
- **手机端发送**：`device_id`、设备型号、Android 版本、上次基准 `last_snapshot_id`、当前权限能力（`has_storage`、`has_sms`、`has_shizuku` 等）。
- **PC 端返回**：`session_id`、服务端存储参数（FastCDC min/avg/max、哈希算法 `blake3`）、以及基准快照的目录树摘要（可选，用于断点续传校验）。

### 阶段 2：元数据差异同步 (`POST /api/v1/sessions/{id}/manifest`)
- 手机端批量上报本次扫描的文件清单（分批流式提交）：
  ```json
  {
    "files": [
      {
        "path": "DCIM/Camera/IMG_20261120_001.jpg",
        "size": 4521980,
        "mtime_ns": 1795183200000000000,
        "mode": "0644"
      }
    ]
  }
  ```
- 对于 `size` 和 `mtime_ns` 与基准快照完全一致的文件，PC 端直接标记为 `UNCHANGED` 并复用旧快照的文件节点。
- 对于新增或变更的文件，进入阶段 3。

### 阶段 3：FastCDC 分块去重与流式上传
1. **分块指纹探测 (`POST /api/v1/chunks/exists`)**：
   - 手机端对变更文件本地计算 FastCDC 分块与 `BLAKE3` 哈希，批量发送 Chunk ID 列表给 PC 端。
   - PC 端返回 **缺失的 Chunk ID 列表**（已存在的块直接秒传复用）。
2. **缺失块上传 (`PUT /api/v1/chunks/{blake3_hash}` 或多路复用流)**：
   - 手机端仅上传缺失的原始块（或传输层压缩块），PC 端校验哈希一致后执行 Zstd 压缩 + AES-GCM 加密落盘。

### 阶段 4：结构化数据与 App 清单上传 (`POST /api/v1/sessions/{id}/structured`)
- 手机端将以下数据序列化为标准 JSON 后上传（同样走内容去重与加密存储）：
  - `contacts.json`（+ 对应 `.vcf` 导出）
  - `sms.json`（含收发时间、号码、内容、会话标识）
  - `call_logs.json`（通话类型、时长、时间戳、号码）
  - `calendar.json`（+ 对应 `.ics`）
  - `installed_apps.json`（`package_name`、`app_name`、`version_name`、`version_code`、`installer_package`）

### 阶段 5：提交快照 (`POST /api/v1/sessions/{id}/commit`)
- PC 端组装完整目录树 Merkle Tree，写入不可变 `Snapshot` 文件，更新索引并清理临时会话状态。
- 返回最终统计：`total_files`、`uploaded_chunks`、`dedup_saved_bytes`、`duration_ms`。
