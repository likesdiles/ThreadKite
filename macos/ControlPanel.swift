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

// A static illustration. No layers, display link or animation while idle.
private final class Devices: NSView {
  var connected = false { didSet { if oldValue != connected { needsDisplay = true } } }
  override func draw(_ dirtyRect: NSRect) {
    let accent = NSColor.systemIndigo
    let ink = NSColor.labelColor.withAlphaComponent(0.8)
    let fill = NSColor.windowBackgroundColor
    func box(
      _ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ r: CGFloat, _ color: NSColor,
      stroke: Bool = false
    ) {
      let p = NSBezierPath(
        roundedRect: NSRect(x: x, y: y, width: w, height: h), xRadius: r, yRadius: r)
      color.setFill()
      p.fill()
      if stroke {
        p.lineWidth = 2.5
        ink.setStroke()
        p.stroke()
      }
    }
    box(24, 6, 118, 118, 59, accent.withAlphaComponent(0.08))
    box(20, 32, 105, 68, 6, fill, stroke: true)
    box(25, 37, 95, 58, 3, accent.withAlphaComponent(0.13))
    box(10, 27, 125, 6, 3, fill, stroke: true)
    box(55, 29, 15, 2, 1, ink)
    box(102, 17, 39, 75, 8, fill, stroke: true)
    box(114, 85, 15, 3, 1.5, ink)
    box(115, 21, 13, 1.5, 0.75, ink)
    let symbol = NSImage(
      systemSymbolName: connected ? "checkmark.circle.fill" : "wifi", accessibilityDescription: nil)?
      .withSymbolConfiguration(.init(paletteColors: [connected ? .systemGreen : accent]))
    symbol?.draw(in: NSRect(x: 111, y: 43, width: 21, height: 21))
    let mark = NSImage(systemSymbolName: "terminal", accessibilityDescription: nil)?
      .withSymbolConfiguration(.init(paletteColors: [accent]))
    mark?.draw(in: NSRect(x: 45, y: 52, width: 35, height: 28))
  }
}

final class ControlPanel: NSObject, NSWindowDelegate {
  unowned let owner: MenuController
  let window: NSWindow
  let search = NSSearchField()
  let table = NSTableView()
  let empty = NSTextField(labelWithString: "")
  let count = NSTextField(labelWithString: "")
  let all = NSButton()
  let network = NSPopUpButton(frame: .zero, pullsDown: false)
  let sync = NSButton(checkboxWithTitle: "自动同步新增项目（仅机主设备）", target: nil, action: nil)
  let terminal = NSButton(checkboxWithTitle: "允许机主使用完整终端权限", target: nil, action: nil)
  let login = NSButton(checkboxWithTitle: "登录 Mac 后自动启动", target: nil, action: nil)
  let auto = NSButton(checkboxWithTitle: "启动时打开 Codex 桌面", target: nil, action: nil)
  let save = NSButton()
  let notice = NSTextField(labelWithString: "")
  private let devices = Devices()
  private let status = NSTextField(labelWithString: "")
  private let detail = NSTextField(labelWithString: "")
  private let pair = NSButton()
  private let pause = NSButton()
  let gravity = NSButton()
  private let diagnostic = NSButton()
  private let more = NSButton()
  private let add = NSButton()
  var selection: ProjectSelection
  var synced = Set<String>()
  var previous: [LocalProject]
  var sites: [RelaySite] = []
  var firstSite = 1
  var originalChoice = 0
  var activeHost = ""
  var initialAuto = false
  var initialLogin = false
  var loading = true
  var saving = false
  private var lastState: String?

  init(owner: MenuController) {
    self.owner = owner
    previous = owner.config?.projects ?? []
    selection = ProjectSelection(fixed: previous)
    let frame = NSRect(x: 0, y: 0, width: 816, height: 554)
    window = NSWindow(
      contentRect: frame, styleMask: [.titled, .closable, .miniaturizable, .fullSizeContentView],
      backing: .buffered, defer: true)
    super.init()
    window.isReleasedWhenClosed = false
    window.delegate = self
    window.title = "ThreadKite"
    window.titleVisibility = .hidden
    window.titlebarAppearsTransparent = true
    window.isMovableByWindowBackground = true
    window.isRestorable = false
    window.standardWindowButton(.zoomButton)?.isHidden = true
    let canvas = Canvas(frame: frame)
    window.contentView = canvas
    build(canvas)
    loadNetwork()
    refreshStartup()
    sync.state = owner.config?.ownerManifest == nil ? .off : .on
    sync.isEnabled = false
    terminal.state = owner.config?.terminal == true ? .on : .off
    refreshState()
    window.center()
  }

  private func build(_ root: NSView) {
    func place(_ v: NSView, _ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) {
      v.frame = NSRect(x: x, y: y, width: w, height: h)
      root.addSubview(v)
    }
    func label(
      _ text: String, _ size: CGFloat, _ weight: NSFont.Weight, _ x: CGFloat, _ y: CGFloat,
      _ w: CGFloat
    ) {
      let v = NSTextField(labelWithString: text)
      v.font = .systemFont(ofSize: size, weight: weight)
      place(v, x, y, w, 30)
    }
    func button(
      _ b: NSButton, _ text: String, _ action: Selector, _ x: CGFloat, _ y: CGFloat,
      _ w: CGFloat, symbol: String? = nil, target: AnyObject? = nil, primary: Bool = false
    ) {
      b.title = text
      b.bezelStyle = .rounded
      b.target = target ?? self
      b.action = action
      if let symbol {
        b.image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)
        b.imagePosition = .imageLeading
        b.imageScaling = .scaleProportionallyDown
      }
      if primary {
        b.controlSize = .large
        b.bezelColor = .systemIndigo
      }
      place(b, x, y, w, primary ? 38 : 30)
    }
    let divider = NSBox()
    divider.boxType = .separator
    place(divider, 224, 0, 1, 554)
    let brand = NSImageView()
    brand.image = NSImage(contentsOf: owner.base.appendingPathComponent("ThreadKite.png"))
    brand.imageScaling = .scaleProportionallyUpOrDown
    brand.wantsLayer = true
    brand.layer?.cornerRadius = 8
    brand.layer?.masksToBounds = true
    place(brand, 32, 53, 34, 34)
    label("ThreadKite", 20, .bold, 75, 56, 144)
    place(devices, 36, 110, 152, 130)
    status.alignment = .center
    status.font = .systemFont(ofSize: 16, weight: .semibold)
    place(status, 8, 249, 208, 24)
    detail.alignment = .center
    detail.textColor = .secondaryLabelColor
    detail.font = .systemFont(ofSize: 12)
    detail.lineBreakMode = .byTruncatingMiddle
    place(detail, 10, 278, 204, 20)
    button(
      pair, "配对手机", #selector(MenuController.pair), 24, 311, 176, symbol: "qrcode", target: owner,
      primary: true)
    button(pause, "暂停手机入口", #selector(MenuController.toggle), 24, 358, 176, target: owner)
    button(gravity, "Antigravity App…", #selector(MenuController.configureGravity), 24, 402, 176, target: owner)
    button(
      diagnostic, "连接诊断", #selector(MenuController.diagnose), 20, 499, 113, symbol: "stethoscope",
      target: owner)
    button(more, "更多", #selector(options), 135, 499, 70)
    label("共享项目", 21, .bold, 253, 38, 115)
    count.textColor = .secondaryLabelColor
    count.font = .systemFont(ofSize: 12)
    place(count, 356, 45, 174, 20)
    button(add, "添加文件夹", #selector(addFolders), 658, 35, 132, symbol: "plus")
    place(search, 254, 80, 442, 26)
    button(all, "全选", #selector(selectAllVisible), 703, 77, 87)
    let list = InsetList()
    place(list, 254, 117, 532, 198)
    installList(list)
    label("连接方式", 13, .medium, 254, 340, 97)
    place(network, 353, 333, 436, 31)
    network.setAccessibilityLabel("连接方式")
    terminal.toolTip = "允许机主设备使用当前 Mac 账户的完整 Shell 权限，可访问项目以外的目录。"
    for (i, v) in [sync, terminal, login, auto].enumerated() {
      place(v, i % 2 == 0 ? 253 : 537, i < 2 ? 379 : 417, i % 2 == 0 ? 278 : 248, 23)
    }
    for control: NSControl in [network, sync, terminal, login, auto] {
      control.target = self
      control.action = #selector(edit)
    }
    let rule = NSBox()
    rule.boxType = .separator
    place(rule, 254, 466, 532, 1)
    notice.font = .systemFont(ofSize: 12)
    notice.maximumNumberOfLines = 2
    notice.lineBreakMode = .byWordWrapping
    notice.cell?.wraps = true
    place(notice, 254, 494, 365, 44)
    button(save, "", #selector(applySettings), 625, 491, 165, primary: true)
    save.keyEquivalent = "s"
    save.keyEquivalentModifierMask = [.command]
    window.initialFirstResponder = table
  }

  func refreshState() {
    let cfg = owner.config
    let online = owner.ready
    let paused = cfg != nil && !owner.enabled
    let title = cfg == nil ? "连接你的手机" : paused ? "手机入口已暂停" : online ? "手机入口已就绪" : "尚未连接"
    let info = cfg == nil ? "选择要共享的本机项目" : online || paused ? activeHost : owner.state
    let key = title + info + String(owner.syncIssue)
    guard key != lastState else { return }
    lastState = key
    devices.connected = online
    status.stringValue = title
    detail.stringValue = owner.syncIssue ? "自动同步异常，请检查设置" : info
    detail.toolTip = online ? "本机服务已就绪。跨网连通性请在手机上确认。" : detail.stringValue
    pause.title = paused ? "恢复手机入口" : "暂停手机入口"
    pause.isEnabled = cfg != nil
    pair.isEnabled = online
    diagnostic.isEnabled = cfg != nil
    gravity.isEnabled = cfg != nil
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
    synced = Set(owner.config?.synced.map(\.path) ?? [])
    selection.include(items ?? [])
    refreshList()
  }

  func configurationChanged() {
    if owner.config?.ownerManifest == nil {
      synced.removeAll()
      sync.state = .off
      table.reloadData()
    }
    lastState = nil
    refreshState()
    edit()
  }

  @objc private func options() {
    let menu = NSMenu()
    func item(_ title: String, _ action: Selector) {
      menu.addItem(withTitle: title, action: action, keyEquivalent: "").target = owner
    }
    if let cfg = owner.config {
      if owner.enabled { item("一键启用 Codex 共享…", #selector(MenuController.openDesktop)) }
      item(owner.launchOption, #selector(MenuController.toggleSharedLaunch))
      owner.energyMenu(menu)
      if cfg.ownerManifest != nil { item("查看自动同步的项目…", #selector(MenuController.showSynced)) }
      item("设置通知联系人…", #selector(MenuController.contact))
      if owner.ready {
        if !cfg.relay { item("显示局域网证书", #selector(MenuController.certificate)) }
        item("撤销全部已配对设备…", #selector(MenuController.reset))
      }
      menu.addItem(.separator())
    }
    item("免服务器连接向导…", #selector(MenuController.connectionGuide))
    item("查看接入说明", #selector(MenuController.manual))
    menu.popUp(positioning: nil, at: NSPoint(x: 0, y: more.bounds.height), in: more)
  }

  func windowShouldClose(_ sender: NSWindow) -> Bool {
    guard !saving else { return false }
    return !dirty || owner.ask("放弃未保存的更改？", "手机仍会使用原来的设置。", ["继续编辑", "放弃更改"]) == 1
  }
  func windowWillClose(_ notification: Notification) {
    window.delegate = nil
    table.delegate = nil
    table.dataSource = nil
    table.target = nil
    table.enclosingScrollView?.documentView = nil
    search.delegate = nil
    window.initialFirstResponder = nil
    window.makeFirstResponder(nil)
    window.contentView = nil
    if owner.panel === self { owner.panel = nil }
    if owner.parentPipe != nil { DispatchQueue.main.async { NSApp.terminate(nil) } }
  }
}
