<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { BookOpen, ChevronDown, ChevronRight, FileText, Folder, MoreHorizontal, Plus, X } from 'lucide-vue-next'
import { ApiError } from '../api/client'
import { jsonCall, repoURL, type FileDoc, type TreeItem } from '../api/synmensis'
import { joinFrontmatter, splitFrontmatter, type EditableMeta } from '../utils/frontmatter'
import DocumentProperties from './editor/DocumentProperties.vue'
import RichMarkdownEditor from './editor/RichMarkdownEditor.vue'
import type { EditorFontStyle, EditorMode, MarkdownEditorHandle } from './editor/types'

const props = defineProps<{ active: boolean; items: TreeItem[]; fontStyle: EditorFontStyle; treeLoading: boolean; mobile: boolean }>()
const showTree = defineModel<boolean>('directoryOpen', { required: true })
const emit = defineEmits<{
  changed: []
  'document-state': [state: { path: string; status: string }]
}>()
const doc = ref<FileDoc | null>(null)
const draft = ref('')
const mode = ref<EditorMode>('wysiwyg')
const editor = ref<MarkdownEditorHandle>()
const documentScroll = ref<HTMLElement>()
const directory = ref<HTMLElement>()
const editorVersion = ref(0)
const autoSave = ref(false)
const busy = ref(false)
const loading = ref(false)
const message = ref('')
const conflict = ref<{ latest: FileDoc | null } | null>(null)
const expanded = ref(new Set<string>(['', 'wiki']))
const newPath = ref('')
const adding = ref(false)
const dirty = computed(() => doc.value !== null && draft.value !== doc.value.content)
const status = computed(() => conflict.value ? '冲突' : busy.value ? '保存中' : loading.value ? '读取中' : dirty.value ? '编辑中' : doc.value?.readonly ? '只读' : doc.value ? '已保存' : '')
const plain = computed(() => !/\.(md|markdown)$/i.test(doc.value?.path ?? ''))
const parsed = computed(() => splitFrontmatter(draft.value))
const docTitle = computed(() => doc.value?.meta.title || doc.value?.path.split('/').at(-1)?.replace(/\.(md|markdown)$/i, '') || '')
watch([() => doc.value?.path, status], ([path, state]) => emit('document-state', { path: path ?? '', status: state }), { immediate: true })
let timer: number | undefined

interface Node { path: string; name: string; kind: 'tree' | 'blob'; depth: number; children: Map<string, Node> }

const rows = computed(() => {
  const root = new Map<string, Node>()
  for (const item of props.items) {
    let children = root
    const parts = item.path.split('/')
    parts.forEach((name, depth) => {
      const path = parts.slice(0, depth + 1).join('/')
      const kind = depth < parts.length - 1 ? 'tree' : item.type
      let node = children.get(name)
      if (!node) {
        node = { path, name, kind, depth, children: new Map() }
        children.set(name, node)
      }
      children = node.children
    })
  }
  const output: Node[] = []
  function visit(nodes: Map<string, Node>) {
    const ordered = [...nodes.values()].sort((a, b) => a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'tree' ? -1 : 1)
    for (const node of ordered) {
      output.push(node)
      if (node.kind === 'tree' && expanded.value.has(node.path)) visit(node.children)
    }
  }
  const topDirectories = new Map<string, Node>()
  const rootDocuments = new Map<string, Node>()
  for (const [name, node] of root) {
    if (node.kind === 'tree') topDirectories.set(name, node)
    else rootDocuments.set(name, { ...node, depth: 1 })
  }
  if (rootDocuments.size) topDirectories.set('', {
    path: '', name: '根文档', kind: 'tree', depth: 0, children: rootDocuments,
  })
  visit(topDirectories)
  return output
})

function select(docToOpen: FileDoc) {
  conflict.value = null
  doc.value = docToOpen
  draft.value = docToOpen.content
  mode.value = 'wysiwyg'
  editorVersion.value++
  const parts = docToOpen.path.split('/')
  for (let i = 1; i < parts.length; i++) expanded.value.add(parts.slice(0, i).join('/'))
  if (props.mobile) showTree.value = false
  void nextTick(() => documentScroll.value?.scrollTo({ top: 0, left: 0 }))
}

function mayLeave() {
  return !busy.value && !loading.value && (!dirty.value || window.confirm('放弃当前文档的未保存修改？'))
}

async function open(path: string) {
  if (path === doc.value?.path) {
    if (props.mobile) showTree.value = false
    await nextTick()
    documentScroll.value?.scrollTo({ left: 0 })
    return
  }
  if (!mayLeave()) return
  loading.value = true
  if (props.mobile) showTree.value = false
  documentScroll.value?.scrollTo({ top: 0, left: 0 })
  message.value = ''
  try {
    select(await jsonCall<FileDoc>(repoURL('doc', { path })))
  } catch (err) {
    message.value = (err as Error).message
  } finally {
    loading.value = false
  }
}

function toggle(path: string) {
  if (expanded.value.has(path)) expanded.value.delete(path)
  else expanded.value.add(path)
}

async function create() {
  if (!mayLeave()) return
  busy.value = true
  message.value = ''
  try {
    const path = newPath.value.trim()
    const result = await jsonCall<FileDoc>(repoURL('doc', { path }), 'POST', { content: '' })
    select(result)
    adding.value = false
    newPath.value = ''
    emit('changed')
  } catch (err) {
    message.value = (err as Error).message
  } finally {
    busy.value = false
  }
}

function updateBody(body: string) {
  if (doc.value?.readonly === false) draft.value = joinFrontmatter(parsed.value, body)
}

function updateSource(source: string) {
  if (doc.value?.readonly === false) draft.value = source.replace(/\r?\n/g, parsed.value.eol)
}

function updateProperties(patch: Partial<EditableMeta>) {
  if (doc.value?.readonly === false) draft.value = joinFrontmatter(parsed.value, parsed.value.body, patch)
}

function toggleMode() {
  if (plain.value) return
  mode.value = mode.value === 'wysiwyg' ? 'source' : 'wysiwyg'
}

function handleError(err: unknown) {
  if (err instanceof ApiError && err.status === 409) {
    conflict.value = { latest: (err.data.latest as FileDoc | null | undefined) ?? null }
  } else {
    message.value = (err as Error).message
  }
}

async function save() {
  const current = doc.value
  if (!current || current.readonly || !dirty.value || busy.value || loading.value || conflict.value) return
  const content = draft.value
  busy.value = true
  message.value = ''
  try {
    doc.value = await jsonCall<FileDoc>(repoURL('doc', { path: current.path }), 'PUT', { content, expectedSha: current.sha })
    emit('changed')
  } catch (err) {
    handleError(err)
  } finally {
    busy.value = false
  }
}

watch([autoSave, draft, busy, loading, conflict, message, () => props.active], () => {
  window.clearTimeout(timer)
  if (props.active && autoSave.value && dirty.value && !busy.value && !loading.value && !conflict.value && !message.value) {
    timer = window.setTimeout(save, 1500)
  }
})

function onKeydown(event: KeyboardEvent) {
  if (props.mobile && showTree.value && event.key === 'Escape') showTree.value = false
  if (props.active && doc.value && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
    event.preventDefault()
    void save()
  }
}

function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}

watch([showTree, () => props.mobile, () => props.active], ([open, mobile, active]) => {
  if (open && mobile && active) void nextTick(() => directory.value?.focus({ preventScroll: true }))
}, { immediate: true })

watch(showTree, (open) => {
  if (!open && props.mobile && props.active && directory.value?.contains(document.activeElement)) {
    void nextTick(() => document.getElementById('knowledge-mobile-directory')?.focus({ preventScroll: true }))
  }
})

watch(() => props.active, (active) => {
  if (active) window.addEventListener('keydown', onKeydown)
  else window.removeEventListener('keydown', onKeydown)
}, { immediate: true })

watch(dirty, (value) => {
  if (value) window.addEventListener('beforeunload', beforeUnload)
  else window.removeEventListener('beforeunload', beforeUnload)
})

onBeforeUnmount(() => {
  window.clearTimeout(timer)
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('beforeunload', beforeUnload)
})

async function remove() {
  const current = doc.value
  if (!current || current.readonly || busy.value || loading.value || conflict.value) return
  if (!window.confirm(`删除「${current.path}」？`)) return
  busy.value = true
  message.value = ''
  try {
    await jsonCall(repoURL('doc', { path: current.path }), 'DELETE', { expectedSha: current.sha })
    doc.value = null
    draft.value = ''
    showTree.value = true
    emit('changed')
  } catch (err) {
    handleError(err)
  } finally {
    busy.value = false
  }
}

function loadLatest() {
  if (!conflict.value || !window.confirm('放弃本地草稿并载入远端版本？')) return
  if (conflict.value.latest) select(conflict.value.latest)
  else {
    doc.value = null
    draft.value = ''
    conflict.value = null
    showTree.value = true
    emit('changed')
  }
}

async function copyDraft() {
  try {
    await navigator.clipboard.writeText(draft.value)
    message.value = '已复制本地草稿'
  } catch {
    mode.value = 'source'
    message.value = '剪贴板不可用，请在编辑框内选中并复制草稿'
  }
}

function followLink(event: MouseEvent) {
  const anchor = (event.target as HTMLElement)?.closest('a')
  const href = anchor?.getAttribute('href')
  if (!href || !doc.value || href.startsWith('#') || /^[a-z][a-z\d+.-]*:|^\/\//i.test(href)) return
  const base = 'https://deck.invalid/' + doc.value.path.split('/').map(encodeURIComponent).join('/')
  try {
    const path = decodeURIComponent(new URL(href, base).pathname.slice(1))
    if (props.items.some((item) => item.type === 'blob' && item.path === path)) {
      event.preventDefault()
      void open(path)
    }
  } catch { /* Invalid relative link. */ }
}

defineExpose({ open })
</script>

<template>
  <div class="browser-layout" :class="{ 'show-tree': showTree }">
    <Transition name="directory-shade">
      <button v-if="mobile && showTree" type="button" class="directory-backdrop" tabindex="-1"
        aria-label="关闭目录遮罩" @click="showTree = false" />
    </Transition>
    <aside id="synmensis-directory" ref="directory" class="directory" data-scrollable="true"
      :inert="!showTree" :role="mobile ? 'dialog' : undefined"
      aria-labelledby="synmensis-directory-title" tabindex="-1">
      <div class="deck-row spread directory-head">
        <h2 id="synmensis-directory-title">目录</h2>
        <div class="deck-row">
          <button type="button" aria-label="新建文件" title="新建文件" @click="adding = !adding"><Plus :size="16" /></button>
          <button v-if="mobile" type="button" aria-label="关闭目录" @click="showTree = false"><X :size="16" /></button>
        </div>
      </div>
      <form v-if="adding" class="create-file" @submit.prevent="create">
        <label>库内路径<input v-model="newPath" placeholder="wiki/新笔记.md" required /></label>
        <button type="submit" :disabled="busy || loading">创建</button>
      </form>
      <p v-if="!rows.length" class="muted directory-empty">{{ treeLoading ? '正在读取目录…' : '暂无文档' }}</p>
      <button v-for="row in rows" :key="row.path" type="button"
        class="tree-row" :class="{ selected: row.path === doc?.path }"
        :style="{ '--tree-depth': Math.min(row.depth, mobile ? 3 : 8) }"
        :aria-current="row.path === doc?.path ? 'page' : undefined"
        :aria-expanded="row.kind === 'tree' ? expanded.has(row.path) : undefined"
        @click="row.kind === 'tree' ? toggle(row.path) : open(row.path)">
        <template v-if="row.kind === 'tree'">
          <ChevronDown v-if="expanded.has(row.path)" :size="13" /><ChevronRight v-else :size="13" /><Folder :size="14" />
        </template>
        <FileText v-else :size="15" />
        <span :title="row.name">{{ row.name }}</span>
      </button>
    </aside>
    <section class="document" :class="{ 'has-format-toolbar': doc && !doc.readonly && !loading }" :inert="mobile && showTree">
      <div ref="documentScroll" class="document-scroll" data-scrollable="true">
        <div class="document-sheet">
          <p v-if="message" class="deck-notice" role="status">{{ message }}</p>
          <p v-if="loading" class="muted" role="status">正在读取文档…</p>
          <template v-else-if="doc">
            <div v-if="conflict" class="deck-notice danger" role="alert">
              <p>{{ conflict.latest ? '远端已有更新，本地草稿仍保留。' : '远端文件已删除，本地草稿仍保留。' }}</p>
              <div class="deck-row">
                <button type="button" @click="loadLatest">{{ conflict.latest ? '加载远端版本' : '确认远端删除' }}</button>
                <button type="button" @click="copyDraft">复制本地草稿</button>
              </div>
            </div>
            <RichMarkdownEditor :key="editorVersion" ref="editor" :model-value="plain ? draft : parsed.body"
              :source-value="draft" :font-style="fontStyle" :mode="mode" :readonly="doc.readonly" :plain="plain"
              @update:model-value="updateBody" @update:source-value="updateSource" @follow-link="followLink">
              <template #properties="{ hasHeading }">
                <h1 v-if="!hasHeading" class="paper-fallback-title">{{ docTitle }}</h1>
                <DocumentProperties v-if="!plain && mode === 'wysiwyg'" :parsed="parsed" :readonly="doc.readonly" @change="updateProperties" />
              </template>
            </RichMarkdownEditor>
          </template>
          <div v-else-if="!message" class="document-empty">
            <BookOpen :size="24" aria-hidden="true" />
            <h1>知识库</h1>
            <p class="muted">从目录或搜索结果打开文档。</p>
            <button v-if="!showTree" type="button" @click="showTree = true">打开目录</button>
          </div>
        </div>
      </div>
      <div v-if="doc && !doc.readonly && !loading" class="format-toolbar" role="toolbar" aria-label="文档格式" @mousedown.prevent.self>
        <button type="button" class="format-bold" aria-label="加粗" title="加粗" @mousedown.prevent @click="editor?.toggleBold()">B</button>
        <button type="button" aria-label="标题" title="标题" @mousedown.prevent @click="editor?.cycleHeading()">H</button>
        <button type="button" aria-label="待办框" title="待办框" @mousedown.prevent @click="editor?.toggleTaskList()">☑</button>
        <button type="button" aria-label="代码块" title="代码块" @mousedown.prevent @click="editor?.toggleCodeBlock()">&lt;/&gt;</button>
        <button v-if="!plain" type="button" aria-label="源码模式" title="无感编辑 / 源码" :aria-pressed="mode === 'source'" @click="toggleMode">MD</button>
        <label v-if="!mobile" class="deck-check format-autosave"><input v-model="autoSave" type="checkbox" /> 自动保存</label>
        <details v-else class="format-more">
          <summary aria-label="文档选项" title="文档选项"><MoreHorizontal :size="17" /></summary>
          <div class="format-menu">
            <label class="deck-check"><input v-model="autoSave" type="checkbox" /> 自动保存</label>
            <button type="button" class="danger" :disabled="busy || Boolean(conflict)" @click="remove">删除</button>
          </div>
        </details>
        <button type="button" class="format-save" :disabled="busy || !dirty || Boolean(conflict)" @click="save">保存</button>
        <button v-if="!mobile" type="button" class="danger" :disabled="busy || Boolean(conflict)" @click="remove">删除</button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.browser-layout { display: grid; grid-template-columns: 0 minmax(0, 1fr); min-width: 0; max-width: 100%; min-height: 0; overflow: hidden; }
.browser-layout.show-tree { grid-template-columns: 240px minmax(0, 1fr); }
.directory {
  overflow: auto; overscroll-behavior: contain; background: var(--paper-sidebar);
  border-right: 1px solid var(--paper-border); padding: 13px 10px 24px;
}
.browser-layout:not(.show-tree) .directory { visibility: hidden; padding-inline: 0; border: 0; }
.directory-head { padding: 1px 4px 10px 8px; flex-wrap: nowrap; }
.directory-head h2 { font-size: 14px; }
.directory-head .deck-row { gap: 2px; flex-wrap: nowrap; }
.directory-head button { padding: 6px; }
.directory-empty { padding: 8px; font-size: 13px; }
.directory-backdrop { display: none; }
button.tree-row {
  display: flex; width: 100%; text-align: left; justify-content: flex-start; min-height: 32px;
  margin: 1px 0; padding: 5px 6px 5px calc(7px + var(--tree-depth) * 12px);
  font-size: 13px; line-height: 1.35; font-weight: 500;
}
.tree-row span { min-width: 0; overflow-wrap: anywhere; }
.tree-row svg { flex: none; }
.tree-row.selected { background: var(--paper-hover); }
.create-file { display: grid; gap: 8px; margin: 0 4px 8px; }
.create-file button { justify-self: start; }
.document { position: relative; min-width: 0; max-width: 100%; min-height: 0; overflow: hidden; }
.document-scroll {
  height: 100%; max-width: 100%; overflow-x: hidden; overflow-y: auto;
  overscroll-behavior: contain; overscroll-behavior-x: none;
  scroll-padding-bottom: 100px; scrollbar-gutter: stable both-edges;
}
.document-sheet {
  width: min(100% - 66px, 740px); min-width: 0; max-width: 100%;
  margin-inline: auto; padding: 42px 0 48px; overflow-wrap: break-word;
}
.has-format-toolbar .document-sheet { padding-bottom: 108px; }
.document-sheet > .deck-notice { margin-bottom: 16px; }
.document-empty { padding: 15vh 0 25px; text-align: center; }
.document-empty h1 { margin: 10px 0 6px; }
.document-empty button { margin-top: 12px; }
.format-toolbar {
  position: absolute; z-index: 3; left: 50%; bottom: 21px; transform: translateX(-50%);
  display: flex; align-items: center; gap: 3px; width: max-content;
  border: 1px solid var(--paper-border); border-radius: 999px;
  padding: 5px 7px; background: var(--paper-sidebar); box-shadow: var(--paper-shadow);
}
.format-toolbar button { justify-content: center; min-width: 36px; min-height: 36px; }
.format-toolbar .format-bold { font-weight: 850; }
.format-toolbar .format-autosave { padding-inline: 10px; border-inline-start: 1px solid var(--paper-border); white-space: nowrap; }
.format-toolbar .format-save { background: var(--paper-save); color: var(--paper-ink); border-radius: 999px; padding-inline: 14px; font-weight: 650; }
.format-more { position: relative; }
.format-more summary { display: grid; place-items: center; min-width: 36px; min-height: 36px; cursor: pointer; list-style: none; }
.format-more summary::-webkit-details-marker { display: none; }
.format-menu {
  position: absolute; bottom: calc(100% + 12px); right: 0; background: var(--paper-sidebar);
  border: 1px solid var(--paper-border); border-radius: 10px; padding: 8px; box-shadow: var(--paper-shadow); white-space: nowrap;
}
.format-menu label { padding: 6px; }
@media (max-width: 768px) {
  .browser-layout, .browser-layout.show-tree { grid-template-columns: minmax(0, 1fr); }
  .directory {
    position: fixed; z-index: 43; inset: 0 auto var(--paper-nav-space) 0; width: 40vw; min-width: 152px; max-width: 240px;
    padding: calc(10px + env(safe-area-inset-top)) 6px 16px;
    transform: translateX(-100%); visibility: hidden; transition: transform .23s ease, visibility .23s;
    box-shadow: 8px 0 26px var(--paper-shadow-color);
  }
  .browser-layout:not(.show-tree) .directory { padding-inline: 6px; border-right: 1px solid var(--paper-border); }
  .show-tree .directory { transform: translateX(0); visibility: visible; }
  .directory-backdrop {
    display: block; position: fixed; z-index: 42; inset: 0 0 var(--paper-nav-space) 0;
    border-radius: 0;
  }
  .directory-shade-enter-active, .directory-shade-leave-active { transition: opacity .23s ease; }
  .directory-shade-enter-from, .directory-shade-leave-to { opacity: 0; }
  .directory-head { padding-inline: 5px 0; }
  .directory-head button { min-width: 32px; }
  button.tree-row { padding-inline-start: calc(5px + var(--tree-depth) * 8px); }
  .tree-row span { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
  .document-scroll { scrollbar-gutter: auto; scroll-padding-bottom: calc(var(--paper-nav-space) + 60px); }
  .document-sheet { width: auto; max-width: calc(100% - 40px); margin-inline: 20px; padding: 25px 0 calc(var(--paper-nav-space) + 20px); }
  .has-format-toolbar .document-sheet { padding-bottom: calc(var(--paper-nav-space) + 75px); }
  .format-toolbar {
    position: fixed; z-index: 40; left: 0; right: 0; bottom: var(--paper-nav-space); transform: none;
    width: auto; border-width: 1px 0 0; border-radius: 0; box-shadow: none;
    padding: 4px 12px; justify-content: flex-start; gap: 2px;
  }
  .format-toolbar .format-save { margin-left: auto; }
}
@media (prefers-reduced-motion: reduce) {
  .directory, .directory-shade-enter-active, .directory-shade-leave-active { transition-duration: .01ms; }
}
</style>

