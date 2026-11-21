import AppKit
import Foundation

// MARK: - Localization

private enum L10n {
    private static let isChinese: Bool = {
        Locale.preferredLanguages.first?.lowercased().hasPrefix("zh") ?? false
    }()

    private static let en: [String: String] = [
        "vault.checking": "Vault: Checking…",
        "vault.unlocked": "Vault: Unlocked",
        "vault.locked": "Vault: Locked (Click Open Dashboard)",
        "vault.uninitialized": "Vault: Setup Required",
        "usb.checking": "USB: Scanning…",
        "usb.connected": "USB: %@ (Android %@)",
        "usb.unauthorized": "USB: %@ (Unauthorized — check phone)",
        "usb.none": "USB: No device connected",
        "usb.unavailable": "USB: adb not found in PATH",
        "sync.running": "Syncing USB Backup (%d/%d)…",
        "menu.openDashboard": "Open Dashboard",
        "menu.openVaultFolder": "Open Vault Folder",
        "menu.viewLog": "View Server Log",
        "menu.quit": "Quit DriodShadow",
        "alert.backupRunning.title": "USB Backup In Progress",
        "alert.backupRunning.body": "A USB incremental backup is currently running. Quitting now will abort the active snapshot safely.",
        "alert.backupRunning.keep": "Keep Running",
        "alert.backupRunning.quit": "Stop & Quit",
        "alert.crash.title": "DriodShadow Server Stopped Unexpectedly",
        "alert.crash.body": "The local server exited with status %d. Check ~/Library/Logs/DriodShadow.log for details.",
        "alert.crash.ok": "OK",
        "alert.crash.viewLog": "Open Log",
    ]

    private static let zhHans: [String: String] = [
        "vault.checking": "保险库：正在检查…",
        "vault.unlocked": "保险库：已解锁",
        "vault.locked": "保险库：已锁定（点击打开控制台解锁）",
        "vault.uninitialized": "保险库：等待首次初始化",
        "usb.checking": "USB 设备：检测中…",
        "usb.connected": "USB 已就绪：%@ (Android %@)",
        "usb.unauthorized": "USB 未授权：%@（请在手机上确认调试弹窗）",
        "usb.none": "USB：未检测到手机",
        "usb.unavailable": "USB：未找到 adb 工具",
        "sync.running": "正在进行 USB 增量备份 (%d/%d)…",
        "menu.openDashboard": "打开管理界面",
        "menu.openVaultFolder": "在 Finder 中打开备份目录",
        "menu.viewLog": "查看运行日志",
        "menu.quit": "退出 DriodShadow",
        "alert.backupRunning.title": "USB 备份正在进行中",
        "alert.backupRunning.body": "当前有手机增量备份尚未完成，立即退出将安全中止本次同步。",
        "alert.backupRunning.keep": "继续运行",
        "alert.backupRunning.quit": "停止并退出",
        "alert.crash.title": "DriodShadow 后台服务意外退出",
        "alert.crash.body": "本地服务退出码为 %d，可打开 ~/Library/Logs/DriodShadow.log 查看详情。",
        "alert.crash.ok": "好",
        "alert.crash.viewLog": "查看日志",
    ]

    static func string(_ key: String) -> String {
        if isChinese, let zh = zhHans[key] {
            return zh
        }
        return en[key] ?? key
    }

    static func format(_ key: String, _ args: CVarArg...) -> String {
        String(format: string(key), arguments: args)
    }
}

// MARK: - API Models

private struct VaultStatusResponse: Decodable {
    let state: String
    let current_repo_path: String
    let repo_exists: Bool
}

private struct ADBDeviceView: Decodable {
    let serial: String
    let state: String
    let model: String?
    let market_name: String?
    let android_version: String?
}

private struct ADBDevicesResponse: Decodable {
    let available: Bool
    let devices: [ADBDeviceView]
}

private struct ADBBackupStatusResponse: Decodable {
    let state: String
    let current: Int
    let total: Int
}

// MARK: - Child Server Lifecycle Manager

private final class ServerManager {
    private let logLock = NSLock()
    private var logHandle: FileHandle?
    private var process: Process?
    private var stdoutBuffer = ""
    private var readyNotified = false
    private(set) var isTerminating = false
    private(set) var dashboardURL = URL(string: "http://127.0.0.1:8765/")!

    let logURL: URL = {
        let home = FileManager.default.homeDirectoryForCurrentUser
        return home.appendingPathComponent("Library/Logs/DriodShadow.log")
    }()

    var isRunning: Bool {
        process?.isRunning ?? false
    }

    func start(
        onReady: @escaping (URL) -> Void,
        onUnexpectedExit: @escaping (Int32) -> Void,
        onCleanExit: @escaping () -> Void
    ) {
        let exeDir = URL(fileURLWithPath: CommandLine.arguments[0]).deletingLastPathComponent()
        let binURL = exeDir.appendingPathComponent("driodshadow-bin")

        do {
            try FileManager.default.createDirectory(
                at: logURL.deletingLastPathComponent(),
                withIntermediateDirectories: true
            )
            if !FileManager.default.fileExists(atPath: logURL.path) {
                FileManager.default.createFile(atPath: logURL.path, contents: nil)
            }
            logHandle = try FileHandle(forWritingTo: logURL)
            logHandle?.seekToEndOfFile()
        } catch {
            logHandle = nil
        }

        let proc = Process()
        proc.executableURL = binURL
        proc.arguments = ["desktop", "--no-open"]

        var env = ProcessInfo.processInfo.environment
        let existingPath = env["PATH"] ?? "/usr/bin:/bin:/usr/sbin:/sbin"
        env["PATH"] = "/opt/homebrew/bin:/usr/local/bin:" + existingPath
        proc.environment = env

        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe

        outPipe.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            if data.isEmpty { return }
            self?.appendLog(data)
            self?.scanStdout(data, onReady: onReady)
        }

        errPipe.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            if data.isEmpty { return }
            self?.appendLog(data)
        }

        proc.terminationHandler = { [weak self] finished in
            outPipe.fileHandleForReading.readabilityHandler = nil
            errPipe.fileHandleForReading.readabilityHandler = nil
            self?.closeLog()

            guard let self = self else { return }
            let code = finished.terminationStatus
            let intentional = self.isTerminating
            DispatchQueue.main.async {
                if intentional {
                    return
                }
                if code == 0 {
                    onCleanExit()
                } else {
                    onUnexpectedExit(code)
                }
            }
        }

        do {
            try proc.run()
            self.process = proc
        } catch {
            closeLog()
            DispatchQueue.main.async {
                onUnexpectedExit(-1)
            }
        }
    }

    func stopGracefully(completion: @escaping () -> Void) {
        isTerminating = true
        guard let proc = process, proc.isRunning else {
            completion()
            return
        }
        proc.terminate()
        DispatchQueue.global(qos: .userInitiated).async {
            let deadline = Date().addingTimeInterval(3.0)
            while proc.isRunning && Date() < deadline {
                Thread.sleep(forTimeInterval: 0.05)
            }
            if proc.isRunning {
                kill(proc.processIdentifier, SIGKILL)
            }
            DispatchQueue.main.async {
                completion()
            }
        }
    }

    private func appendLog(_ data: Data) {
        logLock.lock()
        defer { logLock.unlock() }
        logHandle?.write(data)
    }

    private func closeLog() {
        logLock.lock()
        defer { logLock.unlock() }
        try? logHandle?.close()
        logHandle = nil
    }

    private func scanStdout(_ data: Data, onReady: @escaping (URL) -> Void) {
        guard let chunk = String(data: data, encoding: .utf8) else { return }
        logLock.lock()
        stdoutBuffer.append(chunk)
        var discoveredURL: URL?
        while let range = stdoutBuffer.range(of: "\n") {
            let line = String(stdoutBuffer[..<range.lowerBound]).trimmingCharacters(in: .whitespacesAndNewlines)
            stdoutBuffer.removeSubrange(..<range.upperBound)
            if line.hasPrefix("READY_URL="), !readyNotified {
                let raw = String(line.dropFirst("READY_URL=".count))
                if let url = URL(string: raw) {
                    readyNotified = true
                    dashboardURL = url
                    discoveredURL = url
                }
            }
        }
        logLock.unlock()

        if let url = discoveredURL {
            DispatchQueue.main.async {
                onReady(url)
            }
        }
    }
}

// MARK: - Menu Bar Application Delegate

@main
final class DriodShadowMenuBarApp: NSObject, NSApplicationDelegate, NSMenuDelegate {
    private let serverManager = ServerManager()
    private var statusItem: NSStatusItem!
    private let menu = NSMenu()

    private let vaultStatusItem = NSMenuItem(title: L10n.string("vault.checking"), action: nil, keyEquivalent: "")
    private let usbStatusItem = NSMenuItem(title: L10n.string("usb.checking"), action: nil, keyEquivalent: "")
    private let openDashboardItem = NSMenuItem(title: L10n.string("menu.openDashboard"), action: #selector(openDashboard), keyEquivalent: "o")
    private let openVaultFolderItem = NSMenuItem(title: L10n.string("menu.openVaultFolder"), action: #selector(openVaultFolder), keyEquivalent: "")
    private let viewLogItem = NSMenuItem(title: L10n.string("menu.viewLog"), action: #selector(viewServerLog), keyEquivalent: "")
    private let quitItem = NSMenuItem(title: L10n.string("menu.quit"), action: #selector(requestQuit), keyEquivalent: "q")

    private var currentRepoPath: String?
    private var isSyncingBackup = false
    private var stopApproved = false

    private let session: URLSession = {
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 0.8
        cfg.timeoutIntervalForResource = 1.2
        return URLSession(configuration: cfg)
    }()

    static func main() {
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)

        // Single-instance protection: wake existing browser UI if already running.
        if let bundleID = Bundle.main.bundleIdentifier {
            let myPID = ProcessInfo.processInfo.processIdentifier
            let existing = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
                .filter { $0.processIdentifier != myPID }
            if !existing.isEmpty {
                if let url = URL(string: "http://127.0.0.1:8765/") {
                    NSWorkspace.shared.open(url)
                }
                return
            }
        }

        let delegate = DriodShadowMenuBarApp()
        app.delegate = delegate
        app.run()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        setupMenuBar()

        serverManager.start(
            onReady: { [weak self] url in
                NSWorkspace.shared.open(url)
                self?.refreshLiveStatus()
            },
            onUnexpectedExit: { [weak self] exitCode in
                guard let self = self else { return }
                NSApp.activate(ignoringOtherApps: true)
                let alert = NSAlert()
                alert.alertStyle = .critical
                alert.messageText = L10n.string("alert.crash.title")
                alert.informativeText = L10n.format("alert.crash.body", exitCode)
                alert.addButton(withTitle: L10n.string("alert.crash.ok"))
                alert.addButton(withTitle: L10n.string("alert.crash.viewLog"))
                let resp = alert.runModal()
                if resp == .alertSecondButtonReturn {
                    NSWorkspace.shared.open(self.serverManager.logURL)
                }
                self.stopApproved = true
                NSApp.terminate(nil)
            },
            onCleanExit: { [weak self] in
                self?.stopApproved = true
                NSApp.terminate(nil)
            }
        )
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if stopApproved || !serverManager.isRunning {
            return .terminateNow
        }
        serverManager.stopGracefully { [weak self] in
            self?.stopApproved = true
            NSApp.reply(toApplicationShouldTerminate: true)
        }
        return .terminateLater
    }

    // MARK: - Menu Construction

    private func setupMenuBar() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        updateStatusBarIcon(syncing: false)

        vaultStatusItem.isEnabled = false
        usbStatusItem.isEnabled = false

        openDashboardItem.target = self
        openVaultFolderItem.target = self
        openVaultFolderItem.isEnabled = false
        viewLogItem.target = self
        quitItem.target = self

        menu.delegate = self
        menu.autoenablesItems = false
        menu.addItem(vaultStatusItem)
        menu.addItem(usbStatusItem)
        menu.addItem(.separator())
        menu.addItem(openDashboardItem)
        menu.addItem(openVaultFolderItem)
        menu.addItem(viewLogItem)
        menu.addItem(.separator())
        menu.addItem(quitItem)

        statusItem.menu = menu
    }

    private func updateStatusBarIcon(syncing: Bool) {
        guard let button = statusItem.button else { return }
        let symbolName = syncing ? "arrow.triangle.2.circlepath" : "externaldrive.badge.checkmark"
        let img = NSImage(systemSymbolName: symbolName, accessibilityDescription: "DriodShadow")
            ?? NSImage(systemSymbolName: "lock.shield", accessibilityDescription: "DriodShadow")
        img?.isTemplate = true
        button.image = img
        button.toolTip = "DriodShadow"
    }

    func menuWillOpen(_ menu: NSMenu) {
        refreshLiveStatus()
    }

    // MARK: - Live API Refresh

    private func refreshLiveStatus() {
        let baseURL = serverManager.dashboardURL

        fetchJSON(baseURL.appendingPathComponent("api/v1/vault/status"), as: VaultStatusResponse.self) { [weak self] res in
            guard let self = self else { return }
            switch res?.state {
            case "unlocked":
                self.vaultStatusItem.title = L10n.string("vault.unlocked")
            case "locked":
                self.vaultStatusItem.title = L10n.string("vault.locked")
            case "uninitialized":
                self.vaultStatusItem.title = L10n.string("vault.uninitialized")
            default:
                self.vaultStatusItem.title = L10n.string("vault.checking")
            }

            if let path = res?.current_repo_path, !path.isEmpty,
               FileManager.default.fileExists(atPath: path) {
                self.currentRepoPath = path
                self.openVaultFolderItem.isEnabled = true
            } else {
                self.currentRepoPath = nil
                self.openVaultFolderItem.isEnabled = false
            }
        }

        fetchJSON(baseURL.appendingPathComponent("api/v1/adb/backup/status"), as: ADBBackupStatusResponse.self) { [weak self] job in
            guard let self = self else { return }
            let running = (job?.state == "running")
            self.isSyncingBackup = running
            self.updateStatusBarIcon(syncing: running)
            if running, let j = job {
                self.usbStatusItem.title = L10n.format("sync.running", j.current, j.total)
            }
        }

        fetchJSON(baseURL.appendingPathComponent("api/v1/adb/devices"), as: ADBDevicesResponse.self) { [weak self] devResp in
            guard let self = self, !self.isSyncingBackup else { return }
            guard let resp = devResp else { return }
            if !resp.available {
                self.usbStatusItem.title = L10n.string("usb.unavailable")
                return
            }
            if let ready = resp.devices.first(where: { $0.state == "device" }) {
                let model = ready.market_name ?? ready.model ?? ready.serial
                let android = ready.android_version ?? "—"
                self.usbStatusItem.title = L10n.format("usb.connected", model, android)
            } else if let unauth = resp.devices.first(where: { $0.state == "unauthorized" }) {
                self.usbStatusItem.title = L10n.format("usb.unauthorized", unauth.serial)
            } else {
                self.usbStatusItem.title = L10n.string("usb.none")
            }
        }
    }

    private func fetchJSON<T: Decodable>(_ url: URL, as type: T.Type, completion: @escaping (T?) -> Void) {
        session.dataTask(with: url) { data, response, _ in
            guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode),
                  let data = data,
                  let decoded = try? JSONDecoder().decode(T.self, from: data) else {
                DispatchQueue.main.async { completion(nil) }
                return
            }
            DispatchQueue.main.async { completion(decoded) }
        }.resume()
    }

    // MARK: - Actions

    @objc private func openDashboard() {
        NSWorkspace.shared.open(serverManager.dashboardURL)
    }

    @objc private func openVaultFolder() {
        guard let path = currentRepoPath else { return }
        NSWorkspace.shared.open(URL(fileURLWithPath: path))
    }

    @objc private func viewServerLog() {
        NSWorkspace.shared.open(serverManager.logURL)
    }

    @objc private func requestQuit() {
        let statusURL = serverManager.dashboardURL.appendingPathComponent("api/v1/adb/backup/status")
        fetchJSON(statusURL, as: ADBBackupStatusResponse.self) { [weak self] job in
            guard let self = self else { return }
            if job?.state == "running" {
                NSApp.activate(ignoringOtherApps: true)
                let alert = NSAlert()
                alert.alertStyle = .warning
                alert.messageText = L10n.string("alert.backupRunning.title")
                alert.informativeText = L10n.string("alert.backupRunning.body")
                alert.addButton(withTitle: L10n.string("alert.backupRunning.keep"))
                alert.addButton(withTitle: L10n.string("alert.backupRunning.quit"))
                if alert.runModal() != .alertSecondButtonReturn {
                    return
                }
            }
            self.serverManager.stopGracefully {
                self.stopApproved = true
                NSApp.terminate(nil)
            }
        }
    }
}
