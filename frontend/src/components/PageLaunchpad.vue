<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronUp, Pencil, Pin, Plus } from 'lucide-vue-next'
import type { AppItem } from '../types'
import AppIcon from './AppIcon.vue'
import SearchBar from './SearchBar.vue'

const props = defineProps<{
  apps: AppItem[]
  engineId: string
}>()

const emit = defineEmits<{
  (e: 'update:engineId', id: string): void
  (e: 'open-app', app: AppItem): void
  (e: 'add-app'): void
  (e: 'edit-app', app: AppItem): void
  (e: 'toggle-pin', app: AppItem): void
  (e: 'go-dashboard'): void
}>()

const searchRef = ref<InstanceType<typeof SearchBar> | null>(null)
const activeGroup = ref('全部')

const groups = computed(() => {
  const set = new Set<string>()
  for (const app of props.apps) {
    set.add(app.groupName || '常用网站')
  }
  return ['全部', ...Array.from(set)]
})

const groupedApps = computed(() => {
  const map = new Map<string, AppItem[]>()
  for (const app of props.apps) {
    const g = app.groupName || '常用网站'
    if (activeGroup.value !== '全部' && g !== activeGroup.value) continue
    if (!map.has(g)) map.set(g, [])
    map.get(g)!.push(app)
  }
  return Array.from(map.entries())
})

function focusSearch() {
  searchRef.value?.focusInput()
}

defineExpose({ focusSearch })
</script>

<template>
  <section class="page-launchpad">
    <div class="page-inner">
      <!-- Top Bar -->
      <header class="launch-top">
        <button class="flip-chip" @click="emit('go-dashboard')">
          <ChevronUp :size="15" />
          <span>返回第一页 · 控制面板</span>
        </button>

        <button class="add-primary-btn" @click="emit('add-app')">
          <Plus :size="16" />
          <span>添加网站</span>
        </button>
      </header>

      <!-- Centered Search Bar on Page 2 -->
      <div class="search-row">
        <SearchBar
          ref="searchRef"
          :apps="apps"
          :engine-id="engineId"
          @update:engine-id="emit('update:engineId', $event)"
          @open-app="emit('open-app', $event)"
        />
      </div>

      <!-- Category Filter Pills -->
      <div class="group-tabs">
        <button
          v-for="g in groups"
          :key="g"
          class="group-pill"
          :class="{ active: activeGroup === g }"
          @click="activeGroup = g"
        >
          {{ g }}
        </button>
      </div>

      <!-- Pure Icon Launchpad Grid -->
      <div class="launchpad-scroll" data-scrollable="true">
        <div v-for="[groupName, items] in groupedApps" :key="groupName" class="group-block">
          <div v-if="activeGroup === '全部'" class="group-heading">
            <span>{{ groupName }}</span>
            <span class="group-count">{{ items.length }}</span>
          </div>

          <div class="icon-grid">
            <div
              v-for="app in items"
              :key="app.id"
              class="app-tile glass-card"
              role="button"
              tabindex="0"
              :aria-label="`打开 ${app.title}`"
              @click="emit('open-app', app)"
              @keydown.enter.self="emit('open-app', app)"
              @keydown.space.self.prevent="emit('open-app', app)"
            >
              <div class="tile-actions" @click.stop>
                <button
                  class="tile-mini-btn"
                  :class="{ pinned: app.pinned }"
                  :title="app.pinned ? '取消固定到 Dock' : '固定到左侧 Dock'"
                  @click="emit('toggle-pin', app)"
                >
                  <Pin :size="12" />
                </button>
                <button
                  class="tile-mini-btn"
                  title="编辑"
                  @click="emit('edit-app', app)"
                >
                  <Pencil :size="12" />
                </button>
              </div>

              <AppIcon
                :icon-type="app.iconType"
                :icon-value="app.iconValue"
                :icon-color="app.iconColor"
                :title="app.title"
                :size="54"
                :radius="16"
              />
              <span class="tile-title">{{ app.title }}</span>
            </div>

            <button
              v-if="activeGroup !== '全部' || groupName === groupedApps[groupedApps.length - 1]?.[0]"
              class="app-tile add-tile"
              @click="emit('add-app')"
            >
              <div class="add-icon-circle">
                <Plus :size="24" />
              </div>
              <span class="tile-title">添加应用</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.page-launchpad {
  width: 100%;
  height: 100vh;
  padding: 22px 64px 24px 96px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.page-inner {
  width: 100%;
  max-width: 1160px;
  margin: 0 auto;
  height: 100%;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.launch-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.flip-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-secondary);
  background: rgba(30, 41, 64, 0.65);
  border: 1px solid rgba(148, 163, 184, 0.18);
  transition: all 0.2s ease;
}

.flip-chip:hover {
  color: var(--text-primary);
  border-color: rgba(129, 140, 248, 0.48);
  transform: translateY(-1px);
}

.add-primary-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 15px;
  border-radius: 12px;
  font-size: 13px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
  box-shadow: 0 6px 20px rgba(99, 102, 241, 0.35);
  transition: transform 0.15s ease, filter 0.15s ease;
}

.add-primary-btn:hover {
  filter: brightness(1.08);
  transform: translateY(-1px);
}

.search-row {
  padding: 4px 0;
}

.group-tabs {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  gap: 8px;
}

.group-pill {
  padding: 6px 14px;
  border-radius: 999px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-secondary);
  background: rgba(16, 22, 36, 0.62);
  border: 1px solid rgba(148, 163, 184, 0.14);
  transition: all 0.18s ease;
}

.group-pill:hover {
  color: var(--text-primary);
  border-color: rgba(148, 163, 184, 0.3);
}

.group-pill.active {
  background: rgba(99, 102, 241, 0.26);
  color: #e0e7ff;
  border-color: rgba(129, 140, 248, 0.5);
}

.launchpad-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px 4px 20px;
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.group-block {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.group-heading {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-secondary);
  padding-left: 4px;
}

.group-count {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.12);
  color: var(--text-muted);
}

.icon-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
  gap: 14px;
}

.app-tile {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 18px 10px 14px;
  border-radius: 18px;
  cursor: pointer;
  user-select: none;
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1), border-color 0.2s ease, background 0.2s ease;
}

.app-tile:hover {
  transform: translateY(-4px);
  background: rgba(24, 34, 56, 0.86);
  border-color: rgba(129, 140, 248, 0.42);
}

.tile-title {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-primary);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  text-align: center;
}

.tile-actions {
  position: absolute;
  top: 7px;
  right: 7px;
  display: flex;
  gap: 4px;
  opacity: 0;
  transition: opacity 0.16s ease;
}

.app-tile:hover .tile-actions,
.app-tile:focus-within .tile-actions {
  opacity: 1;
}

@media (hover: none) {
  .tile-actions {
    opacity: 1;
  }
}

.tile-mini-btn {
  width: 24px;
  height: 24px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(15, 23, 42, 0.85);
  border: 1px solid rgba(148, 163, 184, 0.2);
}

.tile-mini-btn:hover {
  color: #ffffff;
  border-color: rgba(129, 140, 248, 0.55);
}

.tile-mini-btn.pinned {
  color: var(--accent-cyan);
  border-color: rgba(34, 211, 238, 0.4);
}

.add-tile {
  background: rgba(15, 23, 42, 0.38);
  border: 1px dashed rgba(148, 163, 184, 0.26);
  box-shadow: none;
}

.add-tile:hover {
  background: rgba(99, 102, 241, 0.12);
  border-color: rgba(129, 140, 248, 0.65);
}

.add-icon-circle {
  width: 54px;
  height: 54px;
  border-radius: 16px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.08);
}

.add-tile:hover .add-icon-circle {
  color: #c7d2fe;
  background: rgba(99, 102, 241, 0.2);
}

@media (max-width: 768px) {
  .page-launchpad {
    padding: 16px 16px 16px 70px;
  }
}
</style>
