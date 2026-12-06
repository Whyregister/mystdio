import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import type { IncomingMessage, ServerResponse } from 'node:http'

function readBody(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    let data = ''
    req.on('data', (chunk) => {
      data += chunk
      if (data.length > 256 * 1024) reject(new Error('payload too large'))
    })
    req.on('end', () => resolve(data))
    req.on('error', reject)
  })
}

function sendJson(res: ServerResponse, status: number, payload: unknown) {
  res.statusCode = status
  res.setHeader('Content-Type', 'application/json; charset=utf-8')
  res.end(JSON.stringify(payload))
}

async function fetchImageAsDataUrl(targetUrl: string): Promise<string | null> {
  const ctrl = new AbortController()
  const timer = setTimeout(() => ctrl.abort(), 6000)
  try {
    const resp = await fetch(targetUrl, {
      signal: ctrl.signal,
      redirect: 'follow',
      headers: {
        'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36',
      },
    })
    if (!resp.ok) return null
    const buf = Buffer.from(await resp.arrayBuffer())
    if (buf.length < 32 || buf.length > 1024 * 1024) return null

    const rawCt = (resp.headers.get('content-type') || '').toLowerCase()
    const headStr = buf.subarray(0, 200).toString('utf8').trim()
    let mime = ''
    if (rawCt.includes('svg') || headStr.includes('<svg')) mime = 'image/svg+xml'
    else if (rawCt.includes('png') || (buf[0] === 0x89 && buf[1] === 0x50)) mime = 'image/png'
    else if (rawCt.includes('webp') || buf.subarray(8, 12).toString('ascii') === 'WEBP') mime = 'image/webp'
    else if (rawCt.includes('jpeg') || rawCt.includes('jpg') || (buf[0] === 0xff && buf[1] === 0xd8)) mime = 'image/jpeg'
    else if (rawCt.includes('icon') || targetUrl.toLowerCase().includes('.ico') || (buf[0] === 0 && buf[1] === 0 && buf[2] === 1)) mime = 'image/x-icon'
    else if (rawCt.includes('gif')) mime = 'image/gif'
    else return null

    return `data:${mime};base64,${buf.toString('base64')}`
  } catch {
    return null
  } finally {
    clearTimeout(timer)
  }
}

function devPreviewApiPlugin(): Plugin {
  return {
    name: 'mystdio-dev-preview-api',
    configureServer(server) {
      server.middlewares.use('/_dev/fetch-icon', async (req, res) => {
        if (req.method !== 'POST') return sendJson(res, 405, { error: 'method not allowed' })
        try {
          const body = JSON.parse(await readBody(req))
          let rawUrl = String(body.url || '').trim()
          if (!rawUrl) return sendJson(res, 400, { error: '请提供有效网址' })
          if (!/^https?:\/\//i.test(rawUrl)) rawUrl = `https://${rawUrl}`

          const parsed = new URL(rawUrl)
          const candidates: string[] = []
          let pageTitle = ''

          // 1. Parse HTML <title> and <link rel="...icon...">
          try {
            const ctrl = new AbortController()
            const timer = setTimeout(() => ctrl.abort(), 5000)
            const htmlResp = await fetch(parsed.toString(), {
              signal: ctrl.signal,
              redirect: 'follow',
              headers: {
                'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36',
              },
            })
            clearTimeout(timer)
            if (htmlResp.ok) {
              const html = (await htmlResp.text()).slice(0, 250_000)
              const titleMatch = html.match(/<title[^>]*>([^<]{1,120})<\/title>/i)
              if (titleMatch?.[1]) {
                pageTitle = titleMatch[1].replace(/\s+/g, ' ').trim()
              }

              const high: string[] = []
              const low: string[] = []
              const linkRegex = /<link\b[^>]*>/gi
              for (const tag of html.match(linkRegex) || []) {
                const relMatch = tag.match(/rel\s*=\s*["']([^"']+)["']/i)
                const hrefMatch = tag.match(/href\s*=\s*["']([^"']+)["']/i)
                if (!relMatch || !hrefMatch) continue
                const rel = relMatch[1].toLowerCase()
                if (!rel.includes('icon')) continue
                try {
                  const resolved = new URL(hrefMatch[1].trim(), parsed).toString()
                  if (rel.includes('apple-touch-icon') || resolved.endsWith('.svg')) high.push(resolved)
                  else low.push(resolved)
                } catch {
                  // ignore
                }
              }
              candidates.push(...high, ...low)
            }
          } catch {
            // ignore HTML fetch errors
          }

          // 2. Origin standard paths & China-friendly favicon APIs
          candidates.push(
            `${parsed.origin}/apple-touch-icon.png`,
            `${parsed.origin}/favicon.ico`,
            `https://favicon.im/${encodeURIComponent(parsed.hostname)}?larger=true`,
            `https://api.iowen.cn/favicon/${encodeURIComponent(parsed.hostname)}.png`,
          )

          for (const cand of candidates) {
            const dataUrl = await fetchImageAsDataUrl(cand)
            if (dataUrl) {
              return sendJson(res, 200, {
                iconType: 'url',
                iconValue: dataUrl,
                title: pageTitle,
                source: cand,
              })
            }
          }

          return sendJson(res, 404, {
            error: `未能从 ${parsed.hostname} 抓到图标，可切换到“图标库搜索”或“首字 / Emoji”`,
            title: pageTitle,
          })
        } catch (err) {
          return sendJson(res, 400, { error: err instanceof Error ? err.message : '网址格式不正确' })
        }
      })

      server.middlewares.use('/_dev/translate', async (req, res) => {
        if (req.method !== 'POST') return sendJson(res, 405, { error: 'method not allowed' })
        try {
          const body = JSON.parse(await readBody(req))
          const text = String(body.text || '').trim()
          const hasZh = /[\u4e00-\u9fa5]/.test(text)
          const from = !body.from || body.from === 'auto' ? (hasZh ? 'zh' : 'en') : String(body.from)
          const to = !body.to || body.to === 'auto' ? (from === 'zh' ? 'en' : 'zh') : String(body.to)

          let youdaoType = 'AUTO'
          if (from === 'zh' && to === 'en') youdaoType = 'ZH_CN2EN'
          else if (from === 'en' && to === 'zh') youdaoType = 'EN2ZH_CN'
          else if (from === 'ja' && to === 'zh') youdaoType = 'JA2ZH_CN'
          else if (from === 'zh' && to === 'ja') youdaoType = 'ZH_CN2JA'

          // 1. Try Youdao free web endpoint server-side
          try {
            const params = new URLSearchParams({
              i: text,
              type: youdaoType,
              doctype: 'json',
              version: '2.1',
              keyfrom: 'fanyi.web',
              ue: 'UTF-8',
            })
            const ydRes = await fetch('https://fanyi.youdao.com/translate', {
              method: 'POST',
              headers: {
                'Content-Type': 'application/x-www-form-urlencoded',
                'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36',
                Referer: 'https://fanyi.youdao.com/',
              },
              body: params.toString(),
            })
            const ydJson = (await ydRes.json()) as {
              errorCode?: number
              translateResult?: Array<Array<{ tgt?: string }>>
            }
            if (ydJson.errorCode === 0 && ydJson.translateResult?.length) {
              const translated = ydJson.translateResult
                .map((para) => para.map((seg) => seg.tgt || '').join(''))
                .join('\n')
                .trim()
              if (translated) {
                return sendJson(res, 200, {
                  sourceText: text,
                  translatedText: translated,
                  from,
                  to,
                  provider: '网易有道免费翻译',
                  webUrl: 'https://fanyi.youdao.com/',
                })
              }
            }
          } catch {
            // fallback below
          }

          // 2. Fallback: MyMemory
          const mapLang = (l: string) => (l === 'zh' ? 'zh-CN' : l)
          const mmRes = await fetch(
            `https://api.mymemory.translated.net/get?q=${encodeURIComponent(text)}&langpair=${encodeURIComponent(`${mapLang(from)}|${mapLang(to)}`)}`,
          )
          const mmJson = (await mmRes.json()) as {
            responseStatus?: number
            responseData?: { translatedText?: string }
          }
          if (mmJson.responseStatus === 200 && mmJson.responseData?.translatedText) {
            return sendJson(res, 200, {
              sourceText: text,
              translatedText: mmJson.responseData.translatedText,
              from,
              to,
              provider: '备用免费翻译 (MyMemory)',
              webUrl: 'https://fanyi.youdao.com/',
            })
          }

          return sendJson(res, 502, { error: '翻译服务暂时不可用，请点击右侧跳转至有道网页' })
        } catch {
          return sendJson(res, 400, { error: '翻译请求格式有误' })
        }
      })
    },
  }
}

export default defineConfig({
  plugins: [vue(), devPreviewApiPlugin()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: false,
      },
      '/uploads': {
        target: 'http://localhost:8080',
        changeOrigin: false,
      },
    },
  },
})
