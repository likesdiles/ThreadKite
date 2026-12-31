export type ComposerCommandId =
  | 'new'
  | 'model'
  | 'git'
  | 'files'
  | 'shell'
  | 'preview'
  | 'rename'
  | 'stop'
  | 'clear'

export interface ComposerCommand {
  id: ComposerCommandId
  name: string
  description: string
  ownerOnly?: boolean
  takesArg?: boolean
}

export interface ComposerMenuItem {
  id: string
  label: string
  detail?: string
  commandId?: ComposerCommandId
  path?: string
}

export interface ComposerCapabilities {
  owner: boolean
  project: boolean
  lab: boolean
  overview: boolean
  terminal: boolean
  preview: boolean
  control: boolean
  writableChat: boolean
  running: boolean
}

export type ComposerTrigger =
  | { type: 'command'; query: string; arg: string; start: number; end: number }
  | { type: 'file'; query: string; start: number; end: number }

const COMMANDS: ComposerCommand[] = [
  { id: 'new', name: 'new', description: '新建会话' },
  { id: 'model', name: 'model', description: '选择模型与思考强度' },
  { id: 'git', name: 'git', description: '查看 Git 改动', ownerOnly: true },
  { id: 'files', name: 'files', description: '浏览项目文件', ownerOnly: true },
  { id: 'shell', name: 'shell', description: '打开本机终端', ownerOnly: true },
  { id: 'preview', name: 'preview', description: '打开网页预览', ownerOnly: true },
  { id: 'rename', name: 'rename', description: '重命名当前会话（支持 /rename 新名称）', takesArg: true },
  { id: 'stop', name: 'stop', description: '中断当前运行中的任务' },
  { id: 'clear', name: 'clear', description: '清空草稿内容' },
]

export function isCommandAvailable(cmd: ComposerCommand, cap: ComposerCapabilities): boolean {
  if (cmd.ownerOnly && !cap.owner) return false
  switch (cmd.id) {
    case 'new':
      return cap.project && cap.control
    case 'model':
      return !cap.running
    case 'git':
    case 'files':
      return cap.owner && !cap.overview && cap.project && !cap.lab
    case 'shell':
      return cap.owner && !cap.overview && cap.terminal
    case 'preview':
      return cap.preview
    case 'rename':
      return cap.writableChat && !cap.lab
    case 'stop':
      return cap.running
    case 'clear':
      return true
  }
}

export function detectComposerTrigger(
  text: string,
  caret: number,
  canSearchFiles: boolean,
): ComposerTrigger | null {
  const pos = Math.max(0, Math.min(caret, text.length))
  const before = text.slice(0, pos)

  // 1. Leading /command at the start of the composer (first line only)
  if (text.startsWith('/') && !before.includes('\n')) {
    const firstLineEnd = text.indexOf('\n')
    const firstLine = firstLineEnd === -1 ? text : text.slice(0, firstLineEnd)
    const space = firstLine.search(/\s/)
    if (space === -1) {
      return {
        type: 'command',
        query: firstLine.slice(1).toLowerCase(),
        arg: '',
        start: 0,
        end: firstLine.length,
      }
    }
    const name = firstLine.slice(1, space).toLowerCase()
    if (name === 'rename') {
      return {
        type: 'command',
        query: name,
        arg: firstLine.slice(space + 1).trim(),
        start: 0,
        end: firstLine.length,
      }
    }
    // Other slash commands do not take inline arguments; fall through in case user typed @file later
  }

  // 2. @<query> file mention at the caret (owner with project workspace only)
  if (!canSearchFiles) return null
  const at = before.lastIndexOf('@')
  if (at === -1) return null
  if (at > 0 && !/\s/.test(before[at - 1])) return null
  const query = before.slice(at + 1)
  if (/\s/.test(query)) return null
  return {
    type: 'file',
    query,
    start: at,
    end: pos,
  }
}

export function filterCommands(
  query: string,
  arg: string,
  cap: ComposerCapabilities,
): ComposerMenuItem[] {
  const q = query.trim().toLowerCase()
  const available = COMMANDS.filter((cmd) => isCommandAvailable(cmd, cap))
  const matched = q
    ? available.filter(
        (cmd) => cmd.name.startsWith(q) || cmd.name.includes(q) || cmd.description.includes(q),
      )
    : available
  matched.sort((a, b) => {
    const aPrefix = a.name.startsWith(q) ? 0 : 1
    const bPrefix = b.name.startsWith(q) ? 0 : 1
    return aPrefix - bPrefix
  })
  return matched.map((cmd) => ({
    id: 'cmd:' + cmd.id,
    label: '/' + cmd.name,
    detail:
      cmd.id === 'rename' && arg
        ? `重命名为「${arg}」`
        : cmd.description,
    commandId: cmd.id,
  }))
}

export function parseSlashSubmission(
  text: string,
  cap: ComposerCapabilities,
): { id: ComposerCommandId; arg: string } | null {
  const trimmed = text.trim()
  if (!trimmed.startsWith('/') || trimmed.includes('\n')) return null
  const space = trimmed.search(/\s/)
  const name = (space === -1 ? trimmed.slice(1) : trimmed.slice(1, space)).toLowerCase()
  const arg = space === -1 ? '' : trimmed.slice(space + 1).trim()
  const cmd = COMMANDS.find((c) => c.name === name)
  if (!cmd || !isCommandAvailable(cmd, cap)) return null
  if (arg && !cmd.takesArg) return null
  return { id: cmd.id, arg }
}

export function applyFileMention(
  text: string,
  start: number,
  end: number,
  path: string,
): { text: string; caret: number } {
  const before = text.slice(0, start)
  const after = text.slice(end)
  const suffix = after.startsWith(' ') ? '' : ' '
  const inserted = '@' + path + suffix
  return {
    text: before + inserted + after,
    caret: before.length + inserted.length,
  }
}
