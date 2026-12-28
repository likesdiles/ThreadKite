import Darwin
import Foundation

struct LocalProject: Codable, Equatable {
  let name: String
  let path: String

  // Foundation may abbreviate /private/tmp or /private/var on macOS. Use
  // the physical path here, as the Go agent does when authorizing roots.
  static func physical(_ path: String) -> String? {
    guard path.hasPrefix("/"), !path.utf8.contains(0), let result = realpath(path, nil) else {
      return nil
    }
    defer { free(result) }
    return String(validatingUTF8: result)
  }

  // Desktop metadata only suggests folders. Authorization always uses a
  // snapshot of the folders the owner actually confirmed.
  private struct Index: Decodable {
    struct Entry: Decodable { let rootPaths: [String]? }
    let local: [String: Entry]?
    let order: [String]?
    let legacy: [String]?
    enum CodingKeys: String, CodingKey {
      case local = "local-projects"
      case order = "project-order"
      case legacy = "electron-saved-workspace-roots"
    }
  }
  static func suggestions(from data: Data) -> [LocalProject]? {
    // Ignore unrelated desktop state (prompts, pane layout, history, etc.).
    guard let index = try? JSONDecoder().decode(Index.self, from: data),
      index.local != nil || index.legacy != nil
    else { return nil }
    let byID = index.local ?? [:]
    var ids = Set<String>()
    var paths = [String]()
    for id in (index.order ?? []) + byID.keys.sorted() where ids.insert(id).inserted {
      paths += byID[id]?.rootPaths ?? []
    }
    paths += index.legacy ?? []
    return folders(paths, canonicalOnly: true)
  }

  static func folders(_ paths: [String], canonicalOnly: Bool = false) -> [LocalProject] {
    var seen = Set<String>()
    var results = [LocalProject]()
    for path in paths where path.hasPrefix("/") && !seen.contains(path) {
      guard let folder = physical(path), !canonicalOnly || folder == path,
        folder != Profile.home, folder != NSHomeDirectory(), folder != "/",
        directoryExists(folder), seen.insert(folder).inserted
      else { continue }
      results.append(LocalProject(name: (folder as NSString).lastPathComponent, path: folder))
      if results.count == 256 { break }
    }
    return results
  }

  static func isDirectory(_ path: String) -> Bool {
    path.hasPrefix("/") && path != "/" && directoryExists(path) && physical(path) == path
  }
  private static func directoryExists(_ path: String) -> Bool {
    var dir: ObjCBool = false
    return FileManager.default.fileExists(atPath: path, isDirectory: &dir) && dir.boolValue
  }
}

enum Profile {
  enum Failure: Error { case invalid }
  static let fm = FileManager.default
  static let home =
    LocalProject.physical(ProcessInfo.processInfo.environment["HOME"] ?? NSHomeDirectory())
    ?? NSHomeDirectory()
  static let base = URL(fileURLWithPath: home).appendingPathComponent(
    "Library/Application Support/Threadline")
  static let menu = base.appendingPathComponent("Menu")
  static let file = menu.appendingPathComponent("settings.json")
  static func check(_ url: URL, directory: Bool = false) throws {
    let attrs = try fm.attributesOfItem(atPath: url.path)
    guard attrs[.type] as? FileAttributeType == (directory ? .typeDirectory : .typeRegular),
      (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
      (attrs[.posixPermissions] as? NSNumber)?.intValue == (directory ? 0o700 : 0o600)
    else { throw Failure.invalid }
  }
  static func load<T: Decodable>(_ url: URL, _ type: T.Type) throws -> T {
    try check(url)
    return try JSONDecoder().decode(T.self, from: Data(contentsOf: url))
  }
  static func save<T: Encodable>(_ value: T, to url: URL) throws {
    for dir in [base, menu] {
      try fm.createDirectory(
        at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
      try check(dir, directory: true)
    }
    try JSONEncoder().encode(value).write(to: url, options: .atomic)
    try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    try check(url)
  }
  static var projectIndex: URL {
    let path = ProcessInfo.processInfo.environment["CODEX_HOME"] ?? home + "/.codex"
    return URL(fileURLWithPath: path).appendingPathComponent(".codex-global-state.json")
  }
  static func discovered() -> [LocalProject]? {
    let file = projectIndex
    if !fm.fileExists(atPath: file.path) { return [] }
    guard let attrs = try? fm.attributesOfItem(atPath: file.path),
      attrs[.type] as? FileAttributeType == .typeRegular,
      (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
      let data = try? Data(contentsOf: file)
    else { return nil }
    return LocalProject.suggestions(from: data)
  }
}

// Only file metadata survives between checks. A desktop save can replace
// the entire file atomically, including with one of exactly the same size.
struct ProjectRevision: Equatable {
  struct Stamp: Equatable {
    let inode: UInt64
    let modified, changed: Int
    let size: Int64
    static func read(_ path: String) -> Stamp? {
      var s = stat()
      guard lstat(path, &s) == 0 else { return nil }
      func ns(_ t: timespec) -> Int { t.tv_sec &* 1_000_000_000 &+ t.tv_nsec }
      return Stamp(
        inode: s.st_ino, modified: ns(s.st_mtimespec), changed: ns(s.st_ctimespec), size: s.st_size)
    }
  }
  let index: Stamp?
  let fixed: Stamp?
  let synced: Stamp?
  init(_ cfg: Settings) {
    index = Stamp.read(Profile.projectIndex.path)
    fixed = cfg.manifest.flatMap(Stamp.read)
    synced = cfg.ownerManifest.flatMap(Stamp.read)
  }
}

struct Settings: Codable, Equatable {
  var root: String
  var config: String
  var preview: String
  var contact: String
  var manifest: String?
  var terminal: Bool?
  var dataFolder: String?
  var labels: String?
  var initial: String?
  var ownerManifest: String?
  var excluded: [String]?
  var synced: [LocalProject] {
    guard let ownerManifest else { return [] }
    return (try? Profile.load(URL(fileURLWithPath: ownerManifest), [LocalProject].self)) ?? []
  }
  func additions(_ suggestions: [LocalProject]) -> [LocalProject] {
    let fixed = projects
    let ignored = Set(fixed.map(\.path) + (excluded ?? []))
    return Array(
      suggestions.filter { !ignored.contains($0.path) }.prefix(max(0, 256 - fixed.count)))
  }
  func sync(_ discovered: [LocalProject]) throws {
    guard let path = ownerManifest else { return }
    let added = additions(discovered)
    if added != synced || !Profile.fm.fileExists(atPath: path) {
      try Profile.save(added, to: URL(fileURLWithPath: path))
    }
  }
  mutating func enableSync(known: [LocalProject]) {
    ownerManifest = Profile.menu.appendingPathComponent("owner-" + UUID().uuidString + ".json").path
    excluded = known.map(\.path)
  }
  var relay: Bool { !config.isEmpty }
  var projects: [LocalProject] {
    if let manifest {
      return (try? Profile.load(URL(fileURLWithPath: manifest), [LocalProject].self)) ?? []
    }
    return [LocalProject(name: URL(fileURLWithPath: root).lastPathComponent, path: root)]
  }
  var valid: Bool {
    if let dataFolder,
      dataFolder.range(of: "^[a-zA-Z0-9_-]{1,64}$", options: .regularExpression) == nil
    {
      return false
    }
    let list = projects
    guard list.first?.path == root, list.count <= 256, Set(list.map(\.path)).count == list.count,
      list.allSatisfy({
        LocalProject.isDirectory($0.path) && !$0.name.isEmpty && $0.name.utf8.count <= 512
      })
    else { return false }
    if relay {
      guard RelaySite(config) != nil, preview.isEmpty || RelaySite.domain(preview)
      else { return false }
    }
    return true
  }
  var selection: [String] {
    if let manifest { return ["-projects", manifest] }
    return ["-project", root]
  }
  func command(_ action: String) -> [String] {
    if action == "doctor" { return ["threadline", "-doctor", "-socket", "auto"] + selection }
    var args = relay ? ["agent.sh", "menu", config] : ["threadline", "-lan"]
    args += selection + ["-socket", "auto", "-control"]
    if let ownerManifest { args += ["-owner-projects", ownerManifest] }
    if terminal == true { args.append("-terminal") }
    if let dataFolder { args += ["-data", Profile.base.appendingPathComponent(dataFolder).path] }
    if relay && !preview.isEmpty {
      args += ["-preview-domain", preview]
      if let labels, !labels.isEmpty { args += ["-preview-labels", labels] }
    }
    switch action {
    case "pair": args += ["-invite-only", "-require-running"]
    case "owners": args.append("-list-owners")
    case "reset": args.append("-reset-devices")
    case "socket": args.append("-print-socket")
    default:
      args += ["-quiet", "-energy-policy", Profile.menu.appendingPathComponent("energy.json").path]
      if let initial, !initial.isEmpty { args += ["-initial-thread", initial] }
    }
    return args
  }
}

enum SharedStep: Equatable {
  case useExisting, start, restore, waitForDesktop, waitForServer
  static func next(ready: Bool, running: Bool, starting: Bool, previouslyConnected: Bool)
    -> SharedStep
  {
    if ready { return .useExisting }
    if starting { return .waitForServer }
    if previouslyConnected { return .restore }
    return running ? .waitForDesktop : .start
  }
}
