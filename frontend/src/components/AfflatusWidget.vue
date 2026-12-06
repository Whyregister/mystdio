<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ChevronRight, FileText, GitBranch, Lightbulb, Pencil, Plus, RefreshCw, Save, Trash2, X } from 'lucide-vue-next'
import { deleteAfflatus, listAfflatus, readAfflatus, saveAfflatus } from '../api/client'
import type { AfflatusDocument, AfflatusList } from '../types'

const props = defineProps<{ backendOnline: boolean }>()
const emit = defineEmits<{ (e: 'auth-required'): void }>()

const list = ref<AfflatusList | null>(null)
const listing = ref(false)
const listError = ref('')
const dialog = ref<HTMLDialogElement | null>(null)
const titleInput = ref<HTMLInputElement | null>(null)
const editor = ref<HTMLTextAreaElement | null>(null)
const openedPath = ref('')
const active = ref<AfflatusDocument | null>(null)
const view = ref<'read' | 'edit' | 'create'>('read')
const busy = ref(false)
const confirmingDelete = ref(false)
const fileError = ref('')
const conflict = ref(false)
const newTitle = ref('')
const draft = ref('')
let listRequest: AbortController | undefined

const dirty = computed(() => view.value === 'create'
  ? Boolean(newTitle.value || draft.value)
  : view.value === 'edit' && draft.value !== active.value?.content)
const sourceLabel = computed(() => list.value?.mode === 'forgejo' ? 'Forgejo' : '本地')

watch(() => props.backendOnline, (online) => {
  if (online) void refreshList()
}, { immediate: true })

onBeforeUnmount(() => listRequest?.abort())

async function refreshList() {
  if (!props.backendOnline) return
  listRequest?.abort()
  const request = new AbortController()
  listRequest = request
  listing.value = true
  listError.value = ''
  try {
    const result = await listAfflatus(request.signal)
    if (!request.signal.aborted) list.value = result
  } catch (error) {
    if (!request.signal.aborted) {
      listError.value = error instanceof Error ? error.message : '读取灵感清单失败'
    }
  } finally {
    if (!request.signal.aborted) listing.value = false
  }
}

function showFileError(error: unknown) {
  const response = error as (Error & { status?: number }) | undefined
  fileError.value = response instanceof Error ? response.message : '灵感操作失败'
  conflict.value = response?.status === 409 && view.value !== 'create'
  if (response?.status === 401) emit('auth-required')
}

async function openNote(path: string) {
  if (busy.value) return
  openedPath.value = path
  view.value = 'read'
  active.value = null
  fileError.value = ''
  conflict.value = false
  confirmingDelete.value = false
  if (!dialog.value?.open) dialog.value?.showModal()
  busy.value = true
  try {
    active.value = await readAfflatus(path)
  } catch (error) {
    showFileError(error)
  } finally {
    busy.value = false
  }
}

async function newNote() {
  openedPath.value = ''
  view.value = 'create'
  newTitle.value = ''
  draft.value = ''
  active.value = null
  fileError.value = ''
  conflict.value = false
  confirmingDelete.value = false
  await nextTick()
  dialog.value?.showModal()
  titleInput.value?.focus()
}

async function editNote() {
  if (!active.value) return
  draft.value = active.value.content
  view.value = 'edit'
  fileError.value = ''
  await nextTick()
  editor.value?.focus()
}

function discardDraft(): boolean {
  return !dirty.value || window.confirm('放弃尚未保存的修改？')
}

function closeDialog() {
  if (!busy.value && discardDraft()) dialog.value?.close()
}

function cancelEdit() {
  if (!discardDraft()) return
  view.value = 'read'
  fileError.value = ''
  conflict.value = false
}

async function saveNote() {
  if (busy.value) return
  const create = view.value === 'create'
  const title = newTitle.value.trim().replace(/\.md$/i, '').trim()
  if (create && !title) {
    fileError.value = '请输入灵感名称'
    titleInput.value?.focus()
    return
  }
  if (!create && (!active.value || !dirty.value || conflict.value)) return
  const path = create ? `${title.replace(/\s+/g, '-')}.md` : openedPath.value
  const content = create
    ? `---\ntags: []\nupdated: ${new Date().toLocaleDateString('sv-SE')}\n---\n\n# ${title}\n\n${draft.value}`
    : draft.value
  // A textarea uses LF even when an existing file was written with CRLF.
  const text = !create && active.value?.content.includes('\r\n')
    ? content.replace(/\r?\n/g, '\r\n')
    : content
  busy.value = true
  fileError.value = ''
  try {
    active.value = await saveAfflatus(path, text, create ? undefined : active.value?.sha)
    openedPath.value = active.value.path
    view.value = 'read'
    if (create) await refreshList()
  } catch (error) {
    showFileError(error)
  } finally {
    busy.value = false
  }
}

async function removeNote() {
  if (busy.value || !active.value) return
  busy.value = true
  fileError.value = ''
  try {
    await deleteAfflatus(openedPath.value, active.value.sha)
    dialog.value?.close()
    await refreshList()
  } catch (error) {
    showFileError(error)
  } finally {
    confirmingDelete.value = false
    busy.value = false
  }
}

function reloadNote() {
  if (discardDraft()) void openNote(openedPath.value)
}
</script>

<template>
  <article class="glass-card afflatus-card">
    <header class="card-head">
      <div class="card-title">
        <Lightbulb :size="16" class="accent" />
        <h2>Synmensis 灵感</h2>
        <span v-if="list" class="source-chip" :title="list.repo ? `${list.repo} (${list.branch}) · afflatus/` : 'afflatus/'">
          <GitBranch v-if="list.mode === 'forgejo'" :size="11" />
          {{ sourceLabel }}
        </span>
        <span v-if="list" class="count-chip">{{ list.items.length }} 份</span>
      </div>
      <div class="actions">
        <button type="button" class="icon-button" aria-label="刷新灵感" title="刷新灵感" :disabled="!backendOnline || listing" @click="refreshList">
          <RefreshCw :size="15" />
        </button>
        <button type="button" class="action-button primary" :disabled="!backendOnline || !list || busy" @click="newNote">
          <Plus :size="15" /> 新建灵感
        </button>
      </div>
    </header>

    <p v-if="listError" class="error" role="alert">{{ listError }}</p>
    <div v-if="backendOnline && list?.items.length" class="note-list" data-scrollable="true">
      <button v-for="path in list.items" :key="path" type="button" class="note-row" :title="path" @click="openNote(path)">
        <FileText :size="16" class="accent" />
        <span>{{ path }}</span>
        <ChevronRight :size="14" class="row-arrow" />
      </button>
    </div>
    <div v-else-if="!listError" class="empty" role="status">
      <Lightbulb v-if="list && !listing" :size="22" class="accent" />
      <span v-if="!backendOnline">连接后端后可读取灵感</span>
      <span v-else-if="listing || !list">正在读取灵感…</span>
      <span v-else>还没有灵感，点「新建灵感」记下一个想法。</span>
    </div>

    <dialog
      ref="dialog"
      class="native-modal afflatus-dialog"
      aria-labelledby="afflatus-dialog-title"
      @cancel.prevent="closeDialog"
      @wheel.stop
      @keydown.stop
    >
      <div class="glass-card dialog-card">
        <header class="card-head">
          <h2 id="afflatus-dialog-title">{{ view === 'create' ? '新建灵感' : openedPath }}</h2>
          <button type="button" class="icon-button" aria-label="关闭" :disabled="busy" @click="closeDialog">
            <X :size="18" />
          </button>
        </header>
        <p v-if="fileError" class="error" role="alert">{{ fileError }}</p>
        <p v-if="view === 'read' && busy && !active" class="dialog-status" role="status">正在读取灵感…</p>
        <template v-if="view !== 'read'">
          <label v-if="view === 'create'" class="field">
            <span>灵感名称</span>
            <input ref="titleInput" v-model="newTitle" :disabled="busy" maxlength="120" />
          </label>
          <label class="field body-field">
            <span>Markdown 正文</span>
            <textarea
              ref="editor"
              v-model="draft"
              :disabled="busy"
              spellcheck="false"
              @keydown.ctrl.s.prevent="saveNote"
              @keydown.meta.s.prevent="saveNote"
            />
          </label>
        </template>
        <pre v-else-if="active" class="note-body" tabindex="0">{{ active.content || '这份灵感还没有正文。' }}</pre>

        <footer v-if="confirmingDelete" class="dialog-footer">
          <span class="footer-note">删除「{{ openedPath }}」？</span>
          <button type="button" class="action-button" :disabled="busy" @click="confirmingDelete = false">取消</button>
          <button type="button" class="action-button danger" :disabled="busy" @click="removeNote">确认删除</button>
        </footer>
        <footer v-else class="dialog-footer">
          <button v-if="view === 'read' && active" type="button" class="action-button danger delete-action" :disabled="busy || conflict" @click="confirmingDelete = true">
            <Trash2 :size="14" /> 删除
          </button>
          <button v-if="conflict || (view === 'read' && !active && fileError)" type="button" class="action-button" :disabled="busy" @click="reloadNote">
            <RefreshCw :size="14" /> 重新读取
          </button>
          <button v-if="view === 'read' && active" type="button" class="action-button primary" :disabled="busy || conflict" @click="editNote">
            <Pencil :size="14" /> 编辑
          </button>
          <template v-if="view !== 'read'">
            <button type="button" class="action-button" :disabled="busy" @click="view === 'create' ? closeDialog() : cancelEdit()">取消</button>
            <button type="button" class="action-button primary" :disabled="busy || conflict || (view === 'edit' ? !dirty : !newTitle.trim())" @click="saveNote">
              <Save :size="14" /> {{ busy ? '保存中…' : '保存灵感' }}
            </button>
          </template>
        </footer>
      </div>
    </dialog>
  </article>
</template>

<style scoped>
.afflatus-card {
  grid-column: span 5;
  min-block-size: 0;
  min-inline-size: 0;
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.card-head,
.card-title,
.actions,
.dialog-footer {
  display: flex;
  align-items: center;
  gap: 8px;
}

.card-head {
  justify-content: space-between;
  flex-wrap: wrap;
}

h2 {
  margin: 0;
  font-size: 13.5px;
  font-weight: 600;
}

.accent { color: #fbbf24; }

.source-chip,
.count-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 7px;
  background: rgb(148 163 184 / 10%);
  color: var(--text-secondary);
  font-size: 11px;
  white-space: nowrap;
}

.count-chip {
  background: rgb(251 191 36 / 13%);
  color: #fcd34d;
}

.icon-button,
.action-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 32px;
  padding: 6px 9px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: rgb(148 163 184 / 7%);
  color: var(--text-secondary);
  font: inherit;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
}

.primary {
  color: #fde68a;
  background: rgb(251 191 36 / 12%);
  border-color: rgb(251 191 36 / 26%);
}

.danger { color: #fda4af; }
.icon-button:not(:disabled):hover,
.action-button:not(:disabled):hover { filter: brightness(1.25); }
button:disabled { cursor: default; opacity: .55; }

.note-list {
  display: grid;
  align-content: start;
  gap: 6px;
  min-height: 0;
  overflow-y: auto;
  padding-bottom: 2px;
}

.note-row {
  display: grid;
  grid-template-columns: 16px minmax(0, 1fr) 14px;
  align-items: center;
  gap: 10px;
  padding: 10px 11px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: rgb(148 163 184 / 5%);
  color: var(--text-primary);
  font: inherit;
  font-size: 13px;
  text-align: start;
  cursor: pointer;
}

.note-row span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.note-row:hover { background: rgb(251 191 36 / 8%); }
.row-arrow { color: var(--text-muted); }

.empty {
  display: grid;
  place-content: center;
  justify-items: center;
  gap: 10px;
  flex: 1;
  min-height: 110px;
  text-align: center;
  color: var(--text-secondary);
  font-size: 13px;
}

.error {
  margin: 0;
  padding: 8px 10px;
  background: rgb(244 63 94 / 12%);
  border-radius: 8px;
  color: #fda4af;
  font-size: 13px;
}

dialog.afflatus-dialog { max-width: min(720px, calc(100vw - 24px)); }

.dialog-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px;
  max-height: calc(100dvh - 32px);
  overflow: auto;
  background: #141b2d;
}

.dialog-card h2 {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 16px;
}

.dialog-status,
.field,
.footer-note { color: var(--text-secondary); }

.field {
  display: grid;
  gap: 6px;
  font-size: 13px;
}

.field input,
.field textarea,
.note-body {
  padding: 10px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: rgb(2 6 23 / 42%);
  color: var(--text-primary);
  font: inherit;
  font-size: 14px;
  line-height: 1.6;
}

.field textarea {
  min-height: 110px;
  height: min(40dvh, 360px);
  resize: vertical;
}

.note-body {
  min-height: 100px;
  max-height: 58dvh;
  margin: 0;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.dialog-footer {
  justify-content: flex-end;
  flex-wrap: wrap;
}

.footer-note { font-size: 13px; overflow-wrap: anywhere; }
.delete-action,
.footer-note { margin-inline-end: auto; }

@media (max-width: 1120px) {
  .afflatus-card { grid-column: span 12; }
  .note-list { max-height: 360px; }
}

@media (max-width: 768px) {
  .afflatus-card { padding: 14px; }
  .dialog-card { padding: 14px; }
  .field input,
  .field textarea { font-size: 16px; }
}
</style>
