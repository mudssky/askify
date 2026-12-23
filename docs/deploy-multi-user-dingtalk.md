# 自托管多用户团队模式、开局引导与钉钉 OAuth 部署指南

Askify 同时支持**单人模式**与**多用户团队模式**，并提供两种开启方式：

1. **零环境变量开局引导（推荐全新自托管试用）**：监听 `0.0.0.0:4173` 且**不设置** `ASKIFY_AUTH_MODE` / `ASKIFY_TOKEN` 启动后，首次打开浏览器会出现一次性「选择运行模式」引导页——选择**团队多用户模式**并创建首个管理员，系统自动将 `auth.mode = "multi-user"` 写入 `/data/config.json` 并立即生效（后续重启自动沿用）；
2. **环境变量锁定（推荐生产团队部署）**：在 Docker Compose 中显式配置 `ASKIFY_AUTH_MODE=multi-user`，跳过开局选择页并固定运行在团队模式。

开启多用户团队模式后具备以下能力：

- **默认按人硬隔离**：每位成员的待审队列、历史、通知中心、产物库与虚拟目录、内置项目、个人偏好、SSE 事件流与桌面端弹窗完全互不干扰；
- **匿名外部分享 100% 保留**：`/s/{code}` 公开只读分享、投票与一次性拍板继续免登录可用；
- **两种入驻路径**：
  1. **默认模式（不开启钉钉）**：首次打开页面注册初始管理员 → 管理员生成邀请链接、手动建号或通过「批量导入」一次导入团队名单；
  2. **可选按需开启钉钉 OAuth 2.0**：填写钉钉应用 `ClientID` + `ClientSecret` 后，登录页自动出现「钉钉一键登录」按钮（同时支持桌面端跳系统浏览器钉钉授权自动签发设备 PAT）。

---

## 1. Docker Compose 示例

```yaml
services:
  askify:
    image: ghcr.io/mudssky/askify:latest # 或本地构建的 askify:local-...
    restart: unless-stopped
    ports:
      - "127.0.0.1:4173:4173"
    volumes:
      - ./data/askify:/data
    environment:
      TZ: Asia/Shanghai
      ASKIFY_LISTEN: 0.0.0.0:4173
      ASKIFY_DATA_DIR: /data
      ASKIFY_CONFIG_DIR: /data
      # 对外访问的完整域名（用于分享链接与自动推导钉钉回调 URL）
      ASKIFY_PUBLIC_URL: https://askify.example.com

      # 可选：显式锁定团队多用户模式；若留空且未设 ASKIFY_TOKEN，首次打开 Web 页可交互式二选一
      # ASKIFY_AUTH_MODE: multi-user
      ASKIFY_AUTH_SESSION_DAYS: "30"

      # 可选：切换 PostgreSQL 后端（默认零配置使用 /data 下的 SQLite）
      # 开启后主库、认证表与工作区表将自动通过 goose/v3 嵌入式迁移写入同一 PostgreSQL 库
      # ASKIFY_DB_DRIVER: postgres
      # ASKIFY_DATABASE_URL: "${ASKIFY_DATABASE_URL}"

      # 可选：首次启动自动初始化首个管理员（不填则首次打开 Web 页通过界面创建）
      # ASKIFY_ADMIN_USERNAME: admin
      # ASKIFY_ADMIN_PASSWORD: "${ASKIFY_ADMIN_PASSWORD}"

      # 可选：开启钉钉 OAuth 2.0 登录（默认关闭；填入 ClientID 与 ClientSecret 即生效）
      # ASKIFY_DINGTALK_CLIENT_ID: "${ASKIFY_DINGTALK_CLIENT_ID}"
      # ASKIFY_DINGTALK_CLIENT_SECRET: "${ASKIFY_DINGTALK_CLIENT_SECRET}"
      # 可选：显式指定回调地址（默认自动推导为 ${ASKIFY_PUBLIC_URL}/api/auth/dingtalk/callback）
      # ASKIFY_DINGTALK_REDIRECT_URL: https://askify.example.com/api/auth/dingtalk/callback
      # 可选：限定仅指定企业 CorpID 登录
      # ASKIFY_DINGTALK_CORP_ID: "${ASKIFY_DINGTALK_CORP_ID}"
      # 可选：首次钉钉登录是否自动建普通成员号（默认 true；设为 false 则仅允许已导入/已建档成员登录）
      # ASKIFY_DINGTALK_AUTO_CREATE: "true"
      # 可选：指定哪些钉钉 unionId/昵称首次登录自动授予 admin（逗号分隔）
      # ASKIFY_DINGTALK_ADMIN_UNIONS: "union_xxx,union_yyy"
```

---

## 2. 钉钉开放平台配置清单（开启钉钉登录时）

1. 登录 [钉钉开放平台](https://open-dev.dingtalk.com/) → 应用开发 → 企业内部应用 → 创建或选择 H5/Web 应用；
2. 在 **应用凭证** 中获取 `Client ID (AppKey)` 与 `Client Secret (AppSecret)`，填入上方环境变量；
3. 在 **分享与登录 / 回调域名** 中添加回调地址：
   ```text
   https://<你的域名>/api/auth/dingtalk/callback
   ```
   （启动后管理员登录 Askify →「设置」→「成员与团队管理」顶部会直接展示生效回调地址并支持一键复制核对）；
4. 权限管理中确认已开通个人基础信息读取权限（`Contact.User.Read` / 通讯录个人信息读权限，对应 `GET /v1.0/contact/users/me`）。

---

## 3. 批量导入 / 同步成员名单

管理员除了在设置页粘贴 CSV/JSON 批量导入外，也可用个人 PAT 直接调用同步脚本：

```bash
curl -fsS -X POST https://askify.example.com/api/admin/users/import \
  -H "Authorization: Bearer ${ASKIFY_ADMIN_PAT}" \
  -H "Content-Type: application/json" \
  -d '{
    "update_existing": true,
    "users": [
      {"username": "zhangsan", "display_name": "张三", "role": "member", "dingtalk_union_id": "union_xxx"},
      {"username": "lisi", "display_name": "李四", "role": "member", "password": "<INITIAL_PASSWORD>"}
    ]
  }'
```

---

## 4. 成员 CLI / MCP 与桌面端接入（支持单人/多人实例混连）

1. **桌面端直连（推荐）**：打开桌面端「设置 → 连接 → 命名实例档案 → 新增实例」，填入服务端地址并点击「检测模式」：
   - 检测到多用户团队实例时，可直接输入**用户名 + 密码**（调用 `POST /api/auth/token` 自动签发并保存设备 PAT）或点击**钉钉一键登录**（跳系统浏览器授权后自动回调写入档案），也可手动粘贴已有 PAT；
   - 可在同一桌面端内同时保存个人单人服、团队多用户服并随时切换回本机独立 Local 模式。
2. **CLI / MCP 接入**：成员登录 Web 工作台 →「设置」→「账号与个人令牌」→ 点击「生成新令牌」得到 `askify_pat_...`，终端一条命令写入命名档案（与个人实例零冲突，随时可切换）：
   ```bash
   askify profile add company \
     --server https://askify.example.com \
     --token askify_pat_... \
     --use
   ```

---

## 5. 数据库选型：默认 SQLite vs 团队 PostgreSQL

Askify 同时支持 **SQLite**（默认零 CGO 单文件，零外部依赖）与 **PostgreSQL**（`pgx/v5/stdlib` 零 CGO + `goose/v3` 自动迁移 + `sqlc` 强类型查询）：

- **小团队快速起跑（默认）**：无需额外配置，`ASKIFY_DATA_DIR` 下自动维护 `askify.db` 与 `workspaces.db`（WAL 模式 + 自动 `goose/v3` 迁移）。
- **接入公司现有 PostgreSQL（推荐用于长期多人并发与标准灾备）**：
  1. 在 PostgreSQL 中为 Askify 创建独立库（如 `CREATE DATABASE askify;`）；
  2. 在 Compose / `.env` 中配置：
     ```bash
     ASKIFY_DB_DRIVER=postgres
     ASKIFY_DATABASE_URL=postgres://${PG_USER}:${PG_PASSWORD}@${PG_HOST}:5432/askify?sslmode=disable
     ```
  3. 启动服务时自动通过 `goose/v3` 执行嵌入式建表与索引迁移（含 `JSONB`、`TIMESTAMPTZ` 与 `tsvector` GIN 全文检索），无需手工跑外部迁移脚本。
  4. 启动日志会自动对连接串密码脱敏输出，不会在终端或健康接口泄露明文口令。

