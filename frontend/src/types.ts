export type IconType = 'local' | 'url' | 'library' | 'letter' | 'emoji'

export interface AppItem {
  id: number
  title: string
  url: string
  groupName: string
  iconType: IconType
  iconValue: string
  iconColor: string
  description: string
  pinned: boolean
  monitor: boolean
  sortOrder: number
  openCount: number
  lastOpenedAt: number
  createdAt?: number
  updatedAt?: number
}

export interface DiskMetric {
  mount: string
  fstype: string
  total: number
  used: number
  usedPercent: number
}

export interface HistoryPoint {
  timestamp: number
  cpu: number
  memory: number
  netRxBps: number
  netTxBps: number
}

export interface SystemSnapshot {
  timestamp: number
  hostname: string
  os: string
  platform: string
  kernelVersion: string
  arch: string
  uptime: number
  cpuModel: string
  cpuCores: number
  cpuPercent: number
  load1: number
  load5: number
  load15: number
  memTotal: number
  memUsed: number
  memPercent: number
  diskTotal: number
  diskUsed: number
  diskPercent: number
  disks: DiskMetric[]
  netRxBps: number
  netTxBps: number
  netBytesRecv: number
  netBytesSent: number
  history: HistoryPoint[]
}

export interface ServiceStatus {
  appId: number
  title: string
  url: string
  online: boolean
  statusCode: number
  latencyMs: number
  checkedAt: number
}

export interface LibraryIconItem {
  name: string
  url: string
}

export interface TranslateResult {
  sourceText: string
  translatedText: string
  from: string
  to: string
  provider: string
  webUrl: string
}

export interface SsqDraw {
  code: string
  date: string
  red: string[]
  blue: string
  announcementUrl?: string
  stale: boolean
}

export interface AfflatusList {
  items: string[]
  mode: 'forgejo' | 'local'
  repo?: string
  branch?: string
}

export interface AfflatusDocument {
  path: string
  sha: string
  content: string
}

export interface TodoDocument {
  content: string
  sha: string
  mode: 'forgejo' | 'local'
  repo?: string
  branch?: string
  path: string
  updatedAt: number
}

export interface TodoOperation {
  op: 'add' | 'toggle' | 'delete'
  section?: string
  text?: string
  lineIndex?: number
  rawLine?: string
  completed?: boolean
}

export interface SearchEngine {
  id: string
  name: string
  placeholder: string
  searchUrl: (query: string) => string
  color: string
}
