import AppKit
import CoreImage
import ServiceManagement

enum LoginItem {
  // macOS may report .notFound before this installation has a login item.
  static func needsRegistration(_ status: SMAppService.Status) -> Bool {
    status == .notRegistered || status == .notFound
  }

  static func enable() throws {
    let service = SMAppService.mainApp
    if needsRegistration(service.status) { try service.register() }
  }
}

func menuIcon(in base: URL) -> NSImage? {
  let size = NSSize(width: 18, height: 18)
  let image = NSImage(size: size)
  for name in ["MenuTemplate1x.png", "MenuTemplate.png"] {
    guard let data = try? Data(contentsOf: base.appendingPathComponent(name)),
      let rep = NSBitmapImageRep(data: data)
    else { return nil }
    rep.size = size
    image.addRepresentation(rep)
  }
  image.isTemplate = true
  image.accessibilityDescription = "ThreadKite"
  return image
}

func qrImage(_ value: String) -> NSImage? {
  guard let filter = CIFilter(name: "CIQRCodeGenerator") else { return nil }
  filter.setValue(Data(value.utf8), forKey: "inputMessage")
  filter.setValue("M", forKey: "inputCorrectionLevel")
  guard let image = filter.outputImage?.transformed(by: CGAffineTransform(scaleX: 5, y: 5)),
    let cg = CIContext(options: [.useSoftwareRenderer: true, .cacheIntermediates: false])
      .createCGImage(image, from: image.extent)
  else { return nil }
  let size = CGFloat(cg.width + 40)
  return NSImage(size: NSSize(width: size, height: size), flipped: false) { rect in
    NSColor.white.setFill()
    rect.fill()
    NSGraphicsContext.current?.cgContext.draw(cg, in: rect.insetBy(dx: 20, dy: 20))
    return true
  }
}

final class MenuController: NSObject, NSApplicationDelegate, NSMenuDelegate {
  let defaults = UserDefaults.standard
  let base = Bundle.main.resourceURL!
  var config: Settings? {
    didSet {
      guard oldValue != config else { return }
      revision = nil
      syncDue = .distantPast
      syncIssue = false
      panel?.configurationChanged()
    }
  }
  var panel: ControlPanel?
  var windowProcess: Process?
  var windowPipe: PanelPipe?
  var parentPipe: PanelPipe?
  var lastStatus: MenuStatus?
  var agent: Process?
  var daemon: Process?
  var desktop: Process?
  var item: NSStatusItem!
  var timer: Timer?
  var state = "尚未选择项目"
  var enabled = false
  var probing = false
  var requestOpen = false
  var showPair = false
  var failures = 0
  var retryAt = Date.distantPast
  var settingUp = false
  var checkDesktop = false
  var waitingForQuit = false
  var connectedBefore = false
  var ready = false
  var epoch = 0
  var syncDue = Date.distantPast
  var revision: ProjectRevision?
  var revalidateAt = Date.distantPast
  var syncing = false
  var syncIssue = false
  var pairing = false
  var terminating = false
  let launchWorker = DispatchQueue(label: "org.threadline.shared-launch", qos: .utility)
  var launchRevision = 0
  var launchStatus = SharedLaunch.Status.off
  var guiRunning: Bool {
    !NSRunningApplication.runningApplications(withBundleIdentifier: "com.openai.codex").isEmpty
      || desktop?.isRunning == true
  }

  func applicationDidFinishLaunching(_ n: Notification) {
    item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    if let icon = menuIcon(in: base) {
      item.button?.image = icon
    } else {
      item.button?.title = "ThreadKite"
    }
    item.button?.toolTip = "ThreadKite · 手机接续 Codex"
    let menu = NSMenu()
    menu.delegate = self
    item.menu = menu
    defaults.register(defaults: ["enabled": true, "autoOpen": true])
    config = loadSettings()
    if config != nil {
      enabled = defaults.bool(forKey: "enabled")
      requestOpen = enabled && defaults.bool(forKey: "autoOpen") && !guiRunning
      state = enabled ? "准备连接…" : "手机入口已暂停"
    }
    if CommandLine.arguments.contains("--reuse-desktop") { requestOpen = false }
    if CommandLine.arguments.contains("--enable-shared-launch"), config != nil {
      defaults.set(true, forKey: SharedLaunch.preference)
    }
    if sharedLaunch { launchStatus = .waiting }
    if !enabled || !sharedLaunch { refreshLaunch() }
    if CommandLine.arguments.contains("--enable-login") && config != nil { registerLogin() }
    let notifications = NSWorkspace.shared.notificationCenter
    notifications.addObserver(
      self, selector: #selector(wake), name: NSWorkspace.didWakeNotification, object: nil)
    notifications.addObserver(
      self, selector: #selector(desktopExited(_:)),
      name: NSWorkspace.didTerminateApplicationNotification, object: nil)
    notifications.addObserver(
      self, selector: #selector(desktopStarted(_:)),
      name: NSWorkspace.didLaunchApplicationNotification, object: nil)
    if config == nil || CommandLine.arguments.contains("--show-window") { configure() }
    poll()
  }

  func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
    configure()
    return true
  }
  @objc private func wake() {
    revision = nil
    syncDue = .distantPast
    if enabled && sharedLaunch { refreshLaunch() }
    poll()
  }
  @objc private func desktopExited(_ event: Notification) {
    guard let app = event.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
      app.bundleIdentifier == "com.openai.codex" else { return }
    if enabled && sharedLaunch { refreshLaunch() }
    if waitingForQuit || (enabled && sharedLaunch) { poll() }
  }

  func menuNeedsUpdate(_ menu: NSMenu) {
    menu.removeAllItems()
    func add(_ name: String, _ action: Selector? = nil) {
      let entry = NSMenuItem(title: name, action: action, keyEquivalent: "")
      entry.target = self
      menu.addItem(entry)
    }
    add("打开 ThreadKite…", #selector(configure))
    add(syncIssue ? "项目同步异常，请检查配置" : state)
    if let cfg = config {
      add(
        "\(cfg.projects.count) 个固定项目"
          + (cfg.ownerManifest == nil ? "" : "  ·  \(cfg.synced.count) 个自动同步")
          + (cfg.relay ? "  ·  自托管" : "  ·  局域网"))
      menu.addItem(.separator())
      if enabled { add("一键启用 Codex 共享…", #selector(openDesktop)) }
      add("设置 Antigravity App…", #selector(configureGravity))
      add(launchOption, #selector(toggleSharedLaunch))
      if (enabled && sharedLaunch) || launchStatus == .cleanupFailed { add(launchStatus.rawValue) }
      energyMenu(menu)
      if ready && agent?.isRunning == true {
        add("配对手机…", #selector(pair))
        if !cfg.relay { add("显示局域网证书", #selector(certificate)) }
        add("撤销全部已配对设备…", #selector(reset))
      }
      add(enabled ? "暂停手机入口" : "恢复手机入口", #selector(toggle))
      add(defaults.bool(forKey: "autoOpen") ? "✓ 启动时打开共享桌面" : "启动时打开共享桌面", #selector(autoOpen))
      add("连接诊断…", #selector(diagnose))
      if cfg.ownerManifest != nil { add("查看自动同步的项目…", #selector(showSynced)) }
      add("设置通知联系人…", #selector(contact))
    }
    menu.addItem(.separator())
    let loginStatus = SMAppService.mainApp.status
    add(
      loginStatus == .enabled ? "关闭登录时启动" : loginStatus == .requiresApproval ? "允许登录启动…" : "登录时启动…",
      #selector(login))
    add("免服务器连接向导…", #selector(connectionGuide))
    add("查看接入说明", #selector(manual))
    if daemon?.isRunning == true && !guiRunning { add("停止本次启动的共享服务…", #selector(stopDaemon)) }
    add("退出 ThreadKite", #selector(quit))
  }

  @objc func showSynced() {
    if let parentPipe {
      parentPipe.send(.synced)
      return
    }
    guard let cfg = config else { return }
    let names = cfg.synced.map { $0.path }
    let view = NSScrollView(frame: NSRect(x: 0, y: 0, width: 395, height: 176))
    view.hasVerticalScroller = true
    let text = NSTextView(frame: view.bounds)
    text.isEditable = false
    text.isVerticallyResizable = true
    text.string = names.isEmpty ? "当前没有新增项目" : names.joined(separator: "\n")
    view.documentView = text
    if ask("仅机主设备可见", "自动同步 Codex 此后新增的本地项目。停止后，自动加入的目录会从手机移除，固定项目保持不变。", ["完成", "停用自动同步"], view)
      == 1
    {
      guard var next = config, let manifest = next.ownerManifest else { return }
      do {
        try Profile.save([LocalProject](), to: URL(fileURLWithPath: manifest))
        next.ownerManifest = nil
        next.excluded = nil
        try Profile.save(next, to: Profile.file)
        config = next
        publish(refresh: true)
        poll()
      } catch { _ = ask("未能停用", "请检查本机配置文件权限。") }
    }
  }
  @objc func contact() {
    if let parentPipe {
      parentPipe.send(.contact)
      return
    }
    guard var cfg = config,
      let email = field("系统通知联系人", "填写邮箱启用 Web Push，地址会提供给推送服务。留空使用站内提醒。保存后重启手机代理。", cfg.contact)
    else { return }
    guard
      email.isEmpty
        || email.range(of: "^[^\\s@:]+@[^\\s@]+\\.[^\\s@]+$", options: .regularExpression) != nil
    else {
      _ = ask("邮箱格式有误", "请检查邮箱地址。")
      return
    }
    cfg.contact = email
    guard cfg != config else { return }
    do {
      try Profile.save(cfg, to: Profile.file)
      config = cfg
      publish(refresh: true)
      stopAgent()
      poll()
    } catch { _ = ask("保存失败", "请检查本机配置目录。") }
  }

  func ask(_ title: String, _ detail: String, _ buttons: [String] = ["知道了"], _ view: NSView? = nil)
    -> Int
  {
    NSApp.activate(ignoringOtherApps: true)
    let alert = NSAlert()
    alert.messageText = title
    alert.informativeText = detail
    alert.accessoryView = view
    for b in buttons { alert.addButton(withTitle: b) }
    return alert.runModal().rawValue - NSApplication.ModalResponse.alertFirstButtonReturn.rawValue
  }
  func field(_ title: String, _ hint: String, _ value: String) -> String? {
    let box = NSTextField(frame: NSRect(x: 0, y: 0, width: 330, height: 26))
    box.stringValue = value
    guard ask(title, hint, ["继续", "取消"], box) == 0 else { return nil }
    return box.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
  }
  func pick(_ title: String, folder: Bool) -> String? {
    NSApp.activate(ignoringOtherApps: true)
    let panel = NSOpenPanel()
    panel.message = title
    panel.canChooseDirectories = folder
    panel.canChooseFiles = !folder
    panel.showsHiddenFiles = !folder
    panel.allowsMultipleSelection = false
    guard panel.runModal() == .OK, let u = panel.url else { return nil }
    return folder ? u.resolvingSymlinksInPath().path : u.path
  }

  func process(_ args: [String]) -> Process {
    let p = Process()
    p.executableURL = base.appendingPathComponent(args[0])
    p.arguments = Array(args.dropFirst())
    var env = ProcessInfo.processInfo.environment
    for key in ["THREADLINE_RELAY_KEY", "THREADLINE_CONTACT", "THREADLINE_WEBHOOK"] {
      env.removeValue(forKey: key)
    }
    let runtime = ["/Applications", NSHomeDirectory() + "/Applications"].flatMap { dir in
      ["ChatGPT", "Codex"].flatMap { name in
        let base = dir + "/" + name + ".app/Contents/Resources"
        return [base + "/codex-cli/CodexCLI.app/Contents/MacOS", base]
      }
    }.filter { FileManager.default.isExecutableFile(atPath: $0 + "/codex") }
    env["PATH"] =
      (runtime + ["/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"])
      .joined(separator: ":")
    if args[0] != "native.sh", let email = config?.contact, !email.isEmpty {
      env["THREADLINE_CONTACT"] = email
    }
    p.environment = env
    p.currentDirectoryURL = URL(fileURLWithPath: Profile.home)
    p.standardInput = FileHandle.nullDevice
    p.standardOutput = FileHandle.nullDevice
    p.standardError = FileHandle.nullDevice
    return p
  }
  func spawn(_ args: [String]) -> Process? {
    let p = process(args)
    p.terminationHandler = { [weak self] finished in
      DispatchQueue.main.async { [weak self] in
        guard let self, !self.terminating else { return }
        if self.desktop === finished {
          self.desktop = nil
          if self.waitingForQuit { self.poll() }
        } else if self.agent === finished || self.daemon === finished {
          self.poll()
        }
      }
    }
    do {
      try p.run()
      return p
    } catch {
      state = "无法启动本机程序"
      return nil
    }
  }
  // Short commands only. Enrollment strings never go to the system log.
  func read(_ args: [String], _ completion: @escaping (Bool, String) -> Void) {
    let p = process(args)
    let pipe = Pipe()
    p.standardOutput = pipe
    if args[0] == "native.sh" { p.standardError = pipe }
    DispatchQueue.global().async {
      var text = ""
      do {
        try p.run()
        text = String(decoding: pipe.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        p.waitUntilExit()
      } catch {
        DispatchQueue.main.async { completion(false, "启动失败") }
        return
      }
      let ok = p.terminationStatus == 0
      let result = text.trimmingCharacters(in: .whitespacesAndNewlines)
      DispatchQueue.main.async { completion(ok, result) }
    }
  }
  func setEnabled(_ value: Bool) {
    epoch += 1
    enabled = value
    defaults.set(value, forKey: "enabled")
    failures = 0
    retryAt = .distantPast
    syncDue = .distantPast
    requestOpen = false
    waitingForQuit = false
    checkDesktop = false
    if value && !ready { state = "准备连接…" }
    if !value {
      showPair = false
      stopAgent()
      state = "手机入口已暂停"
    }
    if !value || ready { refreshLaunch() }
  }
  func stopAgent() {
    epoch += 1
    ready = false
    if agent?.isRunning == true { agent?.terminate() }
    agent = nil
  }
  @objc func toggle() {
    if let parentPipe {
      parentPipe.send(.pause)
      return
    }
    setEnabled(!enabled)
    poll()
  }
  func retry(_ reason: String) {
    failures = min(failures + 1, 6)
    let seconds = min(60, 1 << failures)
    state = reason + " · \(seconds) 秒后重试"
    retryAt = Date().addingTimeInterval(Double(seconds))
  }

  // Never force-quit a desktop. A normal quit requires a separate, explicit
  // button press. Once the owner quits, the menu starts the shared instance.
  func offerReopen() {
    checkDesktop = false
    settingUp = true
    defer { settingUp = false }
    let choice = ask(
      "在共享模式打开 Codex？", "请先保存工作并等待运行中任务结束。独立窗口中的任务无法直接迁移。可以自行退出，ThreadKite 会等待并自动重开。",
      ["等待我退出", "已保存，正常退出并重开", "取消"])
    guard choice == 0 || choice == 1 else {
      requestOpen = false
      state = "等待手动开启共享"
      return
    }
    waitingForQuit = true
    requestOpen = true
    state = "等待 Codex 退出"
    if choice == 1 {
      let instances = NSRunningApplication.runningApplications(
        withBundleIdentifier: "com.openai.codex")
      if instances.count == 1 { _ = instances[0].terminate() }
    }
  }

  func poll() {
    guard parentPipe == nil else { return }
    defer { planWake() }
    guard enabled, let cfg = config, !settingUp, !probing, !terminating else { return }
    if cfg.ownerManifest != nil && Date() >= syncDue { refreshProjects(cfg) }
    guard Date() >= retryAt else { return }
    if waitingForQuit {
      if guiRunning { return }
      waitingForQuit = false
    }
    if let child = daemon, !child.isRunning {
      daemon = nil
      if agent != nil { stopAgent() }
      retry("共享服务已退出")
      return
    }
    if let current = agent {
      if !current.isRunning {
        ready = false
        agent = nil
        retry("手机代理已断开")
        return
      }
      if !ready {
        probing = true
        read(cfg.command("socket")) { [weak self] ok, _ in
          guard let self = self else { return }
          self.probing = false
          guard self.agent === current, current.isRunning else {
            self.poll()
            return
          }
          guard ok else {
            self.planWake()
            return
          }
          self.ready = true
          self.failures = 0
          self.state = self.daemon?.isRunning == true ? "共享服务已连接" : "已连接现有共享服务"
          self.poll()
        }
        return
      }
      if !requestOpen {
        if showPair {
          showPair = false
          pair()
        }
        return
      }
    }
    guard cfg.valid else {
      retry("项目或站点配置无效，请检查设置")
      return
    }
    let token = epoch
    probing = true
    read(["native.sh", "url"]) { [weak self] ok, info in
      guard let self = self else { return }
      self.probing = false
      defer { self.planWake() }
      guard self.epoch == token, self.enabled, self.config == cfg, !self.settingUp,
        !self.terminating
      else { return }
      let step = SharedStep.next(
        ready: ok, running: self.guiRunning, starting: self.daemon?.isRunning == true,
        previouslyConnected: self.connectedBefore || self.sharedLaunch)
      if self.sharedLaunch { self.launchChecked(ok, output: info) }
      switch step {
      case .waitForDesktop:
        self.state = "请在菜单中启用共享"
        if self.checkDesktop || self.requestOpen {
          self.offerReopen()
        } else {
          self.retryAt = Date().addingTimeInterval(10)
        }
      case .waitForServer:
        self.state = "正在等待共享服务…"
      case .start, .restore:
        if info.contains("未找到支持") || info.contains("CODEX_HOME") || info.contains("独立 CLI") {
          self.retry("Codex 不兼容，请查看连接诊断")
          return
        }
        self.daemon = self.spawn(["native.sh", step == .restore ? "recover" : "serve"])
        if self.daemon == nil { self.retry("共享服务未能启动") } else { self.state = "正在启动共享服务…" }
      case .useExisting:
        self.connectedBefore = true
        self.checkDesktop = false
        if self.requestOpen && !self.guiRunning {
          self.desktop = self.spawn(["native.sh", "open"])
        }
        self.requestOpen = false
        if self.agent?.isRunning != true {
          self.agent = self.spawn(cfg.command("service"))
          self.ready = false
          if self.agent == nil { self.retry("手机代理未能启动") } else { self.state = "正在连接项目" }
        } else {
          self.state = "共享服务已连接"
        }
      }
    }
  }
  @objc func autoOpen() {
    defaults.set(!defaults.bool(forKey: "autoOpen"), forKey: "autoOpen")
    publish(refresh: true)
  }
  @objc func openDesktop() {
    if let parentPipe {
      parentPipe.send(.desktop)
      return
    }
    retryAt = .distantPast
    if guiRunning { offerReopen() } else { requestOpen = true }
    poll()
  }

  @objc func pair() {
    if let windowPipe, ready {
      publish()
      windowPipe.send(.pair)
      return
    }
    let current = agent
    guard let cfg = config, ready, !pairing, parentPipe != nil || current?.isRunning == true else {
      return
    }
    pairing = true
    read(cfg.command("pair")) { [weak self] ok, text in
      guard let self else { return }
      defer { self.pairing = false }
      guard self.config == cfg, self.ready, self.agent === current,
        self.parentPipe != nil || current?.isRunning == true
      else { return }
      guard ok,
        let address = text.components(separatedBy: "\n").first(where: {
          $0.hasPrefix("https://") && $0.contains("/#")
        }), let qr = qrImage(address)
      else {
        _ = self.ask("入口尚未就绪", "请确认网络、授权目录和站点凭据，稍后再试。")
        return
      }
      let image = NSImageView(frame: NSRect(origin: .zero, size: qr.size))
      image.image = qr
      let hint = cfg.relay ? "请用手机浏览器打开自己的站点。" : "连接同一 Wi-Fi。首次使用请先点「显示证书」，在手机上安装并信任后再扫码。"
      let actions = cfg.relay ? ["完成", "复制邀请"] : ["完成", "显示证书", "复制邀请"]
      let choice = self.ask("扫码配对手机", hint + "\n五分钟内仅可使用一次。请勿转发。", actions, image)
      if !cfg.relay && choice == 1 {
        self.showCertificate(resumePairing: true)
      } else if choice == actions.count - 1 {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(address, forType: .string)
      }
    }
  }
  @objc func certificate() { showCertificate(resumePairing: false) }
  func showCertificate(resumePairing: Bool) {
    guard let cfg = config, !cfg.relay, ready else { return }
    read(["threadline", "-lan-certificate"]) { ok, text in
      let lines = text.components(separatedBy: "\n")
      if ok, lines.count == 2, lines[0].hasSuffix("/Threadline-LAN.cer") {
        let url = URL(fileURLWithPath: lines[0])
        NSWorkspace.shared.activateFileViewerSelecting([url])
        let buttons = resumePairing ? ["已信任，重新扫码", "稍后"] : ["完成"]
        let choice = self.ask(
          "请只传输选中的 .cer 文件", "在手机上核对 SHA-256 指纹后信任证书。不要传输私钥。\n" + lines[1], buttons)
        if resumePairing && choice == 0 && self.config == cfg { self.pair() }
      } else {
        _ = self.ask("证书暂不可用", "请检查网络或重新开启手机入口。")
      }
    }
  }
  @objc func reset() {
    guard let cfg = config, ask("撤销全部设备？", "包含未使用的邀请，已配对手机将需要重新扫码。", ["取消", "撤销全部"]) == 1 else {
      return
    }
    read(cfg.command("reset")) { ok, _ in _ = self.ask(ok ? "已撤销" : "撤销未确认", "请核对设备状态。") }
  }
  @objc func diagnose() {
    guard let cfg = config else { return }
    read(cfg.command("doctor")) { ok, text in
      let status = cfg.ownerManifest == nil ? "自动同步未开启" : "新增项目仅对机主开放"
      _ = self.ask(
        ok ? (text.contains("独立窗口占用") ? "部分会话仅可查看" : "共享服务可用") : "请检查连接",
        text + "\n\(cfg.projects.count) 个固定项目 · \(status)\n\(self.launchStatus.rawValue)\n任务期间防止自动睡眠 · \(EnergyPolicy.current.title)\n已打开的独立窗口需要在任务结束后完全退出并重开。")
    }
  }
  @objc func login() {
    defer { publish(refresh: true) }
    do {
      let login = SMAppService.mainApp
      if login.status == .enabled {
        try login.unregister()
      } else if login.status == .requiresApproval {
        SMAppService.openSystemSettingsLoginItems()
      } else {
        registerLogin()
      }
    } catch { _ = ask("无法设置登录启动", "请先把应用安装到「应用程序」并在系统设置中允许登录项。") }
  }
  @objc func manual() { NSWorkspace.shared.open(base.appendingPathComponent("native.md")) }
  @objc func stopDaemon() {
    guard !guiRunning, let p = daemon, p.isRunning,
      ask("停止共享服务？", "其他正在使用它的客户端也会断开。请确认所有任务已经结束。", ["取消", "确认已结束并停止"]) == 1, !guiRunning
    else { return }
    setEnabled(false)
    p.terminate()
    daemon = nil
  }
  @objc func quit() { NSApp.terminate(nil) }
  func applicationWillTerminate(_ n: Notification) {
    terminating = true
    windowPipe?.send(.close)
    timer?.invalidate()
    NSWorkspace.shared.notificationCenter.removeObserver(self)
    stopAgent()
    launchWorker.sync { _ = SharedLaunch(defaults: defaults).reconcile(publish: false) }
  }
}

#if !MENU_QA
  @main
  struct ThreadKite {
    static func main() {
      let args = CommandLine.arguments
      if args.contains("--control-window") {
        PanelSession.run()
        return
      }
      if args.contains("--self-check") {
        SelfCheck.run()
        return
      }
      if args.contains("--diagnose-menu") {
        guard let cfg = try? Profile.load(Profile.file, Settings.self), cfg.valid else {
          print("No valid menu profile")
          exit(1)
        }
        let enableLogin = args.contains("--enable-login")
        if args.contains("--verify-shared-launch") {
          guard UserDefaults.standard.bool(forKey: SharedLaunch.preference),
            SharedLaunch.launchctl(["getenv", SharedLaunch.key]) == SharedLaunch.address
          else { print("Automatic desktop launch is not active"); exit(1) }
          print("Automatic desktop launch address verified")
        }
        if enableLogin {
          do { try LoginItem.enable() } catch {
            let failure = error as NSError
            print("Login registration failed (\(failure.domain) \(failure.code))")
            exit(1)
          }
        }
        let login = SMAppService.mainApp.status
        print(
          "Fixed projects \(cfg.projects.count), synced \(cfg.synced.count), automatic \(cfg.ownerManifest != nil), terminal \(cfg.terminal == true), relay \(cfg.relay), login \(login == .enabled ? "enabled" : login == .requiresApproval ? "requires approval" : "inactive")"
        )
        if args.contains("--verify-scope") {
          let controller = MenuController()
          controller.config = cfg
          let read = controller.process(cfg.command("socket"))
          do {
            try read.run()
            read.waitUntilExit()
          } catch { exit(1) }
          guard read.terminationStatus == 0 else {
            print("No matching active device scope")
            exit(1)
          }
          print("Current pairing scope confirmed")
        }
        if enableLogin && login != .enabled { exit(1) }
        return
      }
      let app = NSApplication.shared
      let delegate = MenuController()
      app.setActivationPolicy(.accessory)
      app.delegate = delegate
      withExtendedLifetime(delegate) { app.run() }
    }
  }
#endif
