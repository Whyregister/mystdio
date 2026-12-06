<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { Copy, KeyRound, Lock, Plus } from 'lucide-vue-next'
import { ApiError } from '../api/client'
import { jsonCall, repoURL, type AuthState, type Device, type IndexStatus, type NewDevice, type OAuthConnection, type Policy, type SettingsStatus } from '../api/synmensis'

const props = defineProps<{ device: AuthState['device'] }>()
const emit = defineEmits<{ logout: [] }>()
const directories = ['wiki', 'prompt', 'project', 'role', 'afflatus', 'inbox', 'advice', 'daily']
const status = ref<SettingsStatus | null>(null)
const policy = ref<Policy | null>(null)
const devices = ref<Device[]>([])
const oauthConnections = ref<OAuthConnection[]>([])
const index = ref<IndexStatus | null>(null)
const password = ref('')
const message = ref('')
const busy = ref(false)
const now = ref(Date.now())
const activeConnections = computed(() => oauthConnections.value.filter((item) => !item.revokedAt && item.refreshExpiresAt * 1000 > now.value))
const remaining = computed(() => Math.max(0, (status.value?.expiresAt ?? 0) - Math.floor(now.value / 1000)))
const remainingLabel = computed(() => `${Math.floor(remaining.value / 60)} 分 ${remaining.value % 60} 秒`)
const dialog = ref<HTMLDialogElement | null>(null)
const deviceName = ref('')
const newDevice = ref<NewDevice | null>(null)
const dialogMessage = ref('')
let timer: number | undefined

function clearPanel() {
  policy.value = null
  devices.value = []
  oauthConnections.value = []
  index.value = null
  newDevice.value = null
  dialog.value?.close()
}

async function loadPanel() {
  const [items, rules, stats, connections] = await Promise.all([
    jsonCall<{ items: Device[] }>('/api/settings/devices'),
    jsonCall<Policy>('/api/settings/policy'),
    jsonCall<IndexStatus>('/api/settings/index-status'),
    jsonCall<{ items: OAuthConnection[] }>('/api/settings/oauth-tokens'),
  ])
  devices.value = items.items
  policy.value = rules
  index.value = stats
  oauthConnections.value = connections.items
}

function displayError(err: unknown) {
  message.value = (err as Error).message
  if (err instanceof ApiError && err.data.code === 'SETTINGS_LOCKED' && status.value) {
    status.value = { ...status.value, unlocked: false, expiresAt: 0 }
    clearPanel()
  }
}

async function loadStatus() {
  try {
    status.value = await jsonCall<SettingsStatus>('/api/settings/status')
    if (status.value.unlocked) await loadPanel()
  } catch (err) {
    displayError(err)
  }
}

async function run(operation: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  message.value = ''
  try { await operation() }
  catch (err) { displayError(err) }
  finally { busy.value = false }
}

function unlock() {
  void run(async () => {
    try {
      status.value = await jsonCall<SettingsStatus>('/api/settings/unlock', 'POST', { password: password.value })
    } finally {
      password.value = ''
    }
    await loadPanel()
  })
}

function lock() {
  void run(async () => {
    await jsonCall('/api/settings/lock', 'POST')
    if (status.value) status.value = { ...status.value, unlocked: false, expiresAt: 0 }
    clearPanel()
  })
}

async function showDeviceDialog() {
  deviceName.value = ''
  newDevice.value = null
  dialogMessage.value = ''
  await nextTick()
  dialog.value?.showModal()
}

async function createDevice() {
  if (busy.value) return
  dialogMessage.value = ''
  await run(async () => {
    try {
      const issued = await jsonCall<NewDevice>('/api/settings/devices', 'POST', { name: deviceName.value })
      devices.value = [issued.device, ...devices.value]
      if (dialog.value?.open && status.value?.unlocked) newDevice.value = issued
    } catch (err) {
      dialogMessage.value = (err as Error).message
      throw err
    }
  })
}

function revoke(device: Device) {
  if (!window.confirm(`吊销「${device.name}」的设备密钥并结束其会话？`)) return
  void run(async () => {
    await jsonCall('/api/settings/devices/' + encodeURIComponent(device.id), 'DELETE')
    if (device.id === props.device?.id) {
      emit('logout')
      return
    }
    devices.value = (await jsonCall<{ items: Device[] }>('/api/settings/devices')).items
    message.value = '设备已吊销'
  })
}

function savePolicy() {
  if (!policy.value) return
  const rules = policy.value
  void run(async () => {
    policy.value = await jsonCall<Policy>('/api/settings/policy', 'PUT', rules)
    message.value = '权限配置已保存'
  })
}

function synchronize(force: boolean) {
  if (force && !window.confirm('从仓库重新读取全部可索引文档？')) return
  void run(async () => {
    index.value = await jsonCall<IndexStatus>(force ? '/api/settings/index-rebuild' : repoURL('sync'), 'POST')
    message.value = force ? '索引重建完成' : '增量同步完成'
  })
}

function dateTime(seconds: number) { return seconds ? new Date(seconds * 1000).toLocaleString() : '—' }

async function copy(value: string, inDialog = false) {
  const target = inDialog ? dialogMessage : message
  try {
    await navigator.clipboard.writeText(value)
    target.value = '已复制'
  } catch {
    target.value = '无法访问剪贴板，请手动复制'
  }
}

function copyEndpoint(path: string) {
  void run(async () => {
    const schema = await jsonCall<{ servers: { url: string }[] }>('/api/gpt/openapi.json')
    await copy((schema.servers[0]?.url ?? location.origin) + path)
  })
}

function revokeOAuthConnection(item: OAuthConnection) {
  void run(async () => {
    await jsonCall('/api/settings/oauth-tokens/' + encodeURIComponent(item.id), 'DELETE')
    oauthConnections.value = oauthConnections.value.filter((connection) => connection.id !== item.id)
    message.value = 'MCP 授权已吊销'
  })
}

onMounted(() => {
  void loadStatus()
  timer = window.setInterval(() => {
    now.value = Date.now()
    if (status.value?.unlocked && remaining.value === 0) {
      status.value = { ...status.value, unlocked: false, expiresAt: 0 }
      clearPanel()
    }
  }, 1000)
})
onBeforeUnmount(() => window.clearInterval(timer))
</script>

<template>
  <div class="workspace-page settings-page">
    <header class="deck-row workspace-heading">
      <h1>设置</h1>
      <div class="deck-row">
        <span v-if="status?.unlocked" class="deck-badge">剩余 {{ remainingLabel }}</span>
        <button v-if="status?.unlocked" type="button" :disabled="busy" @click="lock"><Lock :size="15" /> 立即锁定</button>
        <button v-if="device" type="button" @click="emit('logout')">退出设备</button>
      </div>
    </header>
    <p v-if="message" class="deck-notice" role="status">{{ message }}</p>
    <p v-if="!status && !message" role="status">正在检查设置权限…</p>
    <section v-else-if="status && !status.unlocked" class="deck-block unlock-card">
      <h2><KeyRound :size="18" /> 二次验证 · 管理员密码</h2>
      <p v-if="!status.passwordConfigured" class="muted">配置服务端 ADMIN_PASSWORD 后，登录设备即可解锁此面板。</p>
      <form v-else @submit.prevent="unlock">
        <label>管理员密码<input v-model="password" type="password" autocomplete="off" required /></label>
        <button class="primary" :disabled="busy">{{ busy ? '验证中…' : '解锁设置' }}</button>
      </form>
    </section>
    <template v-else-if="status?.unlocked">
      <section class="deck-block settings-block">
        <div class="deck-row spread"><h2>设备密钥管理</h2><button type="button" :disabled="busy" @click="showDeviceDialog"><Plus :size="15" /> 新建设备</button></div>
        <ul class="device-list">
          <li v-for="item in devices" :key="item.id">
            <div class="device-details">
              <div class="deck-row">
                <strong>{{ item.name }}</strong>
                <span v-if="item.id === device?.id" class="deck-badge">当前设备</span>
                <span v-if="item.revokedAt" class="deck-badge danger">已吊销</span>
              </div>
              <small v-if="item.keyPrefix"><code>{{ item.keyPrefix }}…</code></small>
              <small>最近使用 {{ dateTime(item.lastUsedAt) }}</small>
              <small v-if="item.userAgent" class="user-agent">{{ item.userAgent }}</small>
            </div>
            <button v-if="!item.revokedAt" type="button" class="danger" :disabled="busy" @click="revoke(item)">吊销</button>
          </li>
        </ul>
      </section>

      <form v-if="policy" class="deck-block settings-block" @submit.prevent="savePolicy">
        <h2>AI 接口权限（MCP &amp; GPT Actions）</h2>
        <label class="deck-check"><input v-model="policy.gptEnabled" type="checkbox" /> 启用 AI 接口</label>
        <fieldset><legend>可读目录</legend>
          <div class="deck-row choices"><label v-for="dir in [...new Set([...directories, ...policy.gptReadDirs])]" :key="dir" class="deck-check">
            <input v-model="policy.gptReadDirs" type="checkbox" :value="dir" /> {{ dir }}/
          </label></div>
        </fieldset>
        <div class="deck-row choices">
          <label class="deck-check"><input v-model="policy.gptAllowRootDocs" type="checkbox" /> 根文档可读</label>
          <label class="deck-check"><input v-model="policy.gptAllowDailyRead" type="checkbox" /> daily/ 可读</label>
          <label class="deck-check"><input v-model="policy.gptAllowSystemRead" type="checkbox" /> _system/ 可读</label>
        </div>
        <fieldset><legend>可写目录</legend>
          <div class="deck-row choices"><label v-for="dir in [...new Set([...directories, ...policy.gptWriteDirs])]" :key="dir" class="deck-check">
            <input v-model="policy.gptWriteDirs" type="checkbox" :value="dir" /> {{ dir }}/
          </label></div>
        </fieldset>
        <div class="settings-columns">
          <label>每次读取的字符上限<input v-model.number="policy.gptMaxDocChars" type="number" min="2000" max="50000" required /></label>
          <label>公开站点地址<input v-model.trim="policy.publicBaseUrl" type="url" placeholder="https://entrobane.com" /></label>
        </div>
        <div class="deck-row">
          <button type="submit" class="primary" :disabled="busy">保存权限</button>
          <button type="button" :disabled="busy" @click="copyEndpoint('/api/gpt/openapi.json')"><Copy :size="15" /> 复制 OpenAPI 地址</button>
          <button type="button" :disabled="busy" @click="copyEndpoint('/mcp')"><Copy :size="15" /> 复制 MCP 地址</button>
        </div>
      </form>

      <section class="deck-block settings-block">
        <h2>MCP OAuth 授权记录</h2>
        <ul v-if="activeConnections.length" class="device-list">
          <li v-for="item in activeConnections" :key="item.id">
            <div class="device-details">
              <strong class="user-agent">{{ item.clientName || item.clientId }}</strong>
              <span class="muted user-agent">{{ item.resource }}</span>
              <span class="muted">签发 {{ dateTime(item.createdAt) }}</span>
              <span class="muted">最近使用 {{ dateTime(item.lastUsedAt) }}</span>
              <span class="muted">授权到期 {{ dateTime(item.refreshExpiresAt) }}</span>
            </div>
            <button type="button" class="danger" :disabled="busy" @click="revokeOAuthConnection(item)">吊销</button>
          </li>
        </ul>
        <p v-else class="muted">暂无有效的 MCP OAuth 授权。</p>
      </section>

      <section class="deck-block settings-block">
        <h2>网页权限与索引</h2>
        <template v-if="policy">
          <label class="deck-check"><input v-model="policy.webAllowSystemWrite" type="checkbox" /> 允许网页写入 _system/</label>
          <div><button type="button" :disabled="busy" @click="savePolicy">保存网页权限</button></div>
        </template>
        <dl v-if="index" class="index-status">
          <div><dt>已索引文档</dt><dd>{{ index.count }}</dd></div>
          <div><dt>最近同步</dt><dd>{{ dateTime(index.lastSyncAt) }}</dd></div>
          <div><dt>Git Tree SHA</dt><dd><code>{{ index.lastTreeSha || '—' }}</code></dd></div>
        </dl>
        <div class="deck-row">
          <button type="button" :disabled="busy" @click="synchronize(false)">增量同步</button>
          <button type="button" :disabled="busy" @click="synchronize(true)">全量重建索引</button>
        </div>
      </section>
    </template>
    <dialog ref="dialog" class="deck-block device-dialog" aria-labelledby="device-dialog-title" @close="newDevice = null; dialogMessage = ''">
      <h2 id="device-dialog-title">新建设备</h2>
      <div v-if="newDevice" class="device-secret">
        <p>设备密钥仅显示一次，配对链接仅可使用一次。</p>
        <label>设备密钥<input :value="newDevice.deviceKey" readonly @focus="($event.target as HTMLInputElement).select()" /></label>
        <button type="button" @click="copy(newDevice.deviceKey, true)"><Copy :size="15" /> 复制密钥</button>
        <label>配对链接 · {{ dateTime(newDevice.pairingExpiresAt) }} 到期
          <input :value="newDevice.pairingUrl" readonly @focus="($event.target as HTMLInputElement).select()" />
        </label>
        <button type="button" @click="copy(newDevice.pairingUrl, true)"><Copy :size="15" /> 复制链接</button>
      </div>
      <form v-else class="device-secret" @submit.prevent="createDevice">
        <label>设备名称<input v-model.trim="deviceName" required maxlength="100" placeholder="例如 iPhone 16 Pro" /></label>
        <button type="submit" class="primary" :disabled="busy">生成密钥和配对链接</button>
      </form>
      <p v-if="dialogMessage" role="status">{{ dialogMessage }}</p>
      <button type="button" :disabled="busy" @click="dialog?.close()">关闭</button>
    </dialog>
  </div>
</template>

<style scoped>
.settings-page { max-width: 1100px; }
.unlock-card { max-width: 440px; }
.unlock-card h2 { display: flex; align-items: center; gap: 8px; }
.unlock-card form, .settings-block, .device-secret { display: grid; gap: 13px; }
.unlock-card form { margin-top: 14px; }
.settings-columns { display: grid; grid-template-columns: 1fr 2fr; gap: 15px; }
.choices { gap: 10px 18px; }
.settings-block fieldset { border: 1px solid #273950; padding: 10px 12px; border-radius: 9px; min-width: 0; }
.settings-block legend { padding-inline: 5px; }
.device-list { list-style: none; display: grid; gap: 0; }
.device-list li { display: flex; justify-content: space-between; align-items: center; gap: 8px; padding: 9px 0; border-bottom: 1px solid #273950; }
.device-details { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; min-width: 0; }
.user-agent { overflow-wrap: anywhere; }
.index-status { display: flex; flex-wrap: wrap; gap: 10px 24px; }
.index-status dd { margin: 3px 0 0; overflow-wrap: anywhere; }
.index-status dt { color: var(--text-secondary); }
.device-dialog { position: fixed; margin: auto; width: min(460px, calc(100% - 28px)); color: var(--text-primary); background: #111b2e; }
.device-dialog > * + * { margin-top: 13px; }
.device-dialog::backdrop { background: #020614bf; }
@media (max-width: 600px) { .settings-columns { grid-template-columns: 1fr; } }
</style>
