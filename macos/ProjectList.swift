import AppKit

struct ProjectSelection {
  private(set) var entries: [LocalProject]
  private(set) var visible: [LocalProject] = []
  var selected: Set<String>
  var query = ""
  var scope: Set<String>?

  init(fixed: [LocalProject]) {
    entries = fixed
    selected = Set(fixed.map(\.path))
    filter()
  }
  var picked: [LocalProject] { entries.filter { selected.contains($0.path) } }
  var allVisible: Bool { !visible.isEmpty && visible.allSatisfy { selected.contains($0.path) } }

  mutating func include(_ folders: [LocalProject], select: Bool = false) {
    var paths = Set(entries.map(\.path))
    for folder in folders where paths.insert(folder.path).inserted { entries.append(folder) }
    if select {
      selected.formUnion(folders.map(\.path))
      query = ""
    }
    filter()
  }

  mutating func filter() {
    let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
    visible = entries.filter { project in
      (scope?.contains(project.path) ?? true)
        && (term.isEmpty
          || project.name.localizedCaseInsensitiveContains(term)
          || project.path.localizedCaseInsensitiveContains(term))
    }
  }
  mutating func toggleVisible() {
    let clear = allVisible
    for item in visible {
      if clear { selected.remove(item.path) } else { selected.insert(item.path) }
    }
  }
}

// Reuse only the rows that fit in the viewport, including for large workspaces.
private final class ProjectRow: NSTableCellView {
  let check = NSButton(checkboxWithTitle: "", target: nil, action: nil)
  let name = NSTextField(labelWithString: "")
  let path = NSTextField(labelWithString: "")
  let badge = NSTextField(labelWithString: "仅机主同步")
  let folder = NSImageView()
  var id = ""

  init(width: CGFloat) {
    super.init(frame: NSRect(x: 0, y: 0, width: width, height: 48))
    identifier = NSUserInterfaceItemIdentifier("project")
    check.frame = NSRect(x: 10, y: 13, width: 22, height: 22)
    folder.frame = NSRect(x: 39, y: 12, width: 25, height: 24)
    folder.image = NSImage(systemSymbolName: "folder.fill", accessibilityDescription: nil)
    folder.symbolConfiguration = .init(pointSize: 21, weight: .regular)
    name.font = .systemFont(ofSize: 13, weight: .medium)
    name.lineBreakMode = .byTruncatingMiddle
    path.textColor = .secondaryLabelColor
    path.font = .systemFont(ofSize: 11)
    path.lineBreakMode = .byTruncatingMiddle
    badge.font = .systemFont(ofSize: 11)
    badge.textColor = .systemIndigo
    badge.alignment = .right
    for v: NSView in [check, folder, name, path, badge] { addSubview(v) }
  }
  required init?(coder: NSCoder) { fatalError() }
  override func layout() {
    super.layout()
    let w = max(0, bounds.width - (badge.isHidden ? 88 : 165))
    name.frame = NSRect(x: 76, y: 24, width: w, height: 18)
    path.frame = NSRect(x: 76, y: 6, width: w, height: 16)
    badge.frame = NSRect(x: bounds.width - 90, y: 15, width: 76, height: 17)
  }
}

extension ControlPanel: NSTableViewDataSource, NSTableViewDelegate, NSSearchFieldDelegate {
  func installList(_ host: NSView) {
    search.placeholderString = "搜索项目名或路径"
    search.delegate = self
    search.setAccessibilityLabel("筛选项目")
    let column = NSTableColumn(identifier: .init("folder"))
    column.width = host.bounds.width
    column.resizingMask = .autoresizingMask
    table.addTableColumn(column)
    table.columnAutoresizingStyle = .lastColumnOnlyAutoresizingStyle
    table.headerView = nil
    table.rowHeight = 48
    table.intercellSpacing = NSSize(width: 0, height: 1)
    table.selectionHighlightStyle = .none
    table.style = .plain
    table.gridStyleMask = .solidHorizontalGridLineMask
    table.gridColor = .separatorColor
    table.backgroundColor = .clear
    table.delegate = self
    table.dataSource = self
    table.target = self
    table.action = #selector(toggleRow)
    let menu = NSMenu()
    menu.addItem(withTitle: "在 Finder 中显示", action: #selector(revealProject), keyEquivalent: "")
      .target = self
    table.menu = menu
    table.setAccessibilityLabel("选择手机可访问的固定项目")
    let scroll = NSScrollView(frame: host.bounds.insetBy(dx: 1, dy: 1))
    scroll.autoresizingMask = [.width, .height]
    scroll.hasVerticalScroller = true
    scroll.drawsBackground = false
    scroll.autohidesScrollers = true
    scroll.documentView = table
    host.addSubview(scroll)
    empty.autoresizingMask = [.width, .minYMargin, .maxYMargin]
    empty.frame = NSRect(x: 5, y: host.bounds.midY - 10, width: host.bounds.width - 10, height: 20)
    empty.textColor = .secondaryLabelColor
    empty.alignment = .center
    host.addSubview(empty)
    refreshList()
  }

  func numberOfRows(in tableView: NSTableView) -> Int { selection.visible.count }
  func tableView(_ tableView: NSTableView, viewFor column: NSTableColumn?, row: Int) -> NSView? {
    let cell =
      tableView.makeView(withIdentifier: .init("project"), owner: nil) as? ProjectRow
      ?? ProjectRow(width: tableView.bounds.width)
    let item = selection.visible[row]
    cell.id = item.path
    cell.name.stringValue = item.name
    cell.path.stringValue =
      item.path.hasPrefix(Profile.home + "/")
      ? "~" + item.path.dropFirst(Profile.home.count) : item.path
    cell.toolTip = item.path
    let selected = selection.selected.contains(item.path)
    cell.check.state = selected ? .on : .off
    cell.check.target = self
    cell.check.action = #selector(toggleCheck(_:))
    cell.check.setAccessibilityLabel("共享 " + item.name + " " + item.path)
    cell.badge.isHidden = selected || !synced.contains(item.path)
    cell.folder.contentTintColor = selected ? .systemBlue : .tertiaryLabelColor
    cell.needsLayout = true
    return cell
  }
  func controlTextDidChange(_ obj: Notification) {
    if let field = obj.object as? NSTextField, field === ports { edit(); return }
    selection.query = search.stringValue
    selection.filter()
    refreshList()
    if !selection.visible.isEmpty { table.scrollRowToVisible(0) }
  }
  @objc private func revealProject() {
    guard selection.visible.indices.contains(table.clickedRow) else { return }
    NSWorkspace.shared.activateFileViewerSelecting([
      URL(fileURLWithPath: selection.visible[table.clickedRow].path)
    ])
  }
  @objc func filterProjects() {
    refreshList()
    if !selection.visible.isEmpty { table.scrollRowToVisible(0) }
  }
  @objc func selectAllVisible() {
    selection.toggleVisible()
    refreshList()
  }
  @objc private func toggleRow() {
    let row = table.clickedRow
    guard selection.visible.indices.contains(row) else { return }
    let id = selection.visible[row].path
    if selection.selected.remove(id) == nil { selection.selected.insert(id) }
    refreshList()
  }
  @objc private func toggleCheck(_ sender: NSButton) {
    guard let cell = sender.superview as? ProjectRow else { return }
    if sender.state == .on {
      selection.selected.insert(cell.id)
    } else {
      selection.selected.remove(cell.id)
    }
    refreshList()
  }
  @objc func addFolders() {
    let picker = NSOpenPanel()
    picker.message = "选择一个或多个本机项目目录"
    picker.canChooseDirectories = true
    picker.canChooseFiles = false
    picker.allowsMultipleSelection = true
    guard picker.runModal() == .OK else { return }
    let chosen = LocalProject.folders(picker.urls.map(\.path))
    guard !chosen.isEmpty else {
      report("请选取具体项目文件夹，不能添加整个主目录。")
      return
    }
    search.stringValue = ""
    filter.selectedSegment = 0
    selection.include(chosen, select: true)
    refreshList()
    if let last = chosen.last, let row = selection.visible.firstIndex(of: last) {
      table.scrollRowToVisible(row)
    }
  }
  func refreshList() {
    switch filter.selectedSegment {
    case 1: selection.scope = selection.selected
    case 2: selection.scope = synced.subtracting(selection.selected)
    default: selection.scope = nil
    }
    selection.filter()
    table.reloadData()
    empty.isHidden = !selection.visible.isEmpty
    if !search.stringValue.isEmpty {
      empty.stringValue = "没有匹配的项目"
    } else if filter.selectedSegment == 2 {
      empty.stringValue = "暂无自动同步项目"
    } else if filter.selectedSegment == 1 {
      empty.stringValue = "请在「全部」中勾选固定共享项目"
    } else {
      empty.stringValue = "未找到本地项目，请添加文件夹"
    }
    count.stringValue =
      "固定 \(selection.selected.count)  ·  自动同步 \(synced.subtracting(selection.selected).count)"
    all.isHidden = filter.selectedSegment == 2
    manageSync.isHidden = !all.isHidden || owner.config?.ownerManifest == nil
    all.title = selection.allVisible ? "取消全选" : "全选"
    all.isEnabled = !selection.visible.isEmpty
    all.toolTip = "仅影响当前筛选出的项目"
    edit()
  }
}
