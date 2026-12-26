import AppKit

enum EnergyPolicy: String, CaseIterable {
  case off, ac, always
  var title: String {
    switch self {
    case .off: return "关闭"
    case .ac: return "仅接电时"
    case .always: return "包括使用电池时"
    }
  }
  static var file: URL { Profile.menu.appendingPathComponent("energy.json") }
  static var current: EnergyPolicy {
    guard let value = try? Profile.load(file, String.self) else { return .off }
    return EnergyPolicy(rawValue: value) ?? .off
  }
}

extension MenuController {
  func energyMenu(_ menu: NSMenu) {
    let current = EnergyPolicy.current
    let header = NSMenuItem(title: "任务期间防止自动睡眠", action: nil, keyEquivalent: "")
    let choices = NSMenu()
    for policy in EnergyPolicy.allCases {
      let item = choices.addItem(withTitle: policy.title, action: #selector(chooseEnergy(_:)), keyEquivalent: "")
      item.representedObject = policy.rawValue
      item.target = self
      item.state = current == policy ? .on : .off
    }
    choices.addItem(.separator())
    choices.addItem(withTitle: "只在已接入任务执行时生效，屏幕仍可关闭", action: nil, keyEquivalent: "")
    header.submenu = choices
    menu.addItem(header)
  }

  @objc func chooseEnergy(_ sender: NSMenuItem) {
    guard let raw = sender.representedObject as? String,
      let policy = EnergyPolicy(rawValue: raw), policy != EnergyPolicy.current else { return }
    if policy == .always && ask("使用电池时也保持唤醒？",
      "仅在已接入的 Codex 任务执行期间防止自动睡眠，可能增加电量消耗。屏幕仍可关闭。", ["开启", "取消"]) != 0 { return }
    do { try Profile.save(policy.rawValue, to: EnergyPolicy.file) }
    catch { _ = ask("未能保存睡眠选项", "请检查本机配置目录。") }
  }
}
