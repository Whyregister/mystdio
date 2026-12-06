<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ChevronUp, Pencil, Pin, Plus, SlidersHorizontal } from 'lucide-vue-next'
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
const editMode = ref(false)
const logoSrc = ref('/logo.png')
const nowDate = ref(new Date())
let clockTimer: number | null = null

const timeText = computed(() =>
  nowDate.value.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false }),
)

onMounted(() => {
  clockTimer = window.setInterval(() => {
    nowDate.value = new Date()
  }, 15_000)
})

onBeforeUnmount(() => {
  if (clockTimer) clearInterval(clockTimer)
})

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

function onTileClick(app: AppItem) {
  if (editMode.value) {
    emit('edit-app', app)
    return
  }
  emit('open-app', app)
}

function onLogoError() {
  if (logoSrc.value !== '/favicon.svg') logoSrc.value = '/favicon.svg'
}

function focusSearch() {
  searchRef.value?.focusInput()
}

defineExpose({ focusSearch })
</script>

<template>
  <section class="page-launchpad">
    <div class="page-inner">
      <!-- Zone A: Aligned Top Header -->
      <header class="launch-top glass-card">
        <div class="top-left">
          <div class="brand-mark">
            <img :src="logoSrc" alt="MyStdio Deck" @error="onLogoError" />
          </div>
          <div class="top-meta">
            <h1>应用启动台</h1>
            <span class="top-sub tabular-nums">{{ timeText }} · 共 {{ apps.length }} 个应用</span>
          </div>
        </div>

        <div class="top-actions">
          <button type="button" class="flip-chip" @click="emit('go-dashboard')">
            <ChevronUp :size="15" />
            <span>控制面板</span>
          </button>

          <button
            type="button"
            class="edit-mode-btn"
            :class="{ active: editMode }"
            @click="editMode = !editMode"
          >
            <SlidersHorizontal :size="14" />
            <span>{{ editMode ? '完成编辑' : '管理' }}</span>
          </button>

          <button type="button" class="add-primary-btn" @click="emit('add-app')">
            <Plus :size="16" />
            <span>添加网站</span>
          </button>
        </div>
      </header>

      <!-- Zone B: Aligned Hero Search Bar -->
      <div class="search-hero">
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
          type="button"
          class="group-pill"
          :class="{ active: activeGroup === g }"
          @click="activeGroup = g"
        >
          {{ g }}
        </button>
      </div>

      <!-- Spacious Pure App Icon Grid -->
      <div class="launchpad-scroll" :class="{ editing: editMode }" data-scrollable="true">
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
              :aria-label="editMode ? `编辑 ${app.title}` : `打开 ${app.title}`"
              @click="onTileClick(app)"
              @keydown.enter.self="onTileClick(app)"
              @keydown.space.self.prevent="onTileClick(app)"
            >
              <div class="tile-actions" @click.stop>
                <button
                  type="button"
                  class="tile-mini-btn"
                  :class="{ pinned: app.pinned }"
                  :aria-label="app.pinned ? '取消固定到 Dock' : '固定到左侧 Dock'"
                  :title="app.pinned ? '取消固定到 Dock' : '固定到左侧 Dock'"
                  @click="emit('toggle-pin', app)"
                >
                  <Pin :size="12" />
                </button>
                <button
                  type="button"
                  class="tile-mini-btn"
                  aria-label="编辑"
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
                :size="56"
                :radius="16"
              />
              <span class="tile-title">{{ app.title }}</span>
            </div>

            <button
              v-if="activeGroup !== '全部' || groupName === groupedApps[groupedApps.length - 1]?.[0]"
              type="button"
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
  height: 100dvh;
  padding: 20px 52px 24px 92px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.page-inner {
  width: 100%;
  max-width: 1480px;
  height: 100%;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 18px;
  min-height: 0;
}

.launch-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 12px 18px;
  border-radius: 18px;
}

.top-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand-mark {
  width: 40px;
  height: 40px;
  border-radius: 11px;
  overflow: hidden;
  border: 1px solid rgba(129, 140, 248, 0.35);
  background: #0b1222;
  flex-shrink: 0;
}

.brand-mark img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.top-meta h1 {
  font-size: 16px;
  font-weight: 700;
  line-height: 1.2;
}

.top-sub {
  font-size: 12px;
  color: var(--text-muted);
}

.top-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.flip-chip,
.edit-mode-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 7px 13px;
  border-radius: 11px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-secondary);
  background: rgba(24, 34, 56, 0.7);
  border: 1px solid rgba(148, 163, 184, 0.18);
}

.flip-chip:hover,
.edit-mode-btn:hover {
  color: var(--text-primary);
  border-color: rgba(129, 140, 248, 0.45);
}

.edit-mode-btn.active {
  background: rgba(34, 211, 238, 0.2);
  color: #a5f3fc;
  border-color: rgba(34, 211, 238, 0.5);
}

.add-primary-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 15px;
  border-radius: 11px;
  font-size: 13px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
  box-shadow: 0 6px 20px rgba(99, 102, 241, 0.35);
}

.add-primary-btn:hover {
  filter: brightness(1.08);
}

.search-hero {
  padding: 6px 0 4px;
}

.group-tabs {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  flex-wrap: balance;
  gap: 8px;
}

.group-pill {
  padding: 6px 15px;
  border-radius: 999px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-secondary);
  background: rgba(13, 19, 34, 0.68);
  border: 1px solid rgba(148, 163, 184, 0.14);
}

.group-pill:hover {
  color: var(--text-primary);
  border-color: rgba(148, 163, 184, 0.3);
}

.group-pill.active {
  background: rgba(99, 102, 241, 0.26);
  color: #e0e7ff;
  border-color: rgba(129, 140, 248, 0.52);
}

.launchpad-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px 4px 24px;
  display: flex;
  flex-direction: column;
  gap: 26px;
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
  grid-template-columns: repeat(auto-fill, minmax(128px, 1fr));
  gap: 16px;
}

.app-tile {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 11px;
  padding: 20px 12px 16px;
  border-radius: 18px;
  cursor: pointer;
  user-select: none;
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1), border-color 0.2s ease, background 0.2s ease;
}

.app-tile:hover {
  transform: translateY(-4px);
  background: rgba(24, 34, 56, 0.88);
  border-color: rgba(129, 140, 248, 0.45);
}

.tile-title {
  font-size: 13px;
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
.app-tile:focus-within .tile-actions,
.launchpad-scroll.editing .tile-actions {
  opacity: 1;
}

.tile-mini-btn {
  width: 24px;
  height: 24px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(13, 19, 34, 0.9);
  border: 1px solid rgba(148, 163, 184, 0.22);
}

.tile-mini-btn:hover {
  color: #ffffff;
  border-color: rgba(129, 140, 248, 0.58);
}

.tile-mini-btn.pinned {
  color: var(--accent-cyan);
  border-color: rgba(34, 211, 238, 0.44);
}

.add-tile {
  background: rgba(13, 19, 34, 0.36);
  border: 1px dashed rgba(148, 163, 184, 0.28);
  box-shadow: none;
}

.add-tile:hover {
  background: rgba(99, 102, 241, 0.12);
  border-color: rgba(129, 140, 248, 0.65);
}

.add-icon-circle {
  width: 56px;
  height: 56px;
  border-radius: 16px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.08);
}

.add-tile:hover .add-icon-circle {
  color: #c7d2fe;
  background: rgba(99, 102, 241, 0.22);
}

@media (max-width: 768px) {
  .page-launchpad {
    height: auto;
    min-height: 100dvh;
    padding: 14px 14px calc(92px + env(safe-area-inset-bottom, 0px));
    overflow: visible;
  }

  .page-inner {
    height: auto;
    gap: 14px;
  }

  .launch-top {
    padding: 10px 12px;
  }

  .flip-chip,
  .add-primary-btn {
    display: none;
  }

  .group-tabs {
    justify-content: flex-start;
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .group-tabs::-webkit-scrollbar {
    display: none;
  }

  .group-pill {
    flex-shrink: 0;
  }

  .launchpad-scroll {
    overflow: visible;
    padding: 0;
  }

  .icon-grid {
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }

  .app-tile {
    padding: 12px 6px 10px;
    border-radius: 15px;
    gap: 7px;
  }

  .tile-title {
    font-size: 11.5px;
  }
}
</style>
