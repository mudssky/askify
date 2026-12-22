# 浏览器端到端（Playwright E2E）核心流程回归与自动截图统一

## 1. 目标

对照 `/project-standards`（`technology-stacks.md` 指定 Playwright 为浏览器端到端回归标准），针对纯 Vitest 单测难以覆盖的真实浏览器交互建立轻量、快速、稳定的 Playwright E2E 回归套件，并统一替代手写 CDP 截图脚本。

## 2. 核心覆盖场景（高价值冒烟集，控制在 1 分钟内跑完）

1. **审阅与全屏沉浸闭环**：
   - 多方案 Ask 选项预览进入真全屏 → 顶部居中 HUD 1.6s 自动收起 → 悬停/点击展开切换同组方案 → 拖拽停靠吸附记忆 → 退出后聚焦同步；
   - 改前/改后卷帘拖拽对比与截图画框批注（`1/2/3` 坐标回传）。
2. **公开分享域硬隔离与投票闭环（`/s/{code}`）**：
   - 带主 Token 的服务端环境下，未登录访客访问 `/` 与 `/api/items` 返回 `401`，访问 `/s/{code}` 正常渲染；
   - `#code=` 免输直达链接自动静默解锁并抹除地址栏参数；
   - 访客提交投票 → 杂志进度条揭晓 → 改票覆盖不重复计数 → 一次性拍板自动锁定；
   - 所有者端打开全员明细、行内标记匿名设备别名并刷新验证持久化。
3. **官网与 README 高清双主题实机截图统一生成**：
   - 将现有 `scripts/capture-screenshots.sh` 的 CDP 手写逻辑收敛到 Playwright 截图脚本，确保产品界面更新后一条命令复现最新高清双主题截图。
4. **Go 侧顺手技术债收敛（可选同批评估）**：
   - 按 `project-standards/go-libraries.md` 评估将 `internal/server/mcp.go` 迁移到官方 `github.com/modelcontextprotocol/go-sdk`、用 `golang.org/x/time/rate` 替换手写限流桶，以及为 `askify share create --qr` 接入 `github.com/mdp/qrterminal/v3` 终端扫码。

## 3. 验收标准（规划态）

- [ ] `web/` 接入 Playwright 配置与核心 E2E 冒烟用例，支持针对临时隔离 `askify serve` 一键执行并接入 CI；
- [ ] 核心交互（全屏 HUD、公开分享隔离与投票、画框批注）回归全绿；
- [ ] 高清双主题产品截图可通过 Playwright 脚本一键复现。
