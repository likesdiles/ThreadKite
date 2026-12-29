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
  func chooseEnergy(_ policy: EnergyPolicy) {
    guard policy != EnergyPolicy.current else { return }
    if policy == .always && ask("使用电池时也保持唤醒？",
      "仅在已接入的 Codex 任务执行期间防止自动睡眠，可能增加电量消耗。屏幕仍可关闭。", ["开启", "取消"]) != 0 { return }
    do { try Profile.save(policy.rawValue, to: EnergyPolicy.file) }
    catch { _ = ask("未能保存睡眠选项", "请检查本机配置目录。") }
  }
}
