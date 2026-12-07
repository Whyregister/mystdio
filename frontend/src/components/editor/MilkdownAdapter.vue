<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Editor, SerializerReady, defaultValueCtx, editorViewCtx, editorViewOptionsCtx, rootCtx, serializerCtx } from '@milkdown/kit/core'
import { commonmark } from '@milkdown/kit/preset/commonmark'
import { gfm, tableSchema } from '@milkdown/kit/preset/gfm'
import { history } from '@milkdown/kit/plugin/history'
import { cursor } from '@milkdown/kit/plugin/cursor'
import { setBlockType, toggleMark } from '@milkdown/kit/prose/commands'
import { Plugin, type Command, type EditorState } from '@milkdown/kit/prose/state'
import { wrapInList } from '@milkdown/kit/prose/schema-list'
import { Decoration, DecorationSet, type EditorView } from '@milkdown/kit/prose/view'
import { $proseAsync, replaceAll } from '@milkdown/kit/utils'
import '@milkdown/kit/prose/view/style/prosemirror.css'
import '@milkdown/kit/prose/gapcursor/style/gapcursor.css'
import type { EditorFontStyle, MarkdownEditorHandle } from './types'

const props = defineProps<{ modelValue: string; readonly?: boolean; fontStyle: EditorFontStyle; documentHeader?: boolean }>()
const emit = defineEmits<{
  'update:modelValue': [value: string]
  'follow-link': [event: MouseEvent]
  'document-header': [target: HTMLElement, hasHeading: boolean]
  unavailable: []
}>()
const root = ref<HTMLElement>()
let editor: Editor | undefined
let view: EditorView | undefined
let disposed = false
let replacing = false
let original = props.modelValue
let baseline = ''
let valueInEditor = original
let hasHeading = false

function publish(view: EditorView, previous: EditorState, serialize: (doc: EditorState['doc']) => string) {
  if (props.documentHeader && hasHeading !== isTitle(view.state)) {
    hasHeading = isTitle(view.state)
    emit('document-header', documentHeader, hasHeading)
  }
  if (replacing || props.readonly || previous.doc.eq(view.state.doc)) return
  const markdown = serialize(view.state.doc)
  const next = markdown === baseline ? original : markdown
  if (next === valueInEditor) return
  valueInEditor = next
  emit('update:modelValue', next)
}

const documentHeader = document.createElement('div')
documentHeader.className = 'paper-document-header'
const isTitle = (state: EditorState) => state.doc.firstChild?.type.name === 'heading' && state.doc.firstChild.attrs.level === 1

const scrollableTableSchema = tableSchema.extendSchema((previous) => (ctx) => ({
  ...previous(ctx),
  toDOM: () => [
    'div',
    { class: 'tableWrapper', tabindex: '0', role: 'region', 'aria-label': '表格' },
    ['table', ['tbody', 0]],
  ],
}))

const integration = $proseAsync(async (ctx) => {
  await ctx.wait(SerializerReady)
  const serialize = ctx.get(serializerCtx)
  return new Plugin({
    filterTransaction: (tr) => replacing || !props.readonly || !tr.docChanged,
    view: (view) => {
      baseline = serialize(view.state.doc)
      hasHeading = isTitle(view.state)
      return { update: (next, previous) => publish(next, previous, serialize) }
    },
    props: {
      decorations(state) {
        const widgets: Decoration[] = []
        if (props.documentHeader) {
          widgets.push(Decoration.widget(isTitle(state) ? state.doc.firstChild!.nodeSize : 0, documentHeader, {
            key: 'document-header', side: -1, stopEvent: () => true, ignoreSelection: true,
          }))
        }
        state.doc.descendants((node, pos) => {
          if (node.type.name !== 'list_item' || node.attrs.checked == null) return
          const checked = Boolean(node.attrs.checked)
          widgets.push(Decoration.widget(pos + 2, (view, getPos) => {
            const checkbox = document.createElement('input')
            checkbox.type = 'checkbox'
            checkbox.className = 'paper-task-checkbox'
            checkbox.checked = checked
            checkbox.disabled = props.readonly ?? false
            checkbox.setAttribute('aria-label', '任务完成')
            checkbox.onchange = () => {
              const at = getPos()
              if (props.readonly || at === undefined) return
              const item = view.state.doc.nodeAt(at - 2)
              if (item?.type.name !== 'list_item') return
              view.dispatch(view.state.tr.setNodeMarkup(at - 2, undefined, { ...item.attrs, checked: checkbox.checked }))
            }
            return checkbox
          }, { key: `task-${checked}-${Boolean(props.readonly)}`, stopEvent: () => true, ignoreSelection: true }))
        })
        return DecorationSet.create(state.doc, widgets)
      },
    },
  })
})

onMounted(async () => {
  if (!root.value) return
  const mount = root.value
  const instance = Editor.make().config((ctx) => {
    ctx.set(rootCtx, mount)
    ctx.set(defaultValueCtx, original)
    ctx.set(editorViewOptionsCtx, {
      editable: () => !props.readonly,
      attributes: () => ({ 'aria-label': 'Markdown 正文', 'aria-multiline': 'true', 'aria-readonly': String(Boolean(props.readonly)) }),
    })
  }).use(commonmark).use(gfm).use(scrollableTableSchema).use(history).use(cursor).use(integration)
  try {
    await instance.create()
    if (disposed) {
      await instance.destroy()
      return
    }
    editor = instance
    view = instance.action((ctx) => ctx.get(editorViewCtx))
    synchronize(props.modelValue)
    if (props.documentHeader) emit('document-header', documentHeader, hasHeading)
  } catch (error) {
    if (!disposed) {
      console.error('Could not initialize Markdown editor', error)
      emit('unavailable')
    }
    await instance.destroy()
  }
})

function synchronize(markdown: string) {
  if (!editor || !view || markdown === valueInEditor) return
  replacing = true
  try {
    editor.action(replaceAll(markdown, true))
    baseline = editor.action((ctx) => ctx.get(serializerCtx)(view!.state.doc))
    original = valueInEditor = markdown
  } finally {
    replacing = false
  }
}

watch(() => props.modelValue, synchronize)
watch(() => props.readonly, () => { if (view) view.updateState(view.state) })
onBeforeUnmount(() => { disposed = true; void editor?.destroy() })

function followLink(event: MouseEvent) {
  const anchor = (event.target as Element).closest('a[href]')
  if (!anchor) return
  if (!props.readonly && !event.ctrlKey && !event.metaKey) {
    event.preventDefault()
    return
  }
  emit('follow-link', event)
}

function run(command: Command) {
  if (!view || props.readonly) return
  command(view.state, view.dispatch, view)
  view.focus()
}

const commands: MarkdownEditorHandle = {
  toggleBold: () => run((state, dispatch) => toggleMark(state.schema.marks.strong)(state, dispatch)),
  cycleHeading: () => run((state, dispatch) => {
    const level = state.selection.$from.parent.attrs.level ?? 0
    return level >= 3
      ? setBlockType(state.schema.nodes.paragraph)(state, dispatch)
      : setBlockType(state.schema.nodes.heading, { level: level + 1 })(state, dispatch)
  }),
  toggleTaskList: () => run((state, dispatch) => {
    const { $from } = state.selection
    const item = state.schema.nodes.list_item
    for (let depth = $from.depth; depth > 0; depth--) {
      const node = $from.node(depth)
      if (node.type !== item) continue
      dispatch?.(state.tr.setNodeMarkup($from.before(depth), undefined, { ...node.attrs, checked: node.attrs.checked == null ? false : null }))
      return true
    }
    return wrapInList(state.schema.nodes.bullet_list)(state, dispatch && ((tr) => {
      const { $from } = tr.selection
      for (let depth = $from.depth; depth > 0; depth--) {
        const node = $from.node(depth)
        if (node.type !== item) continue
        tr.setNodeMarkup($from.before(depth), undefined, { ...node.attrs, checked: false })
        break
      }
      dispatch(tr)
    }))
  }),
  toggleCodeBlock: () => run((state, dispatch) => {
    const { paragraph, code_block } = state.schema.nodes
    return setBlockType(state.selection.$from.parent.type === code_block ? paragraph : code_block)(state, dispatch)
  }),
  focus: () => { if (!props.readonly) view?.focus() },
}
defineExpose(commands)
</script>

<template>
  <div ref="root" class="paper-rich" :data-font="fontStyle" @click="followLink" />
</template>
