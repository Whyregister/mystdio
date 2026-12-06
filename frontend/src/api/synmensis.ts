import { fetchJson } from './client'

export interface Device {
  id: string
  name: string
  keyPrefix: string
  userAgent: string
  createdAt: number
  lastUsedAt: number
  revokedAt: number
}

export interface AuthState {
  authEnabled: boolean
  authenticated: boolean
  needsBootstrap: boolean
  device: Pick<Device, 'id' | 'name' | 'keyPrefix'> | null
  settingsUnlocked: boolean
}

export interface Policy {
  webAllowSystemWrite: boolean
  gptEnabled: boolean
  gptReadDirs: string[]
  gptAllowRootDocs: boolean
  gptAllowDailyRead: boolean
  gptAllowSystemRead: boolean
  gptWriteDirs: string[]
  gptMaxDocChars: number
  publicBaseUrl: string
}

export interface Metadata {
  title: string
  tags: string[]
  status: string
  updatedAt: string
}

export interface FileDoc {
  path: string
  sha: string
  content: string
  readonly: boolean
  meta: Metadata
  updatedAt: number
  mode: string
}

export interface TreeItem extends Partial<Metadata> {
  path: string
  sha: string
  type: 'tree' | 'blob'
  size: number
}

export interface SearchItem extends Metadata {
  path: string
  snippet: string
}

export interface ReviewSummary {
  path: string
  date: string
  status: string
  totalProposals: number
  pendingCount: number
  acceptedCount: number
  rejectedCount: number
  ambiguousCount: number
}

export type Decision = 'accept' | 'reject' | 'pending'

export interface Review extends ReviewSummary {
  sha: string
  source: string[]
  proposals: {
    index: number
    heading: string
    decision: 'accepted' | 'rejected' | 'pending' | 'ambiguous'
    target: string
    reason: string
    op: string
    source: string
    suggestionRaw: string
  }[]
  appendices: { heading: string; content: string }[]
}

export interface IndexStatus {
  count: number
  lastTreeSha: string
  lastSyncAt: number
  lastCheckedAt: number
}

export interface SettingsStatus {
  unlocked: boolean
  passwordConfigured: boolean
  expiresAt: number
}

export interface NewDevice {
  device: Device
  deviceKey: string
  pairingToken: string
  pairingUrl: string
  pairingExpiresAt: number
}

export interface OAuthConnection {
  id: string
  clientId: string
  clientName: string
  resource: string
  scope: string
  createdAt: number
  lastUsedAt: number
  accessExpiresAt: number
  refreshExpiresAt: number
  revokedAt: number
}

export function jsonCall<T>(url: string, method = 'GET', data?: unknown): Promise<T> {
  return fetchJson<T>(url, {
    method,
    cache: 'no-store',
    ...(data === undefined ? {} : {
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }),
  })
}

export function repoURL(route: string, query?: Record<string, string>): string {
  return '/api/synmensis/' + route + (query ? '?' + new URLSearchParams(query).toString() : '')
}
