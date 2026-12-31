import Darwin
import Foundation
import SQLite3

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
    struct Entry: Decodable {
      let rootPaths: [String]?
      let createdAt: Int64?
    }
    let local: [String: Entry]?
    let order: [String]?
    let legacy: [String]?
    enum CodingKeys: String, CodingKey {
      case local = "local-projects"
      case order = "project-order"
      case legacy = "electron-saved-workspace-roots"
    }
  }
  static func suggestions(from data: Data, sync: Settings? = nil, global: Bool = false) -> [LocalProject]? {
    // Ignore unrelated desktop state (prompts, pane layout, history, etc.).
    guard let index = try? JSONDecoder().decode(Index.self, from: data),
      index.local != nil || index.legacy != nil
    else { return nil }
    let byID = index.local ?? [:]
    var ids = Set<String>()
    var paths = [String]()
    let existing = Set(sync?.synced.map(\.path) ?? [])
    let since = sync?.syncStart.map { Int64($0.timeIntervalSince1970 * 1000) }
    for id in (index.order ?? []) + byID.keys.sorted() where ids.insert(id).inserted {
      guard let entry = byID[id] else { continue }
      for path in entry.rootPaths ?? [] {
        if let since, (entry.createdAt ?? 0) <= since, !existing.contains(path) { continue }
        paths.append(path)
      }
    }
    if !global || index.local == nil { paths += index.legacy ?? [] }
    guard paths.count <= 1024 else { return nil }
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
  static var projectDatabase: URL {
    projectIndex.deletingLastPathComponent().appendingPathComponent("state_5.sqlite")
  }

  static var globalDatabase: URL {
    projectIndex.deletingLastPathComponent().appendingPathComponent(".codex-global-state.sqlite")
  }

  // Newer desktops keep updating project_roots after the JSON index stops
  // changing. Only a missing project schema permits legacy discovery. Never
  // resurrect an old list on a locked, invalid or intentionally empty index.
  private static func indexedProjects(in file: URL, for cfg: Settings?) throws -> [LocalProject]? {
    if !fm.fileExists(atPath: file.path) { return nil }
    let attrs = try fm.attributesOfItem(atPath: file.path)
    guard attrs[.type] as? FileAttributeType == .typeRegular,
      (attrs[.ownerAccountID] as? NSNumber)?.uint32Value == getuid()
    else { throw Failure.invalid }
    var db: OpaquePointer?
    defer { sqlite3_close(db) }
    guard sqlite3_open_v2(file.path, &db, SQLITE_OPEN_READONLY | SQLITE_OPEN_NOFOLLOW, nil) == SQLITE_OK
    else { throw Failure.invalid }
    sqlite3_busy_timeout(db, 100)
    func prepare(_ sql: String) throws -> OpaquePointer {
      var statement: OpaquePointer?
      guard sqlite3_prepare_v2(db, sql, -1, &statement, nil) == SQLITE_OK, let statement
      else { throw Failure.invalid }
      return statement
    }
    if file == globalDatabase {
      let table = try prepare("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='settings'")
      defer { sqlite3_finalize(table) }
      guard sqlite3_step(table) == SQLITE_ROW else { throw Failure.invalid }
      if sqlite3_column_int(table, 0) == 0 { return nil }
      let query = try prepare("""
        SELECT key, value FROM settings
        WHERE scope='global' AND key IN ('local-projects','project-order','electron-saved-workspace-roots')
        """)
      defer { sqlite3_finalize(query) }
      var fields = [String: Any]()
      while true {
        switch sqlite3_step(query) {
        case SQLITE_DONE:
          guard fields["local-projects"] != nil || fields["electron-saved-workspace-roots"] != nil else { return nil }
          let raw = try JSONSerialization.data(withJSONObject: fields)
          guard let items = LocalProject.suggestions(from: raw, sync: cfg, global: true)
          else { throw Failure.invalid }
          return items
        case SQLITE_ROW:
          guard let name = sqlite3_column_text(query, 0), sqlite3_column_type(query, 1) == SQLITE_TEXT,
            sqlite3_column_bytes(query, 1) <= 32 << 20,
            let bytes = sqlite3_column_text(query, 1)
          else { throw Failure.invalid }
          let data = Data(bytes: bytes, count: Int(sqlite3_column_bytes(query, 1)))
          fields[String(cString: name)] = try JSONSerialization.jsonObject(with: data)
        default: throw Failure.invalid
        }
      }
    }
    let schema = try prepare(
      "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('projects','project_roots')")
    defer { sqlite3_finalize(schema) }
    guard sqlite3_step(schema) == SQLITE_ROW else { throw Failure.invalid }
    if sqlite3_column_int(schema, 0) == 0 { return nil }
    guard sqlite3_column_int(schema, 0) == 2 else { throw Failure.invalid }
    let query = try prepare("""
      SELECT r.path, p.created_at_ms FROM projects p JOIN project_roots r ON r.project_id=p.id
      ORDER BY p.position,p.id,r.position LIMIT 1025
      """)
    defer { sqlite3_finalize(query) }
    let since = cfg?.syncStart
    let existing = Set(cfg?.synced.map(\.path) ?? [])
    var paths = [String]()
    for _ in 0...1024 {
      switch sqlite3_step(query) {
      case SQLITE_DONE: return LocalProject.folders(paths, canonicalOnly: true)
      case SQLITE_ROW:
        guard sqlite3_column_type(query, 0) == SQLITE_TEXT,
          sqlite3_column_type(query, 1) == SQLITE_INTEGER,
          let bytes = sqlite3_column_text(query, 0),
          let path = String(bytes: UnsafeBufferPointer(start: bytes, count: Int(sqlite3_column_bytes(query, 0))),
            encoding: .utf8), !path.utf8.contains(0)
        else { throw Failure.invalid }
        if let since, !existing.contains(path),
          sqlite3_column_int64(query, 1) <= Int64(since.timeIntervalSince1970 * 1000)
        { continue }
        paths.append(path)
      default: throw Failure.invalid
      }
    }
    throw Failure.invalid
  }
  static func discovered(for cfg: Settings? = nil) -> [LocalProject]? {
    do {
      for file in [projectDatabase, globalDatabase] {
        if let projects = try indexedProjects(in: file, for: cfg) { return projects }
      }
    } catch { return nil }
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
  let database, wal, global, globalWal: Stamp?
  let fixed: Stamp?
  let synced: Stamp?
  init(_ cfg: Settings) {
    index = Stamp.read(Profile.projectIndex.path)
    database = Stamp.read(Profile.projectDatabase.path)
    wal = Stamp.read(Profile.projectDatabase.path + "-wal")
    global = Stamp.read(Profile.globalDatabase.path)
    globalWal = Stamp.read(Profile.globalDatabase.path + "-wal")
    fixed = cfg.manifest.flatMap(Stamp.read)
    synced = cfg.ownerManifest.flatMap(Stamp.read)
  }
}

struct Settings: Codable, Equatable {
  var root: String
  var config: String
  var preview: String
  var ports: String?
  var contact: String
  // nil preserves the contact in a legacy site file until the user chooses.
  var contactOverride: Bool?
  var manifest: String?
  var terminal: Bool?
  var pairingEpoch: String?
  var projectless: Bool?
  var dataFolder: String?
  var labels: String?
  var initial: String?
  var ownerManifest: String?
  var excluded: [String]?
  var syncStartedAt: Date?
  // Keep legacy pairings on ordinary saves. Returning to a previous terminal
  // setting must not reactivate its old devices or unused invitations.
  mutating func inheritPairing(from previous: Settings?) {
    pairingEpoch = previous?.pairingEpoch
    if (previous?.terminal == true) != (terminal == true) {
      pairingEpoch = UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
    }
  }
  // Older profiles did not record an opt-in date. A project missing from
  // the legacy baseline is not necessarily new to this user.
  var syncStart: Date? {
    guard ownerManifest != nil else { return nil }
    if let syncStartedAt { return syncStartedAt }
    let attrs = try? Profile.fm.attributesOfItem(atPath: Profile.file.path)
    return attrs?[.creationDate] as? Date ?? .distantFuture
  }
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
    syncStartedAt = Date()
    ownerManifest = Profile.menu.appendingPathComponent("owner-" + UUID().uuidString + ".json").path
    excluded = known.map(\.path)
  }
  static func validPorts(_ value: String) -> Bool {
    value.isEmpty || value.split(separator: ",", omittingEmptySubsequences: false).allSatisfy {
      guard $0.allSatisfy({ $0.isASCII && $0.isNumber }), let port = Int($0) else { return false }
      return (1024...65535).contains(port)
    }
  }
  var relay: Bool { !config.isEmpty }
  var menuContact: String? { contactOverride == true || !contact.isEmpty ? contact : nil }
  var projects: [LocalProject] {
    if let manifest {
      return (try? Profile.load(URL(fileURLWithPath: manifest), [LocalProject].self)) ?? []
    }
    return [LocalProject(name: URL(fileURLWithPath: root).lastPathComponent, path: root)]
  }
  var valid: Bool {
    if let pairingEpoch, pairingEpoch.utf8.count != 32 || !pairingEpoch.allSatisfy(\.isHexDigit) {
      return false
    }
    if let dataFolder,
      dataFolder.range(of: "^[a-zA-Z0-9_-]{1,64}$", options: .regularExpression) == nil
    {
      return false
    }
    if let ports, !ports.isEmpty, manifest != nil || !Settings.validPorts(ports) { return false }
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
    if projectless == true { args.append("-projectless") }
    if terminal == true { args.append("-terminal") }
    if let pairingEpoch { args += ["-menu-pairing-epoch", pairingEpoch] }
    if let ports, !ports.isEmpty { args += ["-ports", ports] }
    if let dataFolder { args += ["-data", Profile.base.appendingPathComponent(dataFolder).path] }
    if relay && !preview.isEmpty {
      args += ["-preview-domain", preview]
      if let labels, !labels.isEmpty { args += ["-preview-labels", labels] }
    }
    switch action {
    case "pair": args += ["-invite-only", "-require-running"]
    case "revoke": args.append("-revoke-device")
    case "devices": args.append("-list-devices")
    case "owners": args.append("-list-owners")
    case "reset": args.append("-reset-devices")
    case "socket": args.append("-print-socket")
    default:
      args += ["-quiet", "-host-channels", "-energy-policy", Profile.menu.appendingPathComponent("energy.json").path]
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
