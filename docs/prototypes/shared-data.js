// agent-bench UI 原型共享数据与内置 SVG 视觉对比样例（离线零外链依赖）
window.AGENT_BENCH_DATA = (() => {
  function svgToDataUri(svg) {
    return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg.trim());
  }

  // Pair 1: 结算摘要卡片（改前：金额未右对齐、按钮文字换行溢出、标签错位；改后：精确网格对齐）
  const checkoutBefore = svgToDataUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 420" width="640" height="420">
      <rect width="640" height="420" fill="#f8fafc"/>
      <rect x="0" y="0" width="640" height="48" fill="#ffffff"/>
      <line x1="0" y1="48" x2="640" y2="48" stroke="#e2e8f0" stroke-width="1"/>
      <text x="24" y="29" font-family="system-ui,sans-serif" font-size="14" font-weight="600" fill="#0f172a">Order Checkout</text>
      <text x="540" y="29" font-family="monospace" font-size="12" fill="#64748b">#ORD-4092</text>

      <!-- Card -->
      <rect x="72" y="80" width="496" height="296" rx="12" fill="#ffffff" stroke="#e2e8f0" stroke-width="1"/>
      <text x="100" y="116" font-family="system-ui,sans-serif" font-size="16" font-weight="600" fill="#0f172a">订单结算明细</text>
      <!-- Misaligned badge overlapping title -->
      <rect x="192" y="99" width="78" height="22" rx="11" fill="#fef3c7"/>
      <text x="202" y="114" font-family="system-ui,sans-serif" font-size="11" fill="#92400e">待支付优惠</text>

      <line x1="100" y1="136" x2="540" y2="136" stroke="#f1f5f9" stroke-width="1"/>

      <!-- Rows with broken alignment -->
      <text x="100" y="168" font-family="system-ui,sans-serif" font-size="13" fill="#475569">Pro 工作区年付订阅（12 个月）</text>
      <text x="458" y="168" font-family="system-ui,sans-serif" font-size="13" fill="#0f172a">¥1,280.00</text>

      <text x="100" y="200" font-family="system-ui,sans-serif" font-size="13" fill="#475569">额外协作成员席位 × 3</text>
      <text x="476" y="200" font-family="system-ui,sans-serif" font-size="13" fill="#0f172a">¥360.00</text>

      <text x="100" y="232" font-family="system-ui,sans-serif" font-size="13" fill="#475569">早鸟折扣券 (EARLY20)</text>
      <text x="466" y="232" font-family="system-ui,sans-serif" font-size="13" fill="#16a34a">-¥328.00</text>

      <line x1="100" y1="256" x2="540" y2="256" stroke="#e2e8f0" stroke-width="1"/>

      <!-- Total misaligned -->
      <text x="100" y="290" font-family="system-ui,sans-serif" font-size="14" font-weight="600" fill="#0f172a">应付总额</text>
      <text x="444" y="292" font-family="system-ui,sans-serif" font-size="22" font-weight="700" fill="#0f172a">¥1,312.00</text>

      <!-- Buggy cramped button with overflow text -->
      <rect x="100" y="316" width="112" height="36" rx="6" fill="#f1f5f9" stroke="#cbd5e1"/>
      <text x="112" y="339" font-family="system-ui,sans-serif" font-size="13" fill="#334155">返回修改订单</text>

      <rect x="406" y="316" width="134" height="36" rx="6" fill="#0f766e"/>
      <text x="415" y="333" font-family="system-ui,sans-serif" font-size="12" font-weight="600" fill="#ffffff">立即确认并前往安全</text>
      <text x="454" y="347" font-family="system-ui,sans-serif" font-size="12" font-weight="600" fill="#ffffff">支付页面</text>

      <!-- Subtle red callout markers on Before -->
      <rect x="440" y="152" width="106" height="94" rx="4" fill="none" stroke="#ef4444" stroke-width="1.2" stroke-dasharray="4 3" opacity="0.65"/>
      <rect x="403" y="313" width="140" height="42" rx="8" fill="none" stroke="#ef4444" stroke-width="1.2" stroke-dasharray="4 3" opacity="0.65"/>
    </svg>
  `);

  const checkoutAfter = svgToDataUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 420" width="640" height="420">
      <rect width="640" height="420" fill="#f8fafc"/>
      <rect x="0" y="0" width="640" height="48" fill="#ffffff"/>
      <line x1="0" y1="48" x2="640" y2="48" stroke="#e2e8f0" stroke-width="1"/>
      <text x="24" y="29" font-family="system-ui,sans-serif" font-size="14" font-weight="600" fill="#0f172a">Order Checkout</text>
      <text x="540" y="29" font-family="monospace" font-size="12" fill="#64748b">#ORD-4092</text>

      <!-- Card -->
      <rect x="72" y="80" width="496" height="296" rx="12" fill="#ffffff" stroke="#e2e8f0" stroke-width="1"/>
      <text x="100" y="116" font-family="system-ui,sans-serif" font-size="16" font-weight="600" fill="#0f172a">订单结算明细</text>
      <!-- Clean right-aligned status pill -->
      <rect x="462" y="99" width="78" height="22" rx="11" fill="#ecfdf5"/>
      <text x="501" y="114" text-anchor="middle" font-family="system-ui,sans-serif" font-size="11" font-weight="500" fill="#047857">优惠已生效</text>

      <line x1="100" y1="136" x2="540" y2="136" stroke="#f1f5f9" stroke-width="1"/>

      <!-- Tabular right-aligned rows -->
      <text x="100" y="168" font-family="system-ui,sans-serif" font-size="13" fill="#475569">Pro 工作区年付订阅（12 个月）</text>
      <text x="540" y="168" text-anchor="end" font-family="monospace" font-size="13" fill="#0f172a">¥1,280.00</text>

      <text x="100" y="200" font-family="system-ui,sans-serif" font-size="13" fill="#475569">额外协作成员席位 × 3</text>
      <text x="540" y="200" text-anchor="end" font-family="monospace" font-size="13" fill="#0f172a">¥360.00</text>

      <text x="100" y="232" font-family="system-ui,sans-serif" font-size="13" fill="#475569">早鸟折扣券 (EARLY20)</text>
      <text x="540" y="232" text-anchor="end" font-family="monospace" font-size="13" fill="#047857">-¥328.00</text>

      <line x1="100" y1="256" x2="540" y2="256" stroke="#e2e8f0" stroke-width="1"/>

      <!-- Clean total row -->
      <text x="100" y="290" font-family="system-ui,sans-serif" font-size="14" font-weight="600" fill="#0f172a">应付总额</text>
      <text x="540" y="292" text-anchor="end" font-family="monospace" font-size="22" font-weight="600" fill="#0f172a">¥1,312.00</text>

      <!-- Clean balanced action buttons -->
      <rect x="100" y="316" width="120" height="36" rx="6" fill="#ffffff" stroke="#cbd5e1"/>
      <text x="160" y="339" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" font-weight="500" fill="#334155">返回修改</text>

      <rect x="380" y="316" width="160" height="36" rx="6" fill="#1b6c80"/>
      <text x="460" y="339" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#ffffff">确认并前往支付</text>
    </svg>
  `);

  // Pair 2: 暗色侧边栏与筛选条（改前：长项目名与计数徽章重叠、输入框对比度不足；改后：清晰截断与层级）
  const sidebarBefore = svgToDataUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 420" width="640" height="420">
      <rect width="640" height="420" fill="#0f1115"/>
      <rect x="0" y="0" width="232" height="420" fill="#161920"/>
      <line x1="232" y1="0" x2="232" y2="420" stroke="#262b36" stroke-width="1"/>
      <!-- Low contrast search -->
      <rect x="16" y="18" width="200" height="32" rx="6" fill="#1a1e26" stroke="#232833"/>
      <text x="28" y="38" font-family="system-ui,sans-serif" font-size="12" fill="#333a47">搜索项目或分支...</text>

      <!-- Active item with colliding badge -->
      <rect x="12" y="68" width="208" height="34" rx="6" fill="#232a36"/>
      <text x="24" y="89" font-family="system-ui,sans-serif" font-size="13" fill="#f1f5f9">customer-analytics-pipeline-v2</text>
      <rect x="184" y="76" width="28" height="18" rx="9" fill="#334155"/>
      <text x="198" y="89" text-anchor="middle" font-family="monospace" font-size="11" fill="#e2e8f0">14</text>

      <text x="24" y="128" font-family="system-ui,sans-serif" font-size="13" fill="#94a3b8">billing-webhook-worker-service</text>
      <rect x="184" y="115" width="28" height="18" rx="9" fill="#1e293b"/>
      <text x="198" y="128" text-anchor="middle" font-family="monospace" font-size="11" fill="#94a3b8">3</text>

      <text x="24" y="166" font-family="system-ui,sans-serif" font-size="13" fill="#94a3b8">design-system-tokens</text>

      <!-- Main content area -->
      <text x="264" y="42" font-family="system-ui,sans-serif" font-size="18" font-weight="600" fill="#f8fafc">运行日志与状态</text>
      <rect x="264" y="68" width="344" height="112" rx="8" fill="#161920" stroke="#262b36"/>
      <text x="284" y="102" font-family="monospace" font-size="12" fill="#94a3b8">branch: feat/dark-nav-truncation</text>
      <text x="284" y="130" font-family="monospace" font-size="12" fill="#f87171">WARN: badge collides with long label</text>
      <text x="284" y="156" font-family="monospace" font-size="12" fill="#64748b">contrast ratio: 1.9:1 (fail AA)</text>

      <rect x="150" y="66" width="68" height="38" rx="4" fill="none" stroke="#ef4444" stroke-width="1.2" stroke-dasharray="4 3"/>
    </svg>
  `);

  const sidebarAfter = svgToDataUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 420" width="640" height="420">
      <rect width="640" height="420" fill="#0f1115"/>
      <rect x="0" y="0" width="232" height="420" fill="#161920"/>
      <line x1="232" y1="0" x2="232" y2="420" stroke="#262b36" stroke-width="1"/>
      <!-- Legible search input -->
      <rect x="16" y="18" width="200" height="32" rx="6" fill="#0f1115" stroke="#363d4d"/>
      <text x="28" y="38" font-family="system-ui,sans-serif" font-size="12" fill="#8b95a7">搜索项目或分支...</text>
      <rect x="184" y="25" width="24" height="18" rx="4" fill="#1e2430" stroke="#303848"/>
      <text x="196" y="38" text-anchor="middle" font-family="monospace" font-size="10" fill="#94a3b8">/</text>

      <!-- Active item cleanly truncated with safe gap -->
      <rect x="12" y="68" width="208" height="34" rx="6" fill="#1e2633" stroke="#2e3b4e"/>
      <text x="24" y="89" font-family="system-ui,sans-serif" font-size="13" font-weight="500" fill="#f8fafc">customer-analytics-pi...</text>
      <rect x="182" y="76" width="28" height="18" rx="9" fill="#0f3d38"/>
      <text x="196" y="89" text-anchor="middle" font-family="monospace" font-size="11" fill="#34d399">14</text>

      <text x="24" y="128" font-family="system-ui,sans-serif" font-size="13" fill="#a8b3c4">billing-webhook-work...</text>
      <rect x="182" y="115" width="28" height="18" rx="9" fill="#1f2530"/>
      <text x="196" y="128" text-anchor="middle" font-family="monospace" font-size="11" fill="#94a3b8">3</text>

      <text x="24" y="166" font-family="system-ui,sans-serif" font-size="13" fill="#a8b3c4">design-system-tokens</text>

      <!-- Main content area -->
      <text x="264" y="42" font-family="system-ui,sans-serif" font-size="18" font-weight="600" fill="#f8fafc">运行日志与状态</text>
      <rect x="264" y="68" width="344" height="112" rx="8" fill="#161920" stroke="#262b36"/>
      <text x="284" y="102" font-family="monospace" font-size="12" fill="#cbd5e1">branch: feat/dark-nav-truncation</text>
      <text x="284" y="130" font-family="monospace" font-size="12" fill="#34d399">PASS: flex min-w-0 + text-ellipsis</text>
      <text x="284" y="156" font-family="monospace" font-size="12" fill="#94a3b8">contrast ratio: 5.4:1 (AA pass)</text>
    </svg>
  `);

  // Pair 3: 移动端顶栏（URL 预览模式示例）
  const mobileBefore = svgToDataUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 420" width="640" height="420">
      <rect width="640" height="420" fill="#f1f5f9"/>
      <rect x="180" y="24" width="280" height="372" rx="22" fill="#ffffff" stroke="#cbd5e1" stroke-width="2"/>
      <!-- Overflowing nav tabs -->
      <rect x="180" y="24" width="280" height="52" rx="22" fill="#ffffff"/>
      <line x1="180" y1="76" x2="460" y2="76" stroke="#e2e8f0"/>
      <text x="196" y="55" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">全部订单</text>
      <text x="262" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#64748b">待审核</text>
      <text x="316" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#64748b">已完成</text>
      <text x="370" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#64748b">异常退回</text>
      <text x="434" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#ef4444">导出</text>
      <rect x="424" y="34" width="44" height="32" rx="4" fill="none" stroke="#ef4444" stroke-dasharray="3 2"/>

      <rect x="200" y="96" width="240" height="84" rx="8" fill="#f8fafc" stroke="#e2e8f0"/>
      <text x="216" y="124" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">SO-20261219-018</text>
      <text x="216" y="150" font-family="monospace" font-size="12" fill="#64748b">¥4,200.00 · 待核对</text>
      <rect x="200" y="196" width="240" height="84" rx="8" fill="#f8fafc" stroke="#e2e8f0"/>
      <text x="216" y="224" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">SO-20261219-019</text>
      <text x="216" y="250" font-family="monospace" font-size="12" fill="#64748b">¥890.00 · 待核对</text>
    </svg>
  `);

  const mobileAfter = svgToDataUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 420" width="640" height="420">
      <rect width="640" height="420" fill="#f1f5f9"/>
      <rect x="180" y="24" width="280" height="372" rx="22" fill="#ffffff" stroke="#cbd5e1" stroke-width="2"/>
      <!-- Clean scrollable tab strip + action icon -->
      <rect x="180" y="24" width="280" height="52" rx="22" fill="#ffffff"/>
      <line x1="180" y1="76" x2="460" y2="76" stroke="#e2e8f0"/>
      <text x="196" y="55" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#1b6c80">全部</text>
      <line x1="196" y1="75" x2="224" y2="75" stroke="#1b6c80" stroke-width="2"/>
      <text x="242" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#64748b">待审核</text>
      <text x="298" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#64748b">已完成</text>
      <text x="354" y="55" font-family="system-ui,sans-serif" font-size="13" fill="#64748b">退回</text>
      <rect x="412" y="38" width="32" height="26" rx="6" fill="#f1f5f9" stroke="#cbd5e1"/>
      <text x="428" y="55" text-anchor="middle" font-family="system-ui,sans-serif" font-size="11" fill="#334155">···</text>

      <rect x="200" y="96" width="240" height="84" rx="8" fill="#ffffff" stroke="#e2e8f0"/>
      <text x="216" y="124" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">SO-20261219-018</text>
      <text x="216" y="150" font-family="monospace" font-size="12" fill="#64748b">¥4,200.00 · 待核对</text>
      <rect x="200" y="196" width="240" height="84" rx="8" fill="#ffffff" stroke="#e2e8f0"/>
      <text x="216" y="224" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">SO-20261219-019</text>
      <text x="216" y="250" font-family="monospace" font-size="12" fill="#64748b">¥890.00 · 待核对</text>
    </svg>
  `);

  const prototypeHtmlDoc = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  body { font-family: "IBM Plex Sans", system-ui, sans-serif; background: #f8fafc; color: #0f172a; padding: 24px; }
  .bar { display: flex; justify-content: space-between; align-items: center; margin-bottom: 18px; }
  .bar h2 { font-size: 16px; font-weight: 600; }
  .filters { display: flex; gap: 8px; }
  .chip { padding: 6px 12px; border-radius: 6px; border: 1px solid #d5dbe3; background: #fff; font-size: 12px; cursor: pointer; color: #334155; }
  .chip.active { background: #1b6c80; border-color: #1b6c80; color: #fff; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 12px; }
  .card { background: #fff; border: 1px solid #e2e8f0; border-radius: 8px; padding: 14px; }
  .card h3 { font-size: 14px; font-weight: 600; margin-bottom: 6px; }
  .meta { font-family: monospace; font-size: 11px; color: #64748b; margin-bottom: 10px; }
  .badge { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 11px; background: #ecfdf5; color: #047857; }
  .badge.warn { background: #fffbeb; color: #92400e; }
</style>
</head>
<body>
  <div class="bar">
    <h2>模型路由策略预览（可交互原型）</h2>
    <div class="filters">
      <button class="chip active" onclick="filter('all', this)">全部 (4)</button>
      <button class="chip" onclick="filter('active', this)">已启用 (3)</button>
      <button class="chip" onclick="filter('draft', this)">草稿 (1)</button>
    </div>
  </div>
  <div class="grid" id="grid">
    <div class="card" data-state="active"><h3>主对话 · 均衡路由</h3><div class="meta">p95 1.4s · fallback: 2</div><span class="badge">已启用</span></div>
    <div class="card" data-state="active"><h3>代码审查 · 高精度</h3><div class="meta">p95 3.1s · fallback: 1</div><span class="badge">已启用</span></div>
    <div class="card" data-state="active"><h3>摘要提取 · 低成本</h3><div class="meta">p95 0.6s · fallback: 2</div><span class="badge">已启用</span></div>
    <div class="card" data-state="draft"><h3>视觉对比 · 多模态</h3><div class="meta">p95 2.2s · draft</div><span class="badge warn">草稿</span></div>
  </div>
  <script>
    function filter(state, el) {
      document.querySelectorAll('.chip').forEach(c => c.classList.remove('active'));
      el.classList.add('active');
      document.querySelectorAll('.card').forEach(card => {
        card.style.display = (state === 'all' || card.dataset.state === state) ? 'block' : 'none';
      });
    }
  </script>
</body>
</html>`;

  const items = [
    {
      id: "rev-041",
      kind: "visual-diff",
      title: "结算卡片对齐与暗色侧栏溢出修复",
      project: "apps/portal-web",
      source: "claude-code (MCP)",
      waiting: true,
      createdAt: "18:42",
      status: "pending",
      summary: "修复了 3 处界面视觉缺陷：金额改为 tabular-nums 右对齐、侧栏长标题增加 min-w-0 截断并提升搜索框对比度、移动端顶栏收拢溢出按钮。",
      issueUrl: "https://example.invalid/org/portal-web/issues/418",
      pairs: [
        {
          id: "pair-checkout",
          label: "结算摘要卡片",
          refType: "path",
          beforeRef: "/tmp/verify-418/checkout-before.png",
          afterRef: "/tmp/verify-418/checkout-after.png",
          dimensions: "1280 × 840",
          beforeImg: checkoutBefore,
          afterImg: checkoutAfter,
          note: "右对齐金额与主按钮单行化"
        },
        {
          id: "pair-sidebar",
          label: "暗色侧边栏截断",
          refType: "path",
          beforeRef: "/tmp/verify-418/sidebar-before.png",
          afterRef: "/tmp/verify-418/sidebar-after.png",
          dimensions: "1280 × 840",
          beforeImg: sidebarBefore,
          afterImg: sidebarAfter,
          note: "长项目名省略号 + 徽章防重叠"
        },
        {
          id: "pair-mobile",
          label: "移动端订单顶栏",
          refType: "url",
          beforeRef: "https://staging.example.invalid/orders?v=before",
          afterRef: "http://127.0.0.1:5173/orders",
          dimensions: "390 × 844",
          beforeImg: mobileBefore,
          afterImg: mobileAfter,
          note: "URL 链接对比模式示例（无本地文件副本）"
        }
      ]
    },
    {
      id: "rev-042",
      kind: "prototype",
      title: "模型路由策略配置页交互原型",
      project: "apps/gateway-ui",
      source: "abench push --wait",
      waiting: true,
      createdAt: "18:27",
      status: "pending",
      summary: "按扁平卡片 + 顶部分类筛选重构了路由策略总览，直接引用本地 dev server URL，支持桌面/移动视口实时验收。",
      refType: "url",
      url: "http://127.0.0.1:5173/preview/model-routing",
      htmlSrcDoc: prototypeHtmlDoc
    },
    {
      id: "rev-043",
      kind: "question",
      title: "跨 Tailscale 访问鉴权策略拍板",
      project: "agents/agent-bench",
      source: "codex (CLI)",
      waiting: false,
      createdAt: "17:55",
      status: "pending",
      summary: "服务端监听非 127.0.0.1 地址时，需要确定首次免输密码登录与静态资源读取的最小鉴权方式。",
      body: [
        "当前本地路径引用代理接口 `/api/assets/:itemId/:assetId` 会按需读取宿主机磁盘文件。",
        "为了防止 Tailscale 同网段其他设备在未授权情况下枚举访问，推荐采用以下最小方案：",
        "1. 仅绑定 `127.0.0.1` 时默认免鉴权，零摩擦；",
        "2. 监听 Tailnet / `0.0.0.0` 时自动生成持久化 Token，首次点开带 `?token=...` 的链接自动种下 `HttpOnly + SameSite=Lax` Cookie 并立即跳转清除 URL 参数。"
      ],
      options: [
        { key: "token-cookie", label: "采用首次 URL Token 自动种 Cookie（推荐）", desc: "Windows 浏览器点一次即可长期免登，CLI 与 MCP 走 Authorization Bearer Header" },
        { key: "header-only", label: "仅允许 Bearer Token Header，网页手动输入一次", desc: "URL 永远不携带一次性登录参数，首次打开页面弹窗粘贴一次 Token" },
        { key: "tailscale-whois", label: "额外校验 Tailscale LocalAPI WhoIs 身份", desc: "仅限本人 Tailnet 账号访问，但增加 Tailscale 守护进程强依赖" }
      ]
    },
    {
      id: "rev-039",
      kind: "visual-diff",
      title: "文档站代码块复制按钮定位",
      project: "apps/sitehub",
      source: "abench push",
      waiting: false,
      createdAt: "15:10",
      status: "approved",
      summary: "已通过验收：右上角复制按钮不再遮挡长命令第一行。",
      issueUrl: "https://example.invalid/org/sitehub/issues/92",
      pairs: [
        {
          id: "pair-code",
          label: "代码块工具条",
          refType: "path",
          beforeRef: "/tmp/verify-92/code-before.png",
          afterRef: "/tmp/verify-92/code-after.png",
          dimensions: "1280 × 840",
          beforeImg: checkoutBefore,
          afterImg: checkoutAfter,
          note: "已验收通过"
        }
      ],
      feedback: {
        decision: "approved",
        comment: "对齐很干净，可以直接合入。",
        decidedAt: "15:18"
      }
    }
  ];

  // V1.1 工作区观测数据（全部由真实数组计算，保证数字一致）
  const telemetry = {
    workspace: "dev-workspace",
    windowDays: 30,
    fernflowVersion: "0.4.0",
    tasks: [
      { dir: "12-19-ai-hitl-workbench", scope: "agents", status: "in_progress", priority: "P1", title: "agent-bench 本地 AI 研发工作台" },
      { dir: "12-19-fernflow-hub-merge-migration", scope: "agents", status: "planning", priority: "P1", title: "FernFlow 多父仓历史任务合并导入命令" },
      { dir: "12-17-mac-mini-sync", scope: "workspace", status: "in_progress", priority: "P2", title: "多机工作区同步与健康巡检" },
      { dir: "12-19-fernflow-runtime-telemetry", scope: "agents", status: "completed", priority: "P1", title: "FernFlow 运行期调用记录与统计底座" },
      { dir: "12-19-fernflow-spec-hygiene", scope: "agents", status: "completed", priority: "P1", title: "FernFlow Spec 清洗与防腐化增强" }
    ],
    commands: [
      { cmd: "context", calls: 148, failed: 2, avgMs: 28 },
      { cmd: "spec match", calls: 94, failed: 0, avgMs: 19 },
      { cmd: "list", calls: 86, failed: 0, avgMs: 14 },
      { cmd: "update", calls: 61, failed: 4, avgMs: 22 },
      { cmd: "spec audit", calls: 18, failed: 0, avgMs: 47 }
    ],
    specs: [
      { path: "shared/git-hooks.md", hits: 42, bytes: 8420, status: "healthy" },
      { path: "agents/fernflow-cli.md", hits: 31, bytes: 12180, status: "healthy" },
      { path: "frontend/design-tokens.md", hits: 19, bytes: 24960, status: "oversized" },
      { path: "legacy/deploy-notes.md", hits: 0, bytes: 6340, status: "zombie" }
    ],
    skills: [
      { name: "fern-flow", scope: "project", version: "0.4.0", fired: 407, status: "active" },
      { name: "code-simplifier", scope: "recommended", version: "local", fired: 26, status: "active" },
      { name: "dev-docs-site", scope: "workspace", version: "local", fired: 12, status: "active" },
      { name: "project-standards", scope: "recommended", version: "local", fired: 19, status: "active" }
    ]
  };

  return { items, telemetry };
})();
