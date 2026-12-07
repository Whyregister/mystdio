<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ApiError } from '../api/client'
import { jsonCall, repoURL, type Decision, type Review, type ReviewSummary } from '../api/synmensis'
import MarkdownContent from './MarkdownContent.vue'

const emit = defineEmits<{ changed: [] }>()
const items = ref<ReviewSummary[]>([])
const review = ref<Review | null>(null)
const latest = ref<Review | null>(null)
const message = ref('')
const busy = ref(false)

async function loadList() {
  try { items.value = (await jsonCall<{ items: ReviewSummary[] }>(repoURL('reviews'))).items }
  catch (err) { message.value = (err as Error).message }
}

async function open(path: string) {
  if (busy.value) return
  busy.value = true
  latest.value = null
  message.value = ''
  try { review.value = await jsonCall<Review>(repoURL('reviews/detail', { path })) }
  catch (err) { message.value = (err as Error).message }
  finally { busy.value = false }
}

async function decide(index: number, decision: Decision) {
  if (!review.value || busy.value || latest.value) return
  busy.value = true
  message.value = ''
  try {
    review.value = await jsonCall<Review>(repoURL('reviews/decide'), 'POST', {
      path: review.value.path, expectedSha: review.value.sha, decisions: [{ index, decision }],
    })
    items.value = items.value.map((item) => item.path === review.value?.path ? review.value : item)
    emit('changed')
  } catch (err) {
    latest.value = err instanceof ApiError && err.status === 409 ? (err.data.latest as Review | null) : null
    message.value = (err as Error).message
  } finally { busy.value = false }
}

function useLatest() {
  if (!latest.value) return
  review.value = latest.value
  latest.value = null
  message.value = ''
  void loadList()
}

onMounted(loadList)
</script>

<template>
  <section class="review-layout">
    <aside class="deck-block">
      <div class="deck-row spread"><h2>确认单</h2><button type="button" @click="loadList">刷新</button></div>
      <p v-if="!items.length" class="muted">暂无确认单</p>
      <button v-for="item in items" :key="item.path" type="button" class="review-link"
        :aria-pressed="review?.path === item.path" :disabled="busy" @click="open(item.path)">
        <span>{{ item.path.split('/').at(-1) }}</span>
        <span v-if="item.pendingCount || item.ambiguousCount" class="deck-badge" data-tone="yellow">{{ item.pendingCount + item.ambiguousCount }} 待审</span>
      </button>
    </aside>
    <div class="review-detail">
      <div v-if="message" class="deck-notice" role="alert">
        {{ message }}
        <button v-if="latest" type="button" @click="useLatest">载入远端确认单</button>
      </div>
      <section v-if="review" class="deck-block review-summary">
        <h2>{{ review.date || review.path.split('/').at(-1) }}</h2>
        <p class="muted">共 {{ review.totalProposals }} 条 · 采纳 {{ review.acceptedCount }} · 拒绝 {{ review.rejectedCount }} · 待审 {{ review.pendingCount }}</p>
      </section>
      <article v-for="proposal in review?.proposals ?? []" :key="proposal.index" class="deck-block proposal">
        <header class="deck-row">
          <h3>{{ /^\d+[.、]/.test(proposal.heading) ? proposal.heading : proposal.index + '. ' + proposal.heading }}</h3>
          <span v-if="proposal.op" class="deck-badge">{{ proposal.op }}</span>
          <span v-if="proposal.decision === 'ambiguous'" class="deck-badge danger">两个选项均已勾选</span>
        </header>
        <dl>
          <div v-if="proposal.target"><dt>目标</dt><dd><MarkdownContent :content="proposal.target" /></dd></div>
          <div v-if="proposal.reason"><dt>理由</dt><dd>{{ proposal.reason }}</dd></div>
          <div v-if="proposal.source"><dt>来源</dt><dd><MarkdownContent :content="proposal.source" /></dd></div>
        </dl>
        <details v-if="proposal.suggestionRaw">
          <summary>建议内容</summary>
          <MarkdownContent :content="proposal.suggestionRaw" plain />
        </details>
        <div class="deck-row">
          <button type="button" class="accept" :aria-pressed="proposal.decision === 'accepted'"
            :disabled="busy || Boolean(latest)" @click="decide(proposal.index, proposal.decision === 'accepted' ? 'pending' : 'accept')">✓ 采纳</button>
          <button type="button" class="danger" :aria-pressed="proposal.decision === 'rejected'"
            :disabled="busy || Boolean(latest)" @click="decide(proposal.index, proposal.decision === 'rejected' ? 'pending' : 'reject')">✕ 拒绝</button>
        </div>
      </article>
      <article v-for="(appendix, index) in review?.appendices ?? []" :key="index" class="deck-block">
        <h3>{{ appendix.heading }}</h3>
        <MarkdownContent :content="appendix.content" />
      </article>
    </div>
  </section>
</template>

<style scoped>
.review-layout { display: grid; grid-template-columns: minmax(220px, 300px) minmax(0, 1fr); gap: 15px; align-items: start; }
.review-detail, .proposal { display: grid; gap: 12px; min-width: 0; }
.review-link { display: flex; text-align: left; justify-content: space-between; width: 100%; margin-top: 6px; }
.review-link > span:first-child { overflow-wrap: anywhere; min-width: 0; }
.proposal dl { display: grid; gap: 7px; overflow-wrap: anywhere; }
.proposal dl > div { display: grid; grid-template-columns: 3em minmax(0,1fr); gap: 6px; }
.proposal dt { color: var(--text-secondary); }
.proposal dd { margin: 0; }
.proposal dd :deep(p) { margin: 0; }
.proposal details { min-width: 0; max-width: 100%; }
.proposal details > .markdown-body { margin-top: 8px; }
.proposal details summary { cursor: pointer; }
.proposal .accept[aria-pressed=true] { color: var(--paper-green); background: var(--paper-green-bg); }
.proposal .danger[aria-pressed=true] { color: var(--paper-red); background: var(--paper-red-bg); }
@media (max-width: 768px) { .review-layout { grid-template-columns: minmax(0,1fr); } }
</style>
