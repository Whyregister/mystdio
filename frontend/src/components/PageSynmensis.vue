<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { PanelLeft, RefreshCw, Search } from 'lucide-vue-next'
import { fetchJson } from '../api/client'
import { jsonCall, repoURL, type FileDoc, type SearchItem, type TreeItem } from '../api/synmensis'
import SynmensisBrowser from './SynmensisBrowser.vue'
import SynmensisReviews from './SynmensisReviews.vue'
import TodoWidget from './TodoWidget.vue'
import type { EditorFontStyle } from './editor/types'

export type KnowledgeMobileAction = 'directory' | 'reviews' | 'todo' | 'quick-note' | 'search'
export type KnowledgeMobileNavState = { view: number; directoryOpen: boolean; searchOpen: boolean }

const props = defineProps<{ active: boolean; backendOnline: boolean; mobile: boolean }>()
const emit = defineEmits<{ 'mobile-nav-state': [state: KnowledgeMobileNavState] }>()
const views = ['浏览', '速记', '审批', '待办']
const view = ref(0)
const browser = ref<InstanceType<typeof SynmensisBrowser> | null>(null)
const directoryOpen = ref(true)
const documentState = ref({ path: '', status: '' })
const searchOpen = ref(false)
const mobileSearchPanel = ref<HTMLElement | null>(null)
const mobileSearchInput = ref<HTMLInputElement | null>(null)
const mobileOverlayOpen = computed(() => props.mobile &&
  ((view.value === 0 && directoryOpen.value && props.backendOnline) || searchOpen.value))
const fontKey = 'mystdio_synmensis_font'
const font = ref<EditorFontStyle>(localStorage.getItem(fontKey) === 'serif' ? 'serif' : 'sans')
watch(font, (value) => localStorage.setItem(fontKey, value))
watch([view, directoryOpen, searchOpen], ([view, directoryOpen, searchOpen]) => {
  emit('mobile-nav-state', { view, directoryOpen, searchOpen })
}, { immediate: true })
const items = ref<TreeItem[]>([])
const query = ref('')
const results = ref<SearchItem[]>([])
const showResults = ref(false)
const searching = ref(false)
const syncing = ref(false)
const treeLoading = ref(false)
const message = ref('')
const searchError = ref('')
const note = ref({ title: '', tags: '', content: '' })
const noteMessage = ref('')
const savingNote = ref(false)
let searchTimer: number | undefined
let searchRequest: AbortController | undefined
let treeSequence = 0

async function refreshTree() {
  const sequence = ++treeSequence
  treeLoading.value = true
  try {
    const response = await jsonCall<{ items: TreeItem[] }>(repoURL('tree'))
    if (sequence === treeSequence) items.value = response.items
  } catch (err) {
    if (sequence === treeSequence) message.value = (err as Error).message
  } finally {
    if (sequence === treeSequence) treeLoading.value = false
  }
}

async function search() {
  searchRequest?.abort()
  if (!query.value.trim()) return
  const request = new AbortController()
  searchRequest = request
  searching.value = true
  searchError.value = ''
  try {
    const response = await fetchJson<{ items: SearchItem[] }>(repoURL('search', { q: query.value.trim() }), {
      signal: request.signal, cache: 'no-store',
    })
    if (!request.signal.aborted) results.value = response.items
  } catch (err) {
    if (!request.signal.aborted) searchError.value = (err as Error).message
  } finally {
    if (searchRequest === request) searching.value = false
  }
}

watch(query, (value) => {
  window.clearTimeout(searchTimer)
  searchRequest?.abort()
  results.value = []
  searchError.value = ''
  const hasQuery = Boolean(value.trim())
  showResults.value = hasQuery && (!props.mobile || searchOpen.value)
  searching.value = hasQuery
  if (hasQuery) searchTimer = window.setTimeout(search, 230)
})

function closeMobileSearch() {
  const focused = document.activeElement
  if (focused instanceof HTMLElement && mobileSearchPanel.value?.contains(focused)) focused.blur()
  searchOpen.value = false
  showResults.value = false
}

function dismissMobileSearch() {
  closeMobileSearch()
  document.getElementById('knowledge-mobile-search')?.focus({ preventScroll: true })
}

function onMobileSearchKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.active && searchOpen.value) dismissMobileSearch()
}

function handleMobileNavAction(action: KnowledgeMobileAction) {
  if (action === 'search') {
    if (searchOpen.value) {
      dismissMobileSearch()
    } else {
      directoryOpen.value = false
      searchOpen.value = true
      showResults.value = Boolean(query.value.trim())
      void nextTick(() => mobileSearchInput.value?.focus({ preventScroll: true }))
    }
    return
  }

  closeMobileSearch()
  if (action === 'directory') {
    directoryOpen.value = view.value !== 0 || !directoryOpen.value
    view.value = 0
    return
  }

  directoryOpen.value = false
  selectView({ reviews: 2, todo: 3, 'quick-note': 1 }[action])
}

async function open(path: string) {
  closeMobileSearch()
  view.value = 0
  if (props.mobile) directoryOpen.value = false
  await nextTick()
  if (props.mobile) window.scrollTo({ top: 0, left: 0, behavior: 'instant' })
  await browser.value?.open(path)
  await nextTick()
  if (props.mobile) window.scrollTo({ top: 0, left: 0, behavior: 'instant' })
}

async function synchronize() {
  if (syncing.value) return
  syncing.value = true
  message.value = ''
  try {
    const stats = await jsonCall<{ updated: number; deleted: number; skipped: boolean }>(repoURL('sync'), 'POST')
    message.value = stats.skipped ? '索引已是最新版本' : `同步完成，更新 ${stats.updated} 篇，移除 ${stats.deleted} 篇`
    await refreshTree()
    if (query.value.trim()) await search()
  } catch (err) {
    message.value = (err as Error).message
  } finally {
    syncing.value = false
  }
}

function addTag(tag: string) {
  const tags = note.value.tags.split(/[,，]/).map((item) => item.trim()).filter(Boolean)
  if (!tags.includes(tag)) note.value.tags = [...tags, tag].join(', ')
}

async function saveNote() {
  if (savingNote.value || !note.value.content.trim()) return
  savingNote.value = true
  noteMessage.value = ''
  try {
    const document = await jsonCall<FileDoc>(repoURL('quick-note'), 'POST', {
      title: note.value.title,
      content: note.value.content,
      tags: note.value.tags.split(/[,，]/).map((item) => item.trim()).filter(Boolean),
    })
    note.value = { title: '', content: '', tags: '' }
    noteMessage.value = `已保存到 ${document.path}`
    await refreshTree()
  } catch (err) {
    noteMessage.value = (err as Error).message
  } finally {
    savingNote.value = false
  }
}

function closeSearch(event: KeyboardEvent) {
  if (event.key === 'Escape') showResults.value = false
}

function selectView(index: number) {
  view.value = index
  showResults.value = false
}

onMounted(() => {
  if (props.backendOnline) void refreshTree()
  window.addEventListener('keydown', onMobileSearchKeydown)
})
watch(() => props.active, (active) => {
  if (!active) closeMobileSearch()
  else if (props.backendOnline) void refreshTree()
})
watch(() => props.mobile, (mobile) => {
  if (!mobile) closeMobileSearch()
  directoryOpen.value = !mobile || !documentState.value.path
})
onBeforeUnmount(() => {
  window.clearTimeout(searchTimer)
  searchRequest?.abort()
  window.removeEventListener('keydown', onMobileSearchKeydown)
})

defineExpose({ handleMobileNavAction })
</script>

<template>
  <div class="workspace-page synmensis-page theme-paper" :data-font="font">
    <header class="knowledge-toolbar" :inert="mobileOverlayOpen">
      <button v-if="!mobile && view === 0 && backendOnline" type="button" class="directory-toggle"
        :aria-expanded="directoryOpen" aria-controls="synmensis-directory" aria-label="目录"
        @click="directoryOpen = !directoryOpen">
        <PanelLeft :size="17" />
      </button>
      <nav class="knowledge-path" aria-label="文档路径" :title="view === 0 ? documentState.path : views[view]">
        <template v-if="view === 0 && documentState.path">
          <span v-if="!mobile && documentState.path.includes('/')" class="path-parent">{{ documentState.path.split('/').slice(0, -1).join(' / ') }} / </span>
          {{ documentState.path.split('/').at(-1) }}
        </template>
        <template v-else>{{ view === 0 ? '知识库' : views[view] }}</template>
      </nav>
      <div v-if="!mobile" class="knowledge-controls">
        <nav class="knowledge-views" aria-label="知识库视图">
          <button v-for="(label, index) in views" :key="label" type="button"
            :aria-pressed="view === index" @click="selectView(index)">{{ label }}</button>
        </nav>
        <div class="knowledge-search" @keydown="closeSearch">
          <label class="search-field">
            <Search :size="15" aria-hidden="true" />
            <input v-model="query" type="search" placeholder="搜索知识库" aria-label="搜索知识库"
              :disabled="!backendOnline" @focus="showResults = Boolean(query.trim())" />
          </label>
          <section v-if="showResults" class="deck-block search-results" aria-label="搜索结果">
            <div class="deck-row spread"><h2>搜索结果</h2><button type="button" @click="showResults = false">关闭</button></div>
            <p v-if="searching" role="status">搜索中…</p>
            <p v-else-if="searchError" role="alert">{{ searchError }}</p>
            <p v-else-if="!results.length">没有匹配文档</p>
            <button v-for="item in results" :key="item.path" type="button" class="search-result" @click="open(item.path)">
              <strong>{{ item.title }}</strong><small>{{ item.path }}</small><span>{{ item.snippet }}</span>
            </button>
          </section>
        </div>
        <button class="sync-button" type="button" :disabled="syncing || !backendOnline" @click="synchronize">
          <RefreshCw :size="15" /> {{ syncing ? '同步中…' : '同步' }}
        </button>
      </div>
      <div class="paper-font-picker" role="group" aria-label="阅读字体">
        <button type="button" :aria-pressed="font === 'sans'" @click="font = 'sans'">无衬线</button>
        <button type="button" :aria-pressed="font === 'serif'" @click="font = 'serif'">书卷</button>
      </div>
      <div v-if="view === 0 && documentState.status" class="document-status"
        role="status" :title="documentState.status" :data-status="documentState.status">
        <i aria-hidden="true" /><span>{{ documentState.status }}</span>
      </div>
      <button v-if="mobile" type="button" class="sync-button mobile-sync" aria-label="同步知识库"
        :title="syncing ? '同步中…' : '同步知识库'" :aria-busy="syncing"
        :disabled="syncing || !backendOnline" @click="synchronize">
        <RefreshCw :size="16" aria-hidden="true" />
      </button>
    </header>

    <p v-if="message" class="deck-notice page-message" role="status">{{ message }}</p>
    <p v-if="!backendOnline" class="page-message">连接 Deck 后即可使用知识库。</p>
    <template v-else>
      <SynmensisBrowser v-show="view === 0" ref="browser" v-model:directory-open="directoryOpen" :inert="mobile && searchOpen"
        :active="active && view === 0 && !searchOpen" :items="items" :tree-loading="treeLoading" :font-style="font" :mobile="mobile"
        @changed="refreshTree" @document-state="documentState = $event" />
      <div v-if="view !== 0" class="paper-subview" :inert="mobileOverlayOpen" data-scrollable="true">
      <form v-if="view === 1" class="quick-form" @submit.prevent="saveNote">
        <h2>闪念速记</h2>
        <label>标题（可选）<input v-model="note.title" maxlength="200" /></label>
        <label>标签（用逗号分隔）<input v-model="note.tags" /></label>
        <div class="deck-row"><button v-for="tag in ['灵感', '待整理', '项目']" :key="tag" type="button" class="paper-pill" data-tone="blue" @click="addTag(tag)">{{ tag }}</button></div>
        <label>正文<textarea v-model="note.content" rows="9" required placeholder="记下此刻的想法…" /></label>
        <div class="deck-row">
          <button type="submit" class="primary" :disabled="savingNote || !note.content.trim()">{{ savingNote ? '保存中…' : '保存到 afflatus' }}</button>
          <span v-if="noteMessage" role="status">{{ noteMessage }}</span>
        </div>
      </form>
      <SynmensisReviews v-if="view === 2" @changed="refreshTree" />
      <TodoWidget v-if="view === 3" :backend-online="backendOnline" />
      </div>
    </template>

    <section v-if="mobile && searchOpen" ref="mobileSearchPanel" class="mobile-search-panel" role="dialog" aria-label="搜索知识库">
      <div class="mobile-search-bar">
        <label class="search-field">
          <Search :size="16" aria-hidden="true" />
          <input ref="mobileSearchInput" v-model="query" type="search" placeholder="搜索知识库" aria-label="搜索知识库"
            :disabled="!backendOnline" />
        </label>
        <button type="button" @click="dismissMobileSearch">关闭</button>
      </div>
      <div class="mobile-search-results" role="region" aria-label="搜索结果" data-scrollable="true">
        <p v-if="!backendOnline" class="muted">连接 Deck 后即可搜索知识库。</p>
        <template v-else-if="showResults">
          <p v-if="searching" role="status">搜索中…</p>
          <p v-else-if="searchError" role="alert">{{ searchError }}</p>
          <p v-else-if="!results.length">没有匹配文档</p>
          <button v-for="item in results" :key="item.path" type="button" class="search-result" @click="open(item.path)">
            <strong>{{ item.title }}</strong><small>{{ item.path }}</small><span>{{ item.snippet }}</span>
          </button>
        </template>
      </div>
    </section>
  </div>
</template>

<style scoped>
.synmensis-page {
  max-width: none; height: 100%; grid-template-rows: auto minmax(0, 1fr); align-content: stretch;
  gap: 0; padding: 0 0 0 84px; background: var(--paper-canvas); color: var(--paper-ink);
}
.synmensis-page:has(.page-message):has(.browser-layout, .paper-subview) { grid-template-rows: auto auto minmax(0, 1fr); }
.knowledge-toolbar {
  position: relative; z-index: 6; display: flex; align-items: center; min-width: 0;
  gap: 11px; min-height: 56px; padding: 7px 38px 7px 16px;
  border-bottom: 1px solid var(--paper-border); background: var(--paper-canvas); font-family: var(--paper-sans);
}
.knowledge-path { flex: 0 1 300px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; font-weight: 570; }
.path-parent { color: var(--paper-muted); font-weight: 400; }
.knowledge-controls { flex: 1 1 400px; min-width: 0; display: flex; align-items: center; gap: 9px; }
.knowledge-views, .paper-font-picker {
  display: flex; flex: none; align-items: center; gap: 1px; padding: 2px; border-radius: 999px;
  background: var(--paper-sidebar); white-space: nowrap;
}
.knowledge-toolbar .knowledge-views button, .knowledge-toolbar .paper-font-picker button { border-radius: 999px; padding: 5px 10px; }
.knowledge-toolbar .knowledge-views button[aria-pressed=true],
.knowledge-toolbar .paper-font-picker button[aria-pressed=true] { background: var(--paper-canvas); box-shadow: 0 1px 3px var(--paper-shadow-color); }
.knowledge-search { position: relative; flex: 1 1 100px; min-width: 0; max-width: 290px; margin-inline-start: auto; }
.workspace-page label.search-field { display: flex; align-items: center; position: relative; color: var(--paper-muted); }
.search-field svg { position: absolute; left: 10px; pointer-events: none; }
.workspace-page .search-field input { padding-inline-start: 31px; border-radius: 999px; }
.search-results {
  position: absolute; z-index: 7; inset-inline-end: 0; width: max(100%, min(320px, 58vw));
  top: calc(100% + 7px); max-height: min(60dvh, 500px); overflow: auto; box-shadow: var(--paper-shadow);
}
.search-result { display: grid !important; justify-items: start; text-align: left; width: 100%; min-width: 0; margin-top: 7px; overflow-wrap: anywhere; }
.search-result small { color: var(--paper-blue); }
.search-result > span { color: var(--paper-muted); }
.sync-button, .document-status { flex: none; white-space: nowrap; }
.document-status { display: flex; align-items: center; gap: 6px; color: var(--paper-muted); font-size: 12px; }
.document-status i { width: 7px; height: 7px; border-radius: 50%; background: var(--paper-muted); }
.document-status[data-status="已保存"] i { background: var(--paper-green); }
.document-status[data-status="编辑中"] i, .document-status[data-status="保存中"] i { background: var(--paper-yellow); }
.document-status[data-status="冲突"] i { background: var(--paper-red); }
.page-message { margin: 8px 24px; align-self: start; }
.paper-subview { min-height: 0; max-width: 100%; overflow: hidden auto; padding: 28px clamp(20px, 5vw, 70px) 48px; }
.quick-form { display: grid; gap: 14px; max-width: 740px; margin-inline: auto; }
.quick-form h2 { font-size: 1.35rem; }
.quick-form textarea { line-height: 1.75; }
@media (min-width: 769px) and (max-width: 1040px) {
  .knowledge-toolbar { gap: 5px; padding-inline: 8px 25px; }
  .knowledge-controls { gap: 4px; }
  .knowledge-toolbar .knowledge-views button, .knowledge-toolbar .paper-font-picker button { padding-inline: 6px; }
}
@media (max-width: 768px) {
  .synmensis-page { padding: 0; width: 100%; max-width: 100%; overflow: hidden; }
  .knowledge-toolbar { min-height: calc(46px + env(safe-area-inset-top)); padding: calc(3px + env(safe-area-inset-top)) 10px 3px; gap: 5px; }
  .knowledge-path { flex: 1 1 auto; text-align: center; }
  .knowledge-toolbar .paper-font-picker button { min-height: 32px; padding: 3px 6px; font-size: 12px; }
  .document-status { position: relative; padding: 4px 2px; }
  .document-status span { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .knowledge-toolbar .mobile-sync { justify-content: center; width: 36px; padding: 4px; }
  .mobile-search-panel {
    position: fixed; z-index: 44; inset: 0 0 var(--paper-nav-space) 0;
    display: flex; flex-direction: column; width: 100%; max-width: 100%; overflow: hidden;
    background: var(--paper-canvas); padding-top: env(safe-area-inset-top, 0px); font-family: var(--paper-sans);
  }
  .mobile-search-bar { display: flex; gap: 8px; align-items: center; padding: 8px 14px; border-bottom: 1px solid var(--paper-border); }
  .mobile-search-bar .search-field { flex: 1 1 auto; min-width: 0; }
  .mobile-search-bar .search-field input { font-size: 16px; }
  .mobile-search-bar button { flex: none; min-height: 44px; }
  .mobile-search-results { flex: 1 1 auto; min-height: 0; overflow: hidden auto; overscroll-behavior: contain; padding: 12px 14px; }
  .mobile-search-results .search-result { background: var(--paper-sidebar); padding: 10px; }
  .paper-subview { padding: 20px 15px calc(var(--paper-nav-space) + 25px); }
}
</style>
