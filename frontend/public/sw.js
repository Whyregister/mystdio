const CACHE_PREFIX = 'mystdio-shell-'
const CACHE_NAME = CACHE_PREFIX + 'v1'
const PUBLIC_FILES = ['/logo.png', '/logo-192.png', '/favicon.svg', '/manifest.webmanifest']
const SPA_ROUTES = new Set(['/', '/launchpad', '/synmensis', '/settings'])
const isBuiltAsset = (path) => /^\/assets\/[a-z0-9_.-]+\.(?:js|css|woff2)$/i.test(path)

self.addEventListener('install', (event) => {
  event.waitUntil((async () => {
    const cache = await caches.open(CACHE_NAME)
    const shell = await fetch('/', { cache: 'reload', credentials: 'same-origin' })
    if (!shell.ok || !shell.headers.get('Content-Type')?.includes('text/html')) throw new Error('Deck shell unavailable')
    const html = await shell.clone().text()
    const assets = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)]
      .map((match) => match[1]).filter(isBuiltAsset)
    await cache.addAll([...new Set([...PUBLIC_FILES, ...assets])])
    await cache.put('/', shell)
    await self.skipWaiting()
  })())
})

self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    for (const name of await caches.keys()) {
      if (name.startsWith(CACHE_PREFIX) && name !== CACHE_NAME) await caches.delete(name)
    }
    await self.clients.claim()
  })())
})

self.addEventListener('fetch', (event) => {
  const request = event.request
  const url = new URL(request.url)
  const path = url.pathname
  if (request.method !== 'GET' || url.origin !== self.location.origin ||
      /^\/(?:api|uploads)(?:\/|$)/.test(path)) return

  if (request.mode === 'navigate' && SPA_ROUTES.has(path)) {
    event.respondWith(fetch(request).catch(async () => (await caches.open(CACHE_NAME)).match('/')))
    return
  }

  if (url.search || (!PUBLIC_FILES.includes(path) && !isBuiltAsset(path))) return
  event.respondWith(staticFile(request))
})

async function staticFile(request) {
  const cache = await caches.open(CACHE_NAME)
  const cached = await cache.match(request)
  if (cached) return cached
  const response = await fetch(request)
  if (response.ok && !response.redirected && !response.headers.get('Content-Type')?.includes('text/html')) {
    await cache.put(request, response.clone())
  }
  return response
}

