package desktop

import (
	"encoding/json"
	"strings"
)

// renderSetupPage 生成纯标准 HTTP + JS 的桌面连接与本地缓存管理页面（严格零 Wails JS 绑定）。
// 色板与字体遵循 DESIGN.md（Sheet 浅色纸面 / Darkroom 深灰暗房自动跟随系统）。
func renderSetupPage(initial Snapshot) string {
	initialJSON, _ := json.Marshal(initial)
	escapedJSON := strings.ReplaceAll(string(initialJSON), "</", `<\/`)

	return `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>连接与缓存设置 — askify</title>
  <style>
    :root {
      --askify-bg: #f4f2ee;
      --askify-surface: #fbfaf8;
      --askify-surface-2: #edeae3;
      --askify-border: #e3dfd7;
      --askify-ink: #131518;
      --askify-muted: #5c616a;
      --askify-accent: #1b6c80;
      --askify-accent-soft: rgba(27, 108, 128, 0.12);
      --askify-ok: #1f7a4d;
      --askify-warn: #b35c1e;
      --askify-err: #b83227;
      --askify-shadow: 0 1px 2px rgba(19, 21, 24, 0.05), 0 8px 24px rgba(19, 21, 24, 0.04);
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --askify-bg: #111316;
        --askify-surface: #181b20;
        --askify-surface-2: #21252c;
        --askify-border: #2b303a;
        --askify-ink: #eef0f3;
        --askify-muted: #98a0ad;
        --askify-accent: #4fb3cc;
        --askify-accent-soft: rgba(79, 179, 204, 0.14);
        --askify-ok: #3dbb7a;
        --askify-warn: #e59347;
        --askify-err: #eb665b;
        --askify-shadow: 0 1px 2px rgba(0, 0, 0, 0.35), 0 10px 28px rgba(0, 0, 0, 0.25);
      }
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      background: var(--askify-bg);
      color: var(--askify-ink);
      font-family: "IBM Plex Sans", "PingFang SC", "Microsoft YaHei", -apple-system, BlinkMacSystemFont, sans-serif;
      font-size: 14px;
      line-height: 1.55;
      -webkit-font-smoothing: antialiased;
    }
    .wrap {
      max-width: 780px;
      margin: 0 auto;
      padding: 32px 20px 56px;
    }
    .winbar {
      display: none;
      position: sticky;
      top: 0;
      z-index: 40;
      height: 38px;
      background: var(--askify-surface);
      border-bottom: 1px solid var(--askify-border);
      align-items: center;
      justify-content: space-between;
      user-select: none;
      -webkit-user-select: none;
    }
    .winbar.show {
      display: flex;
    }
    .winbar.mac {
      padding-left: 78px;
    }
    .winbar-drag {
      flex: 1;
      height: 100%;
      display: flex;
      align-items: center;
      gap: 8px;
      padding: 0 12px;
      font-size: 12px;
      font-weight: 600;
      color: var(--askify-muted);
      cursor: default;
    }
    .winbar-logo {
      width: 20px;
      height: 20px;
      border-radius: 5px;
      background: var(--askify-accent);
      color: #fff;
      display: grid;
      place-items: center;
      font-family: "IBM Plex Mono", ui-monospace, monospace;
      font-size: 10px;
      font-weight: 700;
    }
    .winbar-controls {
      display: inline-flex;
      align-items: stretch;
      height: 100%;
    }
    .winbar-btn {
      width: 44px;
      height: 100%;
      padding: 0;
      border: none;
      border-radius: 0;
      background: transparent;
      color: var(--askify-muted);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      cursor: pointer;
      transition: background 0.12s ease, color 0.12s ease;
    }
    .winbar-btn:hover {
      border-color: transparent;
      background: var(--askify-surface-2);
      color: var(--askify-ink);
    }
    .winbar-btn.close:hover {
      background: #e81123;
      color: #fff;
    }
    .header {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 16px;
      margin-bottom: 24px;
    }
    .brand {
      display: flex;
      align-items: center;
      gap: 12px;
    }
    .logo {
      width: 36px;
      height: 36px;
      border-radius: 10px;
      background: var(--askify-accent);
      color: #fff;
      display: grid;
      place-items: center;
      font-weight: 700;
      font-family: "IBM Plex Mono", ui-monospace, monospace;
      font-size: 15px;
      letter-spacing: -0.04em;
    }
    h1 {
      margin: 0;
      font-size: 20px;
      font-weight: 650;
      letter-spacing: -0.02em;
    }
    .subtitle {
      margin: 2px 0 0;
      color: var(--askify-muted);
      font-size: 13px;
    }
    .pill {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      padding: 4px 10px;
      border-radius: 999px;
      font-size: 12px;
      font-weight: 600;
      background: var(--askify-surface-2);
      color: var(--askify-muted);
      border: 1px solid var(--askify-border);
    }
    .pill.ok { color: var(--askify-ok); border-color: color-mix(in srgb, var(--askify-ok) 35%, transparent); }
    .pill.warn { color: var(--askify-warn); border-color: color-mix(in srgb, var(--askify-warn) 35%, transparent); }
    .pill.err { color: var(--askify-err); border-color: color-mix(in srgb, var(--askify-err) 35%, transparent); }
    .dot {
      width: 7px;
      height: 7px;
      border-radius: 50%;
      background: currentColor;
    }
    .alert {
      display: none;
      margin-bottom: 16px;
      padding: 12px 14px;
      border-radius: 10px;
      font-size: 13px;
      border: 1px solid var(--askify-border);
      background: var(--askify-surface);
    }
    .alert.show { display: block; }
    .alert.err { border-color: var(--askify-err); color: var(--askify-err); }
    .alert.ok { border-color: var(--askify-ok); color: var(--askify-ok); }
    .grid {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 16px;
    }
    @media (max-width: 680px) {
      .grid { grid-template-columns: 1fr; }
    }
    .card {
      background: var(--askify-surface);
      border: 1px solid var(--askify-border);
      border-radius: 14px;
      padding: 18px 20px;
      box-shadow: var(--askify-shadow);
    }
    .card.full { grid-column: 1 / -1; }
    .card h2 {
      margin: 0 0 6px;
      font-size: 15px;
      font-weight: 650;
    }
    .desc {
      margin: 0 0 14px;
      font-size: 13px;
      color: var(--askify-muted);
    }
    .field { margin-bottom: 12px; }
    .field label {
      display: block;
      font-size: 12px;
      font-weight: 600;
      color: var(--askify-muted);
      margin-bottom: 5px;
    }
    .field input {
      width: 100%;
      padding: 9px 11px;
      border-radius: 8px;
      border: 1px solid var(--askify-border);
      background: var(--askify-bg);
      color: var(--askify-ink);
      font-size: 13px;
      font-family: "IBM Plex Mono", ui-monospace, monospace;
      outline: none;
    }
    .field input:focus {
      border-color: var(--askify-accent);
      box-shadow: 0 0 0 3px var(--askify-accent-soft);
    }
    .btn-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px;
      margin-top: 14px;
    }
    button, a.btn {
      appearance: none;
      border: 1px solid var(--askify-border);
      background: var(--askify-surface-2);
      color: var(--askify-ink);
      border-radius: 9px;
      padding: 8px 14px;
      font-size: 13px;
      font-weight: 600;
      cursor: pointer;
      text-decoration: none;
      display: inline-flex;
      align-items: center;
      gap: 6px;
      transition: opacity 0.15s ease, border-color 0.15s ease;
    }
    button:hover:not(:disabled), a.btn:hover { border-color: var(--askify-accent); }
    button:disabled { opacity: 0.55; cursor: not-allowed; }
    button.primary, a.btn.primary {
      background: var(--askify-accent);
      border-color: var(--askify-accent);
      color: #fff;
    }
    .meta-grid {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: 10px;
      margin: 12px 0;
    }
    @media (max-width: 560px) {
      .meta-grid { grid-template-columns: 1fr; }
    }
    .stat {
      background: var(--askify-bg);
      border: 1px solid var(--askify-border);
      border-radius: 10px;
      padding: 10px 12px;
    }
    .stat .k {
      font-size: 11px;
      color: var(--askify-muted);
      margin-bottom: 3px;
    }
    .stat .v {
      font-family: "IBM Plex Mono", ui-monospace, monospace;
      font-size: 14px;
      font-weight: 600;
      font-variant-numeric: tabular-nums;
      word-break: break-all;
    }
    .bar {
      height: 6px;
      background: var(--askify-surface-2);
      border-radius: 999px;
      overflow: hidden;
      margin: 8px 0 4px;
    }
    .bar > span {
      display: block;
      height: 100%;
      background: var(--askify-accent);
      width: 0%;
      transition: width 0.25s ease;
    }
    .mono {
      font-family: "IBM Plex Mono", ui-monospace, monospace;
      font-size: 12px;
      color: var(--askify-muted);
      word-break: break-all;
    }
    .toggle-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      padding: 8px 0;
      border-top: 1px solid var(--askify-border);
    }
    .toggle-row:first-of-type { border-top: none; padding-top: 2px; }
  </style>
</head>
<body>
  <div id="winbar" class="winbar">
    <div id="winbarDrag" class="winbar-drag">
      <span class="winbar-logo">ab</span>
      <span>askify 桌面端 · 连接与缓存设置</span>
    </div>
    <div id="winbarControls" class="winbar-controls">
      <button id="winMinBtn" class="winbar-btn" type="button" title="最小化" aria-label="最小化">
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M1 5.5H9" stroke="currentColor" stroke-width="1" shape-rendering="crispEdges" />
        </svg>
      </button>
      <button id="winMaxBtn" class="winbar-btn" type="button" title="最大化 / 还原" aria-label="最大化 / 还原">
        <svg id="winMaxIcon" width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <rect x="1.5" y="1.5" width="7" height="7" stroke="currentColor" stroke-width="1" shape-rendering="crispEdges" />
        </svg>
      </button>
      <button id="winCloseBtn" class="winbar-btn close" type="button" title="关闭窗口" aria-label="关闭窗口">
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M1.5 1.5L8.5 8.5M8.5 1.5L1.5 8.5" stroke="currentColor" stroke-width="1.15" stroke-linecap="square" />
        </svg>
      </button>
    </div>
  </div>
  <div class="wrap">
    <div class="header">
      <div class="brand">
        <div class="logo">ab</div>
        <div>
          <h1>askify 桌面端</h1>
          <p class="subtitle">连接模式切换与内容寻址本地磁盘缓存</p>
        </div>
      </div>
      <div class="btn-row" style="margin-top:0">
        <span id="statusPill" class="pill"><span class="dot"></span><span id="statusText">初始化中</span></span>
        <a id="openWorkbenchBtn" class="btn primary" href="/" style="display:none">进入工作台</a>
      </div>
    </div>

    <div id="alertBox" class="alert"></div>

    <div class="grid">
      <section class="card">
        <h2>远端控制面模式</h2>
        <p class="desc">连接自托管中心服（支持单人 Token 与团队多用户实例），自动识别认证模式并缓存大体积资产。</p>
        <form id="remoteForm">
          <div class="field">
            <label for="serverInput">服务端地址</label>
            <div style="display:flex;gap:8px">
              <input id="serverInput" type="url" placeholder="http://127.0.0.1:4173" required style="flex:1" />
              <button id="probeServerBtn" type="button" style="white-space:nowrap">检测模式</button>
            </div>
            <div id="probeHint" class="mono" style="margin-top:6px;display:none"></div>
          </div>
          <div id="multiUserAuthBox" style="display:none">
            <div class="btn-row" style="margin-top:6px;margin-bottom:10px">
              <button id="authTabPassword" type="button" class="primary" style="padding:5px 10px;font-size:12px">账号密码登录</button>
              <button id="authTabToken" type="button" style="padding:5px 10px;font-size:12px">粘贴个人 PAT</button>
              <button id="dingtalkLoginBtn" type="button" style="padding:5px 10px;font-size:12px;display:none">钉钉一键登录</button>
            </div>
            <div id="passwordFields">
              <div class="field">
                <label for="usernameInput">用户名</label>
                <input id="usernameInput" type="text" autocomplete="username" placeholder="输入团队账号用户名" />
              </div>
              <div class="field">
                <label for="passwordInput">密码</label>
                <input id="passwordInput" type="password" autocomplete="current-password" placeholder="输入登录密码（自动签发设备 PAT）" />
              </div>
            </div>
          </div>
          <div id="tokenFieldWrap" class="field">
            <label for="tokenInput" id="tokenInputLabel">访问 Token（留空保持已保存凭据）</label>
            <input id="tokenInput" type="password" autocomplete="off" placeholder="输入 ASKIFY_TOKEN 或个人 PAT" />
          </div>
          <div class="btn-row">
            <button id="remoteSubmitBtn" class="primary" type="submit">连接并保存</button>
            <button id="openInitBrowserBtn" type="button" style="display:none">在浏览器完成首次初始化</button>
          </div>
        </form>
      </section>

      <section class="card">
        <h2>本机单机模式</h2>
        <p class="desc">优先复用本机运行中的 <code>askify serve</code>；未启动时自动在桌面进程内拉起本地控制面，零外部依赖。</p>
        <div class="stat" style="margin-bottom:12px">
          <div class="k">本机默认监听地址</div>
          <div id="localListenVal" class="v">127.0.0.1:4173</div>
        </div>
        <div class="stat" style="margin-bottom:12px">
          <div class="k">当前活跃目标</div>
          <div id="activeTargetVal" class="v">—</div>
        </div>
        <div class="btn-row">
          <button id="localSwitchBtn" type="button">切换到本机模式</button>
        </div>
      </section>

      <section class="card full">
        <h2>内容寻址本地磁盘缓存（SHA-256 + LRU）</h2>
        <p class="desc">自动拦截 <code>/api/blobs/*</code>（图片、3D 模型、视频、HTML 原型），二次打开与弱网/离线回看零等待并支持 Range 分段拖拽。</p>
        <div class="meta-grid">
          <div class="stat">
            <div class="k">已用空间 / 上限</div>
            <div id="cacheUsageVal" class="v">0 B / 2 GiB</div>
          </div>
          <div class="stat">
            <div class="k">缓存条目数</div>
            <div id="cacheCountVal" class="v">0</div>
          </div>
          <div class="stat">
            <div class="k">命中 / 回源</div>
            <div id="cacheHitVal" class="v">0 / 0</div>
          </div>
        </div>
        <div class="bar"><span id="cacheBar"></span></div>
        <div class="mono" id="cacheDirVal">缓存目录：—</div>
        <div class="btn-row">
          <label for="cacheMaxInput" class="mono" style="color:var(--askify-ink);font-weight:600">容量上限 (MB)</label>
          <input id="cacheMaxInput" type="number" min="64" max="65536" step="128" style="width:110px;padding:7px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px" />
          <button id="saveCacheMaxBtn" type="button">保存上限</button>
          <button id="clearCacheBtn" type="button">清空本地缓存</button>
          <button id="refreshBtn" type="button">刷新状态</button>
        </div>
      </section>

      <section class="card full">
        <h2>桌面弹窗与原生行为</h2>
        <div class="toggle-row">
          <div>
            <strong>桌面置顶自绘弹窗</strong>
            <div class="mono">新待审条目或 askify notify 到达时，弹出置顶浮窗（支持快捷回复与音效，不受系统勿扰静音影响）</div>
          </div>
          <select id="popupModeSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="background">仅主窗后台/失焦时弹出（推荐）</option>
            <option value="always">始终弹出</option>
            <option value="off">关闭自绘弹窗</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>大窗打开载体</strong>
            <div class="mono">查看交互原型、截图对比等富内容时的默认打开方式</div>
          </div>
          <select id="largeTargetSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="desktop_max">桌面端大窗（自动最大化 · 推荐）</option>
            <option value="desktop_normal">桌面端大窗（记住上次尺寸）</option>
            <option value="browser">系统默认浏览器新标签</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>大小窗分流策略</strong>
            <div class="mono">智能分流可让纯文字单题秒回、富内容直接一步进大窗</div>
          </div>
          <select id="splitPolicySelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="smart">智能分流（推荐）</option>
            <option value="always_large">始终直接开大窗 / 浏览器</option>
            <option value="always_small">始终聚焦小窗</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>新待办打断方式</strong>
            <div class="mono">控制来新待办时直接平滑弹出还是先在托盘角轻通知</div>
          </div>
          <select id="interruptModeSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="direct">直接平滑弹出（推荐）</option>
            <option value="toast_first">先托盘轻通知，点击再展开</option>
            <option value="urgent_only">仅高优/紧急直接弹出</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>窗口入场动效</strong>
            <div class="mono">基于 GPU 合成层的入场过渡，缓解窗口出现时的视觉突兀</div>
          </div>
          <select id="motionStyleSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="tray">托盘角投影舒展（推荐）</option>
            <option value="center">居中轻弹淡入</option>
            <option value="none">关闭窗口入场动效</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>提问 / 待审弹窗位置</strong>
            <div class="mono">Ask 提问与审阅确认弹窗默认居中展示，可按需调整到屏幕任意九宫格区域</div>
          </div>
          <select id="askPopupPosSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="top-left">左上角</option>
            <option value="top-center">顶部居中</option>
            <option value="top-right">右上角</option>
            <option value="center-left">左侧居中</option>
            <option value="center">屏幕正中（默认）</option>
            <option value="center-right">右侧居中</option>
            <option value="bottom-left">左下角</option>
            <option value="bottom-center">底部居中</option>
            <option value="bottom-right">右下角</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>单向通知弹窗位置</strong>
            <div class="mono">askify notify 轻提醒贴合系统通知习惯（Windows 默认右下角，macOS/Linux 默认右上角）</div>
          </div>
          <select id="notifyPopupPosSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="top-left">左上角</option>
            <option value="top-center">顶部居中</option>
            <option value="top-right">右上角</option>
            <option value="center-left">左侧居中</option>
            <option value="center">屏幕正中</option>
            <option value="center-right">右侧居中</option>
            <option value="bottom-left">左下角</option>
            <option value="bottom-center">底部居中</option>
            <option value="bottom-right">右下角</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>操作系统原生通知</strong>
            <div class="mono">新待审条目或单向通知入队时发送系统通知，点击直达对应条目</div>
          </div>
          <input id="notifyToggle" type="checkbox" />
        </div>
        <div class="toggle-row">
          <div>
            <strong>关闭主窗口后驻留系统托盘</strong>
            <div class="mono">避免误关窗口错过 Agent 提问，可在托盘菜单随时退出</div>
          </div>
          <input id="trayToggle" type="checkbox" />
        </div>
        <div class="btn-row">
          <button id="testAskPopupBtn" class="primary" type="button">测试提问弹窗</button>
          <button id="testNotifyPopupBtn" type="button">测试通知弹窗</button>
        </div>
      </section>

      <section class="card full">
        <h2>后台内存模式（可选低内存模式）</h2>
        <p class="desc">默认「常驻极速」保留主窗与弹窗 WebView 确保秒开；希望降低常驻内存时，可切换为「闲置自动释放」「关闭即释放」或「极简浏览器（0 WebView）」，后台纯 Go 托盘、SSE 监听与系统原生通知均照常运行。</p>
        <div class="toggle-row">
          <div>
            <strong>后台内存模式</strong>
            <div class="mono">主窗与弹窗 WebView 回收策略；「极简浏览器」永不创建 WebView，全部走系统默认浏览器</div>
          </div>
          <select id="bgMemoryModeSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="keep">常驻极速（保留窗口 · 默认）</option>
            <option value="idle">闲置自动释放</option>
            <option value="aggressive">关闭即释放</option>
            <option value="browser_only">极简浏览器（0 WebView）</option>
          </select>
        </div>
        <div id="idleReleaseRow" class="toggle-row" style="display:none">
          <div>
            <strong>隐藏后闲置释放时长</strong>
            <div class="mono">仅「闲置自动释放」模式生效，超时后自动回收隐藏的 WebView 底座</div>
          </div>
          <select id="idleReleaseMinsSelect" style="padding:6px 10px;border-radius:8px;border:1px solid var(--askify-border);background:var(--askify-bg);color:var(--askify-ink);font-size:13px">
            <option value="2">2 分钟</option>
            <option value="5">5 分钟</option>
            <option value="15">15 分钟</option>
            <option value="30">30 分钟</option>
          </select>
        </div>
        <div class="toggle-row">
          <div>
            <strong>弹窗闲置自动回收</strong>
            <div class="mono">置顶弹窗隐藏无新通知时自动回收弹窗 WebView（闲置模式 3 分钟 / 关闭即释放 30 秒）</div>
          </div>
          <input id="popupIdleReleaseToggle" type="checkbox" />
        </div>
        <div class="btn-row">
          <button id="releaseMemoryBtn" type="button">立即释放闲置内存</button>
        </div>
      </section>
    </div>
  </div>

  <script>
    const INITIAL = ` + escapedJSON + `;

    function fmtBytes(n) {
      if (!n || n <= 0) return '0 B';
      const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
      let v = n, i = 0;
      while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
      return (i === 0 ? Math.round(v) : v.toFixed(1)) + ' ' + units[i];
    }

    function showAlert(kind, msg) {
      const box = document.getElementById('alertBox');
      if (!msg) { box.className = 'alert'; box.textContent = ''; return; }
      box.className = 'alert show ' + kind;
      box.textContent = msg;
    }

    function render(snap) {
      const pill = document.getElementById('statusPill');
      const statusText = document.getElementById('statusText');
      const openBtn = document.getElementById('openWorkbenchBtn');

      if (snap.state === 'connected') {
        pill.className = 'pill ok';
        const kindLabel = snap.mode === 'local'
          ? (snap.local_kind === 'attached' ? '本机（已复用）' : '本机（内嵌）')
          : '远端已连接';
        statusText.textContent = kindLabel + (snap.pending_count > 0 ? ' · ' + snap.pending_count + ' 待办' : '');
        openBtn.style.display = 'inline-flex';
      } else if (snap.state === 'setup') {
        pill.className = 'pill warn';
        statusText.textContent = '等待连接配置';
        openBtn.style.display = 'none';
      } else {
        pill.className = 'pill err';
        statusText.textContent = '连接异常';
        openBtn.style.display = 'none';
      }

      if (snap.last_error) {
        showAlert('err', snap.last_error);
      }

      const serverInput = document.getElementById('serverInput');
      if (!serverInput.value && snap.remote_url) {
        serverInput.value = snap.remote_url;
      }
      const tokenInput = document.getElementById('tokenInput');
      tokenInput.placeholder = snap.has_token ? '已保存访问 Token（留空保持不变）' : '输入 ASKIFY_TOKEN（无鉴权可留空）';

      document.getElementById('localListenVal').textContent = snap.local_listen || '127.0.0.1:4173';
      document.getElementById('activeTargetVal').textContent = snap.target_url || '未连接';

      const c = snap.cache || {};
      const used = c.total_bytes || 0;
      const max = c.max_bytes || (2 * 1024 * 1024 * 1024);
      document.getElementById('cacheUsageVal').textContent = fmtBytes(used) + ' / ' + fmtBytes(max);
      document.getElementById('cacheCountVal').textContent = String(c.entry_count || 0);
      document.getElementById('cacheHitVal').textContent = (c.hits || 0) + ' / ' + (c.misses || 0);
      document.getElementById('cacheDirVal').textContent = '缓存目录：' + (c.dir || '—');
      const pct = max > 0 ? Math.min(100, (used / max) * 100) : 0;
      document.getElementById('cacheBar').style.width = pct.toFixed(1) + '%';

      const cacheMaxInput = document.getElementById('cacheMaxInput');
      if (cacheMaxInput && document.activeElement !== cacheMaxInput) {
        cacheMaxInput.value = String(snap.cache_max_mb || Math.round(max / (1024 * 1024)) || 2048);
      }

      document.getElementById('notifyToggle').checked = !!snap.notify_enabled;
      document.getElementById('trayToggle').checked = !!snap.close_to_tray;
      document.getElementById('popupModeSelect').value = snap.popup_mode || 'background';
      document.getElementById('largeTargetSelect').value = snap.large_window_target || 'desktop_max';
      document.getElementById('splitPolicySelect').value = snap.window_split_policy || 'smart';
      document.getElementById('interruptModeSelect').value = snap.window_interrupt_mode || 'direct';
      document.getElementById('motionStyleSelect').value = snap.window_motion_style || 'tray';
      document.getElementById('askPopupPosSelect').value = snap.ask_popup_position || 'center';
      document.getElementById('notifyPopupPosSelect').value = snap.notify_popup_position || 'top-right';
      const bgMode = snap.background_memory_mode || 'keep';
      document.getElementById('bgMemoryModeSelect').value = bgMode;
      document.getElementById('idleReleaseRow').style.display = bgMode === 'idle' ? 'flex' : 'none';
      const idleSel = document.getElementById('idleReleaseMinsSelect');
      const idleMins = String(snap.idle_release_minutes || 5);
      if (!Array.from(idleSel.options).some((opt) => opt.value === idleMins)) {
        const extraOpt = document.createElement('option');
        extraOpt.value = idleMins;
        extraOpt.textContent = idleMins + ' 分钟';
        idleSel.appendChild(extraOpt);
      }
      idleSel.value = idleMins;
      document.getElementById('popupIdleReleaseToggle').checked = !!snap.popup_idle_release;
      syncWindowBar(snap);
    }

    function updateMaxIcon(maximised) {
      const icon = document.getElementById('winMaxIcon');
      const btn = document.getElementById('winMaxBtn');
      if (!icon || !btn) return;
      if (maximised) {
        btn.title = '还原窗口';
        icon.innerHTML = '<path d="M3 1.5H8.5V7M1.5 3.5H7V8.5H1.5V3.5Z" stroke="currentColor" stroke-width="1" shape-rendering="crispEdges" />';
      } else {
        btn.title = '最大化';
        icon.innerHTML = '<rect x="1.5" y="1.5" width="7" height="7" stroke="currentColor" stroke-width="1" shape-rendering="crispEdges" />';
      }
    }

    function syncWindowBar(snap) {
      const bar = document.getElementById('winbar');
      const controls = document.getElementById('winbarControls');
      if (!bar || !controls) return;
      if (!snap.frameless_main) {
        bar.classList.remove('show', 'mac');
        return;
      }
      bar.classList.add('show');
      if (snap.platform === 'darwin') {
        bar.classList.add('mac');
        controls.style.display = 'none';
      } else {
        bar.classList.remove('mac');
        controls.style.display = 'inline-flex';
      }
      updateMaxIcon(!!snap.main_window_maximised);
    }

    function sendWindowAction(action) {
      fetch('/_desktop/api/main/window', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action })
      }).catch(() => {});
    }

    document.getElementById('winbarDrag').addEventListener('mousedown', (e) => {
      if (e.button !== 0 || e.detail > 1) return;
      sendWindowAction('drag');
    });
    document.getElementById('winbarDrag').addEventListener('dblclick', () => {
      sendWindowAction('toggle_maximise');
    });
    document.getElementById('winMinBtn').addEventListener('click', () => sendWindowAction('minimise'));
    document.getElementById('winMaxBtn').addEventListener('click', () => sendWindowAction('toggle_maximise'));
    document.getElementById('winCloseBtn').addEventListener('click', () => sendWindowAction('close'));

    try {
      const desktopES = new EventSource('/_desktop/api/events');
      desktopES.addEventListener('desktop', (e) => {
        try {
          const ev = JSON.parse(e.data);
          if (ev && ev.type === 'desktop.window_state' && typeof ev.maximised === 'boolean') {
            updateMaxIcon(ev.maximised);
          }
        } catch (_) {}
      });
    } catch (_) {}

    async function postJSON(url, body) {
      const resp = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body || {})
      });
      const data = await resp.json().catch(() => ({}));
      if (!resp.ok) throw new Error(data.error || ('HTTP ' + resp.status));
      return data;
    }

    let probedState = null;
    let multiAuthMethod = 'password';

    function updateRemoteAuthUI() {
      const multiBox = document.getElementById('multiUserAuthBox');
      const pwdFields = document.getElementById('passwordFields');
      const tokenWrap = document.getElementById('tokenFieldWrap');
      const tokenLabel = document.getElementById('tokenInputLabel');
      const tabPwd = document.getElementById('authTabPassword');
      const tabTok = document.getElementById('authTabToken');
      const dingBtn = document.getElementById('dingtalkLoginBtn');
      const initBtn = document.getElementById('openInitBrowserBtn');
      const submitBtn = document.getElementById('remoteSubmitBtn');

      const isMulti = probedState && probedState.reachable && probedState.auth_mode === 'multi-user';
      const needsInit = probedState && probedState.reachable && (probedState.needs_mode_choice || probedState.needs_setup);
      initBtn.style.display = needsInit ? 'inline-flex' : 'none';

      if (isMulti && !needsInit) {
        multiBox.style.display = 'block';
        dingBtn.style.display = probedState.dingtalk_enabled ? 'inline-flex' : 'none';
        const usePwd = multiAuthMethod === 'password';
        pwdFields.style.display = usePwd ? 'block' : 'none';
        tokenWrap.style.display = usePwd ? 'none' : 'block';
        tokenLabel.textContent = '个人访问令牌（askify_pat_...）';
        tabPwd.className = usePwd ? 'primary' : '';
        tabTok.className = usePwd ? '' : 'primary';
        submitBtn.textContent = usePwd ? '登录并连接' : '使用 PAT 连接';
      } else {
        multiBox.style.display = 'none';
        tokenWrap.style.display = (probedState && probedState.reachable && probedState.auth_mode === 'none') ? 'none' : 'block';
        tokenLabel.textContent = '访问 Token（留空保持已保存凭据）';
        submitBtn.textContent = '连接并保存';
      }
    }

    async function probeRemoteTarget() {
      const serverVal = document.getElementById('serverInput').value.trim();
      const hint = document.getElementById('probeHint');
      if (!serverVal) {
        probedState = null;
        hint.style.display = 'none';
        updateRemoteAuthUI();
        return;
      }
      hint.style.display = 'block';
      hint.textContent = '正在探测远端模式…';
      try {
        const res = await postJSON('/_desktop/api/probe', { server: serverVal });
        probedState = res;
        if (!res.reachable) {
          hint.textContent = '探测失败：' + (res.error || '无法连接');
        } else if (res.needs_mode_choice) {
          hint.textContent = '检测到全新自托管实例（尚未选择单人/多人模式），请先在浏览器完成初始化。';
        } else if (res.needs_setup) {
          hint.textContent = '检测到多用户实例尚未创建初始管理员，请先在浏览器完成初始化。';
        } else if (res.auth_mode === 'multi-user') {
          hint.textContent = '检测到多用户团队实例' + (res.dingtalk_enabled ? '（支持账号密码 / 钉钉登录 / PAT）' : '（支持账号密码或个人 PAT 登录）');
        } else if (res.auth_mode === 'none') {
          hint.textContent = '检测到免鉴权实例，可直接连接。';
        } else {
          hint.textContent = '检测到单人 Token 实例，请输入访问 Token 连接。';
        }
      } catch (err) {
        probedState = null;
        hint.textContent = '探测失败：' + (err.message || String(err));
      }
      updateRemoteAuthUI();
    }

    document.getElementById('probeServerBtn').addEventListener('click', () => { void probeRemoteTarget(); });
    document.getElementById('serverInput').addEventListener('blur', () => { void probeRemoteTarget(); });
    document.getElementById('authTabPassword').addEventListener('click', () => {
      multiAuthMethod = 'password';
      updateRemoteAuthUI();
    });
    document.getElementById('authTabToken').addEventListener('click', () => {
      multiAuthMethod = 'token';
      updateRemoteAuthUI();
    });
    document.getElementById('openInitBrowserBtn').addEventListener('click', () => {
      const serverVal = (probedState && probedState.server) || document.getElementById('serverInput').value.trim();
      if (!serverVal) return;
      void postJSON('/_desktop/api/open-url', { url: serverVal }).catch(() => { window.open(serverVal, '_blank'); });
    });
    document.getElementById('dingtalkLoginBtn').addEventListener('click', () => {
      const serverVal = ((probedState && probedState.server) || document.getElementById('serverInput').value.trim()).replace(/\/+$/, '');
      if (!serverVal) return;
      const cb = window.location.origin + '/_desktop/auth/callback?server=' + encodeURIComponent(serverVal);
      const startURL = serverVal + '/api/auth/dingtalk/start?desktop_callback=' + encodeURIComponent(cb);
      void postJSON('/_desktop/api/open-url', { url: startURL }).catch(() => { window.open(startURL, '_blank'); });
      showAlert('ok', '已打开系统浏览器进行钉钉登录，授权完成后桌面端将自动连接。');
    });

    document.getElementById('remoteForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const btn = document.getElementById('remoteSubmitBtn');
      btn.disabled = true;
      showAlert('', '');
      try {
        const serverVal = document.getElementById('serverInput').value.trim();
        const isMultiPwd = probedState && probedState.reachable && probedState.auth_mode === 'multi-user' && !probedState.needs_setup && multiAuthMethod === 'password';
        if (isMultiPwd) {
          const loginRes = await postJSON('/_desktop/api/auth/password-login', {
            server: serverVal,
            username: document.getElementById('usernameInput').value.trim(),
            password: document.getElementById('passwordInput').value,
            activate: true
          });
          render(loginRes.status);
          showAlert('ok', '账号登录成功并已签发设备令牌，正在进入工作台…');
          setTimeout(() => { window.location.href = '/'; }, 350);
          return;
        }
        const snap = await postJSON('/_desktop/connect', {
          mode: 'remote',
          server: serverVal,
          token: document.getElementById('tokenInput').value.trim(),
          save: true
        });
        render(snap);
        showAlert('ok', '远端连接成功，正在进入工作台…');
        setTimeout(() => { window.location.href = '/'; }, 350);
      } catch (err) {
        showAlert('err', err.message || String(err));
      } finally {
        btn.disabled = false;
      }
    });

    document.getElementById('localSwitchBtn').addEventListener('click', async () => {
      const btn = document.getElementById('localSwitchBtn');
      btn.disabled = true;
      showAlert('', '');
      try {
        const snap = await postJSON('/_desktop/connect', { mode: 'local', save: true });
        render(snap);
        showAlert('ok', '已切换到本机模式，正在进入工作台…');
        setTimeout(() => { window.location.href = '/'; }, 350);
      } catch (err) {
        showAlert('err', err.message || String(err));
      } finally {
        btn.disabled = false;
      }
    });

    document.getElementById('clearCacheBtn').addEventListener('click', async () => {
      const btn = document.getElementById('clearCacheBtn');
      btn.disabled = true;
      try {
        const snap = await postJSON('/_desktop/cache/clear', {});
        render(snap);
        showAlert('ok', '已清空本地磁盘缓存');
      } catch (err) {
        showAlert('err', err.message || String(err));
      } finally {
        btn.disabled = false;
      }
    });

    document.getElementById('refreshBtn').addEventListener('click', async () => {
      try {
        const resp = await fetch('/_desktop/status');
        const snap = await resp.json();
        showAlert('', '');
        render(snap);
      } catch (err) {
        showAlert('err', err.message || String(err));
      }
    });

    document.getElementById('saveCacheMaxBtn').addEventListener('click', async () => {
      const btn = document.getElementById('saveCacheMaxBtn');
      const raw = Number(document.getElementById('cacheMaxInput').value);
      if (!Number.isFinite(raw) || raw < 64 || raw > 65536) {
        showAlert('err', '缓存上限需在 64 ~ 65536 MB 之间');
        return;
      }
      btn.disabled = true;
      try {
        const snap = await postJSON('/_desktop/api/prefs', { cache_max_mb: Math.round(raw) });
        render(snap);
        showAlert('ok', '本地缓存上限已更新为 ' + Math.round(raw) + ' MB');
      } catch (err) {
        showAlert('err', err.message || String(err));
      } finally {
        btn.disabled = false;
      }
    });

    async function savePrefs() {
      try {
        const snap = await postJSON('/_desktop/api/prefs', {
          notify_enabled: document.getElementById('notifyToggle').checked,
          close_to_tray: document.getElementById('trayToggle').checked,
          popup_mode: document.getElementById('popupModeSelect').value,
          large_window_target: document.getElementById('largeTargetSelect').value,
          window_split_policy: document.getElementById('splitPolicySelect').value,
          window_interrupt_mode: document.getElementById('interruptModeSelect').value,
          window_motion_style: document.getElementById('motionStyleSelect').value,
          ask_popup_position: document.getElementById('askPopupPosSelect').value,
          notify_popup_position: document.getElementById('notifyPopupPosSelect').value
        });
        render(snap);
        showAlert('ok', '桌面偏好已保存');
      } catch (err) {
        showAlert('err', err.message || String(err));
      }
    }
    document.getElementById('notifyToggle').addEventListener('change', savePrefs);
    document.getElementById('trayToggle').addEventListener('change', savePrefs);
    document.getElementById('popupModeSelect').addEventListener('change', savePrefs);
    document.getElementById('largeTargetSelect').addEventListener('change', savePrefs);
    document.getElementById('splitPolicySelect').addEventListener('change', savePrefs);
    document.getElementById('interruptModeSelect').addEventListener('change', savePrefs);
    document.getElementById('motionStyleSelect').addEventListener('change', savePrefs);
    document.getElementById('askPopupPosSelect').addEventListener('change', savePrefs);
    document.getElementById('notifyPopupPosSelect').addEventListener('change', savePrefs);

    async function saveMemoryPrefs(patch, okMsg) {
      try {
        const snap = await postJSON('/_desktop/api/prefs', patch);
        render(snap);
        showAlert('ok', okMsg);
      } catch (err) {
        showAlert('err', err.message || String(err));
      }
    }
    document.getElementById('bgMemoryModeSelect').addEventListener('change', (e) => {
      const nextMode = e.target.value;
      const optLabel = e.target.options[e.target.selectedIndex]?.textContent || nextMode;
      void saveMemoryPrefs(
        { background_memory_mode: nextMode, popup_idle_release: nextMode !== 'keep' },
        '后台内存模式已切换为：' + optLabel
      );
    });
    document.getElementById('idleReleaseMinsSelect').addEventListener('change', (e) => {
      const mins = Number(e.target.value);
      if (!Number.isFinite(mins)) return;
      void saveMemoryPrefs(
        { idle_release_minutes: Math.round(mins) },
        '闲置释放时长已更新为 ' + Math.round(mins) + ' 分钟'
      );
    });
    document.getElementById('popupIdleReleaseToggle').addEventListener('change', (e) => {
      const enabled = !!e.target.checked;
      void saveMemoryPrefs(
        { popup_idle_release: enabled },
        enabled ? '已开启弹窗闲置自动回收' : '已关闭弹窗闲置自动回收'
      );
    });
    document.getElementById('releaseMemoryBtn').addEventListener('click', async () => {
      const btn = document.getElementById('releaseMemoryBtn');
      btn.disabled = true;
      try {
        const snap = await postJSON('/_desktop/api/memory/release', { target: 'popup' });
        render(snap);
        showAlert('ok', '已通知释放闲置内存');
      } catch (err) {
        showAlert('err', err.message || String(err));
      } finally {
        btn.disabled = false;
      }
    });

    async function triggerTest(kind, btnId, okMsg) {
      const btn = document.getElementById(btnId);
      btn.disabled = true;
      try {
        await postJSON('/_desktop/api/test-popup', { kind });
        showAlert('ok', okMsg);
      } catch (err) {
        showAlert('err', err.message || String(err));
      } finally {
        btn.disabled = false;
      }
    }
    document.getElementById('testAskPopupBtn').addEventListener('click', () => {
      triggerTest('ask', 'testAskPopupBtn', '已发送测试提问弹窗，请留意对应区域与提示音');
    });
    document.getElementById('testNotifyPopupBtn').addEventListener('click', () => {
      triggerTest('notify', 'testNotifyPopupBtn', '已发送测试通知弹窗，请留意对应区域与提示音');
    });

    render(INITIAL);
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        fetch('/_desktop/api/main/ready', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: '{}'
        }).catch(() => {});
      });
    });
  </script>
</body>
</html>`
}
