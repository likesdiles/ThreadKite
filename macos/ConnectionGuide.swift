import AppKit

extension MenuController {
  @objc func connectionGuide() {
    let path = ask("免服务器连接", "手机和 Mac 需要能直接互访。请选择你现在使用的网络。", ["同一 Wi-Fi", "不同网络", "取消"])
    guard path == 0 || path == 1 else { return }
    if path == 1 {
      guard ask("通过自己的网络连接", "已有家庭或办公 VPN 时，先让手机接入能访问这台 Mac 局域网地址的网络，再按局域网方式配对。只使用虚拟地址的网络可能无法被发现。\n\n没有可互访的网络时，请先把两台设备接到同一 Wi-Fi。不要把局域网端口直接暴露到公网。", ["继续局域网设置", "稍后"]) == 0 else { return }
    }
    guard config?.relay == false, enabled, ready else {
      let detail = config?.relay == false && !enabled
        ? "先从菜单栏恢复手机入口，等连接就绪后再打开向导。"
        : "在控制窗口勾选项目，选择「局域网 · 同一 Wi-Fi 下使用」，确认后启用或保存。切换现有站点可能需要重新配对。等入口就绪后，再打开向导。"
      if ask("设置局域网入口", detail, ["打开控制窗口", "稍后"]) == 0 {
        if let panel {
          panel.window.makeKeyAndOrderFront(nil)
          panel.window.makeFirstResponder(panel.network)
        } else { configure() }
      }
      return
    }
    let action = ask("信任这台 Mac 并扫码", "局域网自签证书请用支持它的手机浏览器扫码。Android 原生应用要求系统信任的 HTTPS 证书，手动安装用户证书可能无效。\n\n首次连接仅传输公开证书，核对指纹后信任。iPhone 还需开启根证书信任。\n\n扫码后检查项目列表。无法连接时，请检查访客网络隔离、Mac 防火墙和电脑休眠状态。", ["显示证书并配对", "已信任，直接扫码", "取消"])
    if action == 0 { showCertificate(resumePairing: true) }
    if action == 1 { pair() }
  }
}
