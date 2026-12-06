<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ExternalLink, Ticket } from 'lucide-vue-next'
import { getLatestSsqDraw } from '../api/client'
import type { SsqDraw } from '../types'
import LotteryBall from './LotteryBall.vue'

const draw = ref<SsqDraw>()
const failed = ref(false)
let request: AbortController | undefined
let refreshTimer: number

async function refresh() {
  if (document.hidden || request) return
  const controller = new AbortController()
  request = controller
  try {
    const latest = await getLatestSsqDraw(controller.signal)
    if (!controller.signal.aborted) {
      draw.value = latest
      failed.value = latest.stale
    }
  } catch {
    if (!controller.signal.aborted) failed.value = true
  } finally {
    request = undefined
  }
}

onMounted(() => {
  void refresh()
  refreshTimer = window.setInterval(refresh, 2 * 60_000)
  document.addEventListener('visibilitychange', refresh)
})

onBeforeUnmount(() => {
  request?.abort()
  window.clearInterval(refreshTimer)
  document.removeEventListener('visibilitychange', refresh)
})
</script>

<template>
  <article class="ssq-card" aria-labelledby="ssq-title">
    <div class="ssq-head">
      <h2 id="ssq-title">
        <Ticket :size="15" aria-hidden="true" />
        <span>Latest SSQ Draw</span>
      </h2>
      <a
        v-if="draw?.announcementUrl"
        :href="draw.announcementUrl"
        target="_blank"
        rel="noopener noreferrer"
        aria-label="查看中国福彩网开奖公告"
        title="查看中国福彩网开奖公告"
      ><ExternalLink :size="13" aria-hidden="true" /></a>
    </div>
    <div class="ssq-data" aria-live="polite">
      <template v-if="draw">
        <div class="ssq-meta tabular-nums">
          <span class="ssq-issue">第 {{ draw.code }} 期</span>
          <time :datetime="draw.date">{{ draw.date }}</time>
        </div>
        <div class="ssq-balls" role="group" :aria-label="`红球 ${draw.red.join('、')}，蓝球 ${draw.blue}`">
          <LotteryBall v-for="ball in draw.red" :key="ball" :number="ball" color="red" aria-hidden="true" />
          <LotteryBall class="ssq-blue" :number="draw.blue" color="blue" aria-hidden="true" />
        </div>
        <span v-if="failed" class="ssq-status">更新暂不可用</span>
      </template>
      <p v-else class="ssq-status ssq-empty">{{ failed ? '开奖数据暂不可用' : '正在读取开奖结果…' }}</p>
    </div>
  </article>
</template>

<style scoped>
.ssq-head,
.ssq-head h2,
.ssq-meta {
  display: flex;
  align-items: center;
}

.ssq-head {
  justify-content: space-between;
  gap: 4px;
}

.ssq-head h2 {
  gap: 7px;
  margin: 0;
  color: var(--text-primary);
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.3;
}

.ssq-head h2 svg {
  flex: none;
  color: #fb7185;
}

.ssq-head a {
  display: grid;
  flex: none;
  width: 24px;
  height: 24px;
  place-items: center;
  border-radius: 7px;
  color: var(--text-muted);
}

.ssq-head a:hover,
.ssq-head a:focus-visible {
  color: var(--text-primary);
  background: var(--bg-surface-hover);
}

.ssq-data {
  display: grid;
  flex: 1;
  align-content: start;
  gap: 8px;
}

.ssq-meta {
  flex-wrap: wrap;
  gap: 2px 8px;
  color: var(--text-muted);
  font-size: 11px;
}

.ssq-issue {
  padding: 2px 7px;
  border-radius: 7px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
  white-space: nowrap;
}

.ssq-balls {
  --lottery-ball-size: clamp(17px, 12cqi, 32px);
  display: grid;
  grid-template-columns: repeat(7, var(--lottery-ball-size));
  justify-content: center;
  gap: clamp(2px, 1.5cqi, 7px);
  padding: 7px 0;
  border: 1px solid rgba(148, 163, 184, 0.08);
  border-radius: 10px;
  background: var(--bg-well);
}

.ssq-status {
  color: var(--text-muted);
  font-size: 11px;
}

.ssq-empty {
  margin: 12px 0;
}

@container (max-width: 150px) {
  .ssq-balls {
    --lottery-ball-size: 22px;
    grid-template-columns: repeat(4, var(--lottery-ball-size));
    gap: 4px 5px;
  }

  .ssq-blue {
    grid-area: 1 / 4 / 3;
    align-self: center;
    margin-inline-start: 3px;
  }
}
</style>
