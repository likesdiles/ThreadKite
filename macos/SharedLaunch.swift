import AppKit

// Only publish the canonical, doctor-verified local socket. An existing value
// (including an identical one) belongs to its original owner.
struct SharedLaunch {
  static let key = "CODEX_APP_SERVER_WS_URL"
  static let preference = "sharedLaunch"
  static let marker = "publishedSharedSocket"
  static let home = Profile.home + "/.codex"
  static let address = "ws+unix://localhost\(home)/app-server-control/app-server-control.sock:/rpc"
  enum Status: String {
    case off = "自动连接已关闭"
    case waiting = "等待共享服务"
    case ready = "下次启动 Codex 将自动连接"
    case conflict = "保留已有 Codex 启动配置"
    case failed = "自动连接设置失败，请检查连接诊断"
    case cleanupFailed = "启动地址未能撤销，请检查连接诊断"
  }

  // Invoked only on the resident menu's serial worker. Never pass an arbitrary
  // URL, project metadata or credentials to launchd.
  static func launchctl(_ args: [String]) -> String? {
    let process = Process()
    process.executableURL = URL(fileURLWithPath: "/bin/launchctl")
    process.arguments = args
    process.standardInput = FileHandle.nullDevice
    process.standardError = FileHandle.nullDevice
    let pipe = Pipe()
    process.standardOutput = pipe
    do { try process.run() } catch { return nil }
    let result = pipe.fileHandleForReading.readDataToEndOfFile()
    process.waitUntilExit()
    guard process.terminationStatus == 0, let value = String(data: result, encoding: .utf8)
    else { return nil }
    return value.hasSuffix("\n") ? String(value.dropLast()) : value
  }

  let defaults: UserDefaults
  var run: ([String]) -> String? = SharedLaunch.launchctl
  var inherited = ProcessInfo.processInfo.environment

  func reconcile(publish: Bool) -> Status {
    let owned = defaults.string(forKey: Self.marker) == Self.address
    if !publish && !owned { return .off }
    func read(_ key: String) -> String? { run(["getenv", key]) }
    guard let current = read(Self.key) else { return publish ? .failed : .cleanupFailed }
    if owned && current != Self.address { defaults.removeObject(forKey: Self.marker) }
    func release(_ status: Status) -> Status {
      if owned && current == Self.address {
        guard let value = read(Self.key) else { return .cleanupFailed }
        guard value == Self.address else {
          defaults.removeObject(forKey: Self.marker)
          return status
        }
        guard run(["unsetenv", Self.key]) != nil, let after = read(Self.key),
          after != Self.address else { return .cleanupFailed }
        defaults.removeObject(forKey: Self.marker)
      }
      return status
    }
    if !publish { return release(.off) }
    guard current == "" || current == Self.address else { return .conflict }
    for (key, accepted) in [
      ("CODEX_HOME", Self.home), ("CODEX_APP_SERVER_FORCE_CLI", ""),
      ("CODEX_ELECTRON_USER_DATA_PATH", "")
    ] {
      guard let value = read(key) else { return .failed }
      if ![value, inherited[key] ?? ""].allSatisfy({ $0.isEmpty || $0 == accepted }) {
        return release(.conflict)
      }
    }
    if let url = inherited[Self.key], !url.isEmpty, url != Self.address { return release(.conflict) }
    if current == Self.address { return .ready }
    guard read(Self.key) == "" else { return .conflict }
    guard run(["setenv", Self.key, Self.address]) != nil else { return .failed }
    defaults.set(Self.address, forKey: Self.marker)
    guard read(Self.key) == Self.address else { return .failed }
    return .ready
  }
}

extension MenuController {
  var sharedLaunch: Bool {
    if parentPipe != nil { return lastStatus?.sharedLaunch ?? false }
    return defaults.bool(forKey: SharedLaunch.preference)
  }

  var launchOption: String {
    sharedLaunch ? "✓ 重开 Codex 时自动连接" : "重开 Codex 时自动连接…"
  }

  @objc func toggleSharedLaunch() {
    if let parentPipe { parentPipe.send(.sharedLaunch); return }
    if !sharedLaunch && ask(
      "重开 Codex 时自动连接？",
      "在本次 Mac 登录期间为新启动的应用设置 CODEX_APP_SERVER_WS_URL。它只包含本机共享地址，其他应用也会继承。已有自定义配置会保留。关闭此选项、暂停或正常退出 ThreadKite 时撤销。当前窗口和任务不受影响。",
      ["开启自动连接", "取消"]) != 0 { return }
    defaults.set(!sharedLaunch, forKey: SharedLaunch.preference)
    refreshLaunch()
    publish()
    retryAt = .distantPast
    poll()
  }

  // Refresh only at lifecycle transitions, never from the steady-state timer.
  func refreshLaunch(retries: Int = 2) {
    guard parentPipe == nil, !terminating else { return }
    launchRevision += 1
    let revision = launchRevision
    if !sharedLaunch || !enabled || config == nil {
      applyLaunch(false, revision: revision)
    } else {
      launchStatus = .waiting
      read(["native.sh", "url"]) { [weak self] ok, output in
        guard let self, !self.terminating, self.launchRevision == revision else { return }
        // A wake or login change can briefly delay the handshake. Don't
        // drop a working launch address in the middle of an app restart.
        if !ok && retries > 0 && self.agent?.isRunning == true {
          DispatchQueue.main.asyncAfter(deadline: .now() + 2) { [weak self] in
            guard let self, self.launchRevision == revision else { return }
            self.refreshLaunch(retries: retries - 1)
          }
          return
        }
        self.launchChecked(ok, output: output)
      }
    }
  }

  func launchChecked(_ ok: Bool, output: String) {
    launchRevision += 1
    let canonical = output.split(separator: "\n").last == Substring(SharedLaunch.address)
    applyLaunch(ok && canonical, revision: launchRevision, conflict: ok && !canonical)
  }

  private func applyLaunch(_ install: Bool, revision: Int, conflict: Bool = false) {
    let route = SharedLaunch(defaults: defaults)
    launchWorker.async { [weak self] in
      let status = route.reconcile(publish: install)
      DispatchQueue.main.async { [weak self] in
        guard let self, !self.terminating, self.launchRevision == revision else { return }
        if status == .off && self.sharedLaunch && self.enabled {
          self.launchStatus = conflict ? .conflict : .waiting
        } else {
          self.launchStatus = status
        }
        self.publish()
      }
    }
  }

  @objc func desktopStarted(_ event: Notification) {
    guard sharedLaunch, enabled,
      let app = event.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
      app.bundleIdentifier == "com.openai.codex" else { return }
    refreshLaunch()
    poll()
  }
}
