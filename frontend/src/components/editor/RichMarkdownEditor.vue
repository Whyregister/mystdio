<script setup lang="ts">
import { computed, defineAsyncComponent, ref, useSlots } from 'vue'
import { splitFrontmatter } from '../../utils/frontmatter'
import type { EditorFontStyle, EditorMode, MarkdownEditorHandle } from './types'

const props = defineProps<{
  modelValue: string
  sourceValue: string
  readonly?: boolean
  fontStyle: EditorFontStyle
  mode: EditorMode
  plain?: boolean
}>()
const emit = defineEmits<{
  'update:modelValue': [value: string]
  'update:sourceValue': [value: string]
  'follow-link': [event: MouseEvent]
}>()
const slots = useSlots()
const adapter = ref<MarkdownEditorHandle>()
const source = ref<HTMLTextAreaElement>()
const header = ref<HTMLElement>()
const hasHeading = ref(false)
const unavailable = ref(false)
const MilkdownAdapter = defineAsyncComponent({
  loader: () => import('./MilkdownAdapter.vue'),
  onError: (_error, _retry, fail) => {
    unavailable.value = true
    fail()
  },
})
const useSource = computed(() => props.plain || props.mode === 'source' || unavailable.value)

function setHeader(target: HTMLElement, title: boolean) {
  header.value = target
  hasHeading.value = title
}

function sourceEdit(operation: (input: HTMLTextAreaElement) => void) {
  const input = source.value
  if (props.readonly || !input) return
  if (!props.plain) {
    const parsed = splitFrontmatter(input.value)
    if (input.selectionStart < parsed.rawFrontmatter.length + Number(parsed.leadingBom)) return
  }
  operation(input)
  emit('update:sourceValue', input.value)
  input.focus({ preventScroll: true })
}

function changeLine(input: HTMLTextAreaElement, change: (line: string) => string) {
  const start = input.selectionStart
  const lineStart = start ? input.value.lastIndexOf('\n', start - 1) + 1 : 0
  const nextLine = input.value.indexOf('\n', start)
  const lineEnd = nextLine < 0 ? input.value.length : nextLine
  input.setRangeText(change(input.value.slice(lineStart, lineEnd)), lineStart, lineEnd, 'preserve')
}

const commands: MarkdownEditorHandle = {
  toggleBold() {
    if (!useSource.value) return adapter.value?.toggleBold()
    sourceEdit((input) => {
      const { selectionStart: start, selectionEnd: end, value } = input
      const selected = value.slice(start, end)
      if (selected.startsWith('**') && selected.endsWith('**') && selected.length >= 4) {
        input.setRangeText(selected.slice(2, -2), start, end, 'select')
      } else if (selected && value.slice(start - 2, start) === '**' && value.slice(end, end + 2) === '**') {
        input.setRangeText(selected, start - 2, end + 2, 'select')
      } else {
        input.setRangeText('**' + selected + '**', start, end)
        input.setSelectionRange(start + 2, end + 2)
      }
    })
  },
  cycleHeading() {
    if (!useSource.value) return adapter.value?.cycleHeading()
    sourceEdit((input) => changeLine(input, (line) => {
      const heading = /^(#{1,6})(?:[ \t]+|$)/.exec(line)
      const level = heading?.[1].length ?? 0
      return (level >= 3 ? '' : '#'.repeat(level + 1) + ' ') + line.slice(heading?.[0].length ?? 0)
    }))
  },
  toggleTaskList() {
    if (!useSource.value) return adapter.value?.toggleTaskList()
    sourceEdit((input) => changeLine(input, (line) => {
      const task = /^(\s*(?:[-+*]|\d+[.)])\s+)\[[ xX]\]\s*/.exec(line)
      if (task) return task[1] + line.slice(task[0].length)
      const bullet = /^(\s*(?:[-+*]|\d+[.)])\s+)/.exec(line)
      return bullet ? bullet[1] + '[ ] ' + line.slice(bullet[0].length) : '- [ ] ' + line
    }))
  },
  toggleCodeBlock() {
    if (!useSource.value) return adapter.value?.toggleCodeBlock()
    sourceEdit((input) => {
      const { value, selectionStart: start, selectionEnd: end } = input
      const bodyStart = props.plain ? 0 : value.length - splitFrontmatter(value).body.length
      let opening: { marker: string; start: number; end: number } | undefined
      for (const fence of value.slice(bodyStart).matchAll(/^[ \t]{0,3}(`{3,}|~{3,})([^\n]*)$/gm)) {
        const marker = fence[1]
        const fenceStart = bodyStart + fence.index
        const fenceEnd = fenceStart + fence[0].length
        if (!opening) {
          opening = { marker, start: fenceStart, end: fenceEnd }
        } else if (marker.startsWith(opening.marker) && !fence[2].trim()) {
          if (opening.start <= start && end <= fenceEnd) {
            input.setRangeText(value.slice(opening.end + 1, fenceStart - 1), opening.start, fenceEnd, 'select')
            return
          }
          opening = undefined
        }
      }
      const begin = start ? value.lastIndexOf('\n', start - 1) + 1 : 0
      const endOfLine = value.indexOf('\n', end)
      const finish = endOfLine < 0 ? value.length : endOfLine
      const text = value.slice(begin, finish)
      let fence = '```'
      for (const run of text.matchAll(/`+/g)) {
        if (run[0].length >= fence.length) fence = '`'.repeat(run[0].length + 1)
      }
      input.setRangeText(fence + '\n' + text + '\n' + fence, begin, finish)
      input.setSelectionRange(begin + fence.length + 1, begin + fence.length + 1 + text.length)
    })
  },
  focus() {
    if (props.readonly) return
    if (useSource.value) source.value?.focus()
    else adapter.value?.focus()
  },
}
defineExpose(commands)
</script>

<template>
  <div class="paper-editor" :data-font="fontStyle">
    <template v-if="useSource">
      <slot name="properties" :has-heading="false" />
      <p v-if="unavailable && mode !== 'source'" class="deck-notice" role="status">无感编辑器无法加载，已切换到源码。</p>
      <textarea ref="source" class="paper-source" :value="sourceValue" :readonly="readonly"
        spellcheck="false" aria-label="Markdown 源码"
        @input="emit('update:sourceValue', ($event.target as HTMLTextAreaElement).value)" />
    </template>
    <template v-else>
      <MilkdownAdapter ref="adapter" :model-value="modelValue" :readonly="readonly" :font-style="fontStyle"
        :document-header="Boolean(slots.properties)" @document-header="setHeader" @unavailable="unavailable = true"
        @update:model-value="emit('update:modelValue', $event)" @follow-link="emit('follow-link', $event)" />
      <Teleport v-if="header" :to="header">
        <slot name="properties" :has-heading="hasHeading" />
      </Teleport>
    </template>
  </div>
</template>
