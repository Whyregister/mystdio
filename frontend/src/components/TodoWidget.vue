<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  Check,
  CheckSquare,
  ChevronDown,
  ChevronRight,
  Code2,
  Eye,
  GitBranch,
  Plus,
  RefreshCw,
  Save,
  Trash2,
} from 'lucide-vue-next'
import type { TodoDocument, TodoOperation } from '../types'
import { applyTodoOps, getTodoDocument, saveTodoRaw, TodoConflictError } from '../api/client'

type ViewMode = 'render' | 'source'

interface TaskRow {
  lineIndex: number
  section: string
  checked: boolean
  text: string
  rawLine: string
  indentLevel: number
  subLines: string[]
}

interface SectionBlock {
  name: string
  isDone: boolean
  tasks: TaskRow[]
  extraLines: string[]
}

const props = defineProps<{
  backendOnline?: boolean
}>()

const emit = defineEmits<{
  (e: 'auth-required'): void
}>()

const mode = ref<ViewMode>('render')
const content = ref('')
const sha = ref('')
const storageMode = ref<'forgejo' | 'local'>('local')
const repoLabel = ref('')
const branchLabel = ref('')
const filePath = ref('TODO.md')
const updatedAt = ref(0)

const loading = ref(false)
const saving = ref(false)
const dirtyRaw = ref(false)
const syncState = ref<'synced' | 'pending' | 'saving' | 'error' | 'conflict'>('synced')
const statusMsg = ref('')
const conflictDoc = ref<TodoDocument | null>(null)

const newTaskText = ref('')
const targetSection = ref('近期')
const doneExpanded = ref(false)
const showAllDone = ref(false)

// 2-second batch debounce queue for rapid checkboxes to reduce Git commit noise
const pendingOps = ref<TodoOperation[]>([])
let flushTimer: number | null = null

const PLACEHOLDER_RE = /^-\s+\[\s\]\s*<!--.*-->\s*$/

// Parse sections & tasks strictly without mutating custom headings, comments, or sub-tasks
const parsedSections = computed<SectionBlock[]>(() => {
  const lines = content.value.replace(/\r\n/g, '\n').split('\n')
  const blocks: SectionBlock[] = []
  let current: SectionBlock | null = null

  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i]
    const h2 = raw.match(/^##\s+(.+)$/)
    if (h2) {
      const name = h2[1].trim()
      current = {
        name,
        isDone: name === '已完成',
        tasks: [],
        extraLines: [],
      }
      blocks.push(current)
      continue
    }
    if (!current) continue
    if (!raw.trim()) continue
    if (PLACEHOLDER_RE.test(raw.trim())) continue

    const task = raw.match(/^(\s*)[-*+]\s+\[([ xX])\]\s+(.*)$/)
    if (task) {
      const indentLen = task[1].length
      const subLines: string[] = []
      // Attach immediately following more-indented lines as display sub-notes
      while (i + 1 < lines.length) {
        const nextRaw = lines[i + 1]
        if (!nextRaw.trim()) break
        const nextIndent = nextRaw.match(/^(\s*)/)?.[1].length || 0
        if (nextIndent > indentLen) {
          subLines.push(nextRaw.trim())
          i++
        } else {
          break
        }
      }
      current.tasks.push({
        lineIndex: i - subLines.length,
        section: current.name,
        checked: task[2].toLowerCase() === 'x',
        text: task[3],
        rawLine: raw,
        indentLevel: indentLen,
        subLines,
      })
      continue
    }

    if (!/^<!--.*-->$/.test(raw.trim())) {
      current.extraLines.push(raw.trim())
    }
  }
  return blocks
})

const activeSections = computed(() => parsedSections.value.filter((s) => !s.isDone))
const doneSection = computed(() => parsedSections.value.find((s) => s.isDone) || null)

const visibleDoneTasks = computed(() => {
  const all = doneSection.value?.tasks || []
  return showAllDone.value ? all : all.slice(0, 15)
})

const selectableSections = computed(() => {
  const names = activeSections.value.map((s) => s.name)
  if (!names.includes('近期')) names.unshift('近期')
  if (!names.includes('以后')) names.push('以后')
  return names
})

const taskCounts = computed(() => {
  const openCount = activeSections.value.reduce((acc, s) => acc + s.tasks.filter((t) => !t.checked).length, 0)
  const doneCount = (doneSection.value?.tasks.length || 0) +
    activeSections.value.reduce((acc, s) => acc + s.tasks.filter((t) => t.checked).length, 0)
  return { openCount, doneCount }
})

function formatSyncTime(ms: number): string {
  if (!ms) return ''
  return new Date(ms).toLocaleTimeString('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

function applyDoc(doc: TodoDocument) {
  content.value = doc.content
  sha.value = doc.sha
  storageMode.value = doc.mode
  repoLabel.value = doc.repo || ''
  branchLabel.value = doc.branch || ''
  filePath.value = doc.path || 'TODO.md'
  updatedAt.value = doc.updatedAt
  dirtyRaw.value = false
  conflictDoc.value = null
  syncState.value = 'synced'
  statusMsg.value = ''
}

async function loadTodo(silent = false) {
  if (silent && (dirtyRaw.value || pendingOps.value.length > 0 || saving.value)) return
  if (!silent) loading.value = true
  try {
    const doc = await getTodoDocument(silent ? sha.value : undefined)
    if (doc) applyDoc(doc)
  } catch (err) {
    if (!silent) {
      syncState.value = 'error'
      statusMsg.value = err instanceof Error ? err.message : '读取 TODO.md 失败'
    }
  } finally {
    if (!silent) loading.value = false
  }
}

// Optimistic local preview of a single op so rapid clicks feel instant before the 2s commit flush
function applyOptimistic(op: TodoOperation) {
  const lines = content.value.replace(/\r\n/g, '\n').split('\n')

  const findSectionRange = (name: string): { headIdx: number; endIdx: number } => {
    const headIdx = lines.findIndex((l) => l.trim() === `## ${name}`)
    if (headIdx === -1) return { headIdx: -1, endIdx: lines.length }
    let endIdx = headIdx + 1
    while (endIdx < lines.length && !/^##\s+/.test(lines[endIdx])) endIdx++
    return { headIdx, endIdx }
  }

  const ensureSection = (name: string): { headIdx: number; endIdx: number } => {
    const found = findSectionRange(name)
    if (found.headIdx !== -1) return found
    while (lines.length > 0 && !lines[lines.length - 1].trim()) lines.pop()
    lines.push('', `## ${name}`, '')
    return findSectionRange(name)
  }

  if (op.op === 'add' && op.text) {
    const secName = op.section || '近期'
    const range = ensureSection(secName)
    const body = lines.slice(range.headIdx + 1, range.endIdx)
    const nonBlank = body.filter((l) => l.trim() !== '')
    if (nonBlank.length === 1 && PLACEHOLDER_RE.test(nonBlank[0].trim())) {
      const phRel = body.findIndex((l) => PLACEHOLDER_RE.test(l.trim()))
      lines[range.headIdx + 1 + phRel] = `- [ ] ${op.text}`
    } else {
      let insertAt = range.endIdx
      while (insertAt > range.headIdx + 1 && !lines[insertAt - 1].trim()) insertAt--
      lines.splice(insertAt, 0, `- [ ] ${op.text}`)
    }
  } else if ((op.op === 'toggle' || op.op === 'delete') && op.rawLine) {
    const idx = lines.findIndex((l, i) => l === op.rawLine && (op.lineIndex === undefined || Math.abs(i - op.lineIndex) <= 30))
    const matchIdx = idx !== -1 ? idx : lines.findIndex((l) => l === op.rawLine)
    if (matchIdx === -1) return

    const baseIndent = lines[matchIdx].match(/^(\s*)/)?.[1].length || 0
    let blockEnd = matchIdx + 1
    while (blockEnd < lines.length && lines[blockEnd].trim() !== '') {
      const ind = lines[blockEnd].match(/^(\s*)/)?.[1].length || 0
      if (ind > baseIndent) blockEnd++
      else break
    }
    const block = lines.splice(matchIdx, blockEnd - matchIdx)

    if (op.op === 'toggle') {
      block[0] = block[0].replace(/^(\s*[-*+]\s+\[)([ xX])(\]\s+)/, `$1${op.completed ? 'x' : ' '}$3`)
      if (op.completed) {
        const doneRange = ensureSection('已完成')
        let insertAt = doneRange.headIdx + 1
        if (insertAt < lines.length && lines[insertAt].trim() === '') insertAt++
        lines.splice(insertAt, 0, ...block)
      } else {
        const recentRange = ensureSection('近期')
        const body = lines.slice(recentRange.headIdx + 1, recentRange.endIdx)
        const nonBlank = body.filter((l) => l.trim() !== '')
        if (nonBlank.length === 1 && PLACEHOLDER_RE.test(nonBlank[0].trim())) {
          const phRel = body.findIndex((l) => PLACEHOLDER_RE.test(l.trim()))
          lines.splice(recentRange.headIdx + 1 + phRel, 1, ...block)
        } else {
          let insertAt = recentRange.endIdx
          while (insertAt > recentRange.headIdx + 1 && !lines[insertAt - 1].trim()) insertAt--
          lines.splice(insertAt, 0, ...block)
        }
      }
    }
  }

  content.value = lines.join('\n').replace(/\n*$/, '\n')
}

function enqueueOp(op: TodoOperation, immediate = false) {
  applyOptimistic(op)
  pendingOps.value.push(op)
  syncState.value = 'pending'
  statusMsg.value = ''

  if (flushTimer) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  if (immediate) {
    flushPendingOps()
  } else {
    flushTimer = window.setTimeout(() => {
      flushPendingOps()
    }, 1800)
  }
}

async function flushPendingOps() {
  if (flushTimer) {
    clearTimeout(flushTimer)
    flushTimer = null
  }
  if (pendingOps.value.length === 0 || saving.value) return

  const batch = pendingOps.value.splice(0, pendingOps.value.length)
  saving.value = true
  syncState.value = 'saving'
  statusMsg.value = ''
  let succeeded = false
  try {
    const doc = await applyTodoOps(sha.value, batch)
    applyDoc(doc)
    succeeded = true
  } catch (err) {
    if (err instanceof TodoConflictError) {
      syncState.value = 'conflict'
      conflictDoc.value = err.latest
      statusMsg.value = err.message
    } else {
      const e = err as Error & { status?: number }
      if (e?.status === 401) emit('auth-required')
      syncState.value = 'error'
      statusMsg.value = e?.message || '同步提交失败'
      // Re-fetch authoritative content to avoid local drift
      await loadTodo(false)
    }
  } finally {
    saving.value = false
    if (pendingOps.value.length > 0 && succeeded) {
      flushPendingOps()
    }
  }
}

function handleToggleTask(row: TaskRow) {
  enqueueOp(
    {
      op: 'toggle',
      section: row.section,
      lineIndex: row.lineIndex,
      rawLine: row.rawLine,
      completed: !row.checked,
    },
    false,
  )
}

function handleDeleteTask(row: TaskRow) {
  enqueueOp(
    {
      op: 'delete',
      section: row.section,
      lineIndex: row.lineIndex,
      rawLine: row.rawLine,
    },
    true,
  )
}

function handleAddTask() {
  const clean = newTaskText.value.trim()
  if (!clean) return
  newTaskText.value = ''
  enqueueOp(
    {
      op: 'add',
      section: targetSection.value || '近期',
      text: clean,
    },
    true,
  )
}

async function handleSaveRaw(force = false) {
  saving.value = true
  syncState.value = 'saving'
  statusMsg.value = ''
  try {
    const doc = await saveTodoRaw(content.value, force ? '' : sha.value)
    applyDoc(doc)
  } catch (err) {
    if (err instanceof TodoConflictError) {
      syncState.value = 'conflict'
      conflictDoc.value = err.latest
      statusMsg.value = err.message
    } else {
      const e = err as Error & { status?: number }
      if (e?.status === 401) emit('auth-required')
      syncState.value = 'error'
      statusMsg.value = e?.message || '保存失败'
    }
  } finally {
    saving.value = false
  }
}

function acceptRemoteVersion() {
  if (!conflictDoc.value) return
  pendingOps.value = []
  applyDoc(conflictDoc.value)
}

let pollTimer: number | null = null

watch(
  () => props.backendOnline,
  (online) => {
    if (online) {
      sha.value = ''
      loadTodo(false)
    }
  },
)

onMounted(async () => {
  await loadTodo(false)
  pollTimer = window.setInterval(() => loadTodo(true), 8000)
})

onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  if (pendingOps.value.length > 0) {
    flushPendingOps()
  }
})
</script>

<template>
  <article class="glass-card todo-card">
    <div class="card-head">
      <div class="card-title">
        <CheckSquare :size="16" class="ico-cyan" />
        <span>Synmensis 待办</span>
        <span class="repo-chip" :title="repoLabel ? `${repoLabel} (${branchLabel}) · ${filePath}` : filePath">
          <GitBranch :size="11" />
          {{ storageMode === 'forgejo' ? (repoLabel || 'Forgejo') : '本地联调' }}
        </span>
        <span class="count-chip tabular-nums">
          待办 {{ taskCounts.openCount }} · 完成 {{ taskCounts.doneCount }}
        </span>
      </div>

      <div class="head-controls">
        <button
          v-if="pendingOps.length > 0"
          type="button"
          class="sync-pill pending"
          title="点击立即合并提交到 Git"
          @click="flushPendingOps"
        >
          <span class="sync-dot" />
          <span>合并提交 ({{ pendingOps.length }})</span>
        </button>
        <span
          v-else
          class="sync-pill"
          :class="syncState"
          :title="updatedAt ? `最近同步 ${formatSyncTime(updatedAt)}` : ''"
        >
          <span class="sync-dot" />
          <template v-if="syncState === 'saving'">提交中…</template>
          <template v-else-if="syncState === 'conflict'">远端有更新</template>
          <template v-else-if="syncState === 'error'">同步异常</template>
          <template v-else>{{ storageMode === 'forgejo' ? 'Forgejo 实时' : '本地同步' }}</template>
        </span>

        <div class="mode-switch" role="tablist" aria-label="Todo 视图切换">
          <button
            type="button"
            role="tab"
            :aria-selected="mode === 'render'"
            :class="{ active: mode === 'render' }"
            @click="mode = 'render'"
          >
            <Eye :size="12" /> 渲染
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="mode === 'source'"
            :class="{ active: mode === 'source' }"
            @click="mode = 'source'"
          >
            <Code2 :size="12" /> 源码
          </button>
        </div>

        <button
          type="button"
          class="mini-btn"
          :class="{ spinning: loading }"
          aria-label="拉取最新 TODO.md"
          title="立即拉取"
          @click="loadTodo(false)"
        >
          <RefreshCw :size="13" />
        </button>
      </div>
    </div>

    <!-- Conflict / Error Banner -->
    <div v-if="syncState === 'conflict' && conflictDoc" class="alert-bar conflict">
      <AlertTriangle :size="14" />
      <span>远端 TODO.md 已被手机/电脑或确认单更新</span>
      <div class="alert-actions">
        <button type="button" class="alert-btn" @click="acceptRemoteVersion">加载最新</button>
        <button v-if="mode === 'source'" type="button" class="alert-btn warn" @click="handleSaveRaw(true)">
          覆盖提交
        </button>
      </div>
    </div>
    <div v-else-if="statusMsg" class="alert-bar error">
      <AlertTriangle :size="14" />
      <span>{{ statusMsg }}</span>
    </div>

    <!-- Quick Add Bar -->
    <form v-if="mode === 'render'" class="quick-add" @submit.prevent="handleAddTask">
      <select v-model="targetSection" class="sec-select" aria-label="目标待办分组">
        <option v-for="sec in selectableSections" :key="sec" :value="sec">{{ sec }}</option>
      </select>
      <input
        v-model="newTaskText"
        type="text"
        class="quick-input"
        placeholder="新增一条待办，回车写入 TODO.md 并自动同步…"
      />
      <button type="submit" class="add-btn" :disabled="saving || !newTaskText.trim()">
        <Plus :size="14" />
        <span>添加</span>
      </button>
    </form>

    <!-- Mode 1: Lossless Interactive Renderer -->
    <div v-if="mode === 'render'" class="todo-render" data-scrollable="true">
      <div v-for="sec in activeSections" :key="sec.name" class="sec-group">
        <div class="sec-heading">
          <span>{{ sec.name }}</span>
          <span class="sec-count tabular-nums">{{ sec.tasks.length }}</span>
        </div>

        <div v-if="sec.tasks.length === 0 && sec.extraLines.length === 0" class="sec-empty">
          暂无「{{ sec.name }}」事项
        </div>

        <div
          v-for="row in sec.tasks"
          :key="`${row.section}-${row.lineIndex}-${row.rawLine}`"
          class="md-task"
          :class="{ done: row.checked }"
          :style="{ paddingLeft: `${Math.min(24, row.indentLevel * 8)}px` }"
        >
          <button
            type="button"
            class="task-check"
            :aria-label="row.checked ? '取消完成并移回近期' : '勾选完成并移至已完成'"
            @click="handleToggleTask(row)"
          >
            <Check v-if="row.checked" :size="12" />
          </button>
          <div class="task-body" @click="handleToggleTask(row)">
            <span class="task-text">{{ row.text }}</span>
            <div v-if="row.subLines.length > 0" class="sub-lines">
              <span v-for="(sub, si) in row.subLines" :key="si" class="sub-line">{{ sub }}</span>
            </div>
          </div>
          <button
            type="button"
            class="task-del"
            aria-label="删除任务"
            title="删除"
            @click="handleDeleteTask(row)"
          >
            <Trash2 :size="12" />
          </button>
        </div>

        <p v-for="(extra, ei) in sec.extraLines" :key="ei" class="md-extra">{{ extra }}</p>
      </div>

      <!-- Collapsible "已完成" Section (Collapsed by default per Synmensis contract) -->
      <div v-if="doneSection" class="done-section">
        <button type="button" class="done-toggle" @click="doneExpanded = !doneExpanded">
          <ChevronDown v-if="doneExpanded" :size="14" />
          <ChevronRight v-else :size="14" />
          <span>已完成</span>
          <span class="sec-count tabular-nums">{{ doneSection.tasks.length }}</span>
          <span class="done-tip">{{ doneExpanded ? '点击折叠' : '默认折叠 · 勾选后自动置顶移入' }}</span>
        </button>

        <div v-if="doneExpanded" class="done-list">
          <div v-if="doneSection.tasks.length === 0" class="sec-empty">尚无已完成事项</div>
          <div
            v-for="row in visibleDoneTasks"
            :key="`done-${row.lineIndex}-${row.rawLine}`"
            class="md-task done"
          >
            <button
              type="button"
              class="task-check"
              aria-label="取消完成并移回近期"
              @click="handleToggleTask(row)"
            >
              <Check :size="12" />
            </button>
            <div class="task-body" @click="handleToggleTask(row)">
              <span class="task-text">{{ row.text }}</span>
              <div v-if="row.subLines.length > 0" class="sub-lines">
                <span v-for="(sub, si) in row.subLines" :key="si" class="sub-line">{{ sub }}</span>
              </div>
            </div>
            <button
              type="button"
              class="task-del"
              aria-label="删除任务"
              title="删除"
              @click="handleDeleteTask(row)"
            >
              <Trash2 :size="12" />
            </button>
          </div>

          <button
            v-if="doneSection.tasks.length > 15"
            type="button"
            class="show-more-btn"
            @click="showAllDone = !showAllDone"
          >
            {{ showAllDone ? '收起历史完成项' : `展开全部 ${doneSection.tasks.length} 条已完成` }}
          </button>
        </div>
      </div>
    </div>

    <!-- Mode 2: Raw UTF-8 / LF Markdown Editor -->
    <div v-else class="source-wrap">
      <textarea
        v-model="content"
        class="source-editor"
        data-scrollable="true"
        placeholder="# 待办&#10;&#10;## 近期&#10;- [ ] 输入标准 GFM 待办…"
        @input="dirtyRaw = true"
        @keydown.ctrl.s.prevent="handleSaveRaw(false)"
        @keydown.meta.s.prevent="handleSaveRaw(false)"
      />
      <div class="source-footer">
        <span class="source-hint">
          {{ dirtyRaw ? '有未提交修改 (Ctrl+S 保存并提交到 Git)' : 'UTF-8 (无 BOM) · LF · 严格无损透传' }}
        </span>
        <button
          type="button"
          class="save-md-btn"
          :disabled="saving || !dirtyRaw"
          @click="handleSaveRaw(false)"
        >
          <Save :size="13" />
          <span>{{ saving ? '提交中…' : '保存提交' }}</span>
        </button>
      </div>
    </div>
  </article>
</template>

<style scoped>
.todo-card {
  grid-column: span 7;
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 0;
  min-inline-size: 0;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.card-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
}

.ico-cyan {
  color: #22d3ee;
}

.repo-chip,
.count-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  font-weight: 500;
  padding: 2px 8px;
  border-radius: 7px;
  background: rgba(148, 163, 184, 0.1);
  color: var(--text-secondary);
}

.count-chip {
  background: rgba(34, 211, 238, 0.13);
  color: #67e8f9;
}

.head-controls {
  display: flex;
  align-items: center;
  gap: 8px;
}

.sync-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  font-weight: 600;
  padding: 3px 9px;
  border-radius: 999px;
  background: rgba(16, 185, 129, 0.14);
  color: #6ee7b7;
  border: 1px solid rgba(16, 185, 129, 0.28);
}

.sync-pill.pending {
  background: rgba(34, 211, 238, 0.16);
  color: #67e8f9;
  border-color: rgba(34, 211, 238, 0.42);
}

.sync-pill.saving {
  background: rgba(99, 102, 241, 0.2);
  color: #c7d2fe;
  border-color: rgba(129, 140, 248, 0.4);
}

.sync-pill.conflict,
.sync-pill.error {
  background: rgba(245, 158, 11, 0.18);
  color: #fcd34d;
  border-color: rgba(245, 158, 11, 0.4);
}

.sync-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: currentColor;
}

.mode-switch {
  display: inline-flex;
  padding: 2px;
  border-radius: 9px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.16);
}

.mode-switch button {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 9px;
  border-radius: 7px;
  font-size: 11.5px;
  color: var(--text-secondary);
}

.mode-switch button.active {
  background: rgba(99, 102, 241, 0.28);
  color: #e0e7ff;
  font-weight: 600;
}

.mini-btn {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.08);
}

.mini-btn:hover {
  background: rgba(148, 163, 184, 0.18);
  color: var(--text-primary);
}

@media (prefers-reduced-motion: no-preference) {
  .spinning :deep(svg) {
    animation: spin 1s linear infinite;
  }
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.alert-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 11px;
  border-radius: 10px;
  font-size: 12px;
}

.alert-bar.conflict {
  background: rgba(245, 158, 11, 0.14);
  border: 1px solid rgba(245, 158, 11, 0.34);
  color: #fde68a;
}

.alert-bar.error {
  background: rgba(244, 63, 94, 0.14);
  border: 1px solid rgba(244, 63, 94, 0.34);
  color: #fda4af;
}

.alert-actions {
  margin-left: auto;
  display: flex;
  gap: 6px;
}

.alert-btn {
  padding: 3px 9px;
  border-radius: 7px;
  font-size: 11px;
  font-weight: 600;
  background: rgba(16, 185, 129, 0.22);
  color: #6ee7b7;
}

.alert-btn.warn {
  background: rgba(244, 63, 94, 0.22);
  color: #fda4af;
}

.quick-add {
  display: flex;
  gap: 8px;
  align-items: center;
}

.sec-select {
  height: 36px;
  max-width: 118px;
  padding: 0 8px;
  border-radius: 10px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.24);
  color: var(--text-primary);
  font-size: 12px;
}

.quick-input {
  flex: 1;
  min-width: 0;
  height: 36px;
  padding: 0 12px;
  border-radius: 10px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.24);
  color: var(--text-primary);
  font-size: 13px;
}

.quick-input::placeholder {
  color: var(--text-muted);
}

.add-btn {
  height: 36px;
  padding: 0 13px;
  border-radius: 10px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12.5px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
  flex-shrink: 0;
}

.add-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.todo-render {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 10px 10px 10px 8px;
  border-radius: 12px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.1);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.sec-group {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.sec-heading {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  font-weight: 700;
  color: #93c5fd;
  padding: 2px 6px 4px;
}

.sec-count {
  font-size: 10.5px;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.12);
  color: var(--text-muted);
}

.sec-empty {
  padding: 6px 10px;
  font-size: 12px;
  color: var(--text-muted);
}

.md-task {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 7px 8px;
  border-radius: 9px;
  transition: background 0.14s ease;
}

.md-task:hover {
  background: rgba(148, 163, 184, 0.08);
}

.task-check {
  width: 18px;
  height: 18px;
  margin-top: 2px;
  border-radius: 6px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1.5px solid rgba(148, 163, 184, 0.5);
  background: transparent;
  color: #ffffff;
}

.md-task.done .task-check {
  background: linear-gradient(135deg, #10b981, #059669);
  border-color: transparent;
}

.task-body {
  flex: 1;
  min-width: 0;
  cursor: pointer;
}

.task-text {
  font-size: 13.5px;
  line-height: 1.45;
  color: var(--text-primary);
  word-break: break-word;
}

.md-task.done .task-text {
  color: var(--text-muted);
  text-decoration: line-through;
}

.sub-lines {
  margin-top: 3px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.sub-line {
  font-size: 11.5px;
  color: var(--text-muted);
}

.task-del {
  width: 24px;
  height: 24px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-muted);
  opacity: 0;
  transition: opacity 0.14s ease, color 0.14s ease, background 0.14s ease;
}

.md-task:hover .task-del,
.md-task:focus-within .task-del {
  opacity: 1;
}

@media (hover: none) {
  .task-del {
    opacity: 0.72;
  }
}

.task-del:hover {
  color: #fda4af;
  background: rgba(244, 63, 94, 0.18);
}

.md-extra {
  font-size: 12px;
  color: var(--text-muted);
  padding: 2px 8px;
}

.done-section {
  border-top: 1px solid rgba(148, 163, 184, 0.12);
  padding-top: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.done-toggle {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 6px;
  border-radius: 9px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
  text-align: left;
}

.done-toggle:hover {
  background: rgba(148, 163, 184, 0.08);
  color: var(--text-primary);
}

.done-tip {
  margin-left: auto;
  font-size: 11px;
  font-weight: 400;
  color: var(--text-muted);
}

.done-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.show-more-btn {
  align-self: center;
  padding: 5px 12px;
  border-radius: 8px;
  font-size: 11.5px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
}

.source-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.source-editor {
  flex: 1;
  width: 100%;
  min-height: 180px;
  resize: vertical;
  padding: 12px 14px;
  border-radius: 12px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.18);
  color: var(--text-primary);
  font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
  font-size: 12.5px;
  line-height: 1.6;
}

.source-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.source-hint {
  font-size: 11.5px;
  color: var(--text-muted);
}

.save-md-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 6px 14px;
  border-radius: 9px;
  font-size: 12.5px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
}

.save-md-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

@media (max-width: 1120px) {
  .todo-card {
    grid-column: span 12;
  }
}

@media (max-width: 768px) {
  .todo-card {
    padding: 14px;
  }

  .repo-chip,
  .done-tip {
    display: none;
  }

  .todo-render {
    max-height: 360px;
  }
}
</style>
