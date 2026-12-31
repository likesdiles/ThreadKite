import AppKit
import ServiceManagement

extension MenuController {
  func presentPanel() {
    guard !settingUp else { return }
    if panel == nil {
      let view = ControlPanel(owner: self)
      panel = view
      discover(for: view)
    }
    if NSApp.activationPolicy() == .prohibited {
      panel?.window.setFrameOrigin(NSPoint(x: -5000, y: -5000))
      panel?.window.orderBack(nil)
      return
    }
    NSApp.activate(ignoringOtherApps: true)
    panel?.window.makeKeyAndOrderFront(nil)
  }

  func discover(for view: ControlPanel) {
    DispatchQueue.global(qos: .userInitiated).async { [weak view] in
      let known = Profile.discovered()
      DispatchQueue.main.async { [weak view] in view?.updateKnown(known) }
    }
  }

  func setLogin(_ enabled: Bool) {
    if enabled { registerLogin() } else if SMAppService.mainApp.status == .enabled { login() }
  }

  func registerLogin() {
    let login = SMAppService.mainApp
    guard login.status != .enabled else { return }
    do {
      try LoginItem.enable()
      if login.status == .requiresApproval {
        if ask("登录启动需要系统批准", "在「系统设置 → 通用 → 登录项与扩展」中允许 ThreadKite。", ["打开设置", "稍后"]) == 0 {
          SMAppService.openSystemSettingsLoginItems()
        }
      }
    } catch { _ = ask("未开启登录启动", "请把 ThreadKite 安装在「应用程序」中，再通过「通用设置」开启登录启动。") }
  }
}

extension ControlPanel {
  func discardStagedSite() {
    if let stagedSite, stagedSite.managed, stagedSite.path != owner.config?.config {
      try? Profile.fm.removeItem(atPath: stagedSite.path)
    }
    stagedSite = nil
  }

  @objc func importSite() {
    guard !saving, let path = owner.pick("选择 .threadline 或 .env 站点文件", folder: false) else { return }
    stageSite(path)
  }

  func stageSite(_ path: String) {
    guard let site = RelaySite.imported(path) else {
      report("请选择自己的 .threadline 文件。旧版站点文件需设置为权限 600。")
      return
    }
    if stagedSite != nil {
      network.removeItem(at: firstSite + sites.count)
    }
    discardStagedSite()
    stagedSite = site
    network.insertItem(withTitle: "跨网访问 · " + site.host + "（待保存）", at: firstSite + sites.count)
    network.selectItem(at: firstSite + sites.count)
    network.toolTip = site.host
    edit()
  }

  func loadNetwork() {
    discardStagedSite()
    ports.stringValue = owner.config?.ports ?? ""
    network.toolTip = nil
    network.removeAllItems()
    activeSite = nil
    activeHost = "局域网 · 同一 Wi-Fi"
    network.addItem(withTitle: "局域网 · 同一 Wi-Fi 下使用")
    if let old = owner.config, old.relay {
      activeSite = RelaySite(old.config)?.host
      activeHost = activeSite ?? "请检查原站点文件"
      network.addItem(withTitle: "跨网访问 · \(activeHost)（当前）")
      network.selectItem(at: 1)
    }
    originalChoice = network.indexOfSelectedItem
    firstSite = network.numberOfItems
    sites = RelaySite.saved().filter { $0.path != owner.config?.config }
    for site in sites { network.addItem(withTitle: "跨网访问 · " + site.host) }

  }

  var scopeChanged: Bool {
    guard let cfg = owner.config else { return !selection.selected.isEmpty }
    return selection.picked != previous || (terminal.state == .on) != (cfg.terminal == true)
      || (sync.state == .on) != (cfg.ownerManifest != nil)
      || (projectless.state == .on) != (cfg.projectless == true)
      || ports.stringValue != (cfg.ports ?? "")
      || network.indexOfSelectedItem != originalChoice
  }
  var dirty: Bool {
    scopeChanged || (auto.state == .on) != initialAuto || (login.state == .on) != initialLogin
      || (owner.config == nil
        && (terminal.state == .on || sync.state == .on || projectless.state == .on || network.indexOfSelectedItem != 0))
  }

  func report(_ message: String) {
    notice.textColor = .systemRed
    notice.stringValue = message
    notice.toolTip = message
  }

  @objc func edit() {
    let first = owner.config == nil
    let n = selection.selected.count
    save.title = saving ? "检查中…" : first ? "一键启用并配对" : "保存更改"
    save.isEnabled = !saving && !loading && dirty && n > 0 && n <= 256
    importButton.isEnabled = !saving
    ports.isEnabled = !saving
    manageSync.isEnabled = !dirty && !saving && !loading
    notice.textColor = .secondaryLabelColor
    if loading {
      notice.stringValue = "正在读取本机 Codex 项目…"
    } else if !Settings.validPorts(ports.stringValue) {
      report("预览端口应为 1024 至 65535 的数字，多个端口用英文逗号分隔。")
      save.isEnabled = false
    } else if !ports.stringValue.isEmpty && (n > 1 || sync.state == .on || (selection.picked == previous && owner.config?.manifest != nil)) {
      report("多项目或自动同步模式请留空预览端口。")
      save.isEnabled = false
    } else if n > 256 {
      report("最多可选择 256 个固定项目。")
    } else if terminal.state == .on && owner.config?.terminal != true {
      notice.textColor = .systemOrange
      notice.stringValue = "终端可访问当前 Mac 账户下的其他目录。"
    } else if n == 0 {
      notice.stringValue = "请至少选择一个允许手机访问的项目。"
    } else if first && sites.isEmpty && network.indexOfSelectedItem == 0 {
      notice.stringValue = "同一 Wi-Fi 可直接使用。可到「连接与网络」查看向导。"
    } else if !synced.isDisjoint(with: selection.selected) {
      notice.textColor = .systemOrange
      notice.stringValue = "已将仅机主项目勾选为固定共享，保存后协作者也能访问。"
    } else if filter.selectedSegment == 2 && currentPage == .projects && !dirty && owner.config?.ownerManifest != nil {
      notice.stringValue = "仅机主可见。勾选项目并保存会改为固定共享。"
    } else if !first && scopeChanged {
      notice.stringValue = "更改授权范围后，手机可能需要重新扫码。"
    } else if first {
      notice.stringValue = "机主设备可读取文件、发送任务和审批命令。"
    } else {
      notice.stringValue = dirty ? "更改将在保存后生效。" : "关闭窗口后，ThreadKite 仍在菜单栏运行。"
    }
    notice.toolTip = notice.stringValue
  }

  @objc func applySettings() {
    guard save.isEnabled, !owner.settingUp, !saving else { return }
    if !scopeChanged && owner.config != nil {
      notifyMenu(scope: false)
      return
    }
    saving = true
    owner.settingUp = true
    edit()
    owner.read(["native.sh", "inspect"]) { [weak self] ok, detail in
      guard let self else { return }
      defer { self.owner.settingUp = false }
      self.saving = false
      self.edit()
      guard ok else {
        self.report(detail.isEmpty ? "请检查官方 Codex 桌面版是否兼容。" : detail)
        return
      }
      if self.scopeChanged { self.saveScope() } else if self.dirty { self.notifyMenu(scope: false) }
    }
  }

  private func notifyMenu(scope: Bool) {
    initialLogin = login.state == .on
    initialAuto = auto.state == .on
    owner.parentPipe?.send(.apply(scope: scope, login: initialLogin, autoOpen: initialAuto))
    edit()
  }

  private func assignSite(_ cfg: inout Settings) -> Bool {
    let choice = network.indexOfSelectedItem
    if choice == originalChoice, let old = owner.config {
      cfg.dataFolder = old.dataFolder
      cfg.config = old.config
      cfg.preview = old.preview
      cfg.labels = old.labels
    } else if choice == 0 {
      return true
    } else if sites.indices.contains(choice - firstSite) {
      let site = sites[choice - firstSite]
      guard RelaySite(site.path) == site else {
        report("站点文件已变化，请重新打开窗口。")
        return false
      }
      cfg.config = site.path
      cfg.preview = site.preview ?? ""
    } else {
      guard let site = stagedSite, RelaySite(site.path) == site else {
        report("站点文件已变化，请重新导入。")
        return false
      }
      guard
        let suffix = site.managed ? "" : site.preview ?? owner.field("网页预览域名", "例如 view.example.com。留空只连接 Codex。", "")
      else { return false }
      cfg.config = site.path
      cfg.preview = suffix
    }
    return true
  }

  private func saveScope() {
    let picked = selection.picked
    guard let root = picked.first, picked.count <= 256 else { return }
    if picked.contains(where: { $0.path == Profile.home || $0.path == NSHomeDirectory() }),
      owner.ask("包含整个个人主目录", "机主将能访问该目录下的文件。请确认需要保留这项已有授权。", ["确认保留", "返回"]) != 0
    {
      return
    }
    var cfg = Settings(
      root: root.path, config: "", preview: "", contact: owner.config?.contact ?? "",
      terminal: terminal.state == .on)
    cfg.projectless = projectless.state == .on ? true : nil
    cfg.contactOverride = owner.config?.contactOverride
    cfg.inheritPairing(from: owner.config)
    guard assignSite(&cfg) else { return }
    cfg.ports = ports.stringValue.isEmpty ? nil : ports.stringValue
    let first = owner.config == nil
    let promoted = synced.intersection(selection.selected).count
    var warning = promoted > 0 ? "有 \(promoted) 个仅机主项目将改为固定共享，协作者也可访问。\n" : ""
    if cfg.pairingEpoch != owner.config?.pairingEpoch {
      warning += "切换终端权限会使原配对和二维码失效。请重新扫码并按需重新授权 Antigravity。\n"
    }
    if !first
      && owner.ask("更改手机授权范围？", warning + "旧连接会断开，现有终端和预览会结束。授权范围或站点变化时，需要重新扫码。", ["应用设置", "返回"]) != 0
    {
      return
    }

    do {
      guard owner.loadSettings() == owner.config else {
        report("设置已变化，请重新打开窗口后再试。")
        return
      }
      if picked == previous {
        cfg.manifest = owner.config?.manifest
        cfg.initial = owner.config?.initial
      }
      if (picked.count > 1 || sync.state == .on) && cfg.manifest == nil {
        let url = Profile.menu.appendingPathComponent("projects-" + UUID().uuidString + ".json")
        try Profile.save(picked, to: url)
        cfg.manifest = url.path
      }
      let current = sync.state == .on ? Profile.discovered(for: owner.config) : nil
      if sync.state == .on {
        guard let current else {
          report("暂时无法读取 Codex 项目，请稍后重试。")
          return
        }
        if let old = owner.config, old.ownerManifest != nil {
          cfg.ownerManifest = old.ownerManifest
          cfg.syncStartedAt = old.syncStart
          cfg.excluded = old.excluded
          if picked != previous {
            cfg.excluded = Array(Set((old.excluded ?? []) + previous.map(\.path)))
          }
        } else {
          cfg.enableSync(known: current)
        }
      }
      guard cfg.valid else { throw Profile.Failure.invalid }
      if let current { try cfg.sync(current) }
      try Profile.save(cfg, to: Profile.file)
    } catch {
      report("保存失败，请检查项目目录、站点文件和本机配置权限。")
      return
    }
    previous = picked
    owner.config = cfg
    notifyMenu(scope: true)
    loadNetwork()
    synced = Set(cfg.synced.map(\.path))
    refreshList()
    refreshState()
  }
}
