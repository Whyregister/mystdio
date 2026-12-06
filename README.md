# MyStdio Deck

参考 **Homarr** 深色毛玻璃风格打造的轻量级个人服务器导航与监控面板，采用 **Go (Gin + gopsutil/v4 + 纯 Go SQLite) + Vue 3 (Vite + TypeScript)** 构建。

## 核心特性

1. **四页 Deck**，支持侧边切换、移动端底栏和 `Alt+1` 至 `Alt+4`。前两页保留滚轮和 `PageUp` / `PageDown` 全屏翻页。
   - **第一页 · 服务器控制面板**：CPU、内存、网络指标和在线服务统计，下方并列显示 **Synmensis 灵感**与**待办**。灵感面板可新建、阅读、编辑和删除 Markdown 文件。
   - **第二页 · 纯网页图标启动台**：按分组展示所有常用网站图标，支持点 `+` 随时增删改。
   - **第三页 · Synmensis 知识库**：浏览、编辑、搜索 Markdown，记录闪念，处理确认单和待办。
   - **第四页 · 设置**：管理设备密钥、GPT Actions 权限与搜索索引。
2. **双页居中搜索框**：上下两页各自居中配置独立搜索框，支持谷歌、百度、必应、GitHub、哔哩哔哩快速切换（`Tab` 循环切换），输入时实时匹配站内应用直达。
3. **左侧悬浮 Dock 栏**：按最近打开时间自动排布已访问的应用，支持悬停图钉固定（Pin）与移除最近记录。
4. **4 级图标解决方案**：
   - 自动抓取目标网站高清 `apple-touch-icon` / `favicon` 并本地缓存到服务器；
   - 在线模糊搜索 `homarr-labs/dashboard-icons` 图标库并缓存到本地；
   - 本地上传或弹窗内直接 `Ctrl + V` 粘贴剪贴板图片；
   - 首字 + 配色 / Emoji 自动兜底，永不裂图。

## 安装本地抓取扩展

在控制面板右上角点「本地抓取扩展 → 下载扩展 ZIP」，解压后在桌面版 Chrome 或 Edge 的扩展管理页启用开发者模式，加载包含 `manifest.json` 的文件夹。打开扩展，绑定下载说明里显示的面板地址，再刷新页面。添加网站时点「自动抓图标」，扩展会通过当前浏览器的网络读取网站名称和图标，面板会上传图标文件。

扩展独立维护。更新下载包时，将扩展的运行文件打包到 `frontend/public/downloads/mystdio-deck-local-fetch.zip`，确保 `manifest.json` 位于 ZIP 根目录。

## 快速运行

### 1. 服务器 Docker 部署

将 Forgejo 和 Deck 加入同一外部 Docker 网络 `synmensis-net`。Compose 默认以 `http://forgejo:3000` 访问 Forgejo，通过 `entropy/synmensis` 的 `main` 分支读取和提交文档。已有部署切换前请核对仓库、分支与 `./data` 的挂载位置。

启动前在部署环境中配置 `FORGEJO_DECK_TOKEN`、`ADMIN_PASSWORD` 和 `PUBLIC_BASE_URL`。首次访问时用管理员密码生成首台设备的设备密钥。也可预先设置 `BOOTSTRAP_DEVICE_KEY`，直接用该设备密钥登录。服务启动时会恢复仍由环境变量配置的预置设备，轮换密钥或重新启用设备均会使旧会话失效。永久吊销预置设备时同时移除部署配置中的该变量。仅在需要 ChatGPT Actions 时配置 `GPT_API_KEY`，公开 Schema 路径是 `/api/gpt/openapi.json`。

```bash
docker compose up -d --build
```

Compose 默认将 HTTP 端口发布到 `127.0.0.1:8080`。宿主机反代可以使用该地址，同网络的容器反代可以使用 `mystdio-deck:8080`。代理应保留公开 Host、发送原始 HTTPS 协议，并在信任边界重建或校验转发 IP。将 `TRUSTED_PROXIES` 配置为实际代理信任范围，并让反代访问日志省略配对链接的查询参数。

SQLite、搜索索引和本地图标保存到 `./data`。Forgejo 模式下，待办、灵感、确认单和知识库文档走 Forgejo API。升级本地模式时，旧 `DATA_DIR/todo.md` 与 `DATA_DIR/afflatus/` 中符合条件的 Markdown 会复制到新目录，遇到同路径时保留新目录里的版本。
### 2. 本地开发预览

#### 前端开发（无需后端也可进入预览模式）
```bash
cd frontend
npm install
npm run dev
```

#### Go 后端开发（需 Go 1.23+）
```bash
cd backend
go mod download
go run .
```

## 可选环境变量

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `PORT` | `8080` | 监听端口 |
| `DECK_BIND_HOST` | 空（所有接口） | 本机预览可设为 `127.0.0.1` |
| `DATA_DIR` | `./data` | SQLite 数据库与本地图标缓存目录 |
| `STATIC_DIR` | `../frontend/dist` | 前端构建产物目录 |
| `SYNMENSIS_LOCAL_DIR` | `DATA_DIR/synmensis` | 未配置 Forgejo 时的文档根目录 |
| `FORGEJO_BASE_URL` / `FORGEJO_REPO` | Go 直接运行时为空 | Forgejo 地址及 `owner/repo`，Compose 可通过显式设置 `FORGEJO_BASE_URL=` 使用本地模式 |
| `FORGEJO_DECK_TOKEN` / `FORGEJO_TOKEN` | 空 | Forgejo 写入凭据，优先使用专用 Deck Token |
| `FORGEJO_BRANCH` | `main` | 知识库分支 |
| `PUBLIC_BASE_URL` | Go 直接运行时为空 | 配对链接和 OpenAPI 的公开站点地址，优先于设置页保存的地址 |
| `ADMIN_PASSWORD` | 空 | 首台设备初始化和设置面板二次验证 |
| `BOOTSTRAP_DEVICE_KEY` / `AUTH_REQUIRED` | 空，Compose 默认启用鉴权 | 预置首台设备密钥或显式启用全站门禁 |
| `SESSION_SECRET` / `DEVICE_SESSION_DAYS` | SQLite 持久化随机密钥 / 30 天 | 签名密钥与设备 Cookie 有效期 |
| `GPT_API_KEY` | 空 | GPT Actions 的独立 Bearer 密钥 |
| `TRUSTED_PROXIES` / `CORS_ALLOWED_ORIGINS` | 回环及私网代理 / 空 | 逗号分隔的代理 CIDR/IP 与浏览器来源，代理值可设 `none` 或空字符串 |
| `YOUDAO_APP_KEY` / `YOUDAO_APP_SECRET` | 空 | 可选：配置网易有道智云官方 API，不填默认走免费接口 |
