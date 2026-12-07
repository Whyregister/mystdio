<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { jsonCall, type AuthState } from './api/synmensis'
import type { AppItem, ServiceStatus, SystemSnapshot } from './types'
import {
  checkBackendHealth,
  clearAppRecent,
  createApp,
  deleteApp,
  getServiceStatuses,
  getSystemMetrics,
  listApps,
  recordAppOpen,
  toggleAppPin,
  updateApp,
} from './api/client'
import LeftDock from './components/LeftDock.vue'
import PageDashboard from './components/PageDashboard.vue'
import PageLaunchpad from './components/PageLaunchpad.vue'
import AppModal from './components/AppModal.vue'
import DeviceLoginGate from './components/DeviceLoginGate.vue'
import PageSynmensis, { type KnowledgeMobileAction, type KnowledgeMobileNavState } from './components/PageSynmensis.vue'
import PageSettings from './components/PageSettings.vue'

const pages = [
  { path: '/', title: '控制面板' },
  { path: '/launchpad', title: '网页图标' },
  { path: '/synmensis', title: '知识库' },
  { path: '/settings', title: '设置' },
]

function pageFromLocation() {
  const pathname = location.pathname.replace(/\/$/, '') || '/'
  return Math.max(0, pages.findIndex((page) => page.path === pathname))
}

const currentPage = ref(pageFromLocation())
const visited = ref(new Set([currentPage.value]))
const auth = ref<AuthState | null>(null)
const sessionReady = ref(false)
const offline = ref(false)
const loginNeeded = ref(false)
const pairError = ref('')
const isMobile = ref(typeof window !== 'undefined' ? window.innerWidth <= 768 : false)
const engineId = ref(localStorage.getItem('mystdio_engine') || 'google')
const apps = ref<AppItem[]>([])
const snapshot = ref<SystemSnapshot | null>(null)
const services = ref<ServiceStatus[]>([])
const backendOnline = ref(false)
const refreshingServices = ref(false)

const modalOpen = ref(false)
const editingApp = ref<AppItem | null>(null)
const toastText = ref('')
const dashRef = ref<InstanceType<typeof PageDashboard> | null>(null)
const launchRef = ref<InstanceType<typeof PageLaunchpad> | null>(null)
const synmensisRef = ref<InstanceType<typeof PageSynmensis> | null>(null)
const synmensisNavState = ref<KnowledgeMobileNavState>({ view: 0, directoryOpen: true, searchOpen: false })

function handleKbAction(action: KnowledgeMobileAction) {
  synmensisRef.value?.handleMobileNavAction(action)
}

const existingGroups = computed(() => {
  const set = new Set<string>(['常用网站', '开发工具', '服务器', 'AI 工具'])
  for (const a of apps.value) {
    if (a.groupName) set.add(a.groupName)
  }
  return Array.from(set)
})

function updateEngine(id: string) {
  engineId.value = id
  localStorage.setItem('mystdio_engine', id)
}

let toastTimer: number | null = null
function showToast(msg: string) {
  toastText.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => (toastText.value = ''), 2400)
}

function goPage(page: number, push = true) {
  const target = Math.max(0, Math.min(pages.length - 1, page))
  const route = pages[target]
  if (!route) return
  currentPage.value = target
  visited.value.add(target)
  if (push && location.pathname !== route.path) history.pushState(null, '', route.path)
  if (isMobile.value) window.scrollTo({ top: 0, behavior: 'instant' })
}

function onPopState() {
  goPage(pageFromLocation(), false)
}
async function refreshApps() {
  apps.value = await listApps()
}

async function refreshMetrics() {
  try {
    snapshot.value = await getSystemMetrics()
  } catch {
    // ignore transient poll error
  }
}

async function refreshServices() {
  refreshingServices.value = true
  try {
    services.value = await getServiceStatuses(apps.value)
  } catch {
    // ignore
  } finally {
    refreshingServices.value = false
  }
}

async function handleOpenApp(app: AppItem) {
  window.open(app.url, '_blank', 'noopener,noreferrer')
  try {
    const updated = await recordAppOpen(app.id)
    if (updated) {
      const idx = apps.value.findIndex((a) => a.id === app.id)
      if (idx !== -1) apps.value[idx] = updated
    }
  } catch {
    // ignore
  }
}

function openAddModal() {
  editingApp.value = null
  modalOpen.value = true
}

function openEditModal(app: AppItem) {
  editingApp.value = app
  modalOpen.value = true
}

function handleApiError(err: unknown) {
  const e = err as Error & { status?: number }
  if (e?.status === 401) return
  showToast(e?.message || '操作失败')
}

async function handleSaveApp(
  payload: Omit<AppItem, 'id' | 'openCount' | 'lastOpenedAt'>,
  editingId?: number,
) {
  try {
    if (editingId) {
      await updateApp(editingId, payload)
      showToast('已更新应用')
    } else {
      await createApp(payload)
      showToast('已添加到启动台')
    }
    modalOpen.value = false
    await refreshApps()
    await refreshServices()
  } catch (err) {
    handleApiError(err)
  }
}

async function handleDeleteApp(id: number) {
  try {
    await deleteApp(id)
    modalOpen.value = false
    showToast('已删除应用')
    await refreshApps()
    await refreshServices()
  } catch (err) {
    handleApiError(err)
  }
}

async function handleTogglePin(app: AppItem) {
  try {
    const updated = await toggleAppPin(app.id, !app.pinned)
    const idx = apps.value.findIndex((a) => a.id === app.id)
    if (idx !== -1) apps.value[idx] = updated
    showToast(updated.pinned ? `已将「${app.title}」固定到 Dock` : `已取消固定「${app.title}」`)
  } catch (err) {
    handleApiError(err)
  }
}

async function handleClearRecent(app: AppItem) {
  try {
    const updated = await clearAppRecent(app.id)
    const idx = apps.value.findIndex((a) => a.id === app.id)
    if (idx !== -1) apps.value[idx] = updated
  } catch (err) {
    handleApiError(err)
  }
}

function handleResize() {
  isMobile.value = window.innerWidth <= 768
}

// Smooth full-page wheel flipping on desktop only (mobile uses natural native scroll)
let wheelLock = false
function handleWheel(e: WheelEvent) {
  if (isMobile.value || modalOpen.value || !sessionReady.value || currentPage.value > 1) return
  if (Math.abs(e.deltaY) < 28) return

  let el = e.target as HTMLElement | null
  while (el && el !== document.body) {
    if (el.dataset?.scrollable === 'true') {
      const canScrollDown = el.scrollTop + el.clientHeight < el.scrollHeight - 2
      const canScrollUp = el.scrollTop > 2
      if ((e.deltaY > 0 && canScrollDown) || (e.deltaY < 0 && canScrollUp)) {
        return
      }
    }
    el = el.parentElement
  }

  if (wheelLock) return
  if (e.deltaY > 0 && currentPage.value === 0) {
    wheelLock = true
    goPage(1)
    setTimeout(() => (wheelLock = false), 550)
  } else if (e.deltaY < 0 && currentPage.value === 1) {
    wheelLock = true
    goPage(0)
    setTimeout(() => (wheelLock = false), 550)
  }
}

function handleKeydown(e: KeyboardEvent) {
  if (modalOpen.value || !sessionReady.value) return
  const tag = (e.target as HTMLElement)?.tagName
  const inInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'

  if (e.altKey && /^[1-4]$/.test(e.key)) {
    e.preventDefault()
    goPage(Number(e.key) - 1)
  } else if (currentPage.value < 2 && !inInput && e.key === 'PageDown') {
    e.preventDefault()
    goPage(1)
  } else if (currentPage.value < 2 && !inInput && e.key === 'PageUp') {
    e.preventDefault()
    goPage(0)
  } else if (currentPage.value < 2 && !inInput && e.key === '/') {
    e.preventDefault()
    if (currentPage.value === 0) dashRef.value?.focusSearch()
    else launchRef.value?.focusSearch()
  }
}

let metricsTimer: number | null = null
let serviceTimer: number | null = null

function clearTimers() {
  if (metricsTimer !== null) window.clearInterval(metricsTimer)
  if (serviceTimer !== null) window.clearInterval(serviceTimer)
  metricsTimer = serviceTimer = null
}

function loseSession() {
  if (loginNeeded.value) return
  sessionReady.value = false
  loginNeeded.value = true
  auth.value = null
  pairError.value = ''
  modalOpen.value = false
  apps.value = []
  snapshot.value = null
  services.value = []
  clearTimers()
  void jsonCall<AuthState>('/api/auth/me').then((state) => {
    if (loginNeeded.value) auth.value = state
  }).catch(() => {})
}

async function startSession() {
  clearTimers()
  offline.value = false
  const health = await checkBackendHealth()
  backendOnline.value = health.online
  if (health.online) {
    try {
      auth.value = await jsonCall<AuthState>('/api/auth/me')
    } catch {
      sessionReady.value = false
      offline.value = true
      return
    }
    loginNeeded.value = auth.value.authEnabled && !auth.value.authenticated
    if (loginNeeded.value) return
  } else if (!import.meta.env.DEV) {
    sessionReady.value = false
    offline.value = true
    return
  }
  pairError.value = ''
  sessionReady.value = true
  try {
    await refreshApps()
    if (!sessionReady.value) return
    await Promise.all([refreshMetrics(), refreshServices()])
  } catch (err) {
    handleApiError(err)
  }
  if (!sessionReady.value) return
  metricsTimer = window.setInterval(refreshMetrics, 2500)
  serviceTimer = window.setInterval(refreshServices, 30000)
}

async function logout() {
  try {
    await jsonCall('/api/auth/logout', 'POST')
    loseSession()
  } catch (err) {
    handleApiError(err)
  }
}

onMounted(async () => {
  try { localStorage.removeItem('mystdio_deck_admin_pass') } catch { /* Storage may be disabled. */ }
  const url = new URL(location.href)
  const pairing = url.searchParams.get('pair')
  if (url.searchParams.has('pair')) {
    url.searchParams.delete('pair')
    history.replaceState(history.state, '', url.pathname + url.search + url.hash)
  }
  handleResize()
  window.addEventListener('resize', handleResize)
  window.addEventListener('wheel', handleWheel, { passive: true })
  window.addEventListener('keydown', handleKeydown)
  window.addEventListener('popstate', onPopState)
  window.addEventListener('mystdio:device-required', loseSession)
  if (pairing) {
    try {
      await jsonCall('/api/auth/device-login', 'POST', { pairingToken: pairing })
    } catch (err) {
      pairError.value = (err as Error).message
    }
  }
  await startSession()
})
onBeforeUnmount(() => {
  window.removeEventListener('resize', handleResize)
  window.removeEventListener('wheel', handleWheel)
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('popstate', onPopState)
  window.removeEventListener('mystdio:device-required', loseSession)
  clearTimers()
})
</script>

<template>
  <DeviceLoginGate v-if="loginNeeded && !offline" :needs-bootstrap="Boolean(auth?.needsBootstrap)" :pair-error="pairError" @authenticated="startSession" />
  <main v-else-if="!sessionReady" class="starting">
    <p role="status">{{ offline ? '暂时无法连接 Deck' : '正在连接 Deck…' }}</p>
    <button v-if="offline" type="button" @click="startSession">重新连接</button>
  </main>
  <div v-else class="app-shell" :class="{ mobile: isMobile, 'theme-paper': currentPage === 2 }">
    <!-- Persistent Left Floating Dock (Desktop) + Bottom Tab Bar & Drawer (Mobile) -->
    <LeftDock
      :apps="apps"
      :current-page="currentPage"
      :kb-nav-state="synmensisNavState"
      @kb-action="handleKbAction"
      @navigate="goPage"
      @open-app="handleOpenApp"
      @toggle-pin="handleTogglePin"
      @clear-recent="handleClearRecent"
      @add-app="openAddModal"
    />

    <nav class="page-dots" :class="{ 'theme-paper': currentPage === 2 }" aria-label="页面切换">
      <button v-for="(page, index) in pages" :key="page.path" type="button"
        class="page-dot-btn" :class="{ active: currentPage === index }" :aria-label="page.title"
        :aria-current="currentPage === index ? 'page' : undefined" @click="goPage(index)">
        <span class="dot-label">{{ page.title }}</span>
        <span class="dot-pill" />
      </button>
    </nav>

    <main class="pager-viewport">
      <div class="pager-track" :style="isMobile ? undefined : { transform: `translate3d(0, -${currentPage * 100}dvh, 0)` }">
        <section v-show="!isMobile || currentPage === 0" class="pager-page" :inert="currentPage !== 0" :aria-hidden="currentPage !== 0">
          <PageDashboard
            ref="dashRef" :apps="apps" :engine-id="engineId" :snapshot="snapshot"
            :services="services" :backend-online="backendOnline" @update:engine-id="updateEngine"
            @open-app="handleOpenApp" @go-launchpad="goPage(1)" @auth-required="loseSession"
          />
        </section>
        <section v-show="!isMobile || currentPage === 1" class="pager-page" :inert="currentPage !== 1" :aria-hidden="currentPage !== 1">
          <PageLaunchpad
            ref="launchRef" :apps="apps" :engine-id="engineId" @update:engine-id="updateEngine"
            @open-app="handleOpenApp" @add-app="openAddModal" @edit-app="openEditModal"
            @toggle-pin="handleTogglePin" @go-dashboard="goPage(0)"
          />
        </section>
        <section v-show="!isMobile || currentPage === 2" class="pager-page workspace-scroll knowledge-page" :inert="currentPage !== 2" :aria-hidden="currentPage !== 2">
          <PageSynmensis v-if="visited.has(2)" ref="synmensisRef" :active="currentPage === 2"
            :backend-online="backendOnline" :mobile="isMobile" @mobile-nav-state="synmensisNavState = $event" />
        </section>
        <section v-show="!isMobile || currentPage === 3" class="pager-page workspace-scroll" :inert="currentPage !== 3" :aria-hidden="currentPage !== 3">
          <PageSettings v-if="currentPage === 3" :device="auth?.device ?? null" @logout="logout" />
        </section>
      </div>
    </main>
    <!-- Add / Edit App Modal -->
    <AppModal
      :open="modalOpen"
      :editing-app="editingApp"
      :existing-groups="existingGroups"
      @close="modalOpen = false"
      @save="handleSaveApp"
      @delete="handleDeleteApp"
    />

    <!-- Toast -->
    <Transition name="toast">
      <div v-if="toastText" class="toast-banner" :class="{ 'theme-paper': currentPage === 2 }">{{ toastText }}</div>
    </Transition>
  </div>
</template>

<style scoped>
.app-shell {
  position: relative;
  width: 100%;
  height: 100dvh;
  overflow: hidden;
}

.app-shell.mobile {
  height: auto;
  min-height: 100dvh;
  overflow: visible;
}

.pager-viewport {
  width: 100%;
  height: 100%;
  overflow: hidden;
}

.app-shell.mobile .pager-viewport {
  height: auto;
  overflow: visible;
}

.pager-track {
  width: 100%;
  height: 400dvh;
  transition: transform 0.52s cubic-bezier(0.22, 1, 0.36, 1);
  will-change: transform;
}

@media (prefers-reduced-motion: reduce) {
  .pager-track {
    transition-duration: 0.12s;
  }
}

.pager-page { height: 100dvh; }
.workspace-scroll { overflow-y: auto; overscroll-behavior: contain; }
.app-shell.mobile .pager-track, .app-shell.mobile .pager-page { height: auto; }
.app-shell.mobile .workspace-scroll { overflow: visible; }
.app-shell.mobile .knowledge-page { height: 100dvh; overflow: hidden; max-width: 100%; }
.app-shell.mobile.theme-paper .pager-track { will-change: auto; }
.starting { display: grid; min-height: 100dvh; place-content: center; gap: 16px; text-align: center; }
.starting button { padding: 8px 16px; border: 1px solid #334155; border-radius: 8px; }

.page-dots {
  position: fixed;
  right: 14px;
  top: 50%;
  transform: translateY(-50%);
  z-index: 35;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 12px;
}

@media (max-width: 768px) {
  .page-dots {
    display: none;
  }
}

.page-dot-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 4px;
}

.dot-label {
  font-size: 11px;
  color: var(--text-secondary);
  opacity: 0;
  transform: translateX(4px);
  transition: all 0.18s ease;
  pointer-events: none;
  background: rgba(13, 19, 34, 0.94);
  padding: 3px 8px;
  border-radius: 7px;
  border: 1px solid rgba(148, 163, 184, 0.16);
}

.page-dot-btn:hover .dot-label {
  opacity: 1;
  transform: translateX(0);
}

.dot-pill {
  width: 6px;
  height: 18px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.3);
  transition: all 0.25s ease;
}

.page-dot-btn.active .dot-pill {
  height: 32px;
  background: linear-gradient(180deg, var(--accent-cyan), var(--accent-indigo));
  box-shadow: 0 0 12px rgba(99, 102, 241, 0.65);
}

.toast-banner {
  position: fixed;
  bottom: 24px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 95;
  padding: 9px 18px;
  border-radius: 999px;
  font-size: 13px;
  font-weight: 500;
  color: #f8fafc;
  background: rgba(13, 19, 34, 0.96);
  border: 1px solid rgba(129, 140, 248, 0.45);
  box-shadow: 0 12px 30px rgba(2, 6, 23, 0.65);
}

@media (max-width: 768px) {
  .toast-banner {
    bottom: 84px;
  }
}

.toast-enter-active,
.toast-leave-active {
  transition: all 0.22s ease;
}

.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateX(-50%) translateY(8px);
}
</style>
