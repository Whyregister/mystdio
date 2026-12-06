<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  Activity,
  ArrowDown,
  ArrowUp,
  ChevronDown,
  Cpu,
  HardDrive,
  MemoryStick,
  Network,
} from 'lucide-vue-next'
import type { AppItem, ServiceStatus, SystemSnapshot } from '../types'
import AfflatusWidget from './AfflatusWidget.vue'
import LatestSsqDraw from './LatestSsqDraw.vue'
import LocalFetchDownload from './LocalFetchDownload.vue'
import SearchBar from './SearchBar.vue'
import TodoWidget from './TodoWidget.vue'

const props = defineProps<{
  apps: AppItem[]
  engineId: string
  snapshot: SystemSnapshot | null
  services: ServiceStatus[]
  backendOnline: boolean
}>()

const emit = defineEmits<{
  (e: 'update:engineId', id: string): void
  (e: 'open-app', app: AppItem): void
  (e: 'go-launchpad'): void
  (e: 'auth-required'): void
}>()

const searchRef = ref<InstanceType<typeof SearchBar> | null>(null)
const logoSrc = ref('/logo.png')

// Live Clock & Date
const nowDate = ref(new Date())
let clockTimer: number | null = null

const timeText = computed(() =>
  nowDate.value.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false }),
)
const dateText = computed(() =>
  nowDate.value.toLocaleDateString('zh-CN', { month: 'long', day: 'numeric', weekday: 'short' }),
)

const onlineSummary = computed(() => {
  const total = props.services.length
  if (total === 0) return ''
  const up = props.services.filter((s) => s.online).length
  return `${up}/${total}`
})

onMounted(() => {
  clockTimer = window.setInterval(() => {
    nowDate.value = new Date()
  }, 15_000)
})

onBeforeUnmount(() => {
  if (clockTimer) clearInterval(clockTimer)
})

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let idx = 0
  let val = bytes
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 100 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
}

function formatSpeed(bps: number): string {
  return `${formatBytes(bps)}/s`
}

function formatUptime(sec: number): string {
  if (!sec) return '--'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  if (d > 0) return `${d}天 ${h}时`
  if (h > 0) return `${h}时 ${m}分`
  return `${m}分钟`
}

function buildSparkline(values: number[], maxHint = 100): string {
  if (!values.length) return ''
  const w = 180
  const h = 42
  const maxVal = Math.max(maxHint, ...values, 1)
  const step = values.length > 1 ? w / (values.length - 1) : w
  return values
    .map((v, i) => {
      const x = (i * step).toFixed(1)
      const y = (h - (Math.max(0, v) / maxVal) * (h - 6) - 3).toFixed(1)
      return `${x},${y}`
    })
    .join(' ')
}

function buildSparklineArea(points: string): string {
  if (!points) return ''
  const parts = points.split(' ')
  const firstX = parts[0]?.split(',')[0] || '0'
  const lastX = parts[parts.length - 1]?.split(',')[0] || '180'
  return `${firstX},42 ${points} ${lastX},42`
}

const cpuPoints = computed(() =>
  buildSparkline((props.snapshot?.history || []).map((p) => p.cpu), 100),
)
const cpuArea = computed(() => buildSparklineArea(cpuPoints.value))
const memPoints = computed(() =>
  buildSparkline((props.snapshot?.history || []).map((p) => p.memory), 100),
)
const memArea = computed(() => buildSparklineArea(memPoints.value))
const netRxPoints = computed(() => {
  const vals = (props.snapshot?.history || []).map((p) => p.netRxBps)
  const peak = Math.max(1024 * 64, ...vals)
  return buildSparkline(vals, peak)
})
const netRxArea = computed(() => buildSparklineArea(netRxPoints.value))
const netTxPoints = computed(() => {
  const vals = (props.snapshot?.history || []).map((p) => p.netTxBps)
  const peak = Math.max(1024 * 64, ...vals)
  return buildSparkline(vals, peak)
})

const cpuTone = computed(() => {
  const v = props.snapshot?.cpuPercent || 0
  if (v >= 85) return '#f43f5e'
  if (v >= 65) return '#f59e0b'
  return '#6366f1'
})

const memTone = computed(() => {
  const v = props.snapshot?.memPercent || 0
  if (v >= 85) return '#f43f5e'
  if (v >= 70) return '#f59e0b'
  return '#22d3ee'
})

function onLogoError() {
  if (logoSrc.value !== '/favicon.svg') {
    logoSrc.value = '/favicon.svg'
  }
}

function focusSearch() {
  searchRef.value?.focusInput()
}

defineExpose({ focusSearch })
</script>

<template>
  <section class="page-dashboard">
    <div class="page-inner">
      <!-- Zone A: Top Utility Header (Brand Logo + Clock + Host Status) -->
      <header class="utility-bar glass-card">
        <div class="util-left">
          <div class="brand-mark">
            <img :src="logoSrc" alt="MyStdio Deck" @error="onLogoError" />
          </div>

          <div class="clock-block">
            <span class="clock-time tabular-nums">{{ timeText }}</span>
            <span class="clock-date">{{ dateText }}</span>
          </div>

          <div class="util-sep" aria-hidden="true" />

          <div class="host-block">
            <div class="host-row">
              <strong class="host-name">{{ snapshot?.hostname || 'MyStdio Deck' }}</strong>
              <span class="status-pill" :class="backendOnline ? 'live' : 'preview'">
                <span class="pulse-dot" />
                {{ backendOnline ? '实时监控' : '本地预览' }}
              </span>
            </div>
            <p class="host-sub">
              {{ snapshot?.platform || 'Server Deck' }}
              <span v-if="snapshot?.uptime">· 运行 {{ formatUptime(snapshot.uptime) }}</span>
            </p>
          </div>
        </div>

        <div class="util-right">
          <span v-if="onlineSummary" class="svc-summary tabular-nums">
            <Activity :size="13" class="ico-emerald" />
            <span>在线服务 {{ onlineSummary }}</span>
          </span>
          <LocalFetchDownload />
          <button type="button" class="flip-chip" @click="emit('go-launchpad')">
            <span>网页图标</span>
            <ChevronDown :size="15" />
          </button>
        </div>
      </header>

      <!-- Zone B: Elevated Hero Search Area -->
      <div class="search-hero">
        <SearchBar
          ref="searchRef"
          :apps="apps"
          :engine-id="engineId"
          @update:engine-id="emit('update:engineId', $event)"
          @open-app="emit('open-app', $event)"
        />
      </div>

      <!-- Zone C: Wide 4-Col Telemetry + 5:7 Lower Bento -->
      <div class="bento-stack">
        <!-- Row 1: 4 Equal Telemetry Cards -->
        <div class="telemetry-row">
          <!-- CPU -->
          <article class="glass-card stat-card">
            <div class="card-head">
              <div class="card-title">
                <Cpu :size="15" class="ico-indigo" />
                <span>CPU</span>
              </div>
              <span class="card-badge tabular-nums">{{ snapshot?.cpuCores || 0 }} 核</span>
            </div>
            <div class="stat-figure-row">
              <span class="big-num tabular-nums" :style="{ color: cpuTone }">
                {{ (snapshot?.cpuPercent ?? 0).toFixed(1) }}<small>%</small>
              </span>
              <span class="stat-sub tabular-nums">
                负载 {{ snapshot?.load1 ?? 0 }} / {{ snapshot?.load5 ?? 0 }}
              </span>
            </div>
            <div class="sparkline-wrap">
              <svg viewBox="0 0 180 42" preserveAspectRatio="none" class="sparkline" aria-hidden="true">
                <defs>
                  <linearGradient id="cpuAreaGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" :stop-color="cpuTone" stop-opacity="0.34" />
                    <stop offset="100%" :stop-color="cpuTone" stop-opacity="0" />
                  </linearGradient>
                </defs>
                <polygon v-if="cpuArea" :points="cpuArea" fill="url(#cpuAreaGrad)" />
                <polyline v-if="cpuPoints" :points="cpuPoints" fill="none" :stroke="cpuTone" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </div>
          </article>

          <!-- Memory -->
          <article class="glass-card stat-card">
            <div class="card-head">
              <div class="card-title">
                <MemoryStick :size="15" class="ico-cyan" />
                <span>内存</span>
              </div>
              <span class="card-badge tabular-nums">
                {{ formatBytes(snapshot?.memUsed || 0) }} / {{ formatBytes(snapshot?.memTotal || 0) }}
              </span>
            </div>
            <div class="stat-figure-row">
              <span class="big-num tabular-nums" :style="{ color: memTone }">
                {{ (snapshot?.memPercent ?? 0).toFixed(1) }}<small>%</small>
              </span>
              <span class="stat-sub tabular-nums">
                可用 {{ formatBytes(Math.max(0, (snapshot?.memTotal || 0) - (snapshot?.memUsed || 0))) }}
              </span>
            </div>
            <div class="sparkline-wrap">
              <svg viewBox="0 0 180 42" preserveAspectRatio="none" class="sparkline" aria-hidden="true">
                <defs>
                  <linearGradient id="memAreaGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" :stop-color="memTone" stop-opacity="0.32" />
                    <stop offset="100%" :stop-color="memTone" stop-opacity="0" />
                  </linearGradient>
                </defs>
                <polygon v-if="memArea" :points="memArea" fill="url(#memAreaGrad)" />
                <polyline v-if="memPoints" :points="memPoints" fill="none" :stroke="memTone" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </div>
          </article>

          <!-- Network -->
          <article class="glass-card stat-card">
            <div class="card-head">
              <div class="card-title">
                <Network :size="15" class="ico-emerald" />
                <span>实时网络</span>
              </div>
              <span class="card-badge tabular-nums">
                收 {{ formatBytes(snapshot?.netBytesRecv || 0) }}
              </span>
            </div>
            <div class="net-inline-row">
              <div class="net-pair down tabular-nums">
                <ArrowDown :size="13" />
                <strong>{{ formatSpeed(snapshot?.netRxBps || 0) }}</strong>
              </div>
              <div class="net-pair up tabular-nums">
                <ArrowUp :size="13" />
                <strong>{{ formatSpeed(snapshot?.netTxBps || 0) }}</strong>
              </div>
            </div>
            <div class="sparkline-wrap">
              <svg viewBox="0 0 180 42" preserveAspectRatio="none" class="sparkline" aria-hidden="true">
                <defs>
                  <linearGradient id="netRxGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stop-color="#10b981" stop-opacity="0.3" />
                    <stop offset="100%" stop-color="#10b981" stop-opacity="0" />
                  </linearGradient>
                </defs>
                <polygon v-if="netRxArea" :points="netRxArea" fill="url(#netRxGrad)" />
                <polyline v-if="netRxPoints" :points="netRxPoints" fill="none" stroke="#10b981" stroke-width="2" stroke-linecap="round" />
                <polyline v-if="netTxPoints" :points="netTxPoints" fill="none" stroke="#38bdf8" stroke-width="1.7" stroke-dasharray="3 2" stroke-linecap="round" />
              </svg>
            </div>
          </article>

          <LatestSsqDraw class="glass-card stat-card" />
        </div>

        <div class="lower-row">
          <AfflatusWidget :backend-online="backendOnline" @auth-required="emit('auth-required')" />
          <TodoWidget :backend-online="backendOnline" @auth-required="emit('auth-required')" />
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.page-dashboard {
  width: 100%;
  height: 100dvh;
  padding: 20px 52px 24px 92px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.page-inner {
  width: 100%;
  max-width: 1480px;
  height: 100%;
  margin: 0 auto;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: auto auto 1fr;
  gap: 20px;
  min-height: 0;
}

/* Zone A: Top Utility Bar */
.utility-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 18px;
  border-radius: 18px;
  min-inline-size: 0;
}

.util-left {
  display: flex;
  align-items: center;
  gap: 14px;
  flex: 1;
  min-inline-size: 0;
}

.brand-mark {
  width: 42px;
  height: 42px;
  border-radius: 12px;
  overflow: hidden;
  border: 1px solid rgba(129, 140, 248, 0.35);
  box-shadow: 0 6px 18px rgba(99, 102, 241, 0.25);
  flex-shrink: 0;
  background: #0b1222;
}

.brand-mark img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.clock-block {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-shrink: 0;
}

.clock-time {
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.03em;
  line-height: 1;
}

.clock-date {
  font-size: 12.5px;
  color: var(--text-secondary);
}

.util-sep {
  width: 1px;
  height: 26px;
  background: rgba(148, 163, 184, 0.18);
  flex-shrink: 0;
}

.host-block {
  flex: 1;
  min-inline-size: 0;
}

.host-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-inline-size: 0;
}

.host-name {
  font-size: 14px;
  font-weight: 600;
  min-inline-size: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.host-sub {
  font-size: 11.5px;
  color: var(--text-muted);
  margin-top: 2px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  flex-shrink: 0;
}

.status-pill.live {
  background: rgba(16, 185, 129, 0.16);
  color: #6ee7b7;
  border: 1px solid rgba(16, 185, 129, 0.3);
}

.status-pill.preview {
  background: rgba(245, 158, 11, 0.16);
  color: #fcd34d;
  border: 1px solid rgba(245, 158, 11, 0.3);
}

.pulse-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: currentColor;
}

.util-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.svc-summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: 10px;
  font-size: 12px;
  color: var(--text-secondary);
  background: rgba(8, 13, 24, 0.6);
  border: 1px solid rgba(148, 163, 184, 0.14);
}

.flip-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 7px 14px;
  border-radius: 11px;
  font-size: 12.5px;
  font-weight: 500;
  color: #e0e7ff;
  background: rgba(99, 102, 241, 0.22);
  border: 1px solid rgba(129, 140, 248, 0.42);
}

.flip-chip:hover {
  background: rgba(99, 102, 241, 0.34);
}

/* Zone B: Elevated Search Hero */
.search-hero {
  padding: 8px 0 10px;
  min-inline-size: 0;
}

/* Zone C: Wide Bento Stack */
.bento-stack {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: auto 1fr;
  gap: 16px;
  min-height: 0;
  min-inline-size: 0;
}

.telemetry-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  min-inline-size: 0;
}

.stat-card {
  container-type: inline-size;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-inline-size: 0;
}

.lower-row {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 16px;
  min-height: 0;
  min-inline-size: 0;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.card-title {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--text-primary);
}

.card-badge {
  font-size: 11px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
  padding: 2px 8px;
  border-radius: 7px;
  white-space: nowrap;
}

.ico-indigo { color: #818cf8; }
.ico-cyan { color: #22d3ee; }
.ico-emerald { color: #34d399; }
.ico-amber { color: #fbbf24; }
.ico-rose { color: #fb7185; }

.stat-figure-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.big-num {
  font-size: clamp(22px, 11cqi, 30px);
  font-weight: 700;
  letter-spacing: -0.03em;
  line-height: 1.05;
}

.big-num small {
  font-size: 14px;
  font-weight: 600;
  margin-left: 2px;
  opacity: 0.8;
}

.stat-sub {
  font-size: 11.5px;
  color: var(--text-muted);
  white-space: nowrap;
}

.net-inline-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 31px;
}

.net-pair {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 14px;
}

.net-pair.down { color: #34d399; }
.net-pair.up { color: #38bdf8; }

.sparkline-wrap {
  height: 44px;
  border-radius: 10px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.08);
  padding: 2px 4px;
  margin-top: auto;
}

.sparkline {
  width: 100%;
  height: 100%;
  display: block;
}

/* Translate Workbench */
.trans-controls {
  display: flex;
  align-items: center;
  gap: 6px;
}

.lang-select {
  height: 30px;
  padding: 0 9px;
  border-radius: 9px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.26);
  color: var(--text-primary);
  font-size: 12px;
}

.swap-btn {
  width: 30px;
  height: 30px;
  border-radius: 9px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
}

.swap-btn:hover {
  background: rgba(99, 102, 241, 0.26);
  color: var(--text-primary);
}

.trans-body {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
  flex: 1;
  min-height: 0;
}

.trans-pane {
  display: flex;
  flex-direction: column;
  border-radius: 14px;
  background: var(--bg-well);
  border: 1px solid rgba(148, 163, 184, 0.14);
  padding: 12px 14px;
  min-height: 168px;
}

.trans-pane.output {
  background: rgba(12, 19, 34, 0.62);
}

.trans-pane:has(.trans-textarea:focus-visible) {
  border-color: var(--focus-ring);
}

.trans-textarea {
  flex: 1;
  width: 100%;
  min-height: 100px;
  resize: vertical;
  border: none;
  background: transparent;
  font-size: 14px;
  line-height: 1.6;
  color: var(--text-primary);
}

.trans-textarea:focus-visible {
  outline: none;
}

.trans-textarea::placeholder {
  color: var(--text-muted);
}

.trans-output {
  flex: 1;
  overflow-y: auto;
  font-size: 14px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.trans-placeholder {
  color: var(--text-muted);
  font-size: 13px;
}

.trans-err {
  color: #fda4af;
  font-size: 13px;
}

.pane-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px solid rgba(148, 163, 184, 0.1);
}

.char-count,
.provider-tag {
  font-size: 11.5px;
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pane-btns {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.ghost-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 5px 9px;
  border-radius: 8px;
  font-size: 11.5px;
  text-decoration: none;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
}

.ghost-btn:hover {
  background: rgba(148, 163, 184, 0.2);
  color: var(--text-primary);
}

.translate-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 14px;
  border-radius: 9px;
  font-size: 12.5px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #f43f5e, #e11d48);
  box-shadow: 0 4px 12px rgba(244, 63, 94, 0.32);
}

.translate-btn:hover:not(:disabled) {
  filter: brightness(1.08);
}

.translate-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

@media (max-width: 1120px) {
  .telemetry-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .translate-card {
    grid-column: span 12;
  }
  .page-dashboard {
    overflow-y: auto;
  }
  .page-inner {
    height: auto;
  }
}

@media (max-width: 768px) {
  .page-dashboard {
    height: auto;
    min-height: 100dvh;
    padding: 14px 14px calc(92px + env(safe-area-inset-bottom, 0px));
    overflow: visible;
  }

  .page-inner {
    height: auto;
    gap: 14px;
  }

  .utility-bar {
    padding: 10px 12px;
  }

  .util-left {
    gap: 10px;
  }

  .brand-mark {
    width: 36px;
    height: 36px;
    border-radius: 10px;
  }

  .util-sep,
  .host-sub,
  .svc-summary,
  .flip-chip {
    display: none;
  }

  .clock-time {
    font-size: 21px;
  }

  .clock-date {
    display: none;
  }

  .search-hero {
    padding: 2px 0 4px;
  }

  .telemetry-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }

  .stat-card {
    padding: 12px 13px;
  }

  .stat-sub {
    display: none;
  }

  .net-inline-row {
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
  }

  .net-pair {
    font-size: 12.5px;
  }

  .trans-body {
    grid-template-columns: 1fr;
  }

  .trans-pane {
    min-height: 126px;
  }
}
</style>
