import type {
  AppItem,
  LibraryIconItem,
  ServiceStatus,
  SystemSnapshot,
  TranslateResult,
} from '../types'

const STORAGE_KEY = 'mystdio_deck_apps_v2'
const ADMIN_PASS_KEY = 'mystdio_deck_admin_pass'

let backendOnline = false
let authEnabled = false

const DEFAULT_DEMO_APPS: AppItem[] = [
  {
    id: 1,
    title: 'GitHub',
    url: 'https://github.com',
    groupName: '开发工具',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/github-light.png',
    iconColor: '#334155',
    description: '代码托管与开源社区',
    pinned: true,
    monitor: true,
    sortOrder: 1,
    openCount: 12,
    lastOpenedAt: Date.now() - 10_000,
  },
  {
    id: 2,
    title: '哔哩哔哩',
    url: 'https://www.bilibili.com',
    groupName: '常用网站',
    iconType: 'letter',
    iconValue: 'B',
    iconColor: '#ec4899',
    description: '视频与学习社区',
    pinned: true,
    monitor: false,
    sortOrder: 2,
    openCount: 9,
    lastOpenedAt: Date.now() - 40_000,
  },
  {
    id: 3,
    title: 'ChatGPT',
    url: 'https://chatgpt.com',
    groupName: 'AI 工具',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/chatgpt.png',
    iconColor: '#10b981',
    description: 'AI 对话助手',
    pinned: true,
    monitor: false,
    sortOrder: 3,
    openCount: 8,
    lastOpenedAt: Date.now() - 80_000,
  },
  {
    id: 4,
    title: 'Docker Hub',
    url: 'https://hub.docker.com',
    groupName: '服务器',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/docker.png',
    iconColor: '#0ea5e9',
    description: '容器镜像仓库',
    pinned: false,
    monitor: true,
    sortOrder: 4,
    openCount: 5,
    lastOpenedAt: Date.now() - 120_000,
  },
  {
    id: 5,
    title: 'Cloudflare',
    url: 'https://dash.cloudflare.com',
    groupName: '服务器',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/cloudflare.png',
    iconColor: '#f97316',
    description: 'DNS 与边缘安全网络',
    pinned: false,
    monitor: true,
    sortOrder: 5,
    openCount: 4,
    lastOpenedAt: Date.now() - 240_000,
  },
  {
    id: 6,
    title: '有道翻译',
    url: 'https://fanyi.youdao.com',
    groupName: '常用网站',
    iconType: 'letter',
    iconValue: '译',
    iconColor: '#ef4444',
    description: '网易有道在线翻译',
    pinned: false,
    monitor: false,
    sortOrder: 6,
    openCount: 3,
    lastOpenedAt: Date.now() - 360_000,
  },
  {
    id: 7,
    title: 'Portainer',
    url: 'http://localhost:9000',
    groupName: '服务器',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/portainer.png',
    iconColor: '#38bdf8',
    description: 'Docker 可视化管理',
    pinned: false,
    monitor: false,
    sortOrder: 7,
    openCount: 2,
    lastOpenedAt: 0,
  },
  {
    id: 8,
    title: 'Grafana',
    url: 'http://localhost:3000',
    groupName: '服务器',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/grafana.png',
    iconColor: '#f59e0b',
    description: '指标监控可视化',
    pinned: false,
    monitor: false,
    sortOrder: 8,
    openCount: 1,
    lastOpenedAt: 0,
  },
  {
    id: 9,
    title: 'YouTube',
    url: 'https://www.youtube.com',
    groupName: '常用网站',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/youtube.png',
    iconColor: '#dc2626',
    description: '视频平台',
    pinned: false,
    monitor: false,
    sortOrder: 9,
    openCount: 0,
    lastOpenedAt: 0,
  },
  {
    id: 10,
    title: 'Notion',
    url: 'https://www.notion.so',
    groupName: '开发工具',
    iconType: 'library',
    iconValue: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/notion.png',
    iconColor: '#64748b',
    description: '笔记与知识库',
    pinned: false,
    monitor: false,
    sortOrder: 10,
    openCount: 0,
    lastOpenedAt: 0,
  },
]

const FALLBACK_ICON_SLUGS = [
  'github-light', 'gitlab', 'gitea', 'docker', 'portainer', 'nginx', 'nginx-proxy-manager',
  'cloudflare', 'chatgpt', 'claude-ai', 'google-gemini', 'youtube', 'spotify', 'netflix', 'plex',
  'jellyfin', 'emby', 'grafana', 'prometheus', 'uptime-kuma', 'home-assistant', 'proxmox',
  'truenas', 'synology', 'nextcloud', 'immich', 'alist', 'qbittorrent', 'transmission',
  'vscode', 'notion', 'obsidian', 'telegram', 'discord', 'slack', 'reddit', 'steam',
  'google', 'google-drive', 'gmail', 'tailscale', 'wireguard', 'adguard-home', 'pi-hole',
  'vaultwarden', 'traefik', 'caddy', 'mysql', 'postgresql', 'redis', 'mongodb', 'minio',
  'kubernetes', 'linux', 'ubuntu', 'debian', 'homarr', 'homepage',
]

export function getAdminPassword(): string {
  return localStorage.getItem(ADMIN_PASS_KEY) || ''
}

export function setAdminPassword(pass: string): void {
  if (pass) {
    localStorage.setItem(ADMIN_PASS_KEY, pass)
  } else {
    localStorage.removeItem(ADMIN_PASS_KEY)
  }
}

export function isBackendOnline(): boolean {
  return backendOnline
}

export function isAuthEnabled(): boolean {
  return authEnabled
}

function authHeaders(extra?: Record<string, string>): HeadersInit {
  const headers: Record<string, string> = { ...(extra || {}) }
  const pass = getAdminPassword()
  if (pass) {
    headers['X-Admin-Password'] = pass
  }
  return headers
}

async function fetchJson<T>(input: string, init?: RequestInit): Promise<T> {
  const res = await fetch(input, {
    ...init,
    headers: authHeaders(init?.headers as Record<string, string> | undefined),
  })
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const data = await res.json()
      if (data?.error) msg = data.error
    } catch {
      // ignore
    }
    const err = new Error(msg) as Error & { status?: number }
    err.status = res.status
    throw err
  }
  return res.json() as Promise<T>
}

function loadDemoApps(): AppItem[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      if (Array.isArray(parsed) && parsed.length > 0) return parsed
    }
  } catch {
    // ignore
  }
  localStorage.setItem(STORAGE_KEY, JSON.stringify(DEFAULT_DEMO_APPS))
  return [...DEFAULT_DEMO_APPS]
}

function saveDemoApps(items: AppItem[]) {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(items))
}

export async function checkBackendHealth(): Promise<{ online: boolean; authEnabled: boolean }> {
  try {
    const ctrl = new AbortController()
    const timer = setTimeout(() => ctrl.abort(), 1800)
    const res = await fetch('/api/health', { signal: ctrl.signal })
    clearTimeout(timer)
    if (res.ok) {
      const data = await res.json()
      backendOnline = true
      authEnabled = Boolean(data.authEnabled)
      return { online: true, authEnabled }
    }
  } catch {
    // offline fallback
  }
  backendOnline = false
  authEnabled = false
  return { online: false, authEnabled: false }
}

export async function listApps(): Promise<AppItem[]> {
  if (backendOnline) {
    const data = await fetchJson<{ items: AppItem[] }>('/api/apps')
    return data.items || []
  }
  return loadDemoApps()
}

export async function createApp(payload: Omit<AppItem, 'id' | 'openCount' | 'lastOpenedAt'>): Promise<AppItem> {
  if (backendOnline) {
    return fetchJson<AppItem>('/api/apps', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    })
  }
  const items = loadDemoApps()
  const maxId = items.reduce((m, it) => Math.max(m, it.id), 0)
  const created: AppItem = {
    ...payload,
    id: maxId + 1,
    openCount: 0,
    lastOpenedAt: 0,
    createdAt: Date.now(),
    updatedAt: Date.now(),
  }
  items.push(created)
  saveDemoApps(items)
  return created
}

export async function updateApp(id: number, payload: Partial<AppItem>): Promise<AppItem> {
  if (backendOnline) {
    return fetchJson<AppItem>(`/api/apps/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    })
  }
  const items = loadDemoApps()
  const idx = items.findIndex((i) => i.id === id)
  if (idx === -1) throw new Error('应用不存在')
  items[idx] = { ...items[idx], ...payload, updatedAt: Date.now() }
  saveDemoApps(items)
  return items[idx]
}

export async function deleteApp(id: number): Promise<void> {
  if (backendOnline) {
    await fetchJson(`/api/apps/${id}`, { method: 'DELETE' })
    return
  }
  const items = loadDemoApps().filter((i) => i.id !== id)
  saveDemoApps(items)
}

export async function recordAppOpen(id: number): Promise<AppItem | null> {
  if (backendOnline) {
    return fetchJson<AppItem>(`/api/apps/${id}/open`, { method: 'POST' })
  }
  const items = loadDemoApps()
  const idx = items.findIndex((i) => i.id === id)
  if (idx === -1) return null
  items[idx] = {
    ...items[idx],
    openCount: (items[idx].openCount || 0) + 1,
    lastOpenedAt: Date.now(),
  }
  saveDemoApps(items)
  return items[idx]
}

export async function toggleAppPin(id: number, pinned: boolean): Promise<AppItem> {
  if (backendOnline) {
    return fetchJson<AppItem>(`/api/apps/${id}/pin`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pinned }),
    })
  }
  return updateApp(id, { pinned })
}

export async function clearAppRecent(id: number): Promise<AppItem> {
  if (backendOnline) {
    return fetchJson<AppItem>(`/api/apps/${id}/clear-recent`, { method: 'POST' })
  }
  return updateApp(id, { lastOpenedAt: 0 })
}

// Live demo telemetry generator when Go backend is offline (local preview mode)
const demoHistory: SystemSnapshot['history'] = []
let demoCpu = 24
let demoMem = 48
let demoRx = 420 * 1024
let demoTx = 140 * 1024
let demoTotalRx = 18.4 * 1024 ** 3
let demoTotalTx = 6.2 * 1024 ** 3
const demoBootAt = Date.now() - 14 * 86400 * 1000 - 5 * 3600 * 1000

function nextDemoSnapshot(): SystemSnapshot {
  demoCpu = Math.max(6, Math.min(88, demoCpu + (Math.random() - 0.48) * 9))
  demoMem = Math.max(32, Math.min(82, demoMem + (Math.random() - 0.5) * 2.4))
  demoRx = Math.max(24 * 1024, Math.min(8.5 * 1024 * 1024, demoRx + (Math.random() - 0.48) * 320 * 1024))
  demoTx = Math.max(12 * 1024, Math.min(3.5 * 1024 * 1024, demoTx + (Math.random() - 0.48) * 140 * 1024))
  demoTotalRx += demoRx * 2
  demoTotalTx += demoTx * 2

  const now = Date.now()
  demoHistory.push({
    timestamp: now,
    cpu: Number(demoCpu.toFixed(1)),
    memory: Number(demoMem.toFixed(1)),
    netRxBps: Math.round(demoRx),
    netTxBps: Math.round(demoTx),
  })
  if (demoHistory.length > 30) demoHistory.shift()

  const memTotal = 16 * 1024 ** 3
  const memUsed = Math.round((memTotal * demoMem) / 100)
  const diskTotal = 256 * 1024 ** 3
  const diskUsed = Math.round(diskTotal * 0.436)

  return {
    timestamp: now,
    hostname: 'mystdio-vps-01',
    os: 'linux',
    platform: 'Ubuntu 24.04 LTS (预览模拟)',
    kernelVersion: '6.8.0-49-generic',
    arch: 'amd64',
    uptime: Math.floor((now - demoBootAt) / 1000),
    cpuModel: 'AMD EPYC 7K62 · 4 vCPU',
    cpuCores: 4,
    cpuPercent: Number(demoCpu.toFixed(1)),
    load1: Number((demoCpu / 32).toFixed(2)),
    load5: Number((demoCpu / 35).toFixed(2)),
    load15: Number((demoCpu / 40).toFixed(2)),
    memTotal,
    memUsed,
    memPercent: Number(demoMem.toFixed(1)),
    diskTotal,
    diskUsed,
    diskPercent: 43.6,
    disks: [
      { mount: '/', fstype: 'ext4', total: diskTotal, used: diskUsed, usedPercent: 43.6 },
      { mount: '/data', fstype: 'xfs', total: 512 * 1024 ** 3, used: 168 * 1024 ** 3, usedPercent: 32.8 },
    ],
    netRxBps: Math.round(demoRx),
    netTxBps: Math.round(demoTx),
    netBytesRecv: Math.round(demoTotalRx),
    netBytesSent: Math.round(demoTotalTx),
    history: [...demoHistory],
  }
}

export async function getSystemMetrics(): Promise<SystemSnapshot> {
  if (backendOnline) {
    return fetchJson<SystemSnapshot>('/api/monitor/system')
  }
  return nextDemoSnapshot()
}

export async function getServiceStatuses(apps: AppItem[]): Promise<ServiceStatus[]> {
  if (backendOnline) {
    const data = await fetchJson<{ items: ServiceStatus[] }>('/api/monitor/services')
    return data.items || []
  }
  return apps
    .filter((a) => a.monitor)
    .map((a) => ({
      appId: a.id,
      title: a.title,
      url: a.url,
      online: true,
      statusCode: 200,
      latencyMs: Math.round(28 + Math.random() * 95),
      checkedAt: Date.now(),
    }))
}

export async function fetchSiteIcon(url: string): Promise<{ iconType: 'local' | 'url'; iconValue: string; title?: string }> {
  if (backendOnline) {
    return fetchJson('/api/icons/fetch', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ url }),
    })
  }
  // In local Vite dev mode, call Node server-side fetcher (no CORS, China-friendly)
  const res = await fetch('/_dev/fetch-icon', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url }),
  })
  const data = await res.json()
  if (!res.ok) {
    throw new Error(data?.error || '未能抓取到该网站图标')
  }
  return data
}

export async function searchLibraryIcons(query: string): Promise<LibraryIconItem[]> {
  if (backendOnline) {
    const data = await fetchJson<{ items: LibraryIconItem[] }>(
      `/api/icons/search?q=${encodeURIComponent(query)}&limit=36`,
    )
    return data.items || []
  }
  const q = query.trim().toLowerCase()
  const filtered = q
    ? FALLBACK_ICON_SLUGS.filter((s) => s.includes(q))
    : FALLBACK_ICON_SLUGS
  return filtered.slice(0, 36).map((name) => ({
    name,
    url: `https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/${name}.png`,
  }))
}

export async function cacheLibraryIcon(url: string): Promise<{ iconType: 'local' | 'library'; iconValue: string }> {
  if (backendOnline) {
    try {
      return await fetchJson('/api/icons/cache', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url }),
      })
    } catch {
      return { iconType: 'library', iconValue: url }
    }
  }
  return { iconType: 'library', iconValue: url }
}

export async function uploadIconFile(file: File): Promise<{ iconType: 'local' | 'url'; iconValue: string }> {
  if (backendOnline) {
    const fd = new FormData()
    fd.append('file', file)
    return fetchJson('/api/icons/upload', {
      method: 'POST',
      body: fd,
    })
  }
  // Preview fallback: store small data URL
  const dataUrl = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('读取图片失败'))
    reader.readAsDataURL(file)
  })
  return { iconType: 'url', iconValue: dataUrl }
}

export async function translateText(
  text: string,
  from: string,
  to: string,
): Promise<TranslateResult> {
  if (backendOnline) {
    return fetchJson<TranslateResult>('/api/translate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ text, from, to }),
    })
  }

  // Local Vite dev server proxies Youdao free translate directly (with MyMemory fallback)
  try {
    const devRes = await fetch('/_dev/translate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ text, from, to }),
    })
    if (devRes.ok) {
      return (await devRes.json()) as TranslateResult
    }
  } catch {
    // fallback below
  }

  const hasZh = /[\u4e00-\u9fa5]/.test(text)
  const resolvedFrom = from === 'auto' ? (hasZh ? 'zh' : 'en') : from
  const resolvedTo = to === 'auto' ? (resolvedFrom === 'zh' ? 'en' : 'zh') : to
  const mapLang = (l: string) => (l === 'zh' ? 'zh-CN' : l)
  const pair = `${mapLang(resolvedFrom)}|${mapLang(resolvedTo)}`

  const res = await fetch(
    `https://api.mymemory.translated.net/get?q=${encodeURIComponent(text)}&langpair=${encodeURIComponent(pair)}`,
  )
  const data = await res.json()
  if (data?.responseStatus === 200 && data?.responseData?.translatedText) {
    return {
      sourceText: text,
      translatedText: data.responseData.translatedText,
      from: resolvedFrom,
      to: resolvedTo,
      provider: '备用免费翻译 (MyMemory)',
      webUrl: 'https://fanyi.youdao.com/',
    }
  }
  throw new Error('翻译请求失败，请点击右侧跳转至有道翻译网页')
}
