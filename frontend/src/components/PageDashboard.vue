<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  Activity,
  ArrowDown,
  ArrowRightLeft,
  ArrowUp,
  Check,
  ChevronDown,
  Copy,
  Cpu,
  ExternalLink,
  HardDrive,
  Languages,
  Loader2,
  MemoryStick,
  Network,
  RefreshCw,
  Server,
  Trash2,
} from 'lucide-vue-next'
import type { AppItem, ServiceStatus, SystemSnapshot, TranslateResult } from '../types'
import { translateText } from '../api/client'
import SearchBar from './SearchBar.vue'

const props = defineProps<{
  apps: AppItem[]
  engineId: string
  snapshot: SystemSnapshot | null
  services: ServiceStatus[]
  backendOnline: boolean
  refreshingServices: boolean
}>()

const emit = defineEmits<{
  (e: 'update:engineId', id: string): void
  (e: 'open-app', app: AppItem): void
  (e: 'go-launchpad'): void
  (e: 'refresh-services'): void
}>()

const searchRef = ref<InstanceType<typeof SearchBar> | null>(null)

// Youdao Translate Widget State
const transFrom = ref('auto')
const transTo = ref('auto')
const transInput = ref('')
const transResult = ref<TranslateResult | null>(null)
const transError = ref('')
const transLoading = ref(false)
const copied = ref(false)

async function runTranslate() {
  const text = transInput.value.trim()
  if (!text) return
  transLoading.value = true
  transError.value = ''
  try {
    transResult.value = await translateText(text, transFrom.value, transTo.value)
  } catch (err) {
    transError.value = err instanceof Error ? err.message : '翻译请求失败'
  } finally {
    transLoading.value = false
  }
}

function swapLangs() {
  if (transFrom.value === 'auto' && transTo.value === 'auto') {
    transFrom.value = 'zh'
    transTo.value = 'en'
  } else {
    const tmp = transFrom.value
    transFrom.value = transTo.value
    transTo.value = tmp
  }
  if (transResult.value?.translatedText) {
    transInput.value = transResult.value.translatedText
    runTranslate()
  }
}

function clearTranslate() {
  transInput.value = ''
  transResult.value = null
  transError.value = ''
}

async function copyTranslation() {
  if (!transResult.value?.translatedText) return
  try {
    await navigator.clipboard.writeText(transResult.value.translatedText)
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    // ignore
  }
}

// Formatting & chart helpers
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
  if (d > 0) return `${d}天 ${h}时 ${m}分`
  if (h > 0) return `${h}时 ${m}分`
  return `${m}分钟`
}

const ringCircumference = 2 * Math.PI * 34

function ringOffset(pct: number): number {
  const clamped = Math.max(0, Math.min(100, pct || 0))
  return ringCircumference * (1 - clamped / 100)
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

const shortProvider = computed(() => {
  const p = transResult.value?.provider || ''
  if (!p) return '默认：网易有道翻译'
  if (p.includes('有道')) return '网易有道翻译'
  if (p.includes('MyMemory')) return '备用翻译 · MyMemory'
  return p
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

function focusSearch() {
  searchRef.value?.focusInput()
}

defineExpose({ focusSearch })
</script>

<template>
  <section class="page-dashboard">
    <div class="page-inner">
      <!-- Top Host Status Bar -->
      <header class="host-bar">
        <div class="host-left">
          <div class="brand-badge">
            <Server :size="16" />
          </div>
          <div class="host-meta">
            <div class="host-title-row">
              <h1>{{ snapshot?.hostname || 'Server Deck' }}</h1>
              <span class="status-pill" :class="backendOnline ? 'live' : 'preview'">
                <span class="pulse-dot" />
                {{ backendOnline ? '实时监控' : '本地预览模式' }}
              </span>
            </div>
            <p class="host-sub">
              {{ snapshot?.platform || 'Linux Server' }}
              <span v-if="snapshot?.arch">· {{ snapshot.arch }}</span>
              <span v-if="snapshot?.uptime">· 已运行 {{ formatUptime(snapshot.uptime) }}</span>
            </p>
          </div>
        </div>

        <button class="flip-chip" @click="emit('go-launchpad')">
          <span>前往第二页 · 网页图标</span>
          <ChevronDown :size="15" />
        </button>
      </header>

      <!-- Centered Search Bar on Page 1 -->
      <div class="search-row">
        <SearchBar
          ref="searchRef"
          :apps="apps"
          :engine-id="engineId"
          @update:engine-id="emit('update:engineId', $event)"
          @open-app="emit('open-app', $event)"
        />
      </div>

      <!-- Homarr-style Bento Grid -->
      <div class="bento-grid">
        <!-- CPU Card -->
        <article class="glass-card metric-card">
          <div class="card-head">
            <div class="card-title">
              <Cpu :size="16" class="ico-indigo" />
              <span>CPU 处理器</span>
            </div>
            <span class="card-badge tabular-nums">{{ snapshot?.cpuCores || 0 }} 核</span>
          </div>

          <div class="gauge-row">
            <div class="ring-box">
              <svg viewBox="0 0 84 84" class="ring-svg">
                <circle cx="42" cy="42" r="34" class="ring-track" />
                <circle
                  cx="42"
                  cy="42"
                  r="34"
                  class="ring-fill"
                  :stroke="cpuTone"
                  :stroke-dasharray="ringCircumference"
                  :stroke-dashoffset="ringOffset(snapshot?.cpuPercent || 0)"
                />
              </svg>
              <span class="ring-value tabular-nums">{{ (snapshot?.cpuPercent ?? 0).toFixed(1) }}%</span>
            </div>

            <div class="metric-details">
              <div class="detail-line">
                <span>负载 (1/5/15m)</span>
                <strong class="tabular-nums">
                  {{ snapshot?.load1 ?? 0 }} / {{ snapshot?.load5 ?? 0 }} / {{ snapshot?.load15 ?? 0 }}
                </strong>
              </div>
              <div class="sparkline-wrap">
                <svg viewBox="0 0 180 42" preserveAspectRatio="none" class="sparkline" aria-hidden="true">
                  <defs>
                    <linearGradient id="cpuAreaGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" :stop-color="cpuTone" stop-opacity="0.32" />
                      <stop offset="100%" :stop-color="cpuTone" stop-opacity="0" />
                    </linearGradient>
                  </defs>
                  <polygon v-if="cpuArea" :points="cpuArea" fill="url(#cpuAreaGrad)" />
                  <polyline
                    v-if="cpuPoints"
                    :points="cpuPoints"
                    fill="none"
                    :stroke="cpuTone"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </div>
            </div>
          </div>
        </article>

        <!-- Memory Card -->
        <article class="glass-card metric-card">
          <div class="card-head">
            <div class="card-title">
              <MemoryStick :size="16" class="ico-cyan" />
              <span>内存使用</span>
            </div>
            <span class="card-badge tabular-nums">
              {{ formatBytes(snapshot?.memUsed || 0) }} / {{ formatBytes(snapshot?.memTotal || 0) }}
            </span>
          </div>

          <div class="gauge-row">
            <div class="ring-box">
              <svg viewBox="0 0 84 84" class="ring-svg">
                <circle cx="42" cy="42" r="34" class="ring-track" />
                <circle
                  cx="42"
                  cy="42"
                  r="34"
                  class="ring-fill"
                  :stroke="memTone"
                  :stroke-dasharray="ringCircumference"
                  :stroke-dashoffset="ringOffset(snapshot?.memPercent || 0)"
                />
              </svg>
              <span class="ring-value tabular-nums">{{ (snapshot?.memPercent ?? 0).toFixed(1) }}%</span>
            </div>

            <div class="metric-details">
              <div class="detail-line">
                <span>可用内存</span>
                <strong class="tabular-nums">
                  {{ formatBytes(Math.max(0, (snapshot?.memTotal || 0) - (snapshot?.memUsed || 0))) }}
                </strong>
              </div>
              <div class="sparkline-wrap">
                <svg viewBox="0 0 180 42" preserveAspectRatio="none" class="sparkline" aria-hidden="true">
                  <defs>
                    <linearGradient id="memAreaGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" :stop-color="memTone" stop-opacity="0.3" />
                      <stop offset="100%" :stop-color="memTone" stop-opacity="0" />
                    </linearGradient>
                  </defs>
                  <polygon v-if="memArea" :points="memArea" fill="url(#memAreaGrad)" />
                  <polyline
                    v-if="memPoints"
                    :points="memPoints"
                    fill="none"
                    :stroke="memTone"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </div>
            </div>
          </div>
        </article>

        <!-- Network Card -->
        <article class="glass-card metric-card">
          <div class="card-head">
            <div class="card-title">
              <Network :size="16" class="ico-emerald" />
              <span>实时网络</span>
            </div>
            <span class="card-badge">吞吐监控</span>
          </div>

          <div class="net-grid">
            <div class="net-stat">
              <div class="net-label down">
                <ArrowDown :size="13" /> 下行
              </div>
              <div class="net-val tabular-nums">{{ formatSpeed(snapshot?.netRxBps || 0) }}</div>
              <div class="net-total tabular-nums">累计 {{ formatBytes(snapshot?.netBytesRecv || 0) }}</div>
            </div>
            <div class="net-stat">
              <div class="net-label up">
                <ArrowUp :size="13" /> 上行
              </div>
              <div class="net-val tabular-nums">{{ formatSpeed(snapshot?.netTxBps || 0) }}</div>
              <div class="net-total tabular-nums">累计 {{ formatBytes(snapshot?.netBytesSent || 0) }}</div>
            </div>
          </div>

          <div class="sparkline-wrap net-spark">
            <svg viewBox="0 0 180 42" preserveAspectRatio="none" class="sparkline" aria-hidden="true">
              <defs>
                <linearGradient id="netRxGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#10b981" stop-opacity="0.28" />
                  <stop offset="100%" stop-color="#10b981" stop-opacity="0" />
                </linearGradient>
              </defs>
              <polygon v-if="netRxArea" :points="netRxArea" fill="url(#netRxGrad)" />
              <polyline
                v-if="netRxPoints"
                :points="netRxPoints"
                fill="none"
                stroke="#10b981"
                stroke-width="2"
                stroke-linecap="round"
              />
              <polyline
                v-if="netTxPoints"
                :points="netTxPoints"
                fill="none"
                stroke="#38bdf8"
                stroke-width="1.8"
                stroke-dasharray="3 2"
                stroke-linecap="round"
              />
            </svg>
          </div>
        </article>

        <!-- Disk Storage Card -->
        <article class="glass-card disk-card">
          <div class="card-head">
            <div class="card-title">
              <HardDrive :size="16" class="ico-amber" />
              <span>磁盘存储</span>
            </div>
            <span class="card-badge tabular-nums">
              {{ formatBytes(snapshot?.diskUsed || 0) }} / {{ formatBytes(snapshot?.diskTotal || 0) }}
            </span>
          </div>

          <div class="disk-list" data-scrollable="true">
            <div
              v-for="d in (snapshot?.disks || []).slice(0, 3)"
              :key="d.mount"
              class="disk-row"
            >
              <div class="disk-meta">
                <span class="disk-mount">{{ d.mount }}</span>
                <span class="disk-fs">{{ d.fstype }}</span>
                <span class="disk-pct tabular-nums">
                  {{ formatBytes(d.used) }} / {{ formatBytes(d.total) }} ({{ d.usedPercent.toFixed(1) }}%)
                </span>
              </div>
              <div class="bar-track">
                <div
                  class="bar-fill"
                  :style="{
                    width: `${Math.min(100, d.usedPercent)}%`,
                    background: d.usedPercent > 85 ? '#f43f5e' : d.usedPercent > 70 ? '#f59e0b' : 'linear-gradient(90deg, #6366f1, #22d3ee)',
                  }"
                />
              </div>
            </div>
          </div>

          <!-- Monitored Services Strip -->
          <div class="service-section">
            <div class="service-head">
              <span class="service-label">
                <Activity :size="13" /> 服务在线状态
              </span>
              <button
                class="mini-refresh"
                :class="{ spinning: refreshingServices }"
                title="刷新服务状态"
                @click="emit('refresh-services')"
              >
                <RefreshCw :size="13" />
              </button>
            </div>
            <div v-if="services.length === 0" class="service-empty">
              在第二页编辑应用并勾选“加入状态监测”即可显示
            </div>
            <div v-else class="service-chips">
              <a
                v-for="svc in services"
                :key="svc.appId"
                :href="svc.url"
                target="_blank"
                rel="noopener noreferrer"
                class="svc-chip"
                :class="svc.online ? 'ok' : 'down'"
              >
                <span class="svc-dot" />
                <span class="svc-name">{{ svc.title }}</span>
                <span class="svc-ms tabular-nums">{{ svc.online ? `${svc.latencyMs}ms` : '离线' }}</span>
              </a>
            </div>
          </div>
        </article>

        <!-- Dedicated Youdao Translate Widget -->
        <article class="glass-card translate-card">
          <div class="card-head">
            <div class="card-title">
              <Languages :size="16" class="ico-rose" />
              <span>网易有道快捷翻译</span>
            </div>
            <div class="trans-controls">
              <select v-model="transFrom" class="lang-select" aria-label="源语言">
                <option value="auto">自动检测</option>
                <option value="en">英文</option>
                <option value="zh">中文</option>
                <option value="ja">日文</option>
              </select>
              <button class="swap-btn" title="互换语言" @click="swapLangs">
                <ArrowRightLeft :size="13" />
              </button>
              <select v-model="transTo" class="lang-select" aria-label="目标语言">
                <option value="auto">自动目标</option>
                <option value="zh">中文</option>
                <option value="en">英文</option>
                <option value="ja">日文</option>
              </select>
            </div>
          </div>

          <div class="trans-body">
            <div class="trans-pane">
              <textarea
                v-model="transInput"
                class="trans-textarea"
                data-scrollable="true"
                placeholder="输入要翻译的中文、英文或日文… (Ctrl + Enter 立即翻译)"
                @keydown.ctrl.enter.prevent="runTranslate"
                @keydown.meta.enter.prevent="runTranslate"
              />
              <div class="pane-footer">
                <span class="char-count tabular-nums">{{ transInput.length }} 字</span>
                <div class="pane-btns">
                  <button
                    v-if="transInput"
                    class="ghost-btn"
                    title="清空"
                    @click="clearTranslate"
                  >
                    <Trash2 :size="13" />
                  </button>
                  <button
                    class="translate-btn"
                    :disabled="transLoading || !transInput.trim()"
                    @click="runTranslate"
                  >
                    <Loader2 v-if="transLoading" :size="14" class="spin" />
                    <span>{{ transLoading ? '翻译中…' : '翻译' }}</span>
                  </button>
                </div>
              </div>
            </div>

            <div class="trans-pane output">
              <div class="trans-output" data-scrollable="true">
                <span v-if="transError" class="trans-err">{{ transError }}</span>
                <span v-else-if="transResult?.translatedText" class="trans-text">
                  {{ transResult.translatedText }}
                </span>
                <span v-else class="trans-placeholder">
                  译文将显示在这里，默认对接网易有道免费翻译接口
                </span>
              </div>
              <div class="pane-footer">
                <span class="provider-tag" :title="transResult?.provider || '默认：网易有道免费翻译'">
                  {{ shortProvider }}
                </span>
                <div class="pane-btns">
                  <button
                    v-if="transResult?.translatedText"
                    class="ghost-btn"
                    @click="copyTranslation"
                  >
                    <Check v-if="copied" :size="13" class="ico-emerald" />
                    <Copy v-else :size="13" />
                    <span>{{ copied ? '已复制' : '复制' }}</span>
                  </button>
                  <a
                    href="https://fanyi.youdao.com/"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="ghost-btn"
                  >
                    <span>有道网页</span>
                    <ExternalLink :size="12" />
                  </a>
                </div>
              </div>
            </div>
          </div>
        </article>
      </div>
    </div>
  </section>
</template>

<style scoped>
.page-dashboard {
  width: 100%;
  height: 100vh;
  padding: 20px 64px 20px 96px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  overflow: hidden;
}

.page-inner {
  width: 100%;
  max-width: 1220px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 18px;
  max-height: calc(100vh - 32px);
}

.host-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.host-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand-badge {
  width: 38px;
  height: 38px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg, rgba(99, 102, 241, 0.3), rgba(34, 211, 238, 0.2));
  border: 1px solid rgba(129, 140, 248, 0.35);
  color: #c7d2fe;
}

.host-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.host-title-row h1 {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.host-sub {
  font-size: 12px;
  color: var(--text-muted);
  margin-top: 2px;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 9px;
  border-radius: 999px;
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

.flip-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-secondary);
  background: rgba(30, 41, 64, 0.65);
  border: 1px solid rgba(148, 163, 184, 0.18);
  transition: all 0.2s ease;
}

.flip-chip:hover {
  color: var(--text-primary);
  border-color: rgba(129, 140, 248, 0.48);
  transform: translateY(1px);
}

.search-row {
  padding: 2px 0 4px;
}

.bento-grid {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 14px;
}

.metric-card {
  grid-column: span 4;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.disk-card {
  grid-column: span 5;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.translate-card {
  grid-column: span 7;
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.card-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.card-badge {
  font-size: 11px;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
  padding: 3px 8px;
  border-radius: 8px;
}

.ico-indigo { color: #818cf8; }
.ico-cyan { color: #22d3ee; }
.ico-emerald { color: #34d399; }
.ico-amber { color: #fbbf24; }
.ico-rose { color: #fb7185; }

.gauge-row {
  display: flex;
  align-items: center;
  gap: 16px;
}

.ring-box {
  position: relative;
  width: 82px;
  height: 82px;
  flex-shrink: 0;
}

.ring-svg {
  width: 100%;
  height: 100%;
  transform: rotate(-90deg);
}

.ring-track {
  fill: none;
  stroke: rgba(148, 163, 184, 0.14);
  stroke-width: 7;
}

.ring-fill {
  fill: none;
  stroke-width: 7;
  stroke-linecap: round;
  filter: drop-shadow(0 0 6px rgba(99, 102, 241, 0.35));
  transition: stroke-dashoffset 0.55s ease, stroke 0.3s ease;
}

.ring-value {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 15px;
  font-weight: 700;
}

.metric-details {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.detail-line {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 11px;
  color: var(--text-muted);
}

.detail-line strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.sparkline-wrap {
  height: 42px;
  border-radius: 10px;
  background: rgba(8, 13, 24, 0.52);
  border: 1px solid rgba(148, 163, 184, 0.08);
  padding: 2px 4px;
}

.sparkline {
  width: 100%;
  height: 100%;
  display: block;
}

.net-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.net-stat {
  padding: 8px 10px;
  border-radius: 11px;
  background: rgba(8, 13, 24, 0.45);
  border: 1px solid rgba(148, 163, 184, 0.08);
}

.net-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  font-weight: 600;
}

.net-label.down { color: #34d399; }
.net-label.up { color: #38bdf8; }

.net-val {
  font-size: 15px;
  font-weight: 700;
  margin-top: 3px;
}

.net-total {
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

.net-spark {
  height: 36px;
}

.disk-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.disk-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.disk-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.disk-mount {
  font-weight: 600;
  color: var(--text-primary);
}

.disk-fs {
  font-size: 10px;
  padding: 1px 6px;
  border-radius: 6px;
  background: rgba(148, 163, 184, 0.12);
  color: var(--text-muted);
}

.disk-pct {
  margin-left: auto;
  color: var(--text-secondary);
  font-size: 11px;
}

.bar-track {
  height: 7px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.12);
  overflow: hidden;
}

.bar-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.5s ease;
}

.service-section {
  margin-top: auto;
  padding-top: 10px;
  border-top: 1px solid rgba(148, 163, 184, 0.12);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.service-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.service-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}

.mini-refresh {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-muted);
}

.mini-refresh:hover {
  background: rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
}

@media (prefers-reduced-motion: no-preference) {
  .spinning :deep(svg),
  .spin {
    animation: spin 1s linear infinite;
  }
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.service-empty {
  font-size: 12px;
  color: var(--text-muted);
}

.service-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
}

.svc-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-radius: 9px;
  text-decoration: none;
  font-size: 12px;
  background: rgba(8, 13, 24, 0.55);
  border: 1px solid rgba(148, 163, 184, 0.14);
  color: var(--text-primary);
  transition: border-color 0.15s ease;
}

.svc-chip:hover {
  border-color: rgba(129, 140, 248, 0.5);
}

.svc-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
}

.svc-chip.ok .svc-dot {
  background: #10b981;
  box-shadow: 0 0 8px rgba(16, 185, 129, 0.7);
}

.svc-chip.down .svc-dot {
  background: #f43f5e;
  box-shadow: 0 0 8px rgba(244, 63, 94, 0.7);
}

.svc-ms {
  font-size: 11px;
  color: var(--text-muted);
}

/* Translate Widget */
.trans-controls {
  display: flex;
  align-items: center;
  gap: 6px;
}

.lang-select {
  height: 28px;
  padding: 0 8px;
  border-radius: 8px;
  background: rgba(8, 13, 24, 0.85);
  border: 1px solid rgba(148, 163, 184, 0.28);
  color: var(--text-primary);
  font-size: 12px;
}

.swap-btn {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
}

.swap-btn:hover {
  background: rgba(99, 102, 241, 0.25);
  color: var(--text-primary);
}

.trans-body {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  flex: 1;
}

.trans-pane {
  display: flex;
  flex-direction: column;
  border-radius: 12px;
  background: rgba(8, 13, 24, 0.58);
  border: 1px solid rgba(148, 163, 184, 0.12);
  padding: 10px 12px;
  min-height: 156px;
}

.trans-pane.output {
  background: rgba(15, 23, 42, 0.55);
}

.trans-textarea {
  flex: 1;
  width: 100%;
  min-height: 92px;
  max-height: 180px;
  resize: vertical;
  border: none;
  background: transparent;
  font-size: 13.5px;
  line-height: 1.55;
  color: var(--text-primary);
}

.trans-textarea:focus-visible {
  outline: none;
}

.trans-pane:has(.trans-textarea:focus-visible) {
  border-color: var(--focus-ring);
}

.trans-textarea::placeholder {
  color: var(--text-muted);
}

.trans-output {
  flex: 1;
  overflow-y: auto;
  font-size: 13.5px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
}

.trans-placeholder {
  color: var(--text-muted);
  font-size: 12.5px;
}

.trans-err {
  color: #fda4af;
  font-size: 12.5px;
}

.pane-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px solid rgba(148, 163, 184, 0.1);
}

.char-count,
.provider-tag {
  font-size: 11px;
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
  padding: 4px 8px;
  border-radius: 7px;
  font-size: 11px;
  text-decoration: none;
  color: var(--text-secondary);
  background: rgba(148, 163, 184, 0.1);
  transition: all 0.15s ease;
}

.ghost-btn:hover {
  background: rgba(148, 163, 184, 0.2);
  color: var(--text-primary);
}

.translate-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 12px;
  border-radius: 8px;
  font-size: 12px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #f43f5e, #e11d48);
  box-shadow: 0 4px 12px rgba(244, 63, 94, 0.32);
  transition: all 0.15s ease;
}

.translate-btn:hover:not(:disabled) {
  filter: brightness(1.08);
}

.translate-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

@media (max-width: 1100px) {
  .metric-card { grid-column: span 6; }
  .disk-card, .translate-card { grid-column: span 12; }
}

@media (max-width: 768px) {
  .page-dashboard {
    padding: 16px 16px 16px 70px;
    overflow-y: auto;
  }
  .metric-card { grid-column: span 12; }
  .trans-body { grid-template-columns: 1fr; }
}
</style>
