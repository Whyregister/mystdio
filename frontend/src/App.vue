<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Lock } from 'lucide-vue-next'
import type { AppItem, ServiceStatus, SystemSnapshot } from './types'
import {
  checkBackendHealth,
  clearAppRecent,
  createApp,
  deleteApp,
  getAdminPassword,
  getServiceStatuses,
  getSystemMetrics,
  listApps,
  recordAppOpen,
  setAdminPassword,
  toggleAppPin,
  updateApp,
} from './api/client'
import LeftDock from './components/LeftDock.vue'
import PageDashboard from './components/PageDashboard.vue'
import PageLaunchpad from './components/PageLaunchpad.vue'
import AppModal from './components/AppModal.vue'

const currentPage = ref(0) // 0: Dashboard, 1: Launchpad
const engineId = ref(localStorage.getItem('mystdio_engine') || 'google')
const apps = ref<AppItem[]>([])
const snapshot = ref<SystemSnapshot | null>(null)
const services = ref<ServiceStatus[]>([])
const backendOnline = ref(false)
const authRequired = ref(false)
const refreshingServices = ref(false)

const modalOpen = ref(false)
const editingApp = ref<AppItem | null>(null)
const toastText = ref('')
const authModalOpen = ref(false)
const adminPassInput = ref('')
const authDialogRef = ref<HTMLDialogElement | null>(null)

watch(authModalOpen, async (open) => {
  await nextTick()
  const dialog = authDialogRef.value
  if (!dialog) return
  if (open && !dialog.open) dialog.showModal()
  else if (!open && dialog.open) dialog.close()
})

const dashRef = ref<InstanceType<typeof PageDashboard> | null>(null)
const launchRef = ref<InstanceType<typeof PageLaunchpad> | null>(null)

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

function goPage(page: number) {
  const target = Math.max(0, Math.min(1, page))
  currentPage.value = target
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
  if (e?.status === 401) {
    authModalOpen.value = true
    showToast('请输入管理员密码以保存更改')
    return
  }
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
    showToast(updated.pinned ? `已将「${app.title}」固定到左侧 Dock` : `已取消固定「${app.title}」`)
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

function saveAdminPass() {
  setAdminPassword(adminPassInput.value.trim())
  authModalOpen.value = false
  showToast('已保存管理员密码，请重新提交操作')
}

// Smooth full-page wheel flipping that respects inner scrollable containers
let wheelLock = false
function handleWheel(e: WheelEvent) {
  if (modalOpen.value || authModalOpen.value) return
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
  if (modalOpen.value || authModalOpen.value) return
  const tag = (e.target as HTMLElement)?.tagName
  const inInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'

  if (e.altKey && e.key === '1') {
    e.preventDefault()
    goPage(0)
  } else if (e.altKey && e.key === '2') {
    e.preventDefault()
    goPage(1)
  } else if (!inInput && e.key === 'PageDown') {
    e.preventDefault()
    goPage(1)
  } else if (!inInput && e.key === 'PageUp') {
    e.preventDefault()
    goPage(0)
  } else if (!inInput && e.key === '/') {
    e.preventDefault()
    if (currentPage.value === 0) dashRef.value?.focusSearch()
    else launchRef.value?.focusSearch()
  }
}

let metricsTimer: number | null = null
let serviceTimer: number | null = null

onMounted(async () => {
  window.addEventListener('wheel', handleWheel, { passive: true })
  window.addEventListener('keydown', handleKeydown)

  const health = await checkBackendHealth()
  backendOnline.value = health.online
  authRequired.value = health.authEnabled
  adminPassInput.value = getAdminPassword()

  await refreshApps()
  await refreshMetrics()
  await refreshServices()

  metricsTimer = window.setInterval(refreshMetrics, 2500)
  serviceTimer = window.setInterval(refreshServices, 30000)
})

onBeforeUnmount(() => {
  window.removeEventListener('wheel', handleWheel)
  window.removeEventListener('keydown', handleKeydown)
  if (metricsTimer) clearInterval(metricsTimer)
  if (serviceTimer) clearInterval(serviceTimer)
})
</script>

<template>
  <div class="app-shell">
    <!-- Persistent Left Floating Dock -->
    <LeftDock
      :apps="apps"
      :current-page="currentPage"
      @navigate="goPage"
      @open-app="handleOpenApp"
      @toggle-pin="handleTogglePin"
      @clear-recent="handleClearRecent"
      @add-app="openAddModal"
    />

    <!-- Right-side Vertical Page Indicator -->
    <nav class="page-dots" aria-label="页面切换">
      <button
        class="page-dot-btn"
        :class="{ active: currentPage === 0 }"
        title="第一页：控制面板"
        @click="goPage(0)"
      >
        <span class="dot-label">控制面板</span>
        <span class="dot-pill" />
      </button>
      <button
        class="page-dot-btn"
        :class="{ active: currentPage === 1 }"
        title="第二页：网页图标"
        @click="goPage(1)"
      >
        <span class="dot-label">网页图标</span>
        <span class="dot-pill" />
      </button>
    </nav>

    <!-- Optional Admin Lock Button -->
    <button
      v-if="authRequired"
      class="admin-btn"
      title="设置管理员密码"
      @click="authModalOpen = true"
    >
      <Lock :size="15" />
    </button>

    <!-- Full-screen Vertical Two-Page Deck -->
    <main class="pager-viewport">
      <div
        class="pager-track"
        :style="{ transform: `translate3d(0, -${currentPage * 100}vh, 0)` }"
      >
        <PageDashboard
          ref="dashRef"
          :apps="apps"
          :engine-id="engineId"
          :snapshot="snapshot"
          :services="services"
          :backend-online="backendOnline"
          :refreshing-services="refreshingServices"
          @update:engine-id="updateEngine"
          @open-app="handleOpenApp"
          @go-launchpad="goPage(1)"
          @refresh-services="refreshServices"
        />

        <PageLaunchpad
          ref="launchRef"
          :apps="apps"
          :engine-id="engineId"
          @update:engine-id="updateEngine"
          @open-app="handleOpenApp"
          @add-app="openAddModal"
          @edit-app="openEditModal"
          @toggle-pin="handleTogglePin"
          @go-dashboard="goPage(0)"
        />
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

    <!-- Native Admin Password Modal -->
    <dialog
      ref="authDialogRef"
      class="native-modal auth-dialog"
      closedby="any"
      aria-labelledby="auth-modal-title"
      @close="authModalOpen = false"
    >
      <div class="auth-card glass-card">
        <h1 id="auth-modal-title">管理员密码</h1>
        <p>服务端已启用 <code>ADMIN_PASSWORD</code> 保护，输入后即可增删改应用。</p>
        <input
          v-model="adminPassInput"
          type="password"
          autofocus
          placeholder="输入管理员密码…"
          @keydown.enter="saveAdminPass"
        />
        <div class="auth-actions">
          <button type="button" class="auth-cancel" @click="authModalOpen = false">取消</button>
          <button type="button" class="auth-ok" @click="saveAdminPass">确定</button>
        </div>
      </div>
    </dialog>

    <!-- Toast -->
    <Transition name="toast">
      <div v-if="toastText" class="toast-banner">{{ toastText }}</div>
    </Transition>
  </div>
</template>

<style scoped>
.app-shell {
  position: relative;
  width: 100%;
  height: 100vh;
  overflow: hidden;
}

.pager-viewport {
  width: 100%;
  height: 100vh;
  overflow: hidden;
}

.pager-track {
  width: 100%;
  height: 200vh;
  transition: transform 0.52s cubic-bezier(0.22, 1, 0.36, 1);
  will-change: transform;
}

@media (prefers-reduced-motion: reduce) {
  .pager-track {
    transition-duration: 0.12s;
  }
}

.page-dots {
  position: fixed;
  right: 18px;
  top: 50%;
  transform: translateY(-50%);
  z-index: 35;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 12px;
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
  background: rgba(15, 23, 42, 0.9);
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

.admin-btn {
  position: fixed;
  right: 18px;
  bottom: 18px;
  z-index: 35;
  width: 36px;
  height: 36px;
  border-radius: 11px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(15, 23, 42, 0.8);
  border: 1px solid rgba(148, 163, 184, 0.2);
}

.auth-dialog {
  max-width: 360px;
}

.auth-card {
  width: 100%;
  padding: 20px;
  background: rgba(13, 19, 34, 0.97);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.auth-card h1 {
  font-size: 16px;
  font-weight: 700;
}

.auth-card p {
  font-size: 12px;
  color: var(--text-secondary);
  line-height: 1.5;
}

.auth-card input {
  height: 38px;
  padding: 0 12px;
  border-radius: 10px;
  background: rgba(8, 13, 24, 0.8);
  border: 1px solid rgba(148, 163, 184, 0.28);
  color: var(--text-primary);
}

.auth-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.auth-cancel {
  padding: 7px 14px;
  border-radius: 9px;
  font-size: 12.5px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.12);
}

.auth-ok {
  padding: 7px 16px;
  border-radius: 9px;
  font-size: 12.5px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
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
  background: rgba(15, 23, 42, 0.95);
  border: 1px solid rgba(129, 140, 248, 0.42);
  box-shadow: 0 12px 30px rgba(2, 6, 23, 0.65);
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
