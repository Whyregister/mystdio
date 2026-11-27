<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronDown, CornerDownLeft, ExternalLink, Search, X } from 'lucide-vue-next'
import type { AppItem, SearchEngine } from '../types'
import AppIcon from './AppIcon.vue'

const ENGINES: SearchEngine[] = [
  {
    id: 'google',
    name: 'Google',
    placeholder: '使用 Google 搜索，或输入关键词直达站内应用…',
    searchUrl: (q) => `https://www.google.com/search?q=${encodeURIComponent(q)}`,
    color: '#4285F4',
  },
  {
    id: 'baidu',
    name: '百度',
    placeholder: '百度一下，或输入关键词直达站内应用…',
    searchUrl: (q) => `https://www.baidu.com/s?wd=${encodeURIComponent(q)}`,
    color: '#3385FF',
  },
  {
    id: 'bing',
    name: 'Bing',
    placeholder: '使用必应搜索，或输入关键词直达站内应用…',
    searchUrl: (q) => `https://www.bing.com/search?q=${encodeURIComponent(q)}`,
    color: '#0EA5E9',
  },
  {
    id: 'github',
    name: 'GitHub',
    placeholder: '搜索 GitHub 仓库与代码…',
    searchUrl: (q) => `https://github.com/search?q=${encodeURIComponent(q)}`,
    color: '#E2E8F0',
  },
  {
    id: 'bilibili',
    name: '哔哩哔哩',
    placeholder: '搜索哔哩哔哩视频与教程…',
    searchUrl: (q) => `https://search.bilibili.com/all?keyword=${encodeURIComponent(q)}`,
    color: '#FB7299',
  },
]

const props = defineProps<{
  apps: AppItem[]
  engineId: string
}>()

const emit = defineEmits<{
  (e: 'update:engineId', id: string): void
  (e: 'open-app', app: AppItem): void
}>()

const query = ref('')
const menuOpen = ref(false)
const focused = ref(false)
const inputEl = ref<HTMLInputElement | null>(null)

const currentEngine = computed(
  () => ENGINES.find((e) => e.id === props.engineId) || ENGINES[0],
)

const matchedApps = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return []
  return props.apps
    .filter(
      (a) =>
        a.title.toLowerCase().includes(q) ||
        a.url.toLowerCase().includes(q) ||
        a.groupName.toLowerCase().includes(q) ||
        a.description.toLowerCase().includes(q),
    )
    .slice(0, 5)
})

function selectEngine(id: string) {
  emit('update:engineId', id)
  menuOpen.value = false
  inputEl.value?.focus()
}

function cycleEngine(e: KeyboardEvent) {
  e.preventDefault()
  const idx = ENGINES.findIndex((item) => item.id === currentEngine.value.id)
  const next = ENGINES[(idx + 1) % ENGINES.length]
  emit('update:engineId', next.id)
}

function handleSubmit() {
  const q = query.value.trim()
  if (!q) return
  // Direct URL detection
  if (/^https?:\/\//i.test(q) || /^[a-z0-9-]+(\.[a-z0-9-]+)+(\/.*)?$/i.test(q)) {
    const target = /^https?:\/\//i.test(q) ? q : `https://${q}`
    window.open(target, '_blank', 'noopener,noreferrer')
    query.value = ''
    return
  }
  window.open(currentEngine.value.searchUrl(q), '_blank', 'noopener,noreferrer')
}

function launchMatched(app: AppItem) {
  emit('open-app', app)
  query.value = ''
  focused.value = false
}

function handleBlur() {
  setTimeout(() => {
    focused.value = false
    menuOpen.value = false
  }, 160)
}

function focusInput() {
  inputEl.value?.focus()
}

defineExpose({ focusInput })
</script>

<template>
  <div class="search-shell">
    <form class="search-bar" :class="{ focused }" @submit.prevent="handleSubmit">
      <!-- Engine switcher -->
      <div class="engine-wrap">
        <button
          type="button"
          class="engine-btn"
          title="切换搜索引擎 (按 Tab 快速切换)"
          @mousedown.prevent
          @click="menuOpen = !menuOpen"
        >
          <span class="engine-svg" :style="{ color: currentEngine.color }">
            <!-- Google -->
            <svg v-if="currentEngine.id === 'google'" viewBox="0 0 24 24" width="18" height="18">
              <path fill="#4285F4" d="M23.5 12.3c0-.8-.1-1.6-.2-2.3H12v4.5h6.5c-.3 1.5-1.1 2.8-2.4 3.6v3h3.9c2.3-2.1 3.5-5.2 3.5-8.8z" />
              <path fill="#34A853" d="M12 24c3.2 0 6-1.1 8-2.9l-3.9-3c-1.1.7-2.5 1.2-4.1 1.2-3.1 0-5.8-2.1-6.7-5H1.3v3.1C3.3 21.3 7.3 24 12 24z" />
              <path fill="#FBBC05" d="M5.3 14.3c-.2-.7-.4-1.5-.4-2.3s.1-1.6.4-2.3V6.6H1.3C.5 8.2 0 10.1 0 12s.5 3.8 1.3 5.4l4-3.1z" />
              <path fill="#EA4335" d="M12 4.8c1.8 0 3.4.6 4.6 1.8l3.5-3.5C18 1.1 15.2 0 12 0 7.3 0 3.3 2.7 1.3 6.6l4 3.1c.9-2.9 3.6-4.9 6.7-4.9z" />
            </svg>
            <!-- Baidu -->
            <svg v-else-if="currentEngine.id === 'baidu'" viewBox="0 0 24 24" width="18" height="18">
              <circle cx="6.2" cy="9.5" r="2.1" fill="#3385FF" />
              <circle cx="10" cy="6.2" r="2.2" fill="#3385FF" />
              <circle cx="14.6" cy="6.4" r="2.1" fill="#3385FF" />
              <circle cx="18.2" cy="10" r="2.1" fill="#3385FF" />
              <path fill="#3385FF" d="M12 10.5c-3.4 0-6.2 2.4-6.2 5.4 0 2.3 1.7 3.8 3.9 3.8 1.2 0 1.8-.3 2.4-.3s1.2.3 2.4.3c2.2 0 3.8-1.5 3.8-3.8 0-3-2.8-5.4-6.3-5.4z" />
            </svg>
            <!-- Bing -->
            <svg v-else-if="currentEngine.id === 'bing'" viewBox="0 0 24 24" width="18" height="18">
              <path fill="#0EA5E9" d="M5 3v15.4l4.2 2.6 9.8-5.6V10.6L11.4 8l1.7 4.2 2.9 1.1-6.8 3.8V5.1L5 3z" />
            </svg>
            <!-- GitHub -->
            <svg v-else-if="currentEngine.id === 'github'" viewBox="0 0 24 24" width="18" height="18">
              <path fill="currentColor" d="M12 .5C5.6.5.5 5.6.5 12c0 5.1 3.3 9.4 7.9 10.9.6.1.8-.2.8-.6v-2.1c-3.2.7-3.9-1.5-3.9-1.5-.5-1.3-1.3-1.7-1.3-1.7-1.1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1.1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.8-1.6-2.6-.3-5.3-1.3-5.3-5.7 0-1.3.5-2.3 1.2-3.1-.1-.3-.5-1.5.1-3.1 0 0 1-.3 3.2 1.2a11 11 0 0 1 5.8 0C17.3 4.2 18.3 4.5 18.3 4.5c.6 1.6.2 2.8.1 3.1.8.8 1.2 1.8 1.2 3.1 0 4.4-2.7 5.4-5.3 5.7.4.4.8 1.1.8 2.2v3.3c0 .3.2.7.8.6 4.6-1.5 7.9-5.8 7.9-10.9C23.5 5.6 18.4.5 12 .5z" />
            </svg>
            <!-- Bilibili -->
            <svg v-else viewBox="0 0 24 24" width="18" height="18">
              <path fill="#FB7299" d="M6.8 3.2a1 1 0 0 1 1.4 0L10.4 5.4h3.2l2.2-2.2a1 1 0 1 1 1.4 1.4l-.8.8H18a4 4 0 0 1 4 4v7.2a4 4 0 0 1-4 4H6a4 4 0 0 1-4-4V9.4a4 4 0 0 1 4-4h1.6l-.8-.8a1 1 0 0 1 0-1.4zM6 7.4a2 2 0 0 0-2 2v7.2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9.4a2 2 0 0 0-2-2H6zm2.5 3.6a1.2 1.2 0 0 1 1.2 1.2v1.6a1.2 1.2 0 1 1-2.4 0v-1.6A1.2 1.2 0 0 1 8.5 11zm7 0a1.2 1.2 0 0 1 1.2 1.2v1.6a1.2 1.2 0 1 1-2.4 0v-1.6a1.2 1.2 0 0 1 1.2-1.2z" />
            </svg>
          </span>
          <span class="engine-name">{{ currentEngine.name }}</span>
          <ChevronDown :size="14" class="engine-caret" />
        </button>

        <div v-if="menuOpen" class="engine-dropdown">
          <button
            v-for="eng in ENGINES"
            :key="eng.id"
            type="button"
            class="engine-option"
            :class="{ active: eng.id === currentEngine.id }"
            @mousedown.prevent="selectEngine(eng.id)"
          >
            <span class="opt-dot" :style="{ background: eng.color }" />
            <span>{{ eng.name }}</span>
          </button>
        </div>
      </div>

      <input
        ref="inputEl"
        v-model="query"
        type="text"
        class="search-input"
        :placeholder="currentEngine.placeholder"
        @focus="focused = true"
        @blur="handleBlur"
        @keydown.tab="cycleEngine"
      />

      <button
        v-if="query"
        type="button"
        class="icon-btn"
        title="清空"
        @mousedown.prevent
        @click="query = ''"
      >
        <X :size="16" />
      </button>

      <button type="submit" class="submit-btn" title="搜索">
        <Search :size="16" />
      </button>
    </form>

    <!-- Instant bookmark match dropdown -->
    <div v-if="focused && query.trim()" class="suggestions-panel">
      <div v-if="matchedApps.length > 0" class="sugg-section">
        <div class="sugg-label">站内应用直达</div>
        <button
          v-for="app in matchedApps"
          :key="app.id"
          type="button"
          class="sugg-item"
          @mousedown.prevent="launchMatched(app)"
        >
          <AppIcon
            :icon-type="app.iconType"
            :icon-value="app.iconValue"
            :icon-color="app.iconColor"
            :title="app.title"
            :size="28"
            :radius="8"
          />
          <div class="sugg-meta">
            <span class="sugg-title">{{ app.title }}</span>
            <span class="sugg-url">{{ app.url }}</span>
          </div>
          <ExternalLink :size="14" class="sugg-end" />
        </button>
      </div>

      <button type="button" class="sugg-item web-search" @mousedown.prevent="handleSubmit">
        <Search :size="15" class="web-icon" />
        <span>
          在 <strong>{{ currentEngine.name }}</strong> 中搜索 “{{ query.trim() }}”
        </span>
        <span class="kbd-hint">
          <CornerDownLeft :size="12" /> Enter
        </span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.search-shell {
  position: relative;
  width: 100%;
  max-width: 680px;
  margin: 0 auto;
  z-index: 25;
}

.search-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 54px;
  padding: 6px 8px 6px 10px;
  border-radius: 16px;
  background: rgba(15, 22, 38, 0.84);
  backdrop-filter: blur(20px);
  border: 1px solid rgba(148, 163, 184, 0.2);
  box-shadow: 0 14px 36px rgba(2, 6, 23, 0.45), inset 0 1px 0 rgba(255, 255, 255, 0.05);
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
}

.search-bar.focused {
  border-color: rgba(129, 140, 248, 0.65);
  box-shadow: 0 14px 40px rgba(2, 6, 23, 0.55), 0 0 0 3px rgba(99, 102, 241, 0.16);
}

.engine-wrap {
  position: relative;
  flex-shrink: 0;
}

.engine-btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 40px;
  padding: 0 11px;
  border-radius: 11px;
  background: rgba(30, 41, 64, 0.72);
  border: 1px solid rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
  font-size: 13px;
  font-weight: 500;
  transition: background 0.15s ease;
}

.engine-btn:hover {
  background: rgba(51, 65, 95, 0.76);
}

.engine-svg {
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.engine-caret {
  color: var(--text-muted);
}

.engine-dropdown {
  position: absolute;
  left: 0;
  top: calc(100% + 8px);
  width: 146px;
  padding: 6px;
  border-radius: 13px;
  background: rgba(15, 23, 42, 0.97);
  border: 1px solid rgba(148, 163, 184, 0.2);
  box-shadow: 0 16px 36px rgba(2, 6, 23, 0.68);
  display: flex;
  flex-direction: column;
  gap: 2px;
  z-index: 50;
}

.engine-option {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 8px 10px;
  border-radius: 9px;
  font-size: 13px;
  color: var(--text-secondary);
  text-align: left;
  transition: all 0.14s ease;
}

.engine-option:hover,
.engine-option.active {
  background: rgba(99, 102, 241, 0.22);
  color: var(--text-primary);
}

.opt-dot {
  width: 8px;
  height: 8px;
  border-radius: 999px;
}

.search-input {
  flex: 1;
  min-width: 0;
  height: 100%;
  background: transparent;
  border: none;
  font-size: 15px;
  color: var(--text-primary);
  padding: 0 6px;
}

.search-input:focus-visible {
  outline: none;
}

.search-input::placeholder {
  color: var(--text-muted);
  font-size: 14px;
}

.icon-btn {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-muted);
}

.icon-btn:hover {
  background: rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
}

.submit-btn {
  width: 40px;
  height: 40px;
  border-radius: 11px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
  color: #ffffff;
  box-shadow: 0 4px 14px rgba(99, 102, 241, 0.36);
  transition: transform 0.15s ease, filter 0.15s ease;
}

.submit-btn:hover {
  filter: brightness(1.1);
  transform: translateY(-1px);
}

.suggestions-panel {
  position: absolute;
  left: 0;
  right: 0;
  top: calc(100% + 8px);
  padding: 8px;
  border-radius: 15px;
  background: rgba(13, 19, 34, 0.97);
  backdrop-filter: blur(20px);
  border: 1px solid rgba(148, 163, 184, 0.22);
  box-shadow: 0 20px 48px rgba(2, 6, 23, 0.72);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sugg-label {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
  padding: 4px 10px 6px;
  letter-spacing: 0.04em;
}

.sugg-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 10px;
  text-align: left;
  color: var(--text-primary);
  font-size: 13px;
  transition: background 0.14s ease;
}

.sugg-item:hover {
  background: rgba(99, 102, 241, 0.18);
}

.sugg-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.sugg-title {
  font-weight: 500;
}

.sugg-url {
  font-size: 11px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sugg-end {
  color: var(--text-muted);
}

.web-search {
  color: var(--text-secondary);
  border-top: 1px solid rgba(148, 163, 184, 0.1);
  margin-top: 2px;
  padding-top: 10px;
}

.web-icon {
  color: var(--accent-cyan);
}

.kbd-hint {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  padding: 2px 7px;
  border-radius: 6px;
  background: rgba(148, 163, 184, 0.12);
  color: var(--text-secondary);
}

@media (max-width: 640px) {
  .engine-name {
    display: none;
  }
}
</style>
