<script setup lang="ts">
import { ref } from 'vue'
import { KeyRound } from 'lucide-vue-next'
import { jsonCall } from '../api/synmensis'

const props = defineProps<{ needsBootstrap: boolean; pairError?: string }>()
const emit = defineEmits<{ authenticated: [] }>()
const key = ref('')
const name = ref('')
const error = ref('')
const issuedKey = ref('')
const busy = ref(false)
const copied = ref(false)

async function submit() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (props.needsBootstrap) {
      const result = await jsonCall<{ deviceKey: string }>('/api/auth/bootstrap', 'POST', {
        deviceName: name.value,
        password: key.value,
      })
      issuedKey.value = result.deviceKey
    } else {
      await jsonCall('/api/auth/device-login', 'POST', { deviceKey: key.value })
      emit('authenticated')
    }
    key.value = ''
  } catch (err) {
    error.value = (err as Error).message
  } finally {
    busy.value = false
  }
}

async function copyKey() {
  try {
    await navigator.clipboard.writeText(issuedKey.value)
    copied.value = true
  } catch {
    error.value = '无法访问剪贴板，请选中并复制密钥'
  }
}
</script>

<template>
  <main class="device-gate">
    <section class="glass-card gate-card">
      <KeyRound :size="26" aria-hidden="true" />
      <h1>MyStdio Deck</h1>
      <template v-if="issuedKey">
        <p>首台设备已激活。请保存设备密钥，关闭此页面后无法再次查看。</p>
        <textarea :value="issuedKey" readonly rows="2" aria-label="设备密钥" @focus="($event.target as HTMLTextAreaElement).select()" />
        <div class="gate-actions">
          <button type="button" @click="copyKey">{{ copied ? '已复制' : '复制密钥' }}</button>
          <button type="button" class="primary" @click="issuedKey = ''; emit('authenticated')">进入 Deck</button>
        </div>
      </template>
      <form v-else @submit.prevent="submit">
        <h2>{{ needsBootstrap ? '初始化首台设备' : '设备登录' }}</h2>
        <label v-if="needsBootstrap">设备名称
          <input v-model.trim="name" required maxlength="100" placeholder="例如 iPhone 16 Pro" />
        </label>
        <label>{{ needsBootstrap ? '管理员密码' : '设备密钥' }}
          <input v-model="key" type="password" required autocomplete="off" />
        </label>
        <button class="primary" :disabled="busy">{{ busy ? '正在验证…' : needsBootstrap ? '生成设备密钥' : '登录' }}</button>
      </form>
      <p v-if="error || pairError" role="alert" class="gate-error">{{ error || pairError }}</p>
    </section>
  </main>
</template>

<style scoped>
.device-gate { min-height: 100dvh; display: grid; place-items: center; padding: 20px; }
.gate-card { width: min(100%, 420px); padding: clamp(22px, 6vw, 36px); display: grid; gap: 14px; }
.gate-card svg { color: var(--accent-cyan); }
.gate-card h1 { font-size: 1.6rem; }
.gate-card h2 { font-size: 1rem; font-weight: 500; color: var(--text-secondary); }
.gate-card p { line-height: 1.6; }
.gate-card form, .gate-card label { display: grid; gap: 10px; }
.gate-card form { gap: 15px; }
.gate-card input, .gate-card textarea { border: 1px solid #31405a; background: #0a1324; color: inherit; padding: 10px 12px; border-radius: 9px; width: 100%; }
.gate-card textarea { overflow-wrap: anywhere; resize: none; }
.gate-card button { border: 1px solid #344869; padding: 10px 14px; border-radius: 9px; }
.gate-card button.primary { background: #233b66; }
.gate-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.gate-error { color: #fda4af; }
</style>
