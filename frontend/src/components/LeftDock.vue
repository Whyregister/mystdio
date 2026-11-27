<script setup lang="ts">
import { computed } from 'vue'
import { LayoutDashboard, LayoutGrid, Pin, PinOff, Plus, X } from 'lucide-vue-next'
import type { AppItem } from '../types'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  apps: AppItem[]
  currentPage: number
}>()

const emit = defineEmits<{
  (e: 'navigate', page: number): void
  (e: 'open-app', app: AppItem): void
  (e: 'toggle-pin', app: AppItem): void
  (e: 'clear-recent', app: AppItem): void
  (e: 'add-app'): void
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
</script>

<template>
  <aside class="left-dock" aria-label="应用 Dock 栏">
    <!-- Page quick switch -->
    <div class="dock-section">
      <button
        class="dock-nav-btn"
        :class="{ active: currentPage === 0 }"
        title="第一页：服务器控制面板 (Alt+1)"
        @click="emit('navigate', 0)"
      >
        <LayoutDashboard :size="19" />
        <span class="dock-tooltip">控制面板</span>
      </button>
      <button
        class="dock-nav-btn"
        :class="{ active: currentPage === 1 }"
        title="第二页：应用启动台 (Alt+2)"
        @click="emit('navigate', 1)"
      >
        <LayoutGrid :size="19" />
        <span class="dock-tooltip">网页图标</span>
      </button>
    </div>

    <div class="dock-divider" />

    <!-- Pinned + Recently opened apps -->
    <div class="dock-apps" data-scrollable="true">
      <div v-if="dockApps.length === 0" class="dock-empty" title="点击应用后将按顺序显示在此">
        <span>空</span>
      </div>

      <div
        v-for="app in dockApps"
        :key="app.id"
        class="dock-app-item"
      >
        <button class="dock-app-btn" @click="emit('open-app', app)">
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

        <div class="dock-flyout">
          <div class="flyout-head">
            <span class="flyout-title">{{ app.title }}</span>
            <span class="flyout-tag">{{ app.pinned ? '已固定' : '最近打开' }}</span>
          </div>
          <div class="flyout-actions">
            <button
              class="flyout-action"
              :title="app.pinned ? '取消固定' : '固定到 Dock'"
              @click.stop="emit('toggle-pin', app)"
            >
              <PinOff v-if="app.pinned" :size="13" />
              <Pin v-else :size="13" />
              <span>{{ app.pinned ? '取消固定' : '固定' }}</span>
            </button>
            <button
              v-if="!app.pinned"
              class="flyout-action danger"
              title="从最近打开移除"
              @click.stop="emit('clear-recent', app)"
            >
              <X :size="13" />
              <span>移除</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <div class="dock-divider" />

    <button class="dock-add-btn" title="添加新网站/应用" @click="emit('add-app')">
      <Plus :size="19" />
      <span class="dock-tooltip">添加应用</span>
    </button>
  </aside>
</template>

<style scoped>
.left-dock {
  position: fixed;
  left: 16px;
  top: 50%;
  transform: translateY(-50%);
  z-index: 40;
  width: 62px;
  max-height: calc(100vh - 36px);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 10px 8px;
  background: rgba(13, 19, 33, 0.82);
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
  transition: all 0.2s ease;
}

.dock-nav-btn:hover,
.dock-add-btn:hover {
  background: rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
}

.dock-nav-btn.active {
  background: linear-gradient(135deg, rgba(99, 102, 241, 0.28), rgba(34, 211, 238, 0.22));
  color: #e0e7ff;
  border: 1px solid rgba(129, 140, 248, 0.42);
  box-shadow: 0 4px 16px rgba(99, 102, 241, 0.25);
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
  overflow-x: visible;
  padding: 2px 0;
  max-height: calc(100vh - 240px);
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

.dock-app-item:hover .dock-app-btn {
  transform: scale(1.12) translateX(2px);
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
  background: rgba(15, 23, 42, 0.96);
  border: 1px solid rgba(148, 163, 184, 0.2);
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

.dock-flyout {
  position: fixed;
  left: 84px;
  opacity: 0;
  pointer-events: none;
  transform: translateX(-6px);
  min-width: 152px;
  padding: 8px 10px;
  border-radius: 12px;
  background: rgba(15, 23, 42, 0.96);
  border: 1px solid rgba(148, 163, 184, 0.22);
  box-shadow: 0 14px 32px rgba(2, 6, 23, 0.65);
  transition: all 0.16s ease;
  z-index: 60;
}

.dock-app-item:hover .dock-flyout,
.dock-app-item:focus-within .dock-flyout {
  opacity: 1;
  pointer-events: auto;
  transform: translateX(0);
}

.flyout-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
}

.flyout-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  white-space: nowrap;
}

.flyout-tag {
  font-size: 10px;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(99, 102, 241, 0.2);
  color: #c7d2fe;
}

.flyout-actions {
  display: flex;
  gap: 6px;
}

.flyout-action {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  padding: 4px 7px;
  border-radius: 7px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
  transition: all 0.15s ease;
}

.flyout-action:hover {
  color: var(--text-primary);
  background: rgba(99, 102, 241, 0.26);
}

.flyout-action.danger:hover {
  color: #fecdd3;
  background: rgba(244, 63, 94, 0.28);
}

@media (max-width: 768px) {
  .left-dock {
    left: 8px;
    width: 54px;
    padding: 8px 6px;
  }
}
</style>
