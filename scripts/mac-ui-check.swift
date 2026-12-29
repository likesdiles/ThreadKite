import AppKit
import SQLite3

// Built separately from the shipping binary. Never open a real profile or start Codex.
@main
struct PanelCheck {
  static func drain(_ seconds: Double = 0.06) {
    RunLoop.main.run(until: Date().addingTimeInterval(seconds))
  }

  static func snapshot(_ p: ControlPanel, _ name: String) throws {
    guard let dir = ProcessInfo.processInfo.environment["UI_IMAGES"] else { return }
    let v = p.window.contentView!
    v.layoutSubtreeIfNeeded()
    v.displayIfNeeded()
    let bitmap = v.bitmapImageRepForCachingDisplay(in: v.bounds)!
    v.effectiveAppearance.performAsCurrentDrawingAppearance {
      v.cacheDisplay(in: v.bounds, to: bitmap)
    }
    try bitmap.representation(using: .png, properties: [:])!.write(
      to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".png"))
  }

  static func memory(_ phase: String) {
    var stats = rusage_info_v2()
    let result = withUnsafeMutablePointer(to: &stats) { ptr in
      ptr.withMemoryRebound(to: rusage_info_t?.self, capacity: 1) {
        proc_pid_rusage(getpid(), RUSAGE_INFO_V2, $0)
      }
    }
    precondition(result == 0)
    print(phase, "footprint", stats.ri_phys_footprint, "rss", stats.ri_resident_size)
  }

  static func checkMessages() {
    let input = Pipe()
    let output = Pipe()
    let menu = PanelPipe(reader: output.fileHandleForReading, writer: input.fileHandleForWriting)
    let panel = PanelPipe(reader: input.fileHandleForReading, writer: output.fileHandleForWriting)
    var received = [String]()
    menu.onEvent = { event in
      if case .apply(true, false, true) = event { received.append("apply") }
    }
    panel.onEvent = { event in
      switch event {
      case .status(let s, _, _) where s.ready: received.append("ready")
      case .pair: received.append("pair")
      default: break
      }
    }
    let m = MenuController()
    let child = Process()
    child.executableURL = URL(fileURLWithPath: "/bin/sleep")
    child.arguments = ["20"]
    try! child.run()
    defer { if child.isRunning { child.terminate() } }
    m.windowPipe = menu
    m.agent = child
    m.ready = true
    m.pair()
    drain(0.15)
    precondition(received == ["ready", "pair"])
    panel.send(.apply(scope: true, login: false, autoOpen: true))
    drain(0.15)
    precondition(received == ["ready", "pair", "apply"])
    panel.finish()
    drain()
  }

  static func checkSharedLaunch() {
    let suite = "org.threadline.fixture." + UUID().uuidString
    let store = UserDefaults(suiteName: suite)!
    defer { store.removePersistentDomain(forName: suite) }
    var values = [String: String]()
    var writes = 0
    let key = SharedLaunch.key, expected = SharedLaunch.address
    var route = SharedLaunch(defaults: store, run: { args in
      switch args[0] {
      case "getenv": return values[args[1]] ?? ""
      case "setenv":
        precondition(args == ["setenv", key, expected])
        writes += 1
        values[key] = expected
      case "unsetenv":
        precondition(args == ["unsetenv", key])
        writes += 1
        values[key] = nil
      default: preconditionFailure()
      }
      return ""
    }, inherited: [:])
    precondition(route.reconcile(publish: false) == .off && writes == 0)
    values[key] = "user-configured"
    precondition(route.reconcile(publish: true) == .conflict && writes == 0)
    values[key] = expected
    precondition(route.reconcile(publish: true) == .ready)
    precondition(route.reconcile(publish: false) == .off && values[key] == expected && writes == 0)
    values[key] = nil
    for flag in ["CODEX_HOME", "CODEX_APP_SERVER_FORCE_CLI", "CODEX_ELECTRON_USER_DATA_PATH"] {
      values[flag] = "custom"
      precondition(route.reconcile(publish: true) == .conflict && writes == 0)
      values[flag] = nil
    }
    precondition(route.reconcile(publish: true) == .ready && values[key] == expected)
    precondition(route.reconcile(publish: true) == .ready && writes == 1)
    values[key] = "new-user-address"
    precondition(route.reconcile(publish: false) == .off && values[key] == "new-user-address")
    values[key] = nil
    precondition(route.reconcile(publish: true) == .ready && writes == 2)
    let restart = SharedLaunch(defaults: store, run: route.run, inherited: [key: expected])
    precondition(restart.reconcile(publish: false) == .off && values[key] == nil && writes == 3)
    route.run = { _ in nil }
    precondition(route.reconcile(publish: true) == .failed)
    print("Verified launch environment ownership, conflict, pause and restart cleanup.")
  }

  static func checkDiscovery(_ folders: [LocalProject], _ cfg: Settings) throws {
    let index = Profile.projectIndex, file = Profile.projectDatabase
    let legacy = ["electron-saved-workspace-roots": [folders[0].path]]
    try JSONSerialization.data(withJSONObject: legacy).write(to: index)
    defer {
      try? FileManager.default.removeItem(at: index)
      try? FileManager.default.removeItem(at: file)
      try? FileManager.default.removeItem(at: Profile.globalDatabase)
    }
    var db: OpaquePointer?
    precondition(sqlite3_open(file.path, &db) == SQLITE_OK)
    defer { sqlite3_close(db) }
    func execute(_ sql: String) {
      precondition(sqlite3_exec(db, sql, nil, nil, nil) == SQLITE_OK)
    }
    execute("PRAGMA journal_mode=WAL")
    execute("CREATE TABLE threads(id TEXT)")
    precondition(Profile.discovered() == [folders[0]])
    let root = (folders[0].path as NSString).deletingLastPathComponent
      .replacingOccurrences(of: "'", with: "''")
    let now = Int64(Date().timeIntervalSince1970 * 1000) + 1000
    execute("ATTACH DATABASE '\(Profile.globalDatabase.path.replacingOccurrences(of: "'", with: "''"))' AS globals")
    execute("PRAGMA globals.journal_mode=WAL")
    execute("CREATE TABLE globals.settings(scope TEXT,key TEXT,value TEXT,PRIMARY KEY(scope,key))")
    let oldRevision = ProjectRevision(cfg)
    execute("""
      INSERT INTO globals.settings VALUES
      ('global','local-projects','{"old":{"rootPaths":["\(root)/Atlas Studio"],"createdAt":1},"new":{"rootPaths":["\(root)/Design System"],"createdAt":\(now)}}'),
      ('global','project-order','["new","old"]'),('other','local-projects','broken')
      """)
    precondition(ProjectRevision(cfg) != oldRevision)
    precondition(Profile.discovered() == [folders[3], folders[1]])
    precondition(Profile.discovered(for: cfg) == [folders[3]])
    execute("UPDATE globals.settings SET value='{}' WHERE scope='global' AND key='local-projects'")
    precondition(Profile.discovered() == [])
    execute("UPDATE globals.settings SET value='broken' WHERE scope='global' AND key='local-projects'")
    precondition(Profile.discovered() == nil)
    let before = ProjectRevision(cfg)
    execute("""
      CREATE TABLE projects(id INTEGER,position INTEGER,created_at_ms INTEGER);
      CREATE TABLE project_roots(project_id INTEGER,position INTEGER,path TEXT);
      INSERT INTO projects VALUES (1,1,1),(2,0,\(now));
      INSERT INTO project_roots VALUES (1,0,'\(root)/Atlas Studio'),
        (2,1,'\(root)/Design System'),(2,0,'\(root)/星图 · 数据看板'),
        (2,2,'\(root)/Design System'),(2,3,'/'),(2,4,'\(root)/../Projects');
      """)
    precondition(before != ProjectRevision(cfg))
    precondition(Profile.discovered() == [folders[2], folders[3], folders[1]])
    var sample = cfg
    sample.excluded = []
    precondition(Profile.discovered(for: sample) == [folders[2], folders[3]])
    try sample.sync(Profile.discovered(for: sample)!)
    precondition(sample.synced == [folders[3]])
    execute("DELETE FROM project_roots")
    precondition(Profile.discovered(for: sample) == [])
    execute("DROP TABLE projects")
    precondition(Profile.discovered(for: sample) == nil)
    try sample.sync([])
    print("Verified legacy and SQLite discovery, WAL changes, opt-in date and removal.")
  }

  static func main() throws {
    setbuf(stdout, nil)
    let env = ProcessInfo.processInfo.environment
    guard let home = env["HOME"], home.contains("/.local/panel-test."), Profile.home == home,
      env["CODEX_HOME"] == home + "/.codex"
    else { exit(2) }
    let app = NSApplication.shared
    app.setActivationPolicy(.prohibited)
    if CommandLine.arguments.contains("--control-window") {
      let session = PanelSession()
      app.delegate = session
      DispatchQueue.main.asyncAfter(deadline: .now() + 1) {
        guard let p = session.owner.panel, !p.loading, session.owner.ready,
          p.selection.selected.count == 3, p.network.indexOfSelectedItem == 1,
          p.gravity.isEnabled, p.gravity.action == #selector(MenuController.configureGravity)
        else { exit(12) }
        // The child's user-interface process should never supervise services.
        session.owner.poll()
        guard session.owner.agent == nil, session.owner.daemon == nil,
          session.owner.timer == nil
        else { exit(13) }
        try! "ok".write(toFile: home + "/opened", atomically: true, encoding: .utf8)
        p.window.performClose(nil)
      }
      withExtendedLifetime(session) { app.run() }
      return
    }
    app.finishLaunching()
    let sample = #"{"Configured":true,"Online":false,"Rules":[{"Device":"1234567890abcdef","Root":"/work/sample","Mode":"review","Sessions":2}]}"#
    let gravity = try JSONDecoder().decode(GravityStatus.self, from: Data(sample.utf8))
    precondition(gravity.label.contains("未连接") && gravity.Rules.first?.title.contains("review") == true)
    checkMessages()
    checkSharedLaunch()
    let owner = MenuController()
    precondition(EnergyPolicy.current == .off)
    owner.chooseEnergy(.ac)
    precondition(EnergyPolicy.current == .ac)
    owner.chooseEnergy(.off)
    precondition(EnergyPolicy.current == .off)
    print("Verified idle sleep choices and private policy file.")
    let names = ["ThreadKite", "Atlas Studio", "星图 · 数据看板", "Design System", "Documentation"]
    let projects = try (0..<256).map { i -> LocalProject in
      let name = i < names.count ? names[i] : "workspace-\(i)"
      let url = URL(fileURLWithPath: home).appendingPathComponent("Projects/\(name)")
      try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
      return LocalProject(name: name, path: url.path)
    }
    let checks = URL(fileURLWithPath: home).appendingPathComponent("TestSites")
    try FileManager.default.createDirectory(at: checks, withIntermediateDirectories: false)
    try SelfCheck.checkSites(checks)
    print("Verified private site import from a browser download.")
    let site = Profile.base.appendingPathComponent("Sites/desk.example.com.threadline")
    try FileManager.default.createDirectory(
      at: site.deletingLastPathComponent(), withIntermediateDirectories: true,
      attributes: [.posixPermissions: 0o700])
    let content =
      "DESK_HOST=desk.example.com\nTHREADLINE_RELAY_KEY=" + String(repeating: "0", count: 64)
      + "\nTHREADLINE_PREVIEW_DOMAIN=view.example.com\n"
    try content.write(to: site, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: site.path)
    let path = Profile.menu.appendingPathComponent("projects.json")
    try Profile.save(Array(projects.prefix(3)), to: path)
    var cfg = Settings(
      root: projects[0].path, config: site.path, preview: "view.example.com",
      contact: "", manifest: path.path, terminal: false)
    cfg.enableSync(known: projects)
    try cfg.sync(projects)
    try checkDiscovery(projects, cfg)
    precondition(cfg.valid)
    let before = ProjectRevision(cfg)
    try Profile.save(Array(projects.prefix(3)), to: path)
    precondition(before != ProjectRevision(cfg))
    let child = Process()
    child.executableURL = URL(fileURLWithPath: "/bin/sleep")
    child.arguments = ["90"]
    try child.run()
    defer { if child.isRunning { child.terminate() } }
    owner.config = cfg
    owner.agent = child
    owner.ready = true
    owner.enabled = true
    owner.state = "已连接现有共享服务"
    let quick = NSMenu()
    owner.menuNeedsUpdate(quick)
    precondition(quick.items.compactMap(\.action) == [
      #selector(MenuController.configure), #selector(MenuController.pair),
      #selector(MenuController.toggle), #selector(MenuController.openDesktop),
      #selector(MenuController.diagnose), #selector(MenuController.quit)])
    owner.enabled = false
    owner.menuNeedsUpdate(quick)
    precondition(quick.item(withTitle: "恢复手机入口") != nil && quick.item(withTitle: "配对手机…") == nil)
    owner.enabled = true
    owner.syncDue = Date().addingTimeInterval(12)
    owner.planWake()
    precondition(owner.timer?.isValid == true && owner.timer?.timeInterval == 0)
    var fixed = cfg
    fixed.ownerManifest = nil
    owner.config = fixed
    owner.planWake()
    precondition(owner.timer == nil)
    owner.config = cfg
    owner.enabled = false
    owner.planWake()
    precondition(owner.timer == nil)
    owner.enabled = true
    memory("cold")
    try Profile.save(cfg, to: Profile.file)
    for n in 1...3 {
      owner.configure()
      guard let ui = owner.windowProcess else { exit(10) }
      owner.configure()
      precondition(owner.windowProcess === ui)
      let start = Date()
      while (owner.windowProcess != nil || ui.isRunning) && Date().timeIntervalSince(start) < 6 {
        drain()
      }
      guard owner.windowProcess == nil, owner.windowPipe == nil, !ui.isRunning,
        ui.terminationStatus == 0,
        FileManager.default.fileExists(atPath: home + "/opened"), child.isRunning
      else {
        print(
          "window lifecycle failed", n, owner.windowProcess != nil,
          ui.isRunning ? -1 : ui.terminationStatus)
        exit(11)
      }
      try FileManager.default.removeItem(atPath: home + "/opened")
      memory("resident-after-window-\(n)")
    }
    print("Verified isolated control process exits without restarting the agent.")
    for n in 0..<22 {
      weak var closed: ControlPanel?
      weak var list: NSTableView?
      try autoreleasepool {
        let p = ControlPanel(owner: owner)
        closed = p
        list = p.table
        owner.panel = p
        p.updateKnown(projects)
        p.window.appearance = NSAppearance(named: n == 21 ? .darkAqua : .aqua)
        p.window.setFrameOrigin(NSPoint(x: -5000, y: -5000))
        p.window.orderBack(nil)
        p.window.display()
        drain()
        precondition(p.table.numberOfRows == 256 && !p.dirty && !p.save.isEnabled)
        precondition(p.table.rowView(atRow: 0, makeIfNecessary: false) != nil)
        precondition(p.table.rowView(atRow: 200, makeIfNecessary: false) == nil)
        if n == 0 {
          let row = p.table.view(atColumn: 0, row: 0, makeIfNecessary: true)!
          let check = row.subviews.compactMap { $0 as? NSButton }.first!
          check.performClick(nil)
          precondition(p.selection.selected.count == 2 && p.dirty)
          p.selectAllVisible()
          precondition(p.selection.selected.count == 256)
          p.selection = ProjectSelection(fixed: p.previous)
          p.updateKnown(projects)
        }
        if n >= 20 { try snapshot(p, n == 20 ? "light" : "dark") }
        if n == 20 {
          p.filter.selectedSegment = 1
          p.filterProjects()
          precondition(p.table.numberOfRows == 3)
          p.synced = [projects[5].path]
          p.filter.selectedSegment = 2
          p.filterProjects()
          precondition(p.selection.visible == [projects[5]] && p.all.isHidden && !p.manageSync.isHidden)
          p.selection.selected.insert(projects[5].path)
          p.refreshList()
          precondition(p.notice.stringValue.contains("协作者") && p.manageSync.isEnabled == false)
          p.selection.selected.remove(projects[5].path)
          p.filter.selectedSegment = 0
          p.filterProjects()
          p.search.stringValue = "workspace-25"
          p.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
          p.selectAllVisible()
          for page in ControlPanel.Page.allCases.dropFirst() {
            p.show(page)
            if page == .devices || page == .antigravity {
              let view = page == .devices ? p.pairedList : p.grantList
              let until = Date().addingTimeInterval(5)
              while view.documentView == nil && Date() < until { drain() }
              let labels = view.documentView?.subviews.compactMap { ($0 as? NSTextField)?.stringValue } ?? []
              precondition(labels.contains(page == .devices ? "Pixel 9" : "跟随 Codex · 3 个项目 · 2 个可新建"))
            }
            drain()
            precondition(p.currentPage == page && p.selection.selected.count == 10 && p.dirty)
            print("Verified page", page.title)
            try snapshot(p, "page-\(page.rawValue)")
          }
          p.findProjects()
          precondition(p.search.stringValue == "workspace-25" && p.table.numberOfRows == 7)
          p.selectAllVisible()
          // AppKit can constrain a window to the runner's visible screen. Check
          // that the list and footer follow the actual change in content size.
          let canvas = p.window.contentView!
          let scroll = p.table.enclosingScrollView!
          let initial = canvas.bounds.size
          let listSize = scroll.bounds.size
          let saveOrigin = p.save.frame.origin
          for size in [NSSize(width: 960, height: 680), NSSize(width: 1080, height: 760)] {
            p.window.setContentSize(size)
            drain()
            let dx = canvas.bounds.width - initial.width
            let dy = canvas.bounds.height - initial.height
            print("Panel resize", canvas.bounds.size, scroll.bounds.size, p.save.frame.origin)
            precondition(dx > 0 && dy > 0)
            precondition(abs(scroll.bounds.width - listSize.width - dx) <= 1)
            precondition(abs(scroll.bounds.height - listSize.height - dy) <= 1)
            precondition(abs(p.save.frame.minX - saveOrigin.x - dx) <= 1)
            precondition(abs(p.save.frame.minY - saveOrigin.y - dy) <= 1)
          }
          try snapshot(p, "expanded")
        }
        if n == 2 { memory("visible") }
        p.search.stringValue = "workspace-25"
        p.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        precondition(p.table.numberOfRows == 7)
        if n == 0 { p.all.performClick(nil) } else { p.selectAllVisible() }
        precondition(p.selection.selected.count == 10 && p.dirty && p.save.isEnabled)
        p.selectAllVisible()
        precondition(!p.dirty && p.selection.picked == p.previous)
        p.search.stringValue = ""
        p.controlTextDidChange(Notification(name: NSControl.textDidChangeNotification))
        p.table.scrollRowToVisible(255)
        p.window.display()
        p.window.close()
        precondition(owner.panel == nil)
      }
      drain()
      precondition(closed == nil, "Closed panel retained")
      if list != nil { drain(0.3) }
      precondition(list == nil)
      if n == 0 || n == 2 || n == 19 || n == 21 { memory("closed-\(n+1)") }
    }
    owner.ready = false
    owner.agent = nil
    owner.enabled = false
    owner.config = nil
    try FileManager.default.removeItem(at: Profile.file)
    let first = ControlPanel(owner: owner)
    owner.panel = first
    first.updateKnown([])
    precondition(!first.save.isEnabled && first.network.indexOfSelectedItem == 0)
    first.updateKnown(Array(projects.prefix(5)))
    first.window.setFrameOrigin(NSPoint(x: -5000, y: -5000))
    first.window.orderBack(nil)
    first.window.display()
    drain()
    try snapshot(first, "setup")
    first.selectAllVisible()
    precondition(first.save.isEnabled && first.selection.selected.count == 5)
    let fromUI = Pipe()
    let toUI = Pipe()
    let mockMenu = PanelPipe(reader: fromUI.fileHandleForReading, writer: toUI.fileHandleForWriting)
    owner.parentPipe = PanelPipe(
      reader: toUI.fileHandleForReading, writer: fromUI.fileHandleForWriting)
    var requests = [Bool]()
    mockMenu.onEvent = { event in
      if case .apply(let scope, _, _) = event { requests.append(scope) }
    }
    precondition(first.importButton.title == "导入站点")
    let managed = checks.appendingPathComponent("friend.threadline")
    try Data(("DESK_HOST=friend.example.org\nTHREADLINE_RELAY_KEY=" + String(repeating: "b", count: 64) + "\nTHREADLINE_MANAGED_SITE=1\n").utf8).write(to: managed)
    first.stageSite(managed.path)
    guard let draft = first.stagedSite, first.network.titleOfSelectedItem?.contains("friend.example.org") == true,
      owner.config == nil else { exit(15) }
    first.stageSite("/missing/not-a-site")
    precondition(first.stagedSite == draft)
    first.ports.stringValue = "5173"
    first.edit()
    precondition(!first.save.isEnabled)
    first.ports.stringValue = ""
    first.edit()
    precondition(first.sites.first?.host == "desk.example.com")
    first.network.selectItem(at: first.firstSite)
    precondition(first.projectless.state == .off)
    first.projectless.performClick(nil)
    first.applySettings()
    let until = Date().addingTimeInterval(5)
    while requests.isEmpty && Date() < until { drain() }
    guard let saved = owner.loadSettings(), saved.valid, saved.projects.count == 5,
      saved.relay, saved.preview == "view.example.com", saved.terminal == false,
      saved.ownerManifest == nil, saved.projectless == true, saved.command("start").contains("-projectless"), requests == [true]
    else {
      print("Panel save failed", first.notice.stringValue)
      exit(14)
    }
    precondition(!FileManager.default.fileExists(atPath: draft.path))
    precondition(Settings.validPorts("1024,5173,65535") && !Settings.validPorts("80") && !Settings.validPorts("8080,"))
    let revision = ProjectRevision.Stamp.read(Profile.file.path)
    first.auto.performClick(nil)
    first.applySettings()
    drain(0.15)
    precondition(
      requests == [true, false] && revision == ProjectRevision.Stamp.read(Profile.file.path))
    owner.parentPipe?.finish()
    owner.parentPipe = nil
    first.window.close()
    print("Verified 256 folders, selection, 22 releases, launch defaults and idle scheduling.")
  }
}
