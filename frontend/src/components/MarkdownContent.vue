<script setup lang="ts">
import { computed } from 'vue'
import DOMPurify from 'dompurify'
import { marked } from 'marked'

const props = defineProps<{ content: string; plain?: boolean }>()
const html = computed(() => {
  if (props.plain) return ''
  const source = props.content.replace(/^\uFEFF/, '').replace(/^---\r?\n[\s\S]*?\r?\n---[ \t]*(?:\r?\n|$)/, '')
  return DOMPurify.sanitize(marked.parse(source, { async: false, gfm: true }), {
    USE_PROFILES: { html: true },
    FORBID_TAGS: ['form', 'button', 'textarea', 'select', 'iframe', 'object', 'style'],
    FORBID_ATTR: ['style', 'srcset'],
    SANITIZE_NAMED_PROPS: true,
  })
})
</script>

<template>
  <pre v-if="plain" class="markdown-body plain">{{ content }}</pre>
  <div v-else class="markdown-body" v-html="html" />
</template>

<style scoped>
.markdown-body { line-height: 1.7; overflow-wrap: anywhere; min-width: 0; }
.markdown-body :deep(h1), .markdown-body :deep(h2), .markdown-body :deep(h3) { margin: 1em 0 .4em; line-height: 1.35; }
.markdown-body :deep(h1:first-child) { margin-top: 0; }
.markdown-body :deep(p), .markdown-body :deep(ul), .markdown-body :deep(ol), .markdown-body :deep(pre), .markdown-body :deep(blockquote) { margin: .7em 0; }
.markdown-body :deep(ul), .markdown-body :deep(ol) { padding-left: 1.5em; }
.markdown-body :deep(a) { color: #7dd3fc; text-decoration: underline; }
.markdown-body :deep(pre), .plain {
  white-space: pre-wrap; overflow-wrap: anywhere; word-break: break-word; max-width: 100%;
  padding: .8em; background: #080f1c; border-radius: 8px; overflow: auto;
}
.markdown-body :deep(code) { background: #101c30; padding: .12em .3em; border-radius: 4px; overflow-wrap: anywhere; }
.markdown-body :deep(pre code) {
  background: none; padding: 0;
  white-space: inherit; overflow-wrap: inherit; word-break: inherit;
}
.markdown-body :deep(blockquote) { border-left: 3px solid #466283; padding: 0 .8em; color: var(--text-secondary); }
.markdown-body :deep(table) { display: block; overflow-x: auto; border-collapse: collapse; }
.markdown-body :deep(th), .markdown-body :deep(td) { border: 1px solid #34405a; padding: .4em .6em; }
.markdown-body :deep(img) { max-width: 100%; height: auto; }
</style>

