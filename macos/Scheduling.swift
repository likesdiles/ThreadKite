import Foundation

extension MenuController {
  // Child exit handlers wake the controller. Only transitions and opt-in
  // project discovery need a timer, and there is at most one pending wakeup.
  func planWake() {
    timer?.invalidate()
    timer = nil
    publish()
    guard enabled, let cfg = config, !settingUp, !probing, !terminating else { return }
    let now = Date()
    var next: Date?
    if retryAt > now {
      next = retryAt
    } else if waitingForQuit {
      next = now.addingTimeInterval(3)
    } else if !ready || agent?.isRunning != true || requestOpen || showPair
      || daemon?.isRunning == false
    {
      next = now.addingTimeInterval(0.75)
    }
    if cfg.ownerManifest != nil && !syncing {
      next = min(next ?? .distantFuture, syncDue)
    }
    guard let next else { return }
    let delay = max(0.05, next.timeIntervalSince(now))
    timer = Timer.scheduledTimer(withTimeInterval: delay, repeats: false) { [weak self] _ in
      self?.poll()
    }
    timer?.tolerance = min(1.5, delay * 0.1)
  }

  func refreshProjects(_ cfg: Settings) {
    guard !syncing else { return }
    syncDue = Date().addingTimeInterval(12)
    let stamp = ProjectRevision(cfg)
    // A directory can move or disappear without any change to the index.
    guard stamp != revision || Date() >= revalidateAt else { return }
    syncing = true
    let token = epoch
    DispatchQueue.global(qos: .utility).async { [weak self] in
      let known = autoreleasepool { Profile.discovered(for: cfg) }
      DispatchQueue.main.async { [weak self] in
        guard let self else { return }
        self.syncing = false
        defer { self.planWake() }
        guard self.enabled, !self.terminating, self.epoch == token, self.config == cfg else {
          return
        }
        guard stamp == ProjectRevision(cfg) else {
          self.syncDue = Date().addingTimeInterval(1)
          return
        }
        guard let known else {
          self.syncIssue = true
          return
        }
        do {
          try cfg.sync(known)
          self.revision = ProjectRevision(cfg)
          self.revalidateAt = Date().addingTimeInterval(300)
          self.syncIssue = false
          self.publish(refresh: true)
        } catch {
          self.syncIssue = true
        }
      }
    }
  }
}
