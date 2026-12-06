<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { CalendarDays, CircleDot, Plus, Tag, X } from 'lucide-vue-next'
import type { EditableMeta, ParsedMarkdown } from '../../utils/frontmatter'

const props = defineProps<{ parsed: ParsedMarkdown; readonly?: boolean }>()
const emit = defineEmits<{ change: [patch: Partial<EditableMeta>] }>()
const expanded = ref(false)
const adding = ref(false)
const tagInput = ref<HTMLInputElement>()
const tagDraft = ref('')
const editingStatus = ref(false)
const statusInput = ref<HTMLInputElement>()
const statusDraft = ref('')
const colors = ['blue', 'green', 'yellow', 'red', 'gray']

function editTag() {
  if (props.readonly) return
  adding.value = true
  void nextTick(() => tagInput.value?.focus())
}

function addTag() {
  const tag = tagDraft.value.trim()
  if (!props.readonly && tag && !props.parsed.meta.tags.includes(tag)) emit('change', { tags: [...props.parsed.meta.tags, tag] })
  tagDraft.value = ''
  adding.value = false
}

function editStatus() {
  if (props.readonly) return
  statusDraft.value = props.parsed.meta.status
  editingStatus.value = true
  void nextTick(() => statusInput.value?.select())
}

function commitStatus() {
  if (!editingStatus.value) return
  editingStatus.value = false
  if (!props.readonly) emit('change', { status: statusDraft.value.trim() })
}
</script>

<template>
  <button v-if="!parsed.hasFrontmatter && !expanded && !readonly" class="paper-property-add"
    type="button" @click="expanded = true"><Plus :size="14" /> 添加属性</button>
  <dl v-else-if="expanded || (parsed.hasFrontmatter && (!readonly || parsed.meta.tags.length || parsed.meta.status || parsed.meta.updated || parsed.meta.date))"
    class="paper-properties" aria-label="文档属性">
    <div v-if="!readonly || parsed.meta.tags.length">
      <dt><Tag :size="14" /> 标签</dt>
      <dd>
        <span v-for="(tag, index) in parsed.meta.tags" :key="index" class="paper-pill" :data-tone="colors[index % colors.length]">
          {{ tag }}
          <button v-if="!readonly" type="button" :aria-label="'移除标签 ' + tag"
            @click="emit('change', { tags: parsed.meta.tags.filter((_, i) => i !== index) })"><X :size="12" /></button>
        </span>
        <form v-if="adding && !readonly" class="inline-property" @submit.prevent="addTag">
          <input ref="tagInput" v-model="tagDraft" aria-label="新标签" placeholder="新标签"
            @keydown.esc.stop="adding = false" @blur="addTag" />
        </form>
        <button v-else-if="!readonly" type="button" class="property-plus" aria-label="添加标签" @click="editTag"><Plus :size="15" /></button>
      </dd>
    </div>
    <div v-if="!readonly || parsed.meta.status">
      <dt><CircleDot :size="14" /> 状态</dt>
      <dd>
        <form v-if="editingStatus && !readonly" class="inline-property" @submit.prevent="commitStatus">
          <input ref="statusInput" v-model="statusDraft" aria-label="编辑状态" placeholder="输入状态"
            @keydown.esc.stop="editingStatus = false" @blur="commitStatus" />
        </form>
        <button v-else-if="!readonly" type="button" class="paper-pill" :data-tone="parsed.meta.status ? 'green' : 'gray'"
          aria-label="编辑状态" @click="editStatus">{{ parsed.meta.status || '未设置' }}</button>
        <span v-else class="paper-pill" data-tone="green">{{ parsed.meta.status }}</span>
      </dd>
    </div>
    <div v-if="parsed.meta.updated || parsed.meta.date">
      <dt><CalendarDays :size="14" /> 更新</dt>
      <dd>{{ parsed.meta.updated || parsed.meta.date }}</dd>
    </div>
  </dl>
</template>

<style scoped>
.paper-property-add { margin: 4px 0 18px; color: var(--paper-muted); }
.paper-properties { display: grid; gap: 6px; margin: 0 0 22px; padding: 0 0 15px; border-bottom: 1px solid var(--paper-border); font-size: 14px; line-height: 1.5; }
.paper-properties > div { display: grid; grid-template-columns: 86px minmax(0, 1fr); align-items: start; gap: 8px; }
.paper-properties dt, .paper-properties dd { display: flex; align-items: center; gap: 6px; min-height: 26px; }
.paper-properties dt { color: var(--paper-muted); }
.paper-properties dd { flex-wrap: wrap; margin: 0; }
.paper-properties .paper-pill { min-height: 25px; height: auto; }
.paper-properties .paper-pill button, .paper-properties .property-plus { padding: 3px; min-height: 24px; }
.paper-properties .inline-property { display: inline-flex; }
.paper-properties .inline-property input { width: 120px; padding: 3px 6px; font-size: 16px; }
@media (max-width: 768px) {
  .paper-properties > div { grid-template-columns: 57px minmax(0, 1fr); }
}
</style>
