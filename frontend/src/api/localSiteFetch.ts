interface LocalSiteMetadata {
  title: string
  icon?: File
}

const CHANNEL = 'mystdio-deck:local-fetch:v1'
const MAX_ICON_BASE64_LENGTH = Math.ceil(2 * 1024 * 1024 / 3) * 4
const ICON_EXTENSIONS = new Map([
  ['image/png', 'png'], ['image/jpeg', 'jpg'], ['image/gif', 'gif'],
  ['image/webp', 'webp'], ['image/x-icon', 'ico'], ['image/svg+xml', 'svg'],
])

function decodeIcon(icon: unknown): File | undefined {
  if (!icon || typeof icon !== 'object' || !('mime' in icon) || !('base64' in icon)) return
  if (typeof icon.mime !== 'string' || typeof icon.base64 !== 'string') return
  const extension = ICON_EXTENSIONS.get(icon.mime)
  if (!extension || !icon.base64 || icon.base64.length > MAX_ICON_BASE64_LENGTH) return
  try {
    const bytes = Uint8Array.from(atob(icon.base64), (char) => char.charCodeAt(0))
    if (bytes.length <= 2 * 1024 * 1024) return new File([bytes], `favicon.${extension}`, { type: icon.mime })
  } catch {
    // A malformed extension response can still contain a usable title.
  }
}

export function fetchFromLocalBrowser(url: string): Promise<LocalSiteMetadata | null> {
  const target = url.split('#', 1)[0]
  const hasScheme = /^[a-z][a-z\d+.-]*:/i.test(target) && !/^[^/?#]+:\d+(?:[/?#]|$)/.test(target)
  try {
    const parsed = new URL(hasScheme ? target : `https://${target}`)
    if (!['http:', 'https:'].includes(parsed.protocol) || parsed.username || parsed.password) {
      throw new Error('invalid site URL')
    }
  } catch {
    return Promise.reject(new Error('请输入有效且不含用户名或密码的 HTTP 或 HTTPS 网址'))
  }
  return new Promise((resolve, reject) => {
    const origin = window.location.origin
    const id = Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-')
    let acknowledged = false
    let timer = window.setTimeout(() => {
      cleanup()
      resolve(null)
    }, 700)

    function cleanup() {
      window.clearTimeout(timer)
      window.removeEventListener('message', receive)
    }

    function receive(event: MessageEvent) {
      if (event.source !== window || event.origin !== origin) return
      const message = event.data
      if (message?.channel !== CHANNEL || message.id !== id) return
      if (message.type === 'ack' && !acknowledged) {
        acknowledged = true
        window.clearTimeout(timer)
        timer = window.setTimeout(() => {
          cleanup()
          reject(new Error('本地抓取超时，请检查本机网络后重试'))
        }, 16_000)
      }
      if (message.type !== 'result' || !acknowledged) return
      cleanup()
      if (message.unavailable === true) {
        resolve(null)
        return
      }
      if (typeof message.error === 'string') {
        reject(new Error(message.error))
        return
      }
      const title = typeof message.result?.title === 'string' ? message.result.title : ''
      resolve({ title, icon: decodeIcon(message.result?.icon) })
    }

    window.addEventListener('message', receive)
    window.postMessage({ channel: CHANNEL, type: 'request', id, url: target }, origin)
  })
}
