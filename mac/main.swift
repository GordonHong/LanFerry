import AppKit

final class Launcher: NSObject, NSApplicationDelegate {
    private let service = Process()
    private let companion = Desktop()
    private let input = Pipe()
    private let output = Pipe()
    private let errors = Pipe()
    private var menuItem: NSStatusItem?
    private var address: URL?
    private var stopping = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        menuItem = item
        item.button?.image = NSImage(systemSymbolName: "arrow.left.arrow.right", accessibilityDescription: "近传")
        item.button?.toolTip = "近传 · 局域网互传"
        let menu = NSMenu()
        menu.addItem(withTitle: "打开近传", action: #selector(openPage), keyEquivalent: "o").target = self
        companion.install(menu, item)
        menu.addItem(.separator())
        menu.addItem(withTitle: "退出近传", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        item.menu = menu

        service.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/TransferServer")
        service.arguments = ["-desktop"]
        service.standardInput = input
        service.standardOutput = output
        service.standardError = errors
        service.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async {
                guard let self = self, !self.stopping else { return }
                let data = self.errors.fileHandleForReading.readDataToEndOfFile()
                self.fail(String(decoding: data.prefix(1200), as: UTF8.self))
            }
        }
        do {
            try service.run()
        } catch {
            fail(error.localizedDescription)
            return
        }
        DispatchQueue.global().async {
            let bytes = self.output.fileHandleForReading.availableData
            let line = String(decoding: bytes, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
            DispatchQueue.main.async {
                guard line.hasPrefix("http://127.0.0.1:"), let url = URL(string: line) else { return }
                self.address = url
                self.companion.connect(url)
                self.openPage()
            }
        }
    }

    @objc func openPage() {
        if let url = address { NSWorkspace.shared.open(url) }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        openPage()
        return true
    }

    private func fail(_ message: String) {
        stopping = true
        let alert = NSAlert()
        alert.messageText = "近传服务已停止"
        alert.informativeText = message.isEmpty ? "请重新打开近传。" : message
        NSApp.activate(ignoringOtherApps: true)
        alert.runModal()
        NSApp.terminate(nil)
    }

    func applicationWillTerminate(_ notification: Notification) {
        stopping = true
        input.fileHandleForWriting.closeFile()
        if service.isRunning { service.waitUntilExit() }
    }
}
let app = NSApplication.shared
let launcher = Launcher()
app.delegate = launcher
app.setActivationPolicy(.accessory)
app.run()
