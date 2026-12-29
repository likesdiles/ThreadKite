import AppKit
import ServiceManagement

// The resident menu owns all long-lived processes. The same executable can
// run as a short-lived window using only its inherited, anonymous pipes.
// No socket, notification broadcast, credential or project path in messages.
struct MenuStatus: Codable, Equatable {
  var enabled: Bool
  var ready: Bool
  var syncIssue: Bool
  var message: String
  var autoOpen: Bool
  var sharedLaunch: Bool
  var login: Bool
  var launchMessage: String
  var canStop: Bool
}

enum PanelEvent: Codable {
  case status(MenuStatus, refresh: Bool, show: Bool)
  case pair, pause, desktop, sharedLaunch, contact, synced, stopDaemon, close
  case apply(scope: Bool, login: Bool, autoOpen: Bool)
}

final class PanelPipe {
  private let reader: FileHandle
  private let writer: FileHandle
  private var buffer = Data()
  private var closed = false
  var onEvent: ((PanelEvent) -> Void)?
  var onEnd: (() -> Void)?

  init(reader: FileHandle, writer: FileHandle) {
    self.reader = reader
    self.writer = writer
    // A window may close while a status update is in flight.
    _ = fcntl(writer.fileDescriptor, F_SETNOSIGPIPE, 1)
    reader.readabilityHandler = { [weak self] file in
      let data = file.availableData
      if data.isEmpty { file.readabilityHandler = nil }
      DispatchQueue.main.async { [weak self] in self?.receive(data) }
    }
  }

  private func receive(_ data: Data) {
    guard !closed else { return }
    if data.isEmpty {
      finish()
      return
    }
    buffer.append(data)
    while let end = buffer.firstIndex(of: 10) {
      guard let event = try? JSONDecoder().decode(PanelEvent.self, from: buffer[..<end])
      else {
        finish()
        return
      }
      buffer.removeSubrange(...end)
      onEvent?(event)
    }
    if buffer.count > 8192 { finish() }
  }

  func send(_ message: PanelEvent) {
    guard !closed, var data = try? JSONEncoder().encode(message) else { return }
    data.append(10)
    do { try writer.write(contentsOf: data) } catch { finish() }
  }
  func finish() {
    guard !closed else { return }
    closed = true
    reader.readabilityHandler = nil
    try? writer.close()
    onEnd?()
  }
  deinit { reader.readabilityHandler = nil }
}

extension MenuController {
  func loadSettings() -> Settings? {
    if Profile.fm.fileExists(atPath: Profile.file.path) {
      return try? Profile.load(Profile.file, Settings.self)
    }
    if let blob = defaults.data(forKey: "workspace") {
      return try? JSONDecoder().decode(Settings.self, from: blob)
    }
    return nil
  }

  @objc func configure() {
    guard !settingUp else { return }
    if let child = windowProcess, child.isRunning {
      publish(refresh: true, show: true)
      return
    }
    let input = Pipe()
    let output = Pipe()
    let process = Process()
    process.executableURL = Bundle.main.executableURL
    process.arguments = ["--control-window"]
    process.standardInput = input
    process.standardOutput = output
    process.standardError = FileHandle.nullDevice
    do { try process.run() } catch {
      _ = ask("无法打开控制窗口", "请重新安装完整的 ThreadKite 应用。")
      return
    }
    windowProcess = process
    let pipe = PanelPipe(reader: output.fileHandleForReading, writer: input.fileHandleForWriting)
    windowPipe = pipe
    pipe.onEvent = { [weak self, weak pipe] event in
      guard let self, self.windowPipe === pipe else { return }
      self.handlePanel(event)
    }
    pipe.onEnd = { [weak self, weak pipe] in
      guard let self, self.windowPipe === pipe else { return }
      self.windowProcess = nil
      self.windowPipe = nil
      self.lastStatus = nil
    }
    publish(refresh: true, show: true)
  }

  func publish(refresh: Bool = false, show: Bool = false) {
    guard let windowPipe else { return }
    let status = MenuStatus(
      enabled: enabled, ready: ready && agent?.isRunning == true, syncIssue: syncIssue,
      message: state, autoOpen: defaults.bool(forKey: "autoOpen"),
      sharedLaunch: sharedLaunch,
      login: (refresh ? nil : lastStatus?.login) ?? (SMAppService.mainApp.status == .enabled),
      launchMessage: launchStatus.rawValue, canStop: daemon?.isRunning == true && !guiRunning)
    guard refresh || show || status != lastStatus else { return }
    lastStatus = status
    windowPipe.send(.status(status, refresh: refresh, show: show))
  }

  private func handlePanel(_ event: PanelEvent) {
    switch event {
    case .pause: if config != nil { toggle() }
    case .desktop: if enabled { openDesktop() }
    case .sharedLaunch: toggleSharedLaunch()
    case .contact: contact()
    case .synced: showSynced()
    case .stopDaemon: stopDaemon()
    case .apply(let scope, let login, let autoOpen):
      if scope {
        guard let next = loadSettings(), next.valid else {
          _ = ask("设置未生效", "请检查项目目录和站点文件，原连接未改变。")
          return
        }
        if next != config { stopAgent() }
        config = next
        setEnabled(true)
        showPair = true
        requestOpen = !guiRunning
        checkDesktop = true
      }
      defaults.set(autoOpen, forKey: "autoOpen")
      setLogin(login)
      poll()
    default: return
    }
    publish(refresh: true)
  }
}

final class PanelSession: NSObject, NSApplicationDelegate {
  let owner = MenuController()
  func applicationDidFinishLaunching(_ notification: Notification) {
    // Accessory applications don't get a storyboard's standard Edit menu.
    let bar = NSMenu()
    let edit = NSMenu(title: "编辑")
    bar.addItem(withTitle: "编辑", action: nil, keyEquivalent: "").submenu = edit
    edit.addItem(withTitle: "剪切", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
    edit.addItem(withTitle: "复制", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
    edit.addItem(withTitle: "粘贴", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
    edit.addItem(withTitle: "全选", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
    edit.addItem(
      withTitle: "关闭窗口", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
    edit.addItem(withTitle: "搜索项目", action: #selector(findProjects), keyEquivalent: "f").target = self
    edit.addItem(withTitle: "通用设置", action: #selector(showSettings), keyEquivalent: ",").target = self
    NSApp.mainMenu = bar
    let pipe = PanelPipe(reader: .standardInput, writer: .standardOutput)
    owner.parentPipe = pipe
    pipe.onEnd = { NSApp.terminate(nil) }
    pipe.onEvent = { [weak self] event in self?.handle(event) }
  }
  @objc private func findProjects() { owner.panel?.findProjects() }
  @objc private func showSettings() { owner.panel?.showSettings() }
  private func handle(_ event: PanelEvent) {
    switch event {
    case .status(let status, let refresh, let show):
      let previous = owner.lastStatus
      owner.lastStatus = status
      owner.enabled = status.enabled
      owner.ready = status.ready
      owner.state = status.message
      owner.syncIssue = status.syncIssue
      if refresh {
        owner.config = owner.loadSettings()
        if previous?.autoOpen != status.autoOpen || previous?.login != status.login
          || (owner.panel?.dirty == false
            && (owner.panel?.initialLogin != status.login
              || owner.panel?.initialAuto != status.autoOpen))
        {
          owner.panel?.refreshStartup()
        }
        if let panel = owner.panel, !panel.loading {
          if !panel.dirty { panel.loadNetwork() }
          owner.discover(for: panel)
        }
      }
      if show { owner.presentPanel() }
      owner.panel?.refreshState()
    case .pair: owner.pair()
    case .close: NSApp.terminate(nil)
    default: break
    }
  }
  func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
    owner.presentPanel()
    return true
  }
  func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
  static func run() {
    let app = NSApplication.shared
    let delegate = PanelSession()
    app.setActivationPolicy(.accessory)
    app.delegate = delegate
    withExtendedLifetime(delegate) { app.run() }
  }
}
