<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  AlertCircle,
  CheckCircle2,
  Globe,
  Image as ImageIcon,
  Loader2,
  Search,
  Sparkles,
  Trash2,
  Type,
  Upload,
  X,
} from 'lucide-vue-next'
import type { AppItem, IconType, LibraryIconItem } from '../types'
import { cacheLibraryIcon, fetchSiteIcon, searchLibraryIcons, uploadIconFile } from '../api/client'
import AppIcon from './AppIcon.vue'

const COLOR_SWATCHES = [
  '#6366f1', '#0ea5e9', '#10b981', '#f59e0b',
  '#f43f5e', '#ec4899', '#8b5cf6', '#14b8a6',
  '#ef4444', '#475569',
]

const QUICK_EMOJIS = ['🚀', '🌐', '⚡', '🛠️', '📦', '🤖', '📺', '🎵', '📚', '☁️', '🔒', '💻']

const props = defineProps<{
  open: boolean
  editingApp: AppItem | null
  existingGroups: string[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', payload: Omit<AppItem, 'id' | 'openCount' | 'lastOpenedAt'>, editingId?: number): void
  (e: 'delete', id: number): void
}>()

type PickerTab = 'auto' | 'library' | 'upload' | 'letter'
const tab = ref<PickerTab>('auto')
const dialogRef = ref<HTMLDialogElement | null>(null)
let pressedOutside = false

function isOutsideDialog(e: PointerEvent, dialog: HTMLDialogElement): boolean {
  const r = dialog.getBoundingClientRect()
  return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom
}

function onDialogPointerDown(e: PointerEvent) {
  const dialog = dialogRef.value
  if (!dialog || 'closedBy' in HTMLDialogElement.prototype) return
  pressedOutside = isOutsideDialog(e, dialog)
}

function onDialogPointerUp(e: PointerEvent) {
  const dialog = dialogRef.value
  if (!dialog || 'closedBy' in HTMLDialogElement.prototype) return
  if (pressedOutside && isOutsideDialog(e, dialog)) {
    dialog.close()
  }
  pressedOutside = false
}

function onNativeClose() {
  const dialog = dialogRef.value
  if (dialog) dialog.returnValue = ''
  if (props.open) emit('close')
}

const form = reactive({
  title: '',
  url: '',
  groupName: '常用网站',
  description: '',
  iconType: 'letter' as IconType,
  iconValue: '',
  iconColor: '#6366f1',
  pinned: false,
  monitor: false,
  sortOrder: 0,
})

const fetching = ref(false)
let fetchVersion = 0
const fetchMsg = ref('')
const fetchError = ref(false)
const libQuery = ref('')
const libResults = ref<LibraryIconItem[]>([])
const libLoading = ref(false)
const uploading = ref(false)
const dragging = ref(false)
const customIconUrl = ref('')

function deriveTitleFromUrl(raw: string): string {
  try {
    const normalized = /^https?:\/\//i.test(raw) ? raw : `https://${raw}`
    const host = new URL(normalized).hostname.replace(/^www\./i, '')
    const main = host.split('.')[0] || host
    return main.charAt(0).toUpperCase() + main.slice(1)
  } catch {
    return ''
  }
}

function setStatus(msg: string, isErr = false) {
  fetchMsg.value = msg
  fetchError.value = isErr
}

function isImageIconValue(val: string): boolean {
  return /^(https?:\/\/|\/|data:)/i.test(val.trim())
}

watch(
  () => [props.open, props.editingApp],
  async () => {
    fetchVersion++
    fetching.value = false
    const dialog = dialogRef.value
    if (!props.open) {
      if (dialog?.open) dialog.close()
      return
    }
    setStatus('', false)
    customIconUrl.value = ''
    libQuery.value = ''
    if (props.editingApp) {
      form.title = props.editingApp.title
      form.url = props.editingApp.url
      form.groupName = props.editingApp.groupName || '常用网站'
      form.description = props.editingApp.description || ''
      form.iconType = props.editingApp.iconType
      form.iconValue = props.editingApp.iconValue
      form.iconColor = props.editingApp.iconColor || '#6366f1'
      form.pinned = props.editingApp.pinned
      form.monitor = props.editingApp.monitor
      form.sortOrder = props.editingApp.sortOrder || 0
    } else {
      form.title = ''
      form.url = ''
      form.groupName = props.existingGroups[0] || '常用网站'
      form.description = ''
      form.iconType = 'letter'
      form.iconValue = ''
      form.iconColor = COLOR_SWATCHES[Math.floor(Math.random() * COLOR_SWATCHES.length)]
      form.pinned = false
      form.monitor = false
      form.sortOrder = 99
    }
    tab.value = 'auto'
    loadLibrary('')
    await nextTick()
    if (dialogRef.value && !dialogRef.value.open) {
      dialogRef.value.showModal()
    }
  },
  { immediate: true },
)

let searchTimer: number | null = null
watch(libQuery, (val) => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => loadLibrary(val), 180)
})

async function loadLibrary(q: string) {
  libLoading.value = true
  try {
    libResults.value = await searchLibraryIcons(q)
  } finally {
    libLoading.value = false
  }
}

async function handleAutoFetch() {
  if (fetching.value) return
  const url = form.url.trim()
  if (!url) {
    setStatus('请先输入网站地址（如 bilibili.com 或 https://github.com）', true)
    return
  }
  const version = ++fetchVersion
  const originalIcon = { type: form.iconType, value: form.iconValue }
  fetching.value = true
  setStatus('正在抓取目标网站图标与标题…', false)
  try {
    const res = await fetchSiteIcon(url)
    if (version !== fetchVersion || url !== form.url.trim()) return
    const hasIcon = Boolean(res.iconType && res.iconValue)
    if (res.iconType && res.iconValue && form.iconType === originalIcon.type && form.iconValue === originalIcon.value) {
      form.iconType = res.iconType
      form.iconValue = res.iconValue
    }
    if (!form.title.trim()) {
      const title = res.title?.trim() || ''
      const fromMeta = res.source === 'local' ? title : title.split(/[|\-–—_]/)[0].trim().slice(0, 20)
      form.title = fromMeta || deriveTitleFromUrl(url)
    }
    if (res.iconError) {
      setStatus(`图标已在本地抓取，上传失败：${res.iconError}`, true)
    } else if (hasIcon) {
      setStatus(res.source === 'local' ? '已通过本机抓取图标' : '已抓取图标')
    } else {
      setStatus(res.title ? '已读取网站名称，未找到可用图标' : '未抓取到网站名称和图标', true)
    }
  } catch (err) {
    if (version !== fetchVersion || url !== form.url.trim()) return
    if (!form.title.trim()) {
      form.title = deriveTitleFromUrl(url)
    }
    setStatus(
      err instanceof Error ? err.message : '未抓取到图标，可切换到“图标库搜索”或“首字 / Emoji”',
      true,
    )
  } finally {
    if (version === fetchVersion) fetching.value = false
  }
}

async function pickLibraryIcon(item: LibraryIconItem) {
  form.iconType = 'library'
  form.iconValue = item.url
  if (!form.title.trim()) {
    form.title = item.name.replace(/-light|-dark/g, '')
  }
  setStatus(`已选择图标：${item.name}`, false)
  const cached = await cacheLibraryIcon(item.url)
  form.iconType = cached.iconType
  form.iconValue = cached.iconValue
}

async function handleFileChange(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  await doUpload(file)
  input.value = ''
}

async function handleDrop(e: DragEvent) {
  dragging.value = false
  const file = e.dataTransfer?.files?.[0]
  if (!file || !file.type.startsWith('image/')) {
    setStatus('请拖入图片文件（PNG / SVG / JPG / WebP / ICO）', true)
    return
  }
  await doUpload(file)
}

async function doUpload(file: File) {
  uploading.value = true
  try {
    const res = await uploadIconFile(file)
    form.iconType = res.iconType
    form.iconValue = res.iconValue
    setStatus(`图标「${file.name || '剪贴板图片'}」已载入预览`, false)
  } catch (err) {
    setStatus(err instanceof Error ? err.message : '上传失败', true)
  } finally {
    uploading.value = false
  }
}

function applyCustomUrl() {
  const val = customIconUrl.value.trim()
  if (!val) {
    setStatus('请先粘贴图片链接', true)
    return
  }
  form.iconType = 'url'
  form.iconValue = val
  setStatus('已应用自定义图标链接', false)
}

function selectColorSwatch(color: string) {
  form.iconColor = color
  if (form.iconType !== 'emoji') {
    form.iconType = 'letter'
    if (isImageIconValue(form.iconValue)) {
      form.iconValue = ''
    }
  }
  setStatus('已切换为首字/渐变图标', false)
}

function selectEmoji(em: string) {
  form.iconType = 'emoji'
  form.iconValue = em
  setStatus(`已选择 Emoji 图标：${em}`, false)
}

function handlePaste(e: ClipboardEvent) {
  if (!props.open) return
  const items = e.clipboardData?.items
  if (!items) return
  for (const item of items) {
    if (item.type.startsWith('image/')) {
      const file = item.getAsFile()
      if (file) {
        e.preventDefault()
        doUpload(file)
        break
      }
    }
  }
}

onMounted(() => window.addEventListener('paste', handlePaste))
onBeforeUnmount(() => window.removeEventListener('paste', handlePaste))

function handleSave() {
  let cleanUrl = form.url.trim()
  let cleanTitle = form.title.trim()
  if (!cleanUrl) {
    setStatus('请先填写网站网址 URL', true)
    return
  }
  if (!cleanTitle) {
    cleanTitle = deriveTitleFromUrl(cleanUrl)
  }
  if (!cleanTitle) {
    setStatus('请填写应用名称', true)
    return
  }
  if (!/^https?:\/\//i.test(cleanUrl)) {
    cleanUrl = `https://${cleanUrl}`
  }
  emit(
    'save',
    {
      title: cleanTitle,
      url: cleanUrl,
      groupName: form.groupName.trim() || '常用网站',
      description: form.description.trim(),
      iconType: form.iconType,
      iconValue: form.iconValue,
      iconColor: form.iconColor,
      pinned: form.pinned,
      monitor: form.monitor,
      sortOrder: form.sortOrder,
    },
    props.editingApp?.id,
  )
}
</script>

<template>
  <dialog
    ref="dialogRef"
    class="native-modal"
    closedby="any"
    aria-labelledby="app-modal-title"
    @close="onNativeClose"
    @pointerdown="onDialogPointerDown"
    @pointerup="onDialogPointerUp"
  >
    <div class="modal-card glass-card" data-scrollable="true">
      <header class="modal-head">
        <h1 id="app-modal-title">{{ editingApp ? '编辑应用' : '添加新网站 / 应用' }}</h1>
        <button type="button" class="close-btn" aria-label="关闭弹窗" @click="emit('close')">
          <X :size="18" />
        </button>
      </header>

      <div class="modal-body">
        <!-- Preview + Basic fields -->
        <div class="top-form">
          <div class="preview-col">
            <AppIcon
              :icon-type="form.iconType"
              :icon-value="form.iconValue"
              :icon-color="form.iconColor"
              :title="form.title || 'App'"
              :size="68"
              :radius="18"
            />
            <span class="preview-label">图标预览</span>
          </div>

          <div class="fields-col">
            <div class="field-row">
              <label for="app-url-input">网址 URL</label>
              <div class="url-input-wrap">
                <input
                  id="app-url-input"
                  data-mystdio-local-fetch
                  v-model="form.url"
                  type="url"
                  autofocus
                  placeholder="https://github.com"
                  @keydown.enter.prevent="handleAutoFetch"
                />
                <button
                  type="button"
                  class="fetch-btn"
                  data-mystdio-local-fetch
                  :disabled="fetching"
                  @click="handleAutoFetch"
                >
                  <Loader2 v-if="fetching" :size="14" class="spin" />
                  <Sparkles v-else :size="14" />
                  <span>自动抓图标</span>
                </button>
              </div>
            </div>

            <div class="field-two">
              <div class="field-row">
                <label for="app-title-input">名称</label>
                <input id="app-title-input" v-model="form.title" type="text" placeholder="如：GitHub" />
              </div>
              <div class="field-row">
                <label for="app-group-input">分组</label>
                <input id="app-group-input" v-model="form.groupName" list="group-options" placeholder="常用网站" />
                <datalist id="group-options">
                  <option v-for="g in existingGroups" :key="g" :value="g" />
                </datalist>
              </div>
            </div>

            <div class="checks-row">
              <label class="check-item">
                <input v-model="form.pinned" type="checkbox" />
                <span>固定到左侧 Dock</span>
              </label>
              <label class="check-item">
                <input v-model="form.monitor" type="checkbox" />
                <span>加入第一页服务存活监测</span>
              </label>
            </div>
          </div>
        </div>

        <p v-if="fetchMsg" class="status-hint" :class="{ error: fetchError }" role="status">
          <AlertCircle v-if="fetchError" :size="14" aria-hidden="true" />
          <CheckCircle2 v-else :size="14" aria-hidden="true" />
          <span>{{ fetchMsg }}</span>
        </p>

        <!-- 4-Tier Icon Picker -->
        <div class="icon-picker">
          <div class="picker-tabs" role="tablist" aria-label="图标获取方式">
            <button type="button" role="tab" :aria-selected="tab === 'auto'" :class="{ active: tab === 'auto' }" @click="tab = 'auto'">
              <Globe :size="14" /> 自动抓取
            </button>
            <button type="button" role="tab" :aria-selected="tab === 'library'" :class="{ active: tab === 'library' }" @click="tab = 'library'">
              <Search :size="14" /> 图标库搜索
            </button>
            <button type="button" role="tab" :aria-selected="tab === 'upload'" :class="{ active: tab === 'upload' }" @click="tab = 'upload'">
              <Upload :size="14" /> 上传 / 粘贴
            </button>
            <button type="button" role="tab" :aria-selected="tab === 'letter'" :class="{ active: tab === 'letter' }" @click="tab = 'letter'">
              <Type :size="14" /> 首字 / Emoji
            </button>
          </div>

          <!-- Tab 1: Auto fetch -->
          <div v-if="tab === 'auto'" class="picker-pane">
            <p class="pane-desc">
              已绑定本地抓取扩展时，点击「自动抓图标」会使用本机网络，并把图标上传到服务器。其他设备可继续使用服务端抓取。
            </p>
            <div class="url-input-wrap">
              <input
                v-model="customIconUrl"
                type="url"
                placeholder="也可以直接粘贴任意图片直链 URL…"
              />
              <button type="button" class="sub-btn" @click="applyCustomUrl">
                <ImageIcon :size="14" /> 使用链接
              </button>
            </div>
          </div>

          <!-- Tab 2: Dashboard Icons Library -->
          <div v-else-if="tab === 'library'" class="picker-pane">
            <div class="lib-search">
              <Search :size="14" class="lib-ico" />
              <input
                v-model="libQuery"
                type="search"
                aria-label="搜索图标库"
                placeholder="搜索应用名（如 docker、github、nginx、chatgpt、youtube）…"
              />
            </div>
            <div class="lib-grid" data-scrollable="true">
              <div v-if="libLoading" class="lib-empty">搜索中…</div>
              <div v-else-if="libResults.length === 0" class="lib-empty">
                未找到匹配图标，可尝试英文名或切换到首字/上传
              </div>
              <button
                v-for="item in libResults"
                :key="item.name"
                type="button"
                class="lib-item"
                :class="{ selected: form.iconValue === item.url }"
                :title="item.name"
                @click="pickLibraryIcon(item)"
              >
                <div class="lib-thumb">
                  <img
                    :src="item.url"
                    :alt="item.name"
                    loading="lazy"
                    @error="(e) => ((e.target as HTMLImageElement).style.opacity = '0.25')"
                  />
                </div>
                <span>{{ item.name }}</span>
              </button>
            </div>
          </div>

          <!-- Tab 3: Upload / Paste -->
          <div v-else-if="tab === 'upload'" class="picker-pane">
            <label
              class="upload-drop"
              :class="{ dragging }"
              @dragover.prevent="dragging = true"
              @dragleave="dragging = false"
              @drop.prevent="handleDrop"
            >
              <input
                type="file"
                accept="image/png,image/jpeg,image/svg+xml,image/webp,image/x-icon"
                hidden
                @change="handleFileChange"
              />
              <Upload :size="24" />
              <span>{{ uploading ? '正在上传…' : '点击或拖拽本地图标到此 (PNG / SVG / WebP)' }}</span>
              <small>或直接按 Ctrl + V 粘贴剪贴板截图</small>
            </label>
          </div>

          <!-- Tab 4: Letter / Emoji fallback -->
          <div v-else class="picker-pane">
            <div class="letter-controls">
              <input
                :value="(form.iconType === 'letter' || form.iconType === 'emoji') && !isImageIconValue(form.iconValue) ? form.iconValue : ''"
                type="text"
                maxlength="2"
                placeholder="输入 1~2 个字或 Emoji（留空则自动取首字）"
                @input="(e) => {
                  const v = (e.target as HTMLInputElement).value
                  form.iconType = /\p{Emoji_Presentation}/u.test(v) ? 'emoji' : 'letter'
                  form.iconValue = v
                }"
              />
              <div class="swatches">
                <button
                  v-for="c in COLOR_SWATCHES"
                  :key="c"
                  type="button"
                  class="swatch"
                  :class="{ active: form.iconColor === c }"
                  :style="{ background: c }"
                  :aria-label="`选择图标背景色 ${c}`"
                  @click="selectColorSwatch(c)"
                />
              </div>
              <div class="emoji-row">
                <button
                  v-for="em in QUICK_EMOJIS"
                  :key="em"
                  type="button"
                  class="emoji-btn"
                  :aria-label="`选择表情 ${em}`"
                  @click="selectEmoji(em)"
                >
                  {{ em }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>

      <footer class="modal-foot">
        <button
          v-if="editingApp"
          type="button"
          class="delete-btn"
          @click="emit('delete', editingApp.id)"
        >
          <Trash2 :size="15" /> 删除
        </button>
        <div class="foot-right">
          <button type="button" class="cancel-btn" @click="emit('close')">取消</button>
          <button type="button" class="save-btn" @click="handleSave">
            {{ editingApp ? '保存修改' : '添加到启动台' }}
          </button>
        </div>
      </footer>
    </div>
  </dialog>
</template>

<style scoped>
.modal-card {
  width: 100%;
  max-height: calc(100vh - 44px);
  overflow-y: auto;
  padding: 22px 24px;
  background: rgba(13, 19, 34, 0.97);
  border-color: rgba(148, 163, 184, 0.24);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.modal-head h1 {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.close-btn {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
}

.close-btn:hover {
  background: rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
}

.modal-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.top-form {
  display: flex;
  gap: 18px;
}

.preview-col {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding-top: 14px;
}

.preview-label {
  font-size: 11px;
  color: var(--text-muted);
}

.fields-col {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.field-row {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.field-row label {
  font-size: 12px;
  color: var(--text-secondary);
}

.field-row input,
.url-input-wrap input,
.letter-controls input {
  width: 100%;
  height: 38px;
  padding: 0 11px;
  border-radius: 10px;
  background: rgba(8, 13, 24, 0.82);
  border: 1px solid rgba(148, 163, 184, 0.28);
  color: var(--text-primary);
  font-size: 13px;
}

.field-row input:focus-visible,
.url-input-wrap input:focus-visible,
.letter-controls input:focus-visible {
  border-color: var(--focus-ring);
}

.field-two {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.url-input-wrap {
  display: flex;
  gap: 8px;
}

.fetch-btn,
.sub-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 0 12px;
  height: 38px;
  border-radius: 10px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  color: #e0e7ff;
  background: rgba(99, 102, 241, 0.26);
  border: 1px solid rgba(129, 140, 248, 0.45);
}

.fetch-btn:hover,
.sub-btn:hover {
  background: rgba(99, 102, 241, 0.38);
}

.checks-row {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  padding-top: 2px;
}

.check-item {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
  color: var(--text-secondary);
  cursor: pointer;
}

.status-hint {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: #93c5fd;
  padding: 8px 12px;
  border-radius: 10px;
  background: rgba(59, 130, 246, 0.14);
  border: 1px solid rgba(59, 130, 246, 0.3);
}

.status-hint.error {
  color: #fda4af;
  background: rgba(244, 63, 94, 0.14);
  border-color: rgba(244, 63, 94, 0.36);
}

.icon-picker {
  border-radius: 14px;
  background: rgba(8, 13, 24, 0.56);
  border: 1px solid rgba(148, 163, 184, 0.14);
  overflow: hidden;
}

.picker-tabs {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  border-bottom: 1px solid rgba(148, 163, 184, 0.12);
}

.picker-tabs button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 10px 6px;
  font-size: 12px;
  color: var(--text-secondary);
  transition: all 0.15s ease;
}

.picker-tabs button.active {
  background: rgba(99, 102, 241, 0.2);
  color: #e0e7ff;
  font-weight: 600;
}

.picker-pane {
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pane-desc {
  font-size: 12px;
  line-height: 1.55;
  color: var(--text-secondary);
}

.pane-desc code {
  padding: 1px 5px;
  border-radius: 5px;
  background: rgba(148, 163, 184, 0.14);
  color: #c7d2fe;
}

.lib-search {
  position: relative;
  display: flex;
  align-items: center;
}

.lib-ico {
  position: absolute;
  left: 11px;
  color: var(--text-muted);
}

.lib-search input {
  width: 100%;
  height: 36px;
  padding: 0 12px 0 32px;
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.9);
  border: 1px solid rgba(148, 163, 184, 0.2);
  color: var(--text-primary);
  font-size: 12.5px;
  outline: none;
}

.lib-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(74px, 1fr));
  gap: 8px;
  max-height: 176px;
  overflow-y: auto;
}

.lib-empty {
  grid-column: 1 / -1;
  text-align: center;
  padding: 20px;
  font-size: 12px;
  color: var(--text-muted);
}

.lib-item {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 5px;
  padding: 8px 4px;
  border-radius: 10px;
  background: rgba(15, 23, 42, 0.6);
  border: 1px solid rgba(148, 163, 184, 0.12);
  transition: all 0.14s ease;
}

.lib-item:hover,
.lib-item.selected {
  border-color: var(--accent-indigo);
  background: rgba(99, 102, 241, 0.2);
}

.lib-thumb {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  background: rgba(255, 255, 255, 0.08);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 4px;
}

.lib-item img {
  width: 24px;
  height: 24px;
  object-fit: contain;
}

.lib-item span {
  font-size: 10px;
  color: var(--text-secondary);
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.upload-drop {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 26px 14px;
  border-radius: 12px;
  border: 1px dashed rgba(148, 163, 184, 0.3);
  color: var(--text-secondary);
  cursor: pointer;
  transition: all 0.15s ease;
}

.upload-drop:hover,
.upload-drop.dragging {
  border-color: var(--accent-indigo);
  background: rgba(99, 102, 241, 0.12);
  color: var(--text-primary);
}

.upload-drop small {
  font-size: 11px;
  color: var(--text-muted);
}

.letter-controls {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.swatches {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.swatch {
  width: 24px;
  height: 24px;
  border-radius: 8px;
  border: 2px solid transparent;
  forced-color-adjust: none;
}

.swatch.active {
  border-color: #ffffff;
  transform: scale(1.1);
}

.emoji-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.emoji-btn {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  font-size: 17px;
  background: rgba(15, 23, 42, 0.7);
  border: 1px solid rgba(148, 163, 184, 0.14);
}

.emoji-btn:hover {
  border-color: var(--accent-indigo);
  background: rgba(99, 102, 241, 0.2);
}

.modal-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-top: 8px;
  border-top: 1px solid rgba(148, 163, 184, 0.12);
}

.foot-right {
  display: flex;
  gap: 10px;
  margin-left: auto;
}

.delete-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 8px 12px;
  border-radius: 10px;
  font-size: 13px;
  color: #fda4af;
  background: rgba(244, 63, 94, 0.14);
}

.delete-btn:hover {
  background: rgba(244, 63, 94, 0.28);
}

.cancel-btn {
  padding: 8px 16px;
  border-radius: 10px;
  font-size: 13px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.12);
}

.save-btn {
  padding: 8px 18px;
  border-radius: 10px;
  font-size: 13px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #6366f1, #4f46e5);
}

@media (prefers-reduced-motion: no-preference) {
  .spin {
    animation: spin 1s linear infinite;
  }
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

@media (max-width: 640px) {
  .top-form { flex-direction: column; }
  .field-two { grid-template-columns: 1fr; }
}
</style>
