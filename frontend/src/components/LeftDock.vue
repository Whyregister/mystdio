<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  BookOpen,
  ClipboardCheck,
  FolderTree,
  Settings,
  Clock,
  LayoutDashboard,
  LayoutGrid,
  ListTodo,
  PenLine,
  Pin,
  PinOff,
  Plus,
  Search,
  X,
} from 'lucide-vue-next'
import type { AppItem } from '../types'
import type { KnowledgeMobileAction, KnowledgeMobileNavState } from './PageSynmensis.vue'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  apps: AppItem[]
  currentPage: number
  kbNavState?: KnowledgeMobileNavState
}>()

const emit = defineEmits<{
  (e: 'navigate', page: number): void
  (e: 'open-app', app: AppItem): void
  (e: 'toggle-pin', app: AppItem): void
  (e: 'clear-recent', app: AppItem): void
  (e: 'add-app'): void
  (e: 'kb-action', action: KnowledgeMobileAction): void
}>()

const dockApps = computed(() => {
  const pinned = props.apps
    .filter((a) => a.pinned)
    .sort((a, b) => (b.lastOpenedAt || 0) - (a.lastOpenedAt || 0) || a.sortOrder - b.sortOrder)
  const recents = props.apps
    .filter((a) => !a.pinned && a.lastOpenedAt > 0)
    .sort((a, b) => b.lastOpenedAt - a.lastOpenedAt)
    .slice(0, 8)
  return [...pinned, ...recents].slice(0, 12)
})

// Desktop flyout state with safe hover bridge + 200ms close delay + right-click lock
const activeAppId = ref<number | null>(null)
const flyoutTop = ref(200)
const lockedOpen = ref(false)
const mobileDrawerOpen = ref(false)

const activeApp = computed(() => dockApps.value.find((a) => a.id === activeAppId.value) || null)

let closeTimer: number | null = null

function cancelClose() {
  if (closeTimer !== null) {
    clearTimeout(closeTimer)
    closeTimer = null
  }
}

function positionFlyout(el: HTMLElement) {
  const rect = el.getBoundingClientRect()
  const centerY = rect.top + rect.height / 2
  const minY = 64
  const maxY = Math.max(minY, window.innerHeight - 64)
  flyoutTop.value = Math.max(minY, Math.min(maxY, centerY))
}

function openFlyout(app: AppItem, e: Event, lock = false) {
  cancelClose()
  const target = e.currentTarget as HTMLElement | null
  if (target) positionFlyout(target)
  activeAppId.value = app.id
  if (lock) lockedOpen.value = true
}

function scheduleClose() {
  if (lockedOpen.value) return
  cancelClose()
  closeTimer = window.setTimeout(() => {
    activeAppId.value = null
  }, 200)
}

function closeImmediately() {
  cancelClose()
  lockedOpen.value = false
  activeAppId.value = null
}

function handleTogglePin(app: AppItem) {
  emit('toggle-pin', app)
}

function handleClearRecent(app: AppItem) {
  emit('clear-recent', app)
  closeImmediately()
}

function handleGlobalPointerDown(e: PointerEvent) {
  if (!lockedOpen.value && !mobileDrawerOpen.value) return
  const target = e.target as HTMLElement | null
  if (!target) return
  if (lockedOpen.value && !target.closest('.dock-flyout') && !target.closest('.left-dock')) {
    closeImmediately()
  }
}

function handleGlobalKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    closeImmediately()
    mobileDrawerOpen.value = false
  }
}

onMounted(() => {
  window.addEventListener('pointerdown', handleGlobalPointerDown)
  window.addEventListener('keydown', handleGlobalKeydown)
})

onBeforeUnmount(() => {
  cancelClose()
  window.removeEventListener('pointerdown', handleGlobalPointerDown)
  window.removeEventListener('keydown', handleGlobalKeydown)
})
</script>

<template>
  <!-- Desktop Left Floating Dock -->
  <aside class="left-dock" :class="{ 'theme-paper': currentPage === 2 }" aria-label="应用 Dock 栏">
    <!-- Page quick switch -->
    <div class="dock-section">
      <button
        type="button"
        class="dock-nav-btn"
        :class="{ active: currentPage === 0 }"
        aria-label="控制面板"
        title="第一页：服务器控制面板 (Alt+1)"
        @click="emit('navigate', 0)"
      >
        <LayoutDashboard :size="19" />
        <span class="dock-tooltip">控制面板</span>
      </button>
      <button
        type="button"
        class="dock-nav-btn"
        :class="{ active: currentPage === 1 }"
        aria-label="网页图标"
        title="第二页：应用启动台 (Alt+2)"
        @click="emit('navigate', 1)"
      >
        <LayoutGrid :size="19" />
        <span class="dock-tooltip">网页图标</span>
      </button>
      <button type="button" class="dock-nav-btn" :class="{ active: currentPage === 2 }"
        aria-label="知识库" title="知识库 (Alt+3)" @click="emit('navigate', 2)">
        <BookOpen :size="19" /><span class="dock-tooltip">知识库</span>
      </button>
      <button type="button" class="dock-nav-btn" :class="{ active: currentPage === 3 }"
        aria-label="设置" title="设置 (Alt+4)" @click="emit('navigate', 3)">
        <Settings :size="19" /><span class="dock-tooltip">设置</span>
      </button>
    </div>

    <div class="dock-divider" />

    <!-- Pinned + Recently opened apps -->
    <div class="dock-apps" data-scrollable="true" @scroll="closeImmediately">
      <div v-if="dockApps.length === 0" class="dock-empty" title="点击应用后将按顺序显示在此">
        <span>空</span>
      </div>

      <div
        v-for="app in dockApps"
        :key="app.id"
        class="dock-app-item"
        :class="{ hovered: activeAppId === app.id }"
      >
        <button
          type="button"
          class="dock-app-btn"
          :aria-label="app.title"
          @click="emit('open-app', app)"
          @mouseenter="openFlyout(app, $event, false)"
          @mouseleave="scheduleClose"
          @focus="openFlyout(app, $event, false)"
          @blur="scheduleClose"
          @contextmenu.prevent="openFlyout(app, $event, true)"
        >
          <AppIcon
            :icon-type="app.iconType"
            :icon-value="app.iconValue"
            :icon-color="app.iconColor"
            :title="app.title"
            :size="40"
            :radius="11"
          />
          <span v-if="app.pinned" class="pin-dot" title="已固定" />
        </button>
      </div>
    </div>

    <div class="dock-divider" />

    <button
      type="button"
      class="dock-add-btn"
      aria-label="添加应用"
      title="添加新网站/应用"
      @click="emit('add-app')"
    >
      <Plus :size="19" />
      <span class="dock-tooltip">添加应用</span>
    </button>
  </aside>

  <!-- Tethered Desktop Flyout with 22px invisible hover bridge -->
  <Teleport to="body">
    <Transition name="flyout">
      <div
        v-if="activeApp"
        class="dock-flyout"
        :class="{ 'theme-paper': currentPage === 2 }"
        :style="{ top: `${flyoutTop}px` }"
        role="region"
        :aria-label="`${activeApp.title} 快捷操作`"
        @mouseenter="cancelClose"
        @mouseleave="scheduleClose"
        @focusin="cancelClose"
        @focusout="scheduleClose"
      >
        <div class="flyout-head">
          <span class="flyout-title">{{ activeApp.title }}</span>
          <span class="flyout-tag">{{ activeApp.pinned ? '已固定' : '最近打开' }}</span>
        </div>
        <div class="flyout-hint">左键打开 · 右键锁定此菜单</div>
        <div class="flyout-actions">
          <button
            type="button"
            class="flyout-action"
            @click.stop="handleTogglePin(activeApp)"
          >
            <PinOff v-if="activeApp.pinned" :size="13" />
            <Pin v-else :size="13" />
            <span>{{ activeApp.pinned ? '取消固定' : '固定' }}</span>
          </button>
          <button
            v-if="!activeApp.pinned"
            type="button"
            class="flyout-action danger"
            @click.stop="handleClearRecent(activeApp)"
          >
            <X :size="13" />
            <span>移除</span>
          </button>
        </div>
      </div>
    </Transition>
  </Teleport>

  <!-- Mobile Bottom Floating Navigation Bar (< 769px) -->
  <nav class="mobile-nav" :class="{ 'theme-paper': currentPage === 2 }" aria-label="移动端底部导航">
    <template v-if="currentPage === 2">
      <button id="knowledge-mobile-directory" type="button" class="mnav-btn" aria-label="目录"
        aria-controls="synmensis-directory"
        :aria-expanded="kbNavState?.view === 0 && kbNavState?.directoryOpen && !kbNavState?.searchOpen"
        :class="{ active: kbNavState?.view === 0 && !kbNavState?.searchOpen }"
        @click="mobileDrawerOpen = false; emit('kb-action', 'directory')">
        <FolderTree :size="18" aria-hidden="true" /><span>目录</span>
      </button>
      <button type="button" class="mnav-btn" aria-label="审批"
        :class="{ active: kbNavState?.view === 2 && !kbNavState?.searchOpen }"
        @click="mobileDrawerOpen = false; emit('kb-action', 'reviews')">
        <ClipboardCheck :size="18" aria-hidden="true" /><span>审批</span>
      </button>
      <button type="button" class="mnav-btn" aria-label="待办"
        :class="{ active: kbNavState?.view === 3 && !kbNavState?.searchOpen }"
        @click="mobileDrawerOpen = false; emit('kb-action', 'todo')">
        <ListTodo :size="18" aria-hidden="true" /><span>待办</span>
      </button>
      <button type="button" class="mnav-btn" aria-label="速记"
        :class="{ active: kbNavState?.view === 1 && !kbNavState?.searchOpen }"
        @click="mobileDrawerOpen = false; emit('kb-action', 'quick-note')">
        <PenLine :size="18" aria-hidden="true" /><span>速记</span>
      </button>
      <button id="knowledge-mobile-search" type="button" class="mnav-btn" aria-label="搜索"
        :aria-expanded="Boolean(kbNavState?.searchOpen)"
        :class="{ active: Boolean(kbNavState?.searchOpen) }"
        @click="mobileDrawerOpen = false; emit('kb-action', 'search')">
        <Search :size="18" aria-hidden="true" /><span>搜索</span>
      </button>
      <button type="button" class="mnav-btn" aria-label="返回控制面板"
        @click="mobileDrawerOpen = false; emit('navigate', 0)">
        <LayoutDashboard :size="18" aria-hidden="true" /><span>面板</span>
      </button>
    </template>
    <template v-else>
    <button
      type="button"
      class="mnav-btn"
      aria-label="控制面板"
      :class="{ active: currentPage === 0 && !mobileDrawerOpen }"
      @click="mobileDrawerOpen = false; emit('navigate', 0)"
    >
      <LayoutDashboard :size="18" />
      <span>面板</span>
    </button>
    <button
      type="button"
      class="mnav-btn"
      aria-label="网页图标"
      :class="{ active: currentPage === 1 && !mobileDrawerOpen }"
      @click="mobileDrawerOpen = false; emit('navigate', 1)"
    >
      <LayoutGrid :size="18" />
      <span>图标</span>
    </button>
    <button type="button" class="mnav-btn" aria-label="知识库" :class="{ active: currentPage === 2 && !mobileDrawerOpen }"
      @click="mobileDrawerOpen = false; emit('navigate', 2)">
      <BookOpen :size="18" /><span>知识库</span>
    </button>
    <button type="button" class="mnav-btn" aria-label="设置" :class="{ active: currentPage === 3 && !mobileDrawerOpen }"
      @click="mobileDrawerOpen = false; emit('navigate', 3)">
      <Settings :size="18" /><span>设置</span>
    </button>
    <button
      type="button"
      class="mnav-btn"
      aria-label="最近 Dock"
      :class="{ active: mobileDrawerOpen }"
      @click="mobileDrawerOpen = !mobileDrawerOpen"
    >
      <Clock :size="18" />
      <span>Dock</span>
    </button>
    <button
      type="button"
      class="mnav-btn accent"
      aria-label="添加应用"
      @click="mobileDrawerOpen = false; emit('add-app')"
    >
      <Plus :size="18" />
      <span>添加</span>
    </button>
    </template>
  </nav>

  <!-- Mobile Recent Dock Bottom Sheet Drawer -->
  <Teleport to="body">
    <Transition name="sheet">
      <div
        v-if="mobileDrawerOpen"
        class="mobile-drawer-backdrop"
        :class="{ 'theme-paper': currentPage === 2 }"
        @click.self="mobileDrawerOpen = false"
      >
        <div class="mobile-drawer glass-card" data-scrollable="true">
          <div class="drawer-head">
            <div>
              <h2>最近打开 & 已固定</h2>
              <p>点击直接访问，或随时固定/移出 Dock</p>
            </div>
            <button type="button" class="drawer-close" aria-label="关闭抽屉" @click="mobileDrawerOpen = false">
              <X :size="18" />
            </button>
          </div>

          <div v-if="dockApps.length === 0" class="drawer-empty">
            暂无最近打开记录，点击启动台中的应用后会按顺序出现在这里
          </div>

          <div v-else class="drawer-list">
            <div v-for="app in dockApps" :key="app.id" class="drawer-row">
              <button
                type="button"
                class="drawer-open-btn"
                @click="mobileDrawerOpen = false; emit('open-app', app)"
              >
                <AppIcon
                  :icon-type="app.iconType"
                  :icon-value="app.iconValue"
                  :icon-color="app.iconColor"
                  :title="app.title"
                  :size="38"
                  :radius="11"
                />
                <div class="drawer-meta">
                  <span class="drawer-title">{{ app.title }}</span>
                  <span class="drawer-sub">{{ app.pinned ? '已固定' : '最近打开' }} · {{ app.groupName }}</span>
                </div>
              </button>

              <div class="drawer-ops">
                <button
                  type="button"
                  class="flyout-action"
                  @click="emit('toggle-pin', app)"
                >
                  <PinOff v-if="app.pinned" :size="14" />
                  <Pin v-else :size="14" />
                </button>
                <button
                  v-if="!app.pinned"
                  type="button"
                  class="flyout-action danger"
                  @click="emit('clear-recent', app)"
                >
                  <X :size="14" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.left-dock {
  position: fixed;
  left: 14px;
  top: 50%;
  transform: translateY(-50%);
  z-index: 40;
  width: 60px;
  max-height: calc(100dvh - 32px);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 10px 8px;
  background: rgba(11, 17, 30, 0.86);
  backdrop-filter: blur(22px);
  -webkit-backdrop-filter: blur(22px);
  border: 1px solid rgba(148, 163, 184, 0.16);
  border-radius: 22px;
  box-shadow: 0 18px 44px rgba(2, 6, 23, 0.56), inset 0 1px 0 rgba(255, 255, 255, 0.06);
}

.dock-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dock-nav-btn,
.dock-add-btn {
  position: relative;
  width: 42px;
  height: 42px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
}

.dock-nav-btn:hover,
.dock-add-btn:hover {
  background: rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
}

.dock-nav-btn.active {
  background: linear-gradient(135deg, rgba(99, 102, 241, 0.3), rgba(34, 211, 238, 0.22));
  color: #e0e7ff;
  border: 1px solid rgba(129, 140, 248, 0.44);
  box-shadow: 0 4px 16px rgba(99, 102, 241, 0.26);
}

.dock-add-btn {
  border: 1px dashed rgba(148, 163, 184, 0.28);
}

.dock-add-btn:hover {
  border-color: var(--accent-indigo);
  color: #c7d2fe;
}

.dock-divider {
  width: 28px;
  height: 1px;
  background: rgba(148, 163, 184, 0.16);
  flex-shrink: 0;
}

.dock-apps {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 2px 6px;
  max-height: calc(100dvh - 240px);
  scrollbar-width: none;
}

.dock-apps::-webkit-scrollbar {
  display: none;
}

.dock-empty {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  color: var(--text-muted);
  border: 1px dashed rgba(148, 163, 184, 0.2);
}

.dock-app-item {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
}

.dock-app-btn {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 12px;
  transition: transform 0.18s cubic-bezier(0.22, 1, 0.36, 1);
}

.dock-app-item.hovered .dock-app-btn,
.dock-app-item:hover .dock-app-btn {
  transform: scale(1.1) translateX(2px);
}

.pin-dot {
  position: absolute;
  left: -6px;
  top: 50%;
  transform: translateY(-50%);
  width: 4px;
  height: 14px;
  border-radius: 999px;
  background: linear-gradient(180deg, var(--accent-cyan), var(--accent-indigo));
  box-shadow: 0 0 8px rgba(34, 211, 238, 0.7);
}

.dock-tooltip {
  position: absolute;
  left: calc(100% + 14px);
  top: 50%;
  transform: translateY(-50%) translateX(-4px);
  white-space: nowrap;
  padding: 6px 10px;
  border-radius: 9px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-primary);
  background: rgba(13, 19, 34, 0.96);
  border: 1px solid rgba(148, 163, 184, 0.22);
  box-shadow: 0 10px 26px rgba(2, 6, 23, 0.6);
  opacity: 0;
  pointer-events: none;
  transition: all 0.16s ease;
}

.dock-nav-btn:hover .dock-tooltip,
.dock-add-btn:hover .dock-tooltip {
  opacity: 1;
  transform: translateY(-50%) translateX(0);
}

.mobile-nav {
  display: none;
}

@media (max-width: 768px) {
  .left-dock {
    display: none;
  }

  .mobile-nav {
    position: fixed;
    left: 12px;
    right: 12px;
    bottom: calc(10px + env(safe-area-inset-bottom, 0px));
    z-index: 45;
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    gap: 6px;
    padding: 6px;
    border-radius: 20px;
    background: rgba(11, 17, 30, 0.92);
    backdrop-filter: blur(22px);
    -webkit-backdrop-filter: blur(22px);
    border: 1px solid rgba(148, 163, 184, 0.22);
    box-shadow: 0 14px 36px rgba(2, 6, 23, 0.68);
  }

  .mnav-btn {
    display: flex;
    min-height: 44px;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 3px;
    padding: 7px 4px;
    border-radius: 14px;
    font-weight: 500;
    color: var(--text-secondary);
  }

  .mnav-btn span {
    white-space: nowrap;
    font-size: 10px;
  }

  .mnav-btn.active {
    background: rgba(99, 102, 241, 0.26);
    color: #e0e7ff;
  }

  .mnav-btn.accent {
    color: #a5b4fc;
  }
}
</style>

<!-- Unscoped styles for Teleported flyout & mobile drawer -->
<style>
.dock-flyout {
  position: fixed;
  left: 84px;
  transform: translateY(-50%);
  z-index: 70;
  min-width: 176px;
  padding: 10px 12px;
  border-radius: 14px;
  background: rgba(13, 19, 35, 0.97);
  backdrop-filter: blur(20px);
  -webkit-backdrop-filter: blur(20px);
  border: 1px solid rgba(148, 163, 184, 0.24);
  box-shadow: 0 18px 40px rgba(2, 6, 23, 0.72), inset 0 1px 0 rgba(255, 255, 255, 0.06);
}

/* Invisible 22px hover bridge spanning the gap between Dock and flyout */
.dock-flyout::before {
  content: '';
  position: absolute;
  left: -22px;
  top: -14px;
  bottom: -14px;
  width: 26px;
}

.dock-flyout .flyout-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.dock-flyout .flyout-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

.dock-flyout .flyout-tag {
  font-size: 10px;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(99, 102, 241, 0.22);
  color: #c7d2fe;
}

.dock-flyout .flyout-hint {
  font-size: 10.5px;
  color: var(--text-muted);
  margin: 4px 0 8px;
}

.dock-flyout .flyout-actions {
  display: flex;
  gap: 6px;
}

.flyout-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  flex: 1;
  font-size: 12px;
  font-weight: 500;
  padding: 6px 9px;
  border-radius: 9px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.12);
}

.flyout-action:hover {
  color: var(--text-primary);
  background: rgba(99, 102, 241, 0.3);
}

.flyout-action.danger:hover {
  color: #fecdd3;
  background: rgba(244, 63, 94, 0.3);
}

.flyout-enter-active,
.flyout-leave-active {
  transition: opacity 0.14s ease, transform 0.14s ease;
}

.flyout-enter-from,
.flyout-leave-to {
  opacity: 0;
  transform: translateY(-50%) translateX(-6px);
}

.mobile-drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 65;
  background: rgba(2, 6, 23, 0.68);
  backdrop-filter: blur(6px);
  display: flex;
  align-items: flex-end;
  padding: 12px 12px calc(76px + env(safe-area-inset-bottom, 0px));
}

.mobile-drawer {
  width: 100%;
  max-height: 62dvh;
  overflow-y: auto;
  padding: 16px;
  background: rgba(13, 19, 35, 0.98);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.drawer-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.drawer-head h2 {
  font-size: 15px;
  font-weight: 700;
}

.drawer-head p {
  font-size: 11.5px;
  color: var(--text-muted);
  margin-top: 2px;
}

.drawer-close {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.12);
}

.drawer-empty {
  padding: 20px 8px;
  text-align: center;
  font-size: 12.5px;
  color: var(--text-muted);
}

.drawer-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.drawer-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px;
  border-radius: 13px;
  background: rgba(8, 13, 24, 0.65);
  border: 1px solid rgba(148, 163, 184, 0.14);
}

.drawer-open-btn {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 10px;
  text-align: left;
}

.drawer-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.drawer-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.drawer-sub {
  font-size: 11px;
  color: var(--text-muted);
}

.drawer-ops {
  display: flex;
  gap: 6px;
}

.drawer-ops .flyout-action {
  flex: none;
  padding: 7px 9px;
}

.sheet-enter-active,
.sheet-leave-active {
  transition: opacity 0.18s ease;
}

.sheet-enter-from,
.sheet-leave-to {
  opacity: 0;
}
</style>
