import Foundation

// Only host names and a path enter the UI. The key stays in the owner-only
// file read by agent.sh, never in preferences, arguments or diagnostics.
struct RelaySite: Equatable {
  let path: String
  let host: String
  let preview: String?
  let managed: Bool

  static func domain(_ value: String) -> Bool {
    value.utf8.count <= 253
      && value.range(
        of: #"^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$"#,
        options: .regularExpression) != nil
  }

  init?(_ path: String) {
    let url = URL(fileURLWithPath: path)
    guard path.hasPrefix("/"), (try? Profile.check(url)) != nil,
      let size = try? Profile.fm.attributesOfItem(atPath: path)[.size] as? NSNumber,
      size.intValue <= 65536, let text = try? String(contentsOf: url, encoding: .utf8)
    else { return nil }
    let lines = text.split(separator: "\n")
    func values(_ name: String) -> [String] {
      lines.filter { $0.hasPrefix(name + "=") }.map { String($0.dropFirst(name.count + 1)) }
    }
    let hosts = values("DESK_HOST")
    let keys = values("THREADLINE_RELAY_KEY")
    let previews = values("THREADLINE_PREVIEW_DOMAIN")
    let modes = values("THREADLINE_MANAGED_SITE")
    guard modes.isEmpty || (modes == ["1"] && previews.isEmpty),
      hosts.count == 1, Self.domain(hosts[0]), keys.count == 1,
      keys[0].range(of: "^[0-9a-f]{64}$", options: .regularExpression) != nil,
      previews.count <= 1
    else { return nil }
    if let suffix = previews.first {
      guard Self.domain(suffix), suffix.utf8.count <= 220, hosts[0] != suffix,
        !hosts[0].hasSuffix("." + suffix), !suffix.hasSuffix("." + hosts[0])
      else { return nil }
    }
    self.path = path
    host = hosts[0]
    preview = previews.first
    managed = !modes.isEmpty
  }

  // A browser download may not be 0600. Read only a regular, owner-selected
  // file and store a validated private copy outside Downloads for agent.sh.
  static func imported(_ path: String, in directory: URL = Profile.base.appendingPathComponent("ManagedSites")) -> RelaySite? {
    if let site = RelaySite(path), !site.managed { return site }
    guard path.hasPrefix("/"), path.hasSuffix(".threadline") else { return nil }
    let fd = open(path, O_RDONLY | O_NOFOLLOW | O_NONBLOCK)
    guard fd >= 0 else { return nil }
    let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
    defer { try? handle.close() }
    var st = stat()
    guard fstat(fd, &st) == 0, (st.st_mode & S_IFMT) == S_IFREG, st.st_uid == getuid(),
      st.st_size > 0, st.st_size <= 65536,
      let data = try? handle.read(upToCount: 65537), data.count == st.st_size,
      let text = String(data: data, encoding: .utf8)
    else { return nil }
    let lines = text.split(separator: "\n")
    guard lines.count == 3, lines.contains("THREADLINE_MANAGED_SITE=1") else { return nil }
    let url = directory.appendingPathComponent(UUID().uuidString + ".threadline")
    do {
      try Profile.fm.createDirectory(
        at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
      try Profile.check(directory, directory: true)
      try data.write(to: url, options: .withoutOverwriting)
    } catch { return nil }
    do {
      try Profile.fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
      guard let site = RelaySite(url.path), site.managed else { throw Profile.Failure.invalid }
      return site
    } catch {
      try? Profile.fm.removeItem(at: url)
      return nil
    }
  }

  static func saved(in directory: URL = Profile.base.appendingPathComponent("Sites")) -> [RelaySite]
  {
    guard (try? Profile.check(directory, directory: true)) != nil,
      let urls = try? Profile.fm.contentsOfDirectory(
        at: directory, includingPropertiesForKeys: nil, options: .skipsHiddenFiles)
    else { return [] }
    return urls.compactMap { url -> RelaySite? in
      guard url.pathExtension == "threadline", let site = RelaySite(url.path),
        site.host + ".threadline" == url.lastPathComponent, site.preview != nil
      else { return nil }
      return site
    }.sorted { $0.host < $1.host }
  }
}
