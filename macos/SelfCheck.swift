import AppKit
import ServiceManagement

enum SelfCheck {
  static func run() {
    let base = Bundle.main.resourceURL!
    let test = Settings(root: "/tmp", config: "", preview: "", contact: "")
    let ready = ["threadline", "native.sh", "agent.sh"].allSatisfy {
      FileManager.default.isExecutableFile(atPath: base.appendingPathComponent($0).path)
    }
    guard LoginItem.needsRegistration(.notFound), LoginItem.needsRegistration(.notRegistered),
      !LoginItem.needsRegistration(.enabled), !LoginItem.needsRegistration(.requiresApproval),
      let icon = menuIcon(in: base), icon.isTemplate,
      icon.representations.map(\.pixelsWide).sorted() == [18, 36],
      NSImage(contentsOf: base.appendingPathComponent("ThreadKite.icns")) != nil,
      ready, test.command("pair").contains("-require-running"),
      test.command("owners").contains("-list-owners"), !test.command("owners").contains("-invite-only"),
      qrImage("threadline-fixture") != nil
    else { exit(1) }
    do {
      let tmp = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
      try FileManager.default.createDirectory(at: tmp, withIntermediateDirectories: true)
      defer { try? FileManager.default.removeItem(at: tmp) }
      try checkSites(tmp)
      var roots = [String]()
      for name in ["Alpha", "项目 乙", "Other"] {
        let u = tmp.appendingPathComponent(name)
        try FileManager.default.createDirectory(at: u, withIntermediateDirectories: false)
        guard let path = LocalProject.physical(u.path) else { exit(1) }
        roots.append(path)
      }
      let snapshot: [String: Any] = [
        "unrelated": ["body": String(repeating: "0", count: 500000)],
        "project-order": ["b", "a"],
        "local-projects": [
          "a": ["rootPaths": [roots[0]]], "b": ["rootPaths": [roots[1], roots[1]]],
        ], "electron-saved-workspace-roots": [roots[0], "/", NSHomeDirectory()],
      ]
      guard
        let projects = LocalProject.suggestions(
          from: try JSONSerialization.data(withJSONObject: snapshot)),
        projects.map(\.path) == [roots[1], roots[0]],
        LocalProject.suggestions(from: Data(#"{"local-projects": {"a": {"rootPaths": 1}}}"#.utf8))
          == nil,
        LocalProject.suggestions(from: Data("{}".utf8)) == nil
      else { exit(1) }
      var cfg = Settings(root: roots[0], config: "", preview: "", contact: "")
      guard cfg.menuContact == nil else { exit(1) }
      cfg.contactOverride = true
      guard cfg.menuContact == "" else { exit(1) }
      cfg.enableSync(known: projects)
      guard cfg.additions(LocalProject.folders(roots)).map(\.path) == [roots[2]] else { exit(1) }
      cfg.manifest = tmp.appendingPathComponent("list.json").path
      var prior = cfg
      cfg.terminal = false
      cfg.inheritPairing(from: prior)
      guard !cfg.command("pair").contains("-menu-pairing-epoch") else { exit(1) }
      var epochs = Set<String>()
      for enabled in [true, false, true] {
        prior = cfg
        cfg.terminal = enabled
        cfg.inheritPairing(from: prior)
        guard let epoch = cfg.pairingEpoch, epoch.count == 32, epochs.insert(epoch).inserted else { exit(1) }
        prior = cfg
        cfg.contact = "owner@example.org"
        cfg.inheritPairing(from: prior)
        guard cfg.pairingEpoch == epoch, cfg.menuContact == "owner@example.org" else { exit(1) }
      }
      let actions = ["service", "pair", "reset", "socket", "owners", "devices", "revoke"].map { cfg.command($0) }
      guard
        cfg.command("service").contains("-host-channels"),
        actions.allSatisfy({
          $0.contains("-projects") && $0.contains("-owner-projects") && $0.contains("-lan")
            && $0.contains("-terminal") && !$0.contains("-project")
            && $0.contains("-menu-pairing-epoch") && $0.contains(cfg.pairingEpoch!)
        })
      else { exit(1) }
      cfg.config = tmp.appendingPathComponent("site.env").path
      cfg.preview = "view.example.com"
      guard cfg.command("pair").prefix(3) == ["agent.sh", "menu", cfg.config],
        cfg.command("service").contains("-preview-domain")
      else { exit(1) }
      guard
        SharedStep.next(ready: true, running: true, starting: false, previouslyConnected: false)
          == .useExisting,
        SharedStep.next(ready: false, running: true, starting: false, previouslyConnected: false)
          == .waitForDesktop,
        SharedStep.next(ready: false, running: false, starting: false, previouslyConnected: false)
          == .start,
        SharedStep.next(ready: false, running: true, starting: false, previouslyConnected: true)
          == .restore,
        SharedStep.next(ready: false, running: false, starting: true, previouslyConnected: true)
          == .waitForServer
      else { exit(1) }
    } catch { exit(1) }
    print(
      "Menu resources, offline QR, desktop lifecycle, project discovery, opt-in scope and launch arguments verified"
    )
  }

  static func checkSites(_ directory: URL) throws {
    let fm = FileManager.default
    try fm.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
    let url = directory.appendingPathComponent("desk.example.com.threadline")
    let legacy =
      "DESK_HOST=desk.example.com\nTHREADLINE_RELAY_KEY=" + String(repeating: "7", count: 64) + "\n"
    func write(_ contents: String, _ mode: Int = 0o600) throws {
      try Data(contents.utf8).write(to: url)
      try fm.setAttributes([.posixPermissions: mode], ofItemAtPath: url.path)
    }
    try write(legacy)
    guard let previous = RelaySite(url.path), previous.preview == nil,
      RelaySite.saved(in: directory).isEmpty
    else { throw Profile.Failure.invalid }
    let managed = legacy + "THREADLINE_MANAGED_SITE=1\n"
    let imports = directory.appendingPathComponent("ManagedSites")
    try write(managed, 0o644)
    guard let copy = RelaySite.imported(url.path, in: imports), copy.managed, copy.path != url.path,
      copy.preview == nil, RelaySite(copy.path) == copy else { throw Profile.Failure.invalid }
    try write(managed + "THREADLINE_PREVIEW_DOMAIN=view.example.com\n")
    guard RelaySite.imported(url.path, in: imports) == nil else { throw Profile.Failure.invalid }
    let current = legacy + "THREADLINE_PREVIEW_DOMAIN=view.example.com\n"
    try write(current)
    let sites = RelaySite.saved(in: directory)
    guard sites.count == 1, sites.first?.host == "desk.example.com",
      let preview = sites.first?.preview, preview == "view.example.com",
      let root = LocalProject.physical(directory.path)
    else { throw Profile.Failure.invalid }
    let cfg = Settings(root: root, config: url.path, preview: preview, contact: "")
    guard cfg.valid, cfg.command("service").contains(preview),
      !cfg.command("pair").joined().contains(String(repeating: "7", count: 64))
    else { throw Profile.Failure.invalid }
    try write(current, 0o644)
    guard !cfg.valid, RelaySite.saved(in: directory).isEmpty else { throw Profile.Failure.invalid }
    for invalid in [
      current + "DESK_HOST=second.example.com\n",
      current + "THREADLINE_PREVIEW_DOMAIN=other.example.com\n",
      current.replacingOccurrences(of: "view.example.com", with: "desk.example.com"),
      current.replacingOccurrences(of: "view.example.com", with: "https://view.example.com"),
      current.replacingOccurrences(of: "777", with: "ABC"),
    ] {
      try write(invalid)
      guard RelaySite(url.path) == nil else { throw Profile.Failure.invalid }
    }
    try write(current)
    let link = directory.appendingPathComponent("link")
    try fm.createSymbolicLink(at: link, withDestinationURL: url)
    guard RelaySite(link.path) == nil else { throw Profile.Failure.invalid }
  }
}
