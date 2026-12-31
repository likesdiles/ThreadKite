import AppKit
import ServiceManagement

private final class Canvas: NSView {
  override var isFlipped: Bool { true }
  override var isOpaque: Bool { true }
  override func draw(_ dirtyRect: NSRect) {
    NSColor.windowBackgroundColor.setFill()
    dirtyRect.fill()
    NSColor.systemIndigo.withAlphaComponent(0.055).setFill()
    NSRect(x: 0, y: 0, width: 224, height: bounds.height).fill()
  }
}

private final class InsetList: NSView {
  override func draw(_ dirtyRect: NSRect) {
    let outline = NSBezierPath(
      roundedRect: bounds.insetBy(dx: 0.5, dy: 0.5), xRadius: 10, yRadius: 10)
    NSColor.controlBackgroundColor.setFill()
    outline.fill()
    NSColor.separatorColor.setStroke()
    outline.stroke()
  }
}

private class Pane: NSView {
  override var isFlipped: Bool { true }
}

private final class SidebarButton: NSButton {
  override func draw(_ dirtyRect: NSRect) {
    let chosen = state == .on
    if chosen || isHighlighted {
      NSColor.controlAccentColor.withAlphaComponent(isHighlighted ? 0.22 : 0.13).setFill()
      NSBezierPath(roundedRect: bounds, xRadius: 7, yRadius: 7).fill()
    }
    let color = chosen ? NSColor.controlAccentColor : NSColor.labelColor
    let config = NSImage.SymbolConfiguration(pointSize: 14, weight: .medium)
      .applying(.init(paletteColors: [color]))
    image?.withSymbolConfiguration(config)?.draw(
      in: NSRect(x: 12, y: (bounds.height - 18) / 2, width: 19, height: 18),
      from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
    let attrs: [NSAttributedString.Key: Any] = [
      .foregroundColor: color,
      .font: NSFont.systemFont(ofSize: 14, weight: chosen ? .semibold : .regular),
    ]
    let h = title.size(withAttributes: attrs).height
    title.draw(at: NSPoint(x: 42, y: (bounds.height - h) / 2), withAttributes: attrs)
  }
}

private struct PairedDevice: Decodable {
  let id, name, role: String
  let issued: TimeInterval
}

final class ControlPanel: NSObject, NSWindowDelegate {
  unowned let owner: MenuController
  let window: NSWindow
  let search = NSSearchField()
  let table = NSTableView()
  let empty = NSTextField(labelWithString: "")
  let count = NSTextField(labelWithString: "")
  let all = NSButton()
  let manageSync = NSButton()
  let importButton = NSButton()
  let ports = NSTextField()
  var stagedSite: RelaySite?
  let network = NSPopUpButton(frame: .zero, pullsDown: false)
  let projectless = NSButton(checkboxWithTitle: "同步已有及新增的无项目会话（仅机主）", target: nil, action: nil)
  let sync = NSButton(checkboxWithTitle: "自动同步新增项目（仅机主设备）", target: nil, action: nil)
  let terminal = NSButton(checkboxWithTitle: "允许机主使用完整终端权限", target: nil, action: nil)
  let login = NSButton(checkboxWithTitle: "登录 Mac 后自动启动", target: nil, action: nil)
  let auto = NSButton(checkboxWithTitle: "启动时打开 Codex 桌面", target: nil, action: nil)
  let save = NSButton()
  let notice = NSTextField(labelWithString: "")
  enum Page: Int, CaseIterable {
    case projects, devices, network, codex, antigravity, settings
    var title: String { ["共享项目", "设备管理", "连接与网络", "Codex", "Antigravity", "通用设置"][rawValue] }
    var symbol: String {
      ["folder", "iphone", "network", "terminal", "sparkles", "gearshape"][rawValue]
    }
  }
  private(set) var currentPage = Page.projects
  private var pages = [Pane]()
  private var links = [SidebarButton]()
  private let sectionStatus = NSTextField(labelWithString: "")
  private let launchStatus = NSTextField(labelWithString: "")
  private let contactStatus = NSTextField(labelWithString: "")
  private let deviceStatus = NSTextField(labelWithString: "")
  private let gravityStatus = NSTextField(labelWithString: "")
  let pairedList = NSScrollView()
  let grantList = NSScrollView()
  private var requestID = 0
  private var paired = [PairedDevice]()
  private let desktop = NSButton()
  private let connect = NSButton()
  private let stop = NSButton()
  private let contacts = NSButton()
  private let reset = NSButton()
  private let certificate = NSButton()
  private let energy = NSPopUpButton()
  let filter = NSSegmentedControl(
    labels: ["全部", "固定", "自动同步"], trackingMode: .selectOne, target: nil, action: nil)
  private let status = NSTextField(labelWithString: "")
  private let detail = NSTextField(labelWithString: "")
  private let pair = NSButton()
  private let pause = NSButton()
  let gravity = NSButton()
  private let diagnostic = NSButton()
  private let codexDiagnostic = NSButton()
  private let address = NSTextField(labelWithString: "")
  private let copyAddress = NSButton()
  private let add = NSButton()
  var selection: ProjectSelection
  var synced = Set<String>()
  var previous: [LocalProject]
  var sites: [RelaySite] = []
  var firstSite = 1
  var originalChoice = 0
  var activeSite: String?
  var activeHost = ""
  var initialAuto = false
  var initialLogin = false
  var loading = true
  var saving = false

  init(owner: MenuController) {
    self.owner = owner
    previous = owner.config?.projects ?? []
    selection = ProjectSelection(fixed: previous)
    let frame = NSRect(x: 0, y: 0, width: 884, height: 610)
    window = NSWindow(
      contentRect: frame,
      styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
      backing: .buffered, defer: true)
    super.init()
    window.isReleasedWhenClosed = false
    window.delegate = self
    window.title = "ThreadKite"
    window.titleVisibility = .hidden
    window.titlebarAppearsTransparent = true
    window.isMovableByWindowBackground = true
    window.isRestorable = false
    window.contentMinSize = frame.size
    let canvas = Canvas(frame: frame)
    window.contentView = canvas
    build(canvas)
    loadNetwork()
    refreshStartup()
    sync.state = owner.config?.ownerManifest == nil ? .off : .on
    projectless.state = owner.config?.projectless == true ? .on : .off
    projectless.toolTip = "仅按 Codex 的会话 ID 同步，不共享工作目录、终端或文件工具。"
    sync.isEnabled = false
    terminal.state = owner.config?.terminal == true ? .on : .off
    refreshState()
    window.center()
  }

  private func build(_ root: NSView) {
    var host = root
    let stretch: NSView.AutoresizingMask = [.width]
    let fill: NSView.AutoresizingMask = [.width, .height]
    let right: NSView.AutoresizingMask = [.minXMargin]
    let bottom: NSView.AutoresizingMask = [.minYMargin]
    func place(
      _ v: NSView, _ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat,
      _ mask: NSView.AutoresizingMask = []
    ) {
      v.frame = NSRect(x: x, y: y, width: w, height: h)
      v.autoresizingMask = mask
      host.addSubview(v)
    }
    func text(
      _ title: String, _ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ size: CGFloat = 13,
      _ weight: NSFont.Weight = .regular, _ label: NSTextField = NSTextField(labelWithString: "")
    ) {
      label.stringValue = title
      label.font = .systemFont(ofSize: size, weight: weight)
      label.textColor = weight == .regular || size < 12 ? .secondaryLabelColor : .labelColor
      label.lineBreakMode = .byTruncatingTail
      place(label, x, y, w, size + 10)
    }
    func button(
      _ b: NSButton, _ title: String, _ action: Selector, _ x: CGFloat, _ y: CGFloat,
      _ w: CGFloat, _ mask: NSView.AutoresizingMask = [], target: AnyObject? = nil,
      icon: String? = nil, primary: Bool = false
    ) {
      b.title = title
      b.target = target ?? owner
      b.action = action
      b.bezelStyle = .rounded
      if let icon {
        b.image = NSImage(systemSymbolName: icon, accessibilityDescription: nil)
        b.imagePosition = .imageLeading
        b.imageScaling = .scaleProportionallyDown
      }
      if primary {
        b.controlSize = .large
        b.bezelColor = .systemIndigo
      }
      place(b, x, y, w, primary ? 38 : 30, mask)
    }
    func rule(_ y: CGFloat, _ mask: NSView.AutoresizingMask = [.width]) {
      let line = NSBox()
      line.boxType = .separator
      place(line, 0, y, 600, 1, mask)
    }
    let divider = NSBox()
    divider.boxType = .separator
    place(divider, 224, 0, 1, 610, [.height])
    let brand = NSImageView()
    brand.image = NSImage(contentsOf: owner.base.appendingPathComponent("ThreadKite.png"))
    brand.imageScaling = .scaleProportionallyUpOrDown
    brand.wantsLayer = true
    brand.layer?.cornerRadius = 8
    brand.layer?.masksToBounds = true
    place(brand, 24, 46, 36, 36)
    text("ThreadKite", 69, 51, 142, 19, .bold)
    text("", 24, 101, 182, 13, .semibold, status)
    text("", 24, 124, 180, 12, .regular, detail)
    detail.lineBreakMode = .byTruncatingMiddle
    button(
      pair, "配对手机", #selector(MenuController.pair), 18, 151, 188, icon: "qrcode", primary: true)
    button(pause, "暂停手机入口", #selector(MenuController.toggle), 18, 190, 188)
    text("工作台", 25, 244, 162, 11, .semibold)
    text("桌面接入", 25, 398, 162, 11, .semibold)
    for page in Page.allCases {
      let i = page.rawValue
      let link = SidebarButton()
      link.title = page.title
      link.setAccessibilityLabel(page.title)
      link.image = NSImage(systemSymbolName: page.symbol, accessibilityDescription: nil)
      link.isBordered = false
      link.tag = i
      link.target = self
      link.action = #selector(navigate(_:))
      place(link, 14, [266, 305, 344, 420, 459, 549][i], 196, 36, page == .settings ? bottom : [])
      links.append(link)
      let content = Pane()
      place(content, 254, 40, 600, 482, fill)
      pages.append(content)
      host = content
      text(page.title, 0, 0, 232, 23, .bold)
      host = root
    }
    host = pages[Page.projects.rawValue]
    text("", 106, 9, 280, 12, .regular, count)
    button(add, "添加文件夹", #selector(addFolders), 465, -1, 140, right, target: self, icon: "plus")
    filter.target = self
    filter.action = #selector(filterProjects)
    filter.selectedSegment = 0
    filter.setAccessibilityLabel("项目范围")
    place(filter, 0, 48, 202, 28)
    place(search, 214, 49, 297, 26, stretch)
    button(all, "全选", #selector(selectAllVisible), 516, 47, 89, right, target: self)
    button(manageSync, "管理同步", #selector(MenuController.showSynced), 516, 47, 89, right)
    let list = InsetList()
    place(list, 0, 88, 600, 323, fill)
    installList(list)
    place(projectless, 0, 422, 598, 24, bottom)
    place(sync, 0, 454, 298, 24, bottom)
    place(terminal, 310, 454, 290, 24, bottom)

    host = pages[Page.devices.rawValue]
    text("", 0, 46, 590, 13, .regular, deviceStatus)
    button(
      NSButton(), "刷新", #selector(reloadDetails), 515, 0, 90, right, target: self,
      icon: "arrow.clockwise")
    place(pairedList, 0, 84, 600, 338, fill)
    button(
      reset, "撤销全部配对…", #selector(MenuController.reset), 453, 449, 152, [.minXMargin, .minYMargin])
    reset.contentTintColor = .systemRed
    let hint = NSTextField(labelWithString: "")
    text("撤销全部配对也会使未使用的邀请失效。", 0, 456, 440, 12, .regular, hint)
    hint.autoresizingMask = bottom

    host = pages[Page.network.rawValue]
    text("连接方式", 0, 66, 150, 14, .semibold)
    network.setAccessibilityLabel("连接方式")
    place(network, 137, 58, 330, 31, stretch)
    button(importButton, "导入站点", #selector(importSite), 473, 57, 132, right, target: self,
      icon: "square.and.arrow.down")
    text("选择 .threadline 文件后核对域名，保存时才会切换站点。", 0, 104, 600)
    text("预览端口", 0, 142, 122, 14, .semibold)
    ports.placeholderString = "可选，例如 5173,8080"
    ports.setAccessibilityLabel("预览端口")
    ports.delegate = self
    place(ports, 142, 138, 454, 26, stretch)
    rule(187)
    text("连接工具", 0, 201, 300, 15, .semibold)
    button(
      diagnostic, "连接诊断", #selector(MenuController.diagnose), -5, 233, 129, icon: "stethoscope")
    button(NSButton(), "免服务器连接向导", #selector(MenuController.connectionGuide), 128, 233, 166)
    button(certificate, "显示局域网证书", #selector(MenuController.certificate), 300, 233, 158)
    text("手动指定端口仅适用于单个项目。切换站点或端口后可能需要重新扫码。", 0, 278, 590)

    rule(318)
    text("当前入口", 0, 345, 300, 15, .semibold)
    text("", 0, 386, 430, 13, .regular, address)
    address.isSelectable = true
    button(
      copyAddress, "复制地址", #selector(copySite), 461, 378, 144, right, target: self,
      icon: "doc.on.doc")

    host = pages[Page.codex.rawValue]
    text("", 0, 48, 595, 13, .regular, sectionStatus)
    button(
      desktop, "一键启用 Codex 共享…", #selector(MenuController.openDesktop), -5, 87, 217,
      icon: "terminal", primary: true)
    button(codexDiagnostic, "连接诊断", #selector(MenuController.diagnose), 220, 92, 125)
    rule(157)
    text("启动选项", 0, 186, 400, 15, .semibold)
    place(auto, 0, 224, 390, 24)
    text("保存后，启动 ThreadKite 时会按此选项打开 Codex。", 0, 253, 592)
    text("重开 Codex 时自动连接", 0, 316, 345, 14, .medium)
    text("", 0, 343, 445, 13, .regular, launchStatus)
    button(connect, "", #selector(MenuController.toggleSharedLaunch), 461, 313, 144, right)
    button(stop, "停止本次启动的共享服务…", #selector(MenuController.stopDaemon), -5, 421, 232)

    host = pages[Page.antigravity.rawValue]
    text("", 0, 48, 600, 13, .regular, gravityStatus)
    button(
      NSButton(), "刷新", #selector(reloadDetails), 515, 0, 90, right, target: self,
      icon: "arrow.clockwise")
    text("项目授权", 0, 102, 300, 15, .semibold)
    button(gravity, "管理授权…", #selector(MenuController.configureGravity), 463, 94, 142, right)
    place(grantList, 0, 139, 600, 340, fill)

    host = pages[Page.settings.rawValue]
    text("启动与电源", 0, 62, 300, 15, .semibold)
    place(login, 0, 99, 340, 24)
    text("任务期间防止自动睡眠", 0, 151, 320, 14, .medium)
    energy.addItems(withTitles: EnergyPolicy.allCases.map(\.title))
    energy.target = self
    energy.action = #selector(changeEnergy)
    energy.setAccessibilityLabel("任务期间防止自动睡眠")
    place(energy, 362, 143, 241, 31, right)
    text("仅在已接入的 Codex 任务执行期间保持唤醒，屏幕仍可关闭。选择后立即生效。", 0, 183, 600)
    rule(227)
    text("通知", 0, 254, 320, 15, .semibold)
    text("", 0, 288, 405, 13, .regular, contactStatus)
    button(contacts, "设置通知联系人…", #selector(MenuController.contact), 430, 275, 175, right)
    text("钉钉等渠道由机主在手机「设备与通知」中管理。撤销配对不会停发。", 0, 314, 600)
    rule(345)
    text("帮助", 0, 376, 225, 15, .semibold)
    let version = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String
    let build = Bundle.main.infoDictionary?["CFBundleVersion"] as? String
    text("ThreadKite  " + (version ?? "") + (build.map { "  ·  构建 " + $0 } ?? ""), 0, 415, 360)
    button(NSButton(), "查看接入说明", #selector(MenuController.manual), 455, 403, 150, right)
    for control: NSControl in [network, sync, projectless, terminal, login, auto] {
      control.target = self
      control.action = #selector(edit)
    }

    host = root
    let line = NSBox()
    line.boxType = .separator
    place(line, 254, 539, 600, 1, [.width, .minYMargin])
    notice.font = .systemFont(ofSize: 12)
    notice.maximumNumberOfLines = 2
    notice.lineBreakMode = .byWordWrapping
    notice.cell?.wraps = true
    place(notice, 254, 565, 414, 40, [.width, .minYMargin])
    button(
      save, "", #selector(applySettings), 690, 552, 170, [.minXMargin, .minYMargin], target: self,
      primary: true)
    save.keyEquivalent = "s"
    save.keyEquivalentModifierMask = [.command]
    window.initialFirstResponder = table
    show(.projects)
  }

  @objc private func navigate(_ sender: NSButton) {
    if let page = Page(rawValue: sender.tag) { show(page) }
  }

  func show(_ page: Page) {
    currentPage = page
    edit()
    for index in pages.indices {
      let selected = index == page.rawValue
      pages[index].isHidden = !selected
      links[index].state = selected ? .on : .off
      links[index].setAccessibilityValue(selected ? "已选中" : "")
    }
    window.title = "ThreadKite · " + page.title
    refreshState()
    reloadDetails()
    window.recalculateKeyViewLoop()
  }

  @objc func findProjects() {
    show(.projects)
    window.makeFirstResponder(search)
    search.selectText(nil)
  }

  @objc func showSettings() { show(.settings) }

  @objc private func changeEnergy() {
    owner.chooseEnergy(EnergyPolicy.allCases[energy.indexOfSelectedItem])
    refreshState()
  }

  @objc private func copySite() {
    guard let cfg = owner.config, cfg.relay, let site = RelaySite(cfg.config) else { return }
    NSPasteboard.general.clearContents()
    NSPasteboard.general.setString("https://" + site.host, forType: .string)
    copyAddress.title = "已复制"
    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { [weak self] in
      self?.copyAddress.title = "复制地址"
    }
  }

  func refreshState() {
    let configured = owner.config != nil
    let paused = configured && !owner.enabled
    let online = configured && owner.ready && owner.enabled
    status.stringValue = !configured ? "连接你的手机" : paused ? "手机入口已暂停" : "尚未连接"
    status.textColor = .labelColor
    if online {
      let label = NSMutableAttributedString(string: "●  手机入口已就绪")
      label.addAttribute(
        .foregroundColor, value: NSColor.systemGreen, range: NSRange(location: 0, length: 1))
      status.attributedStringValue = label
    }
    detail.stringValue =
      owner.syncIssue
      ? "自动同步异常，请检查设置" : !configured ? "选择要共享的本机项目" : online || paused ? activeHost : owner.state
    detail.toolTip = online && !owner.syncIssue ? "本机服务已就绪，跨网连通性请在手机上确认。" : detail.stringValue
    pause.title = paused ? "恢复手机入口" : "暂停手机入口"
    pause.isEnabled = configured
    pair.isEnabled = online
    diagnostic.isEnabled = configured
    codexDiagnostic.isEnabled = configured
    let site = activeSite
    address.stringValue = site.map { "https://" + $0 } ?? (configured ? activeHost : "尚未启用手机入口")
    address.toolTip = address.stringValue
    copyAddress.isHidden = site == nil
    gravity.isEnabled = configured
    desktop.isEnabled = configured && owner.enabled
    connect.isEnabled = configured
    connect.title = owner.sharedLaunch ? "关闭自动连接" : "开启自动连接…"
    launchStatus.stringValue = owner.lastStatus?.launchMessage ?? owner.launchStatus.rawValue
    sectionStatus.stringValue = configured ? owner.state : "请先在「共享项目」中选择项目并启用手机入口。"
    stop.isHidden = owner.lastStatus?.canStop != true
    certificate.isHidden = owner.config?.relay != false
    certificate.isEnabled = online
    contacts.isEnabled = configured
    contactStatus.stringValue =
      !configured
      ? "请先启用手机入口。" : owner.config?.contact.isEmpty == false ? "已设置 Web Push 通知联系人"
      : owner.config?.contactOverride == true ? "Web Push 已关闭" : "未在此处设置通知联系人"
    if currentPage == .settings { energy.selectItem(withTitle: EnergyPolicy.current.title) }
    reset.isEnabled = online
    stop.isEnabled = configured
  }

  func refreshStartup() {
    initialAuto =
      owner.config == nil || (owner.lastStatus?.autoOpen ?? owner.defaults.bool(forKey: "autoOpen"))
    initialLogin =
      owner.config == nil || (owner.lastStatus?.login ?? (SMAppService.mainApp.status == .enabled))
    login.state = initialLogin ? .on : .off
    auto.state = initialAuto ? .on : .off
    edit()
  }

  func updateKnown(_ items: [LocalProject]?) {
    loading = false
    sync.isEnabled = items != nil || sync.state == .on
    sync.toolTip = items == nil ? "暂时无法读取 Codex 项目记录" : "未勾选的已有项目仍然排除，协作者的权限保持不变。"
    let additions = owner.config?.synced ?? []
    synced = Set(additions.map(\.path))
    selection.include((items ?? []) + additions)
    refreshList()
  }

  func configurationChanged() {
    if owner.config?.ownerManifest == nil {
      synced.removeAll()
      sync.state = .off
      refreshList()
    }
    reloadDetails()
    refreshState()
    edit()
  }

  // Load private lists only when their page is opened. Ignore replies for an
  // old page or a previous project scope, even if the window is still alive.
  @objc func reloadDetails() {
    requestID += 1
    let ticket = requestID
    let devices = currentPage == .devices
    guard devices || currentPage == .antigravity else { return }
    let label = devices ? deviceStatus : gravityStatus
    let list = devices ? pairedList : grantList
    list.documentView = nil
    paired.removeAll()
    guard let cfg = owner.config else {
      label.stringValue = "请先在「共享项目」中启用手机入口。"
      return
    }
    label.toolTip = nil
    label.stringValue = "正在读取…"
    owner.read(devices ? cfg.command("devices") : ["threadline", "-antigravity-status"]) {
      [weak self] ok, text in
      guard let self, self.requestID == ticket, self.owner.config == cfg else { return }
      let data = Data(text.utf8)
      if devices, ok, let records = try? JSONDecoder().decode([PairedDevice].self, from: data) {
        self.paired = records
        label.stringValue =
          records.isEmpty ? "尚未配对设备，点击左侧「配对手机」开始。" : "当前共享范围内有 \(records.count) 台已配对设备"
        self.render(
          list,
          records.map { d in
            let role = ["reader": "只读", "operator": "任务控制", "owner": "机主"][d.role] ?? d.role
            let date = DateFormatter.localizedString(
              from: Date(timeIntervalSince1970: d.issued), dateStyle: .medium, timeStyle: .short)
            return (d.name, "\(role)  ·  \(d.id.suffix(8))  ·  \(date) 配对")
          }, devices: true)
      } else if !devices, ok, let state = try? JSONDecoder().decode(GravityStatus.self, from: data)
      {
        label.stringValue = state.label
        label.toolTip = state.label
        let rows = state.Rules.map { rule -> (String, String) in
          let name =
            rule.Root == "*"
            ? "跟随 Codex · \(rule.Projects ?? 0) 个项目 · \(rule.Workspaces ?? 0) 个可新建" : rule.Root
          let mode =
            [
              "read": "只读", "send": "可发送", "create": "新建独立对话", "all": "可发送和新建",
              "review": "逐次审批", "review-all": "逐次审批和新建", "off": "已排除",
            ][rule.Mode] ?? rule.Mode
          let skipped = rule.Skipped?.count ?? 0
          return (
            name,
            "\(rule.Device.suffix(8))  ·  \(mode)  ·  \(rule.Sessions) 条会话"
              + (skipped > 0 ? "  ·  \(skipped) 个未同步" : "")
          )
        }
        self.render(list, rows.isEmpty ? [("尚未授权", "点击「管理授权」选择机主设备和项目。")] : rows, devices: false)
      } else {
        label.stringValue = "暂时无法读取，请检查连接或刷新重试。"
      }
    }
  }

  private func render(_ list: NSScrollView, _ rows: [(String, String)], devices: Bool) {
    list.hasVerticalScroller = true
    list.autohidesScrollers = true
    list.drawsBackground = false
    let content = Pane(
      frame: NSRect(x: 0, y: 0, width: list.contentSize.width, height: CGFloat(rows.count * 64)))
    content.autoresizingMask = [.width]
    for (index, row) in rows.enumerated() {
      let y = CGFloat(index * 64)
      for (value, title) in [(row.0, true), (row.1, false)] {
        let text = NSTextField(labelWithString: value)
        text.lineBreakMode = .byTruncatingMiddle
        text.toolTip = value
        text.textColor = title ? .labelColor : .secondaryLabelColor
        text.font = title ? .systemFont(ofSize: 14, weight: .medium) : .systemFont(ofSize: 12)
        text.frame = NSRect(
          x: 0, y: y + (title ? 10 : 33), width: content.bounds.width - (devices ? 125 : 10),
          height: 20)
        text.autoresizingMask = [.width]
        content.addSubview(text)
      }
      if devices {
        let button = NSButton(title: "撤销配对…", target: self, action: #selector(revoke(_:)))
        button.tag = index
        button.setAccessibilityLabel("撤销配对 " + row.0 + " " + paired[index].id.suffix(8))
        button.frame = NSRect(x: content.bounds.width - 111, y: y + 16, width: 108, height: 30)
        button.autoresizingMask = [.minXMargin]
        content.addSubview(button)
      }
      let line = NSBox()
      line.boxType = .separator
      line.frame = NSRect(x: 0, y: y + 63, width: content.bounds.width, height: 1)
      line.autoresizingMask = [.width]
      content.addSubview(line)
    }
    list.documentView = content
  }

  @objc private func revoke(_ sender: NSButton) {
    guard let cfg = owner.config, currentPage == .devices, paired.indices.contains(sender.tag),
      sender.superview === pairedList.documentView
    else { return }
    let device = paired[sender.tag]
    guard
      owner.ask(
        "撤销这台设备的配对？", "\(device.name) · \(device.id.suffix(8))\n此设备需要重新扫码，其他设备不受影响。独立通知渠道仍会发送，如需停发请先在手机上暂停或删除渠道。",
        ["取消", "撤销配对"]) == 1, owner.config == cfg
    else { return }
    sender.isEnabled = false
    owner.read(cfg.command("revoke") + [device.id]) { [weak self] ok, _ in
      guard let self, self.owner.config == cfg else { return }
      self.reloadDetails()
      if !ok { _ = self.owner.ask("请核对撤销结果", "请刷新设备列表，并在 Antigravity 中核对该设备的项目授权。") }
    }
  }

  func windowShouldClose(_ sender: NSWindow) -> Bool {
    guard !saving else { return false }
    return !dirty || owner.ask("放弃未保存的更改？", "手机仍会使用原来的设置。", ["继续编辑", "放弃更改"]) == 1
  }
  func windowWillClose(_ notification: Notification) {
    requestID += 1
    window.delegate = nil
    table.delegate = nil
    table.dataSource = nil
    table.target = nil
    table.enclosingScrollView?.documentView = nil
    ports.delegate = nil
    discardStagedSite()
    search.delegate = nil
    window.initialFirstResponder = nil
    window.makeFirstResponder(nil)
    window.contentView = nil
    if owner.panel === self { owner.panel = nil }
    if owner.parentPipe != nil { DispatchQueue.main.async { NSApp.terminate(nil) } }
  }
}
