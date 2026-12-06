<script setup lang="ts">
import { ref } from 'vue'
import { Download, Puzzle, X } from 'lucide-vue-next'

const dialog = ref<HTMLDialogElement | null>(null)
const dashboardUrl = `${window.location.origin}/`
const downloadUrl = '/downloads/mystdio-deck-local-fetch.zip'
</script>

<template>
  <button type="button" class="extension-entry" aria-haspopup="dialog" @click="dialog?.showModal()">
    <Puzzle :size="15" aria-hidden="true" />
    <span>本地抓取扩展</span>
  </button>

  <Teleport to="body">
    <dialog ref="dialog" class="extension-dialog" aria-labelledby="extension-dialog-title" data-scrollable="true">
      <header class="extension-header">
        <h2 id="extension-dialog-title">本地抓取扩展</h2>
        <form method="dialog">
          <button type="submit" class="extension-close" aria-label="关闭安装说明">
            <X :size="18" aria-hidden="true" />
          </button>
        </form>
      </header>

      <p>桌面版 Chrome 或 Edge 安装后，可用本机网络抓取网站名称和图标。图标会上传到这个面板。</p>

      <ol>
        <li>下载并解压 ZIP，保留解压后的文件夹。</li>
        <li>在浏览器地址栏打开 <code>chrome://extensions</code> 或 <code>edge://extensions</code>，开启「开发者模式」。</li>
        <li>点「加载已解压的扩展程序」，选择包含 <code>manifest.json</code> 的文件夹。</li>
        <li>打开浏览器工具栏里的「MyStdio Deck 本地抓取」，复制下面的面板地址，在扩展里点「绑定面板」。</li>
        <li>刷新本页，添加网站时点「自动抓图标」。绑定后，新标签页也会打开这个面板。</li>
      </ol>

      <label class="extension-address">
        <span>当前面板地址</span>
        <input type="text" :value="dashboardUrl" readonly @focus="($event.target as HTMLInputElement).select()" />
      </label>

      <a class="extension-download" :href="downloadUrl" download="mystdio-deck-local-fetch.zip">
        <Download :size="16" aria-hidden="true" />
        下载扩展 ZIP
      </a>
    </dialog>
  </Teleport>
</template>

<style scoped>
.extension-entry,
.extension-download {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 7px 10px;
  border: 1px solid var(--border-strong);
  border-radius: 11px;
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.extension-entry:hover,
.extension-close:hover {
  background: var(--bg-surface-hover);
}

.extension-dialog {
  width: min(480px, calc(100% - 28px));
  max-height: calc(100dvh - 28px);
  margin: auto;
  padding: 20px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-lg);
  background: #11192b;
  box-shadow: var(--shadow-card);
  color: var(--text-secondary);
  font-size: 13px;
  line-height: 1.6;
  overflow: auto;
}

.extension-dialog::backdrop {
  background: rgba(2, 6, 23, 0.65);
}

.extension-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
  color: var(--text-primary);
}

.extension-header h2 {
  font-size: 17px;
}

.extension-close {
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
}

.extension-dialog ol {
  display: grid;
  gap: 5px;
  margin: 12px 0;
  padding-left: 20px;
}

.extension-address {
  display: grid;
  gap: 4px;
  margin-bottom: 16px;
}

.extension-address input {
  width: 100%;
  padding: 6px 9px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: var(--bg-well);
}

.extension-download {
  background: #4f46e5;
  text-decoration: none;
}

.extension-download:hover {
  background: #4338ca;
}

@media (max-width: 768px) {
  .extension-entry {
    padding: 6px 7px;
    font-size: 11px;
  }
}
</style>
