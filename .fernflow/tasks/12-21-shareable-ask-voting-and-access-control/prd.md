# 可分享 Ask 投票链接与访问安全治理：底特律变人式分支统计、安全码/次数/二维码与拍板模式

## 1. 背景与定位

`askify` 的统一 Ask 与 CompareStage 已经把“多方案对比 + 异构原型预览 + 批注收集”做顺了。在真实开发与团队协作中，经常会出现以下延伸场景：

1. **想听听同事/朋友的意见再做决定**：拿到 Agent 给出的 2–3 套 UI 原型或技术方案，自己拿不准时，希望把这条 Ask 一键分享给别人体验和投票，看看大家倾向哪个选项；
2. **纯人与人之间的轻量投票/拍板**：哪怕不连 Agent，也可以直接发起一个带交互原型/对比图的方案卡片，让协作者、产品、设计师或决策人手机扫码拍板；
3. **局域网免打扰 vs 公网安全护栏**：平时主要在局域网/私网单人使用，但一旦想发给外网同事或公网演示，必须防止主工作台和管理接口被扫描攻击。

---

## 2. 核心功能设计

### 2.1 底特律变人式可分享 Ask 投票链接（隔离于真实 Agent 回复）
- **核心边界**：访客通过分享链接提交的投票与建议**仅写入独立的投票表（`share_votes`）**，**绝不触发或篡改**所有者对 Agent 的真实决策与回复；所有者在主工作台看到汇总意见后，依然由本人最终拍板回复 Agent。
- **分支百分比统计（定稿：克制杂志进度条）与全员明细页**：
  - 投票结果揭晓统一采用 **杂志进度条样式**（整行浅底占比铺底 + 右侧百分比与票数，贴合 `DESIGN.md` 暖纸/浅纸克制美学，不堆冗余视觉切换开关），支持配置「投票后揭晓比例」或「始终可见」；
  - 访客页可选称呼与补充建议（Note）采用清晰 `label + placeholder`（不预填假字、不阻塞单点投票提交）；
  - **独立「全员投票与建议明细页」**：在单条 Ask 卡片汇总栏右上角（`查看全员明细 (N 人) ↗`）与整条 Task 决策树中提供入口，完整列出所有参与者的**设备短码/已标记别名（支持行内点击「标记设备」改名）、自报称呼、角色（普通投票 / 最终拍板）、具体选项、完整 Note 建议、首次提交与改票时间**，支持按选项筛选、仅看含 Note 记录与关键词搜索；
  - 投票统计与 `12-21-unified-artifact-library` 的短链访问遥测打通，可查看访问人数、转化率与主要设备分布。
- **任务级整章决策流程图（复用 Task ↔ Ask 双向绑定）**：
  - 复用已落地的 `TaskRef` 与 `GET /api/tasks/links` 绑定关系，自动聚合同一任务下按时间线串联的**全部 Ask 决策节点**（如「需求定界 → 原型选型 → 架构拍板 → 视觉验收」）；
  - **任务详情内嵌视图**：在工作区任务详情页新增「决策流程图」视图，直观回放该任务经历的所有关键拍板、每个节点的访客投票比例、最终拍板签章与关联产物版本；
  - **整条任务打包分享（`target_kind: "task"`）**：支持把整个任务关联的 Ask 序列生成一个分享链接，访客按章节步骤一路做选择，结尾揭晓整张《底特律：变人》式全链路章节流程图（展示每一步的分支占比与整条路线的组合稀有度）。

### 2.2 分享访问安全治理（局域网 / 公网模式 + 安全码 + 次数限制 + 二维码）
与统一产物中心短链共用一套轻量 `share_links` 令牌底座：

1. **全局模式切换（默认宽松局域网，按需切公网严格模式）**：
   - **局域网模式（默认）**：适合内网/Tailscale 私有网络，零额外门槛开箱即用；
   - **公网模式（Public Safe Mode）**：一旦部署到公网或开启对外分享：
     - 分享路由（`/s/{token}`、`/api/share/{token}/...`）与主工作台管理 API 严格隔离，分享 Token **只能读对应单条 Ask/Artifact 并提交投票**，无法枚举其他条目、任务看板或系统配置；
     - 强随机不可预测短码（128-bit+ URL-safe token，防遍历）；
     - 内置按 IP + Token 的轻量限流（防暴力撞安全码与刷票）和请求体体积限制；
     - 公开模式支持设置**全局主安全码 / 访问口令**保护主工作台入口，与单链接安全码互不干扰。
2. **单链接细粒度控制（默认零门槛直达，按需加锁）**：
   - **安全码（Passcode，默认关闭、按需开启）**：1 对 1 链接依靠 128-bit 不可预测短码 +「拍板 1 次即完成锁定」即可安全直达，无需逼对方手敲密码；开启 4–8 位安全码后，同时提供 **「复制直达链接（免输安全码）」**（将安全码编码在 URL `#code=...` hash 中，不进服务器访问日志与 Referer，前端静默调 `/unlock` 换取签名 Cookie 后立即抹除地址栏 `#code`）与 **「复制链接与安全码（分离）」** 两种复制方式；
   - **一次性拍板锁定与最大访问次数上限**：拍板模式优先按 **「提交拍板 1 次即完成锁定」**（避免微信/钉钉卡片预览爬虫 GET 提前消耗掉 1 次访问额度）；访问次数上限作为防扩散兜底（预设 `5 次 / 10 次 / 50 次 / 不限`，耗尽后自动失效，支持续期或一键吊销）；
   - **有效期（TTL）**：如 `1 小时 / 24 小时 / 7 天 / 永久`；
   - **一键切二维码（QR Code）**：纯前端本地生成 SVG/Canvas（零外链），默认编码免输直达链接，微信/浏览器扫码即进。

### 2.3 分层防重复投票机制
针对“能否用浏览器指纹防重复投票”的工程取舍，采用**分层防重 + 诚实边界**设计（不依赖侵扰式追踪，也能挡住 95%+ 常规误点与随手重复投）：

1. **第一层（登录态优先）**：若未来开启多用户模式且访客已登录，直接按 `user_id` 唯一约束（1 账号 1 票）。
2. **第二层（服务端签名 Cookie + 本地票据）**：首次投票后服务端下发 `HttpOnly + SameSite=Lax` 签名 `voter_id` Cookie，同一浏览器再次打开自动识别为「你已投过票」。
3. **第三层（轻量浏览器指纹 Hash + IP 频控）**：
   - 前端采集轻量稳定特征（UA / Client Hints / 屏幕分辨率与色深 / 时区 / 语言 / 轻量 Canvas 渲染哈希），提交到服务端后与**该分享链接专属盐值（per-share salt）**合并计算 `SHA-256` 存入数据库（不落原始指纹明细，跨链接不可关联，保护隐私）；
   - 配合 IP 滑动窗口限流，即使访客开无痕窗口也难以批量刷票；同时对公司同一 NAT 出口（多人共用公网 IP）保持宽容——不单纯按 IP 封死，而是结合 Cookie + 指纹 Hash 判断。
4. **两种投票策略可选**：
   - **允许改票覆盖（默认推荐）**：同一访客重复提交时覆盖自己上一票并提示「已更新你的选择」，体验友好且天然防止重复计数；
   - **严格单次锁定**：提交后锁定选项，适合正式调研或单次拍板。
5. **免登录设备指纹别名标记（所有者认人备注）**：
   - **使用场景**：在单人模式/未开启用户账号体系下，访客往往匿名或随意填称呼；所有者可在「全员投票与建议明细页」中，对任意投票记录对应的设备指纹短码（如 `设备 #a8f3 · iOS Safari`）点击 **「标记设备」**，备注为「王总（手机）」「陈设计（Mac）」等自定义称呼与角色备注；
   - **跨分享复用**：使用当前实例私有盐值（留在本地配置，不对外暴露）计算稳定的 `device_fp_hash`，存入独立 `voter_device_aliases` 表；标记后该设备在历史与后续所有分享链接中的投票都会在所有者视角自动显示已标记称呼（若访客另填了自报昵称则并列提示，且支持随时改名或清除）；
   - **安全边界**：设备指纹可能随浏览器升级/换设备变化，因此别名标记**仅用于所有者侧的熟人识别与归属展示，绝不作为鉴权或自动授予拍板权限的依据**（让渡选择权依然严格依赖拍板链接令牌 + 安全码）。

### 2.4 拍板模式（Sign-off Mode · 支持显式让渡选择权）× 夸夸师联动
- **专属拍板链接**：创建分享时可切换「征集投票（仅作参考，绝不回复 Agent）」或「拍板模式（Sign-off）」：
  - 页面与徽章默认使用中性、无“班味”的 **「最终拍板 / Sign-off」** 措辞（绝不写死“领导”字样），创建链接时可选填自定义场景标签（如 `产品确认` / `设计定稿` / `负责人拍板` / `客户验收`）；
  - 拍板链接默认推荐开启「安全码 + 访问次数限制（如 1–3 次）+ 二维码」；
  - **两种生效策略（显式区分，默认保守）**：
    1. **参考签章模式（默认）**：拍板结果在工作台顶部以醒目的「最终拍板签章」独立呈现，仍由所有者点一次确认再唤醒 Agent；
    2. **让渡选择权模式（显式勾选 `delegate_decision: true`）**：适用于把拍板权正式交给决策人（产品 / 负责人 / 客户等）的场景——勾选时强制要求配置安全码与有限访问次数，对方扫码确认盖章后**直接作为该条 Ask 的最终回执写盘并唤醒阻塞中的 Agent**，回执中明确标注 `answered_by: "share_signoff:<label>"` 与拍板批示，且自动锁定该拍板链接防止二次篡改；
  - 可选开启**与 `12-21-praise-coach-emotional-feedback` 联动**：拍板完成时触发克制/趣味可选的 celebratory 卡片或语音反馈（支持一键静音/开关，默认尊重场合不突兀外放）。

### 2.5 CLI 分享工作流、薄 Skill 与拍板受众风格（厚 CLI · 薄 Skill）
遵循「厚 CLI、薄 Skill」原则，所有参数规范与拍板文案模板均沉淀在 `askify` 二进制内（`askify guide share`），`skills/askify/SKILL.md` 仅保持 2 行发现入口：

1. **CLI 双入口与向后兼容**：
   - **一步发问并生成分享链接**：`askify ask ... --share vote|signoff [--share-label "产品确认"] [--share-passcode <code|auto>] [--share-onetime=true] [--share-delegate] [--share-ttl 24h]`，创建 Ask 的同时返回 `share.direct_url`（免输 `#code=` 直达链接）、`share.base_url` 与可选 `share.passcode`；
   - **独立分享管理子命令**：
     - `askify share create <item-id|task-id> [--mode vote|signoff] [--label "..."] [--passcode ...] [--onetime] [--delegate] [--max-visits 10] [--ttl 24h]`
     - `askify share list [--item <id>]` / `askify share votes <share-id>` / `askify share revoke <share-id>`
     - 保持向后兼容：当 `askify share` 首参不属于 `create|list|votes|revoke|help` 时，自动继续走原有 `askify artifact push` 别名。
2. **拍板受众风格提示词体系（内置于 `askify guide share`）**：
   面向对外投票与拍板场景，Agent 按需拉取 `askify guide share`（或 `askify guide share --style eli5|product|client|tech`），自动按受众翻译 Ask 标题、背景与选项文案：
   - **`eli5`（默认拍板推荐 · 非技术决策人 / 5 岁孩童大白话）**：严禁底层技术术语与缩写，强制用「生活类比 + 带来什么直观变化 + 时间/成本对比 + 最坏有什么风险」3 句话讲清背景，每个选项只写“选它会怎样”的大白话与明确推荐项，确保零技术背景对象 30 秒内能直接拍板；
   - **`product`（产品 / 设计协作）**：聚焦用户操作路径、交互细节、页面直观对比与上线节奏；
   - **`client`（外部客户 / 甲方验收）**：聚焦可见交付效果、改前/改后对比图或原型与清晰确认项；
   - **`tech`（技术同行评审）**：保留架构权衡、性能/安全边界与维护成本。
3. **薄 Skill 更新（`skills/askify/SKILL.md`）**：
   仅补充一条极简路由规则：当用户要求“发给别人投票 / 发给产品、老板或客户拍板”时，先跑 `askify guide share` 拿命令与受众风格卡（非技术对象默认采用 `eli5` 大白话风格改写文案后再生成分享链接）。

---

## 3. 技术架构要点（草案）

- **数据表（SQLite）**：
  - `share_links`：`token_hash`, `short_code`, `target_kind` (`ask` | `artifact` | `task`), `target_id`, `mode` (`vote` | `signoff` | `view`), `passcode_hash`, `max_visits`, `visit_count`, `expires_at`, `revoked_at`, `allow_revote`, `show_results_before_vote`, `created_at`
  - `share_votes`：`id`, `share_id`, `item_id`（单条 Ask 为该条目 ID，任务级分享则记录对应步骤的 Ask ID，天然支持跨任务与单条聚合统计）, `voter_key_hash`（单链接防重哈希）, `device_fp_hash`（实例级加盐设备指纹哈希，用于关联设备别名）, `voter_label`, `role` (`voter` | `signoff`), `answers_json`, `note`, `ip_hash`, `ua_summary`, `created_at`, `updated_at`
  - `voter_device_aliases`：`device_fp_hash`（PK）, `alias`（所有者标注的称呼）, `note`（可选角色/设备备注）, `ua_summary`, `first_seen_at`, `last_seen_at`, `updated_at`
- **隔离原则（公开分享域 vs Token 鉴权域硬边界）**：
  1. **路由硬分域（`internal/server/auth.go`）**：
     - **公开分享白名单（绕过主工作台 `authMiddleware`，走独立分享令牌与安全码校验）**：仅限 `GET /s/{code}`（独立轻入口 `share.html`，不加载主工作台侧栏/设置/SSE）、只读静态构建资产 `GET /assets/*` & `/favicon.svg`、以及 `/api/share/{code}`（`GET` 脱敏详情、`POST /unlock`、`POST /vote`、`GET /media/{assetId}` 受控媒体代理）；
     - **主工作台 Token 域（零松动）**：`/`、`/api/items/*`、`/api/artifacts/*`、`/api/blobs/*`、`/api/assets/*`、`/api/workspaces/*`、`/api/events`、`/api/settings`、`/mcp` 一律保持强制主 Token / 管理 Cookie 校验，访客持有任何分享码或公开 Cookie 访问上述路由均返回 `401`。
  2. **独立媒体代理与脱敏 DTO**：
     - 公开页严禁复用 `/api/blobs/*` 或 `/api/assets/*`；所有被分享的截图与 HTML 原型必须通过 `GET /api/share/{code}/media/{assetId}` 访问，服务端强校验该 `assetId` 属于该未过期/未吊销/已解锁的分享目标；
     - `/api/share/{code}` 使用专用白名单结构体 `PublicSharePayload`，显式剥离来源主机名 `host`、本地文件路径 `ref`、Agent 最近对话上下文、任务源配置与待办总数，杜绝隐私侧漏。
  3. **双 Cookie 域隔离**：
     - 主工作台管理 Cookie（`askify_token`）与访客安全码 Cookie（`askify_share_pass_{code}`，限定 `Path=/api/share/{code}` 且 HMAC 绑定 `share_id + passcode_hash`）、访客防重票据（`askify_voter_id`，限定 `Path=/api/share/`）彻底隔离，互不串权。
  4. **反代物理级隔离友好**：
     - 因为公开能力全部收敛在 `/s/`、`/api/share/`、`/assets/` 三个前缀下，用户部署公网反代（Nginx / Caddy / Cloudflare Tunnel）时可直接仅开放这三个前缀，把主工作台和 `/mcp` 彻底锁在局域网 / Tailscale 内网，达到物理级安全隔离。

---

## 4. 验收标准（已完成）

- [x] 支持为任意 Ask 生成分享投票链接与本地零外链 SVG 二维码（`uqr`），访客可在独立公开页 `/s/{code}` 查看原型/对比图并投票，实时以杂志进度条呈现分支统计且默认绝不影响所有者对 Agent 的真实回复；
- [x] 实现公开分享域与主工作台 Token 鉴权域硬隔离（`internal/server/auth.go` 仅放行 `/s/{code}`、`/api/share/{code}/*` 与 `/assets/*`），单条链接支持可选 4 位字母数字提取码、`#code=` 免输直达、最大访问次数、TTL、预览爬虫免计次与一键吊销，公开媒体代理严禁越权读取未分享 Blob；
- [x] 实现分层防重复投票（签名 `askify_voter_id` Cookie + 加盐轻量指纹 Hash + IP 滑动窗口防爆破限流 + 默认改票覆盖 / 严格单次锁定）与独立「全员投票与设备明细」行内设备别名标记；
- [x] 支持中性「拍板模式（Sign-off）」（自定义场景标签、一次性拍板锁定与可选让渡选择权唤醒 Agent）；
- [x] 提供 `askify share create|list|votes|revoke`（兼容旧别名 `askify share <文件>`）、`askify ask --share` 及 `askify guide share`（内置 `eli5` / `product` / `client` / `tech` 受众风格卡），并同步更新薄 Skill `skills/askify/SKILL.md`。
