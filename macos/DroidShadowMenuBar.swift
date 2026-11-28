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
        "menu.quit": "Quit DroidShadow",
        "alert.backupRunning.title": "USB Backup In Progress",
        "alert.backupRunning.body": "A USB incremental backup is currently running. Quitting now will abort the active snapshot safely.",
        "alert.backupRunning.keep": "Keep Running",
        "alert.backupRunning.quit": "Stop & Quit",
        "alert.crash.title": "DroidShadow Server Stopped Unexpectedly",
        "alert.crash.body": "The local server exited with status %d. Check ~/Library/Logs/DroidShadow.log for details.",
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
        "menu.quit": "退出 DroidShadow",
        "alert.backupRunning.title": "USB 备份正在进行中",
        "alert.backupRunning.body": "当前有手机增量备份尚未完成，立即退出将安全中止本次同步。",
        "alert.backupRunning.keep": "继续运行",
        "alert.backupRunning.quit": "停止并退出",
        "alert.crash.title": "DroidShadow 后台服务意外退出",
        "alert.crash.body": "本地服务退出码为 %d，可打开 ~/Library/Logs/DroidShadow.log 查看详情。",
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
        return home.appendingPathComponent("Library/Logs/DroidShadow.log")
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
        let binURL = exeDir.appendingPathComponent("droidshadow-bin")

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
final class DroidShadowMenuBarApp: NSObject, NSApplicationDelegate, NSMenuDelegate {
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

        let delegate = DroidShadowMenuBarApp()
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
        let img = Self.makeStatusBarIcon(syncing: syncing)
        img.isTemplate = true
        button.image = img
        button.toolTip = "DroidShadow"
    }

    /// Draws a custom 18x18pt monochrome template icon matching the DroidShadow app icon silhouette:
    /// a tilted smartphone over an offset protection shield, encircled by an angled orbital ring.
    private static func makeStatusBarIcon(syncing: Bool) -> NSImage {
        let size = NSSize(width: 18, height: 18)
        let image = NSImage(size: size, flipped: false) { _ in
            guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
            ctx.saveGState()

            // Foreground tilted smartphone (slightly left-of-center so shield & ring breathe)
            let phoneCenter = CGPoint(x: 7.9, y: 9.4)
            let phoneAngle: CGFloat = -21.0 * .pi / 180.0
            let phoneW: CGFloat = 5.4
            let phoneH: CGFloat = 9.8
            let phoneRect = CGRect(x: -phoneW / 2, y: -phoneH / 2, width: phoneW, height: phoneH)
            let phonePathLocal = CGPath(roundedRect: phoneRect, cornerWidth: 1.25, cornerHeight: 1.25, transform: nil)

            var phoneTransform = CGAffineTransform(translationX: phoneCenter.x, y: phoneCenter.y)
                .rotated(by: phoneAngle)
            guard let phonePathWorld = phonePathLocal.copy(using: &phoneTransform) else {
                ctx.restoreGState()
                return false
            }

            let phoneKnockoutRect = phoneRect.insetBy(dx: -0.95, dy: -0.95)
            let phoneKnockoutLocal = CGPath(roundedRect: phoneKnockoutRect, cornerWidth: 1.85, cornerHeight: 1.85, transform: nil)
            guard let phoneKnockoutWorld = phoneKnockoutLocal.copy(using: &phoneTransform) else {
                ctx.restoreGState()
                return false
            }

            // 1. Background protection shield (peeking out bottom-right, clipped cleanly outside phone)
            ctx.saveGState()
            ctx.addRect(CGRect(x: 0, y: 0, width: 18, height: 18))
            ctx.addPath(phoneKnockoutWorld)
            ctx.clip(using: .evenOdd)

            ctx.translateBy(x: 10.6, y: 7.7)
            ctx.rotate(by: -15.0 * .pi / 180.0)
            let shield = CGMutablePath()
            shield.move(to: CGPoint(x: 0, y: 4.0))
            shield.addLine(to: CGPoint(x: 3.0, y: 3.0))
            shield.addCurve(to: CGPoint(x: 2.5, y: -1.7), control1: CGPoint(x: 3.1, y: 0.8), control2: CGPoint(x: 3.0, y: -0.6))
            shield.addCurve(to: CGPoint(x: 0, y: -4.0), control1: CGPoint(x: 1.9, y: -3.0), control2: CGPoint(x: 0.8, y: -3.7))
            shield.addCurve(to: CGPoint(x: -2.5, y: -1.7), control1: CGPoint(x: -0.8, y: -3.7), control2: CGPoint(x: -1.9, y: -3.0))
            shield.addCurve(to: CGPoint(x: -3.0, y: 3.0), control1: CGPoint(x: -3.0, y: -0.6), control2: CGPoint(x: -3.1, y: 0.8))
            shield.closeSubpath()

            ctx.setFillColor(NSColor.black.withAlphaComponent(0.28).cgColor)
            ctx.addPath(shield)
            ctx.fillPath()

            ctx.setStrokeColor(NSColor.black.cgColor)
            ctx.setLineWidth(1.05)
            ctx.setLineJoin(.round)
            ctx.setLineCap(.round)
            ctx.addPath(shield)
            ctx.strokePath()
            ctx.restoreGState()

            // Helper for angled orbital ring arc
            let ringCenter = CGPoint(x: 9.1, y: 8.9)
            let ringAngle: CGFloat = 38.0 * .pi / 180.0
            let rx: CGFloat = 8.3
            let ry: CGFloat = 5.3

            func drawOrbitalArc(startAngle: CGFloat, endAngle: CGFloat, clipOutPhone: Bool, arrowAtEnd: Bool = false) {
                let arc = CGMutablePath()
                arc.addArc(center: .zero, radius: rx, startAngle: startAngle, endAngle: endAngle, clockwise: false)
                var t = CGAffineTransform(translationX: ringCenter.x, y: ringCenter.y)
                    .rotated(by: ringAngle)
                    .scaledBy(x: 1.0, y: ry / rx)
                guard let worldArc = arc.copy(using: &t) else { return }

                ctx.saveGState()
                if clipOutPhone {
                    ctx.addRect(CGRect(x: 0, y: 0, width: 18, height: 18))
                    ctx.addPath(phoneKnockoutWorld)
                    ctx.clip(using: .evenOdd)
                }
                ctx.setStrokeColor(NSColor.black.cgColor)
                ctx.setLineWidth(1.0)
                ctx.setLineCap(.round)
                ctx.addPath(worldArc)
                ctx.strokePath()

                if arrowAtEnd {
                    let pEnd = CGPoint(x: rx * cos(endAngle), y: rx * sin(endAngle)).applying(t)
                    let pPrev = CGPoint(x: rx * cos(endAngle - 0.14), y: rx * sin(endAngle - 0.14)).applying(t)
                    let dir = atan2(pEnd.y - pPrev.y, pEnd.x - pPrev.x)
                    let arrowLen: CGFloat = 1.75
                    let spread: CGFloat = 0.58
                    let a1 = CGPoint(x: pEnd.x - arrowLen * cos(dir - spread), y: pEnd.y - arrowLen * sin(dir - spread))
                    let a2 = CGPoint(x: pEnd.x - arrowLen * cos(dir + spread), y: pEnd.y - arrowLen * sin(dir + spread))
                    ctx.beginPath()
                    ctx.move(to: a1)
                    ctx.addLine(to: pEnd)
                    ctx.addLine(to: a2)
                    ctx.setLineJoin(.round)
                    ctx.strokePath()
                }
                ctx.restoreGState()
            }

            // 2. Back orbital arc (passes behind upper phone)
            if syncing {
                drawOrbitalArc(startAngle: 0.10 * .pi, endAngle: 0.85 * .pi, clipOutPhone: true, arrowAtEnd: true)
            } else {
                drawOrbitalArc(startAngle: -0.02 * .pi, endAngle: 1.02 * .pi, clipOutPhone: true)
            }

            // 3. Foreground tilted smartphone
            ctx.saveGState()
            ctx.setFillColor(NSColor.black.withAlphaComponent(0.12).cgColor)
            ctx.addPath(phonePathWorld)
            ctx.fillPath()

            ctx.setStrokeColor(NSColor.black.cgColor)
            ctx.setLineWidth(1.2)
            ctx.setLineJoin(.round)
            ctx.addPath(phonePathWorld)
            ctx.strokePath()

            ctx.concatenate(phoneTransform)
            ctx.setLineWidth(0.95)
            ctx.setLineCap(.round)
            ctx.beginPath()
            ctx.move(to: CGPoint(x: -0.9, y: phoneH / 2 - 1.45))
            ctx.addLine(to: CGPoint(x: 0.9, y: phoneH / 2 - 1.45))
            ctx.strokePath()
            ctx.restoreGState()

            // 4. Front orbital arc (sweeps in front of lower phone)
            if syncing {
                drawOrbitalArc(startAngle: 1.10 * .pi, endAngle: 1.85 * .pi, clipOutPhone: false, arrowAtEnd: true)
            } else {
                drawOrbitalArc(startAngle: 1.02 * .pi, endAngle: 1.98 * .pi, clipOutPhone: false)
            }

            ctx.restoreGState()
            return true
        }
        image.isTemplate = true
        return image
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
