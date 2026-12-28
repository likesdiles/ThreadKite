import AppKit

struct GravityOwner: Decodable {
  let ID, Name: String
}

struct GravityStatus: Decodable {
  struct Rule: Decodable {
    let Device, Root, Mode: String
    let Sessions: Int
    var title: String {
      let project = URL(fileURLWithPath: Root).lastPathComponent
      return "\(project)  ·  \(Device.suffix(8))  ·  \(Mode)  ·  \(Sessions) 条会话"
    }
  }
  let Configured, Online: Bool
  let Rules: [Rule]
  var label: String {
    Online ? "自动化已连接" : Configured ? "自动化未连接，请在 Antigravity App 中开启 ThreadKite" : "尚未配置自动化"
  }
}

extension MenuController {
  @objc func configureGravity() {
    guard config != nil else {
      _ = ask("请先保存共享项目", "添加项目并应用设置后，即可为机主设备授权。")
      return
    }
    read(["threadline", "-antigravity-status"]) { ok, text in
      guard ok, let state = try? JSONDecoder().decode(GravityStatus.self, from: Data(text.utf8)) else {
        _ = self.ask("无法读取 Antigravity 状态", "请检查 ThreadKite 主机版本及个人目录权限。")
        return
      }
      guard let cfg = self.config else { return }
      self.read(cfg.command("owners")) { ok, result in
        guard self.config == cfg else { return }
        let devices = ok ? try? JSONDecoder().decode([GravityOwner].self, from: Data(result.utf8)) : nil
        self.gravityForm(state, devices: devices)
      }
    }
  }

  private func gravityForm(_ status: GravityStatus, devices: [GravityOwner]?) {
    guard let cfg = config else { return }
    var prior: GravityStatus.Rule?
    if !status.Rules.isEmpty {
      let rules = NSPopUpButton(frame: NSRect(x: 0, y: 0, width: 420, height: 28))
      rules.setAccessibilityLabel("已授权的项目和设备")
      rules.addItems(withTitles: status.Rules.map { $0.title })
      let action = ask("Antigravity App · \(status.Rules.count) 项授权",
        status.label + "\n选择现有授权查看完整路径和设备，或添加新的项目与设备。",
        ["查看或更改", "添加授权", "取消"], rules)
      if action == 2 { return }
      if action == 0 {
        guard status.Rules.indices.contains(rules.indexOfSelectedItem) else { return }
        prior = status.Rules[rules.indexOfSelectedItem]
        if !(cfg.projects + cfg.synced).contains(where: { $0.path == prior?.Root }) {
          guard let r = prior, ask("撤销已移除项目的授权？", r.Root + "\n设备  " + r.Device,
            ["取消", "撤销"]) == 1 else { return }
          applyGravity(root: r.Root, id: r.Device, mode: "off")
          return
        }
      }
    }
    let folders = cfg.projects + cfg.synced
    guard !folders.isEmpty else {
      _ = ask("没有可用项目", "先在 ThreadKite 中选择工作目录。")
      return
    }
    let form = NSView(frame: NSRect(x: 0, y: 0, width: 390, height: 114))
    let project = NSPopUpButton(frame: NSRect(x: 0, y: 80, width: 390, height: 30))
    project.addItems(withTitles: folders.map { $0.path })
    project.setAccessibilityLabel("授权项目")
    let device = NSPopUpButton(frame: NSRect(x: 0, y: 42, width: 390, height: 30))
    let owners = devices ?? []
    device.addItems(withTitles: owners.map { "\($0.Name) · \($0.ID.suffix(8))" })
    device.setAccessibilityLabel("已配对的机主设备")
    let manual = NSTextField(frame: device.frame)
    manual.placeholderString = "粘贴 32 位机主设备 ID"
    manual.setAccessibilityLabel("机主设备 ID")
    if prior == nil && devices?.isEmpty == true {
      _ = ask("请先配对手机", "点击控制面板中的「配对手机」，用机主设备扫码后再授权。")
      return
    }
    let usePicker = prior == nil && !owners.isEmpty
    let policy = NSPopUpButton(frame: NSRect(x: 0, y: 4, width: 390, height: 30))
    let options = [
      ("read", "发现项目对话 · 只读"),
      ("send", "发现项目对话 · 可发送和添加附件"),
      ("create", "仅新建和接续独立对话"),
      ("all", "发现项目对话、发送、添加附件和新建独立对话"),
      ("review", "发现和发送 · 逐次审批工具、下一步停止"),
      ("review-all", "逐次审批、下一步停止和新建独立对话"),
      ("off", "撤销这台设备的项目授权"),
    ]
    policy.addItems(withTitles: options.map { $0.1 })
    if let r = prior, let folder = folders.firstIndex(where: { $0.path == r.Root }),
      let mode = options.firstIndex(where: { $0.0 == r.Mode }) {
      project.selectItem(at: folder)
      manual.stringValue = r.Device
      project.isEnabled = false
      manual.isEditable = false
      policy.selectItem(at: mode)
    }
    policy.setAccessibilityLabel("项目权限")
    form.addSubview(project)
    if usePicker { form.addSubview(device) } else { form.addSubview(manual) }
    form.addSubview(policy)
    let hint = usePicker ? "选择已配对的机主设备。" : prior == nil ? "在手机「连接详情 → 设备与通知」复制本机设备 ID。" : ""
    guard ask("设置 Antigravity App",
      status.label + "\n" + hint + "仅选择可信项目。开启发现后，设备可查看该项目后续活动的主会话及其历史。",
      ["继续", "取消"], form) == 0 else { return }
    guard !usePicker || owners.indices.contains(device.indexOfSelectedItem) else { return }
    let id = usePicker ? owners[device.indexOfSelectedItem].ID
      : manual.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
    guard id.range(of: "^[0-9a-f]{32}$", options: .regularExpression) != nil,
      folders.indices.contains(project.indexOfSelectedItem),
      options.indices.contains(policy.indexOfSelectedItem)
    else {
      _ = ask("请检查设备 ID", "请填写 32 位设备 ID。不要粘贴配对链接或密钥。")
      return
    }
    let (mode, label) = options[policy.indexOfSelectedItem]
    if mode != "off", let devices, !devices.contains(where: { $0.ID == id }) {
      _ = ask("该设备已不在当前配对范围内", "请先撤销旧授权，再为当前机主设备添加权限。")
      return
    }
    let root = folders[project.indexOfSelectedItem].path
    var details: String
    switch mode {
    case "off":
      details = "保留已单独授权的会话和项目 Hooks。已提交的消息不会被撤回。"
    case "create":
      details = "在 Antigravity 自动化专属项目创建独立对话，不挂载此文件夹。发送会使用桌面账号额度。"
    default:
      details = "将创建本机自动化配置和项目 .agents/hooks.json，保留已有文件。请勿提交含本机路径的配置。"
        + (mode == "read" ? "" : "允许以用户身份发送，沿用桌面工具权限和账号额度。")
      if mode.hasPrefix("review") {
        details += "\n项目主会话的每次工具调用都可向该机主显示完整参数（可能含敏感信息）。同意本次可通过默认询问，显式权限规则仍有效。等待约 50 秒无人答复时拒绝本次调用。停止在调用边界生效。"
      }
      if mode == "all" || mode == "review-all" {
        details += "新建的独立对话位于自动化专属项目，不挂载此文件夹。"
      }
    }
    if mode != "off" {
      details += "\n\n更换权限模式会重建会话列表。项目对话需在电脑重新打开，旧独立对话仍可在电脑查看。"
    }
    guard ask(label, "项目  \(root)\n设备  \(id)\n\n\(details)",
      [mode == "off" ? "撤销" : "确认授权", "取消"]) == 0 else { return }
    applyGravity(root: root, id: id, mode: mode)
  }

  private func applyGravity(root: String, id: String, mode: String) {
    read(["threadline", "-antigravity-access", mode, "-antigravity-device", id, "-project", root]) { ok, text in
      if ok {
        _ = self.ask(mode == "off" ? "已撤销项目授权" : "已配置 Antigravity", text)
      } else {
        _ = self.ask("未能更新授权", "请检查本机自动化配置和目录权限。已有 .agents/hooks.json 时，请手动合并 ~/.threadkite-ag/\(mode.hasPrefix("review") ? "hooks.review.json" : "hooks.example.json") 中的 threadkite 项后重试。")
      }
    }
  }
}
