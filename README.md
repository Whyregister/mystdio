# MyStdio Deck

参考 **Homarr** 深色毛玻璃风格打造的轻量级个人服务器导航与监控面板，采用 **Go (Gin + gopsutil/v4 + 纯 Go SQLite) + Vue 3 (Vite + TypeScript)** 构建。

## 核心特性

1. **上下双页全屏平滑翻页**（支持滚轮、侧边指示点、`Alt+1` / `Alt+2`、`PageUp` / `PageDown`）
   - **第一页 · 服务器控制面板**：CPU / 内存环形仪表盘与实时折线图、磁盘占用、实时上下行网络吞吐、服务在线存活监测 + **网易有道快捷翻译控件**（默认对接有道免费接口，异常时自动回退备用翻译并支持一键打开有道网页）。
   - **第二页 · 纯网页图标启动台**：按分组展示所有常用网站图标，支持点 `+` 随时增删改。
2. **双页居中搜索框**：上下两页各自居中配置独立搜索框，支持谷歌、百度、必应、GitHub、哔哩哔哩快速切换（`Tab` 循环切换），输入时实时匹配站内应用直达。
3. **左侧悬浮 Dock 栏**：按最近打开时间自动排布已访问的应用，支持悬停图钉固定（Pin）与移除最近记录。
4. **4 级图标解决方案**：
   - 自动抓取目标网站高清 `apple-touch-icon` / `favicon` 并本地缓存到服务器；
   - 在线模糊搜索 `homarr-labs/dashboard-icons` 图标库并缓存到本地；
   - 本地上传或弹窗内直接 `Ctrl + V` 粘贴剪贴板图片；
   - 首字 + 配色 / Emoji 自动兜底，永不裂图。

## 快速运行

### 1. 服务器 Docker 一键部署（推荐）

```bash
docker compose up -d --build
```

访问 `http://<你的服务器IP>:8080`。数据（SQLite 数据库与本地缓存图标）保存在 `./data` 目录。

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
go mod tidy
go run .
```

## 可选环境变量

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `PORT` | `8080` | 监听端口 |
| `DATA_DIR` | `./data` | SQLite 数据库与本地图标缓存目录 |
| `STATIC_DIR` | `../frontend/dist` | 前端构建产物目录 |
| `ADMIN_PASSWORD` | 空（不鉴权） | 设置后，新增/编辑/删除/固定应用需输入管理员密码 |
| `YOUDAO_APP_KEY` / `YOUDAO_APP_SECRET` | 空 | 可选：配置网易有道智云官方 API，不填默认走免费接口 |
