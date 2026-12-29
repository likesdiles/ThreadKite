export interface Settings {
  Shared: boolean
  Terminal: boolean
  Sync: boolean
  Projectless: boolean
  Energy: 'off' | 'ac' | 'always'
  Folders: string[]
  Ports: string
  Network: 'lan' | 'saved' | 'file'
  SiteHost: string
  Contact: string
}
export interface Rule {
  Device: string
  Root: string
  Mode: string
  Sessions: number
  Projects?: number
  Workspaces?: number
  Skipped?: string[]
}
export interface State {
  TerminalAvailable: boolean
  DesktopConnected: boolean
  Settings: Settings
  SavedSite: string
  Synced: string[] | null
  SyncIssue: boolean
  Configured: boolean
  Managed: boolean
  Login: boolean
  Running: boolean
  RelayPending: boolean
  Starting: boolean
  Codex: boolean
  Address: string
  Problem: string
  Devices: { id: string; role: string; name: string; issued?: number }[]
  Gravity: { Configured: boolean; Online: boolean; UserHook?: boolean; Rules: Rule[] }
}
export interface Pairing {
  ID: string
  Image: string
  Fingerprint: string
}
interface Desktop {
  State(): Promise<State>
  OpenCodexGuide(): Promise<void>
  RetryCodex(): Promise<void>
  Discover(): Promise<string[]>
  ChooseFolder(): Promise<string>
  ChooseSite(): Promise<string>
  Save(settings: Settings, migrate: boolean): Promise<void>
  Enable(enabled: boolean): Promise<void>
  Login(enabled: boolean): Promise<void>
  Pair(): Promise<Pairing>
  CopyPairLink(id: string): Promise<void>
  CancelPair(id: string): Promise<void>
  ExportCertificate(): Promise<void>
  Revoke(id: string): Promise<void>
  RevokeAll(): Promise<void>
  Gravity(root: string, device: string, mode: string): Promise<string>
  OpenCodex(mode: 'cli' | 'desktop'): Promise<string>
  Diagnose(): Promise<string>
  Exit(): Promise<void>
}
// Scoped to this view. No HTTP endpoint or remote control binding.
export const native = window as unknown as {
  go: { main: { Desktop: Desktop } }
  runtime: { EventsOn: (name: string, callback: () => void) => void }
}
