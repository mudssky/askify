// agent-bench V2 去班味多方案对比共享数据（支持 2/3/4/N 个候选同台比选，离线零外链）
window.AGENT_BENCH_V2 = (() => {
  function svgUri(svg) {
    return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg.trim());
  }

  // 4 套风格鲜明的“个人音频/灵感播放器”视觉方案，方便直观体验网格海选、翻页、一滚一屏与任意两张卷帘 PK
  const playerClean = svgUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 500" width="800" height="500">
      <rect width="800" height="500" fill="#fbfbfa"/>
      <rect x="0" y="0" width="800" height="52" fill="#ffffff"/>
      <line x1="0" y1="52" x2="800" y2="52" stroke="#ecebe6" stroke-width="1"/>
      <circle cx="32" cy="26" r="8" fill="#18181b"/>
      <text x="48" y="31" font-family="system-ui,sans-serif" font-size="14" font-weight="600" fill="#18181b">Melo Studio</text>
      <text x="640" y="30" font-family="system-ui,sans-serif" font-size="12" fill="#71717a">正在播放 · Hi-Res</text>

      <!-- Large pure white gallery layout -->
      <rect x="56" y="88" width="260" height="260" rx="22" fill="#f1efe9" stroke="#e5e2d9"/>
      <circle cx="186" cy="218" r="78" fill="#18181b"/>
      <circle cx="186" cy="218" r="24" fill="#fbfbfa"/>
      <circle cx="186" cy="218" r="7" fill="#18181b"/>

      <text x="356" y="132" font-family="system-ui,sans-serif" font-size="12" font-weight="500" fill="#0d9488">NOW PLAYING · 01 / 12</text>
      <text x="356" y="172" font-family="system-ui,sans-serif" font-size="30" font-weight="700" fill="#18181b">Midnight Rain in Kyoto</text>
      <text x="356" y="204" font-family="system-ui,sans-serif" font-size="15" fill="#71717a">Haruka Nakamura · Quiet Tape Sessions</text>

      <!-- Waveform bars -->
      <g fill="#d4d4d8">
        <rect x="356" y="242" width="5" height="28" rx="2.5" fill="#18181b"/>
        <rect x="367" y="232" width="5" height="48" rx="2.5" fill="#18181b"/>
        <rect x="378" y="246" width="5" height="20" rx="2.5" fill="#18181b"/>
        <rect x="389" y="228" width="5" height="56" rx="2.5" fill="#18181b"/>
        <rect x="400" y="238" width="5" height="36" rx="2.5" fill="#18181b"/>
        <rect x="411" y="244" width="5" height="24" rx="2.5" fill="#18181b"/>
        <rect x="422" y="224" width="5" height="64" rx="2.5" fill="#0d9488"/>
        <rect x="433" y="236" width="5" height="40" rx="2.5"/>
        <rect x="444" y="248" width="5" height="16" rx="2.5"/>
        <rect x="455" y="234" width="5" height="44" rx="2.5"/>
        <rect x="466" y="240" width="5" height="32" rx="2.5"/>
        <rect x="477" y="228" width="5" height="56" rx="2.5"/>
        <rect x="488" y="244" width="5" height="24" rx="2.5"/>
        <rect x="499" y="238" width="5" height="36" rx="2.5"/>
        <rect x="510" y="246" width="5" height="20" rx="2.5"/>
        <rect x="521" y="230" width="5" height="52" rx="2.5"/>
        <rect x="532" y="242" width="5" height="28" rx="2.5"/>
      </g>
      <text x="356" y="308" font-family="monospace" font-size="12" fill="#71717a">01:42 / 04:18</text>

      <!-- Minimal controls -->
      <circle cx="380" cy="346" r="22" fill="#18181b"/>
      <polygon points="376,338 389,346 376,354" fill="#ffffff"/>
      <rect x="418" y="328" width="96" height="36" rx="18" fill="#ffffff" stroke="#e4e4e7"/>
      <text x="466" y="351" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" fill="#18181b">歌词视图</text>
      <rect x="526" y="328" width="96" height="36" rx="18" fill="#ffffff" stroke="#e4e4e7"/>
      <text x="574" y="351" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" fill="#18181b">播放队列</text>

      <!-- Bottom subtle queue strip -->
      <rect x="56" y="396" width="688" height="62" rx="14" fill="#ffffff" stroke="#ecebe6"/>
      <text x="80" y="424" font-family="system-ui,sans-serif" font-size="12" fill="#71717a">下一首</text>
      <text x="80" y="444" font-family="system-ui,sans-serif" font-size="14" font-weight="600" fill="#18181b">02 · Morning Coffee &amp; Lo-Fi Tape</text>
      <text x="720" y="434" text-anchor="end" font-family="monospace" font-size="12" fill="#71717a">03:54</text>
    </svg>
  `);

  const playerDarkVinyl = svgUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 500" width="800" height="500">
      <rect width="800" height="500" fill="#0d0e11"/>
      <circle cx="230" cy="240" r="165" fill="#171920" stroke="#282c37"/>
      <circle cx="230" cy="240" r="142" fill="none" stroke="#232732" stroke-width="1"/>
      <circle cx="230" cy="240" r="118" fill="none" stroke="#232732" stroke-width="1"/>
      <circle cx="230" cy="240" r="92" fill="none" stroke="#232732" stroke-width="1"/>
      <circle cx="230" cy="240" r="52" fill="#e07a5f"/>
      <circle cx="230" cy="240" r="12" fill="#0d0e11"/>

      <text x="444" y="128" font-family="monospace" font-size="11" fill="#e07a5f">SIDE A · 33 RPM · FLAC 24-BIT</text>
      <text x="444" y="172" font-family="system-ui,sans-serif" font-size="28" font-weight="600" fill="#f4f4f5">Midnight Rain</text>
      <text x="444" y="206" font-family="system-ui,sans-serif" font-size="28" font-weight="400" fill="#a1a1aa">in Kyoto</text>
      <text x="444" y="240" font-family="system-ui,sans-serif" font-size="14" fill="#71717a">Haruka Nakamura</text>

      <!-- Progress track -->
      <rect x="444" y="282" width="292" height="4" rx="2" fill="#27272a"/>
      <rect x="444" y="282" width="128" height="4" rx="2" fill="#e07a5f"/>
      <circle cx="572" cy="284" r="6" fill="#f4f4f5"/>
      <text x="444" y="304" font-family="monospace" font-size="11" fill="#71717a">01:42</text>
      <text x="736" y="304" text-anchor="end" font-family="monospace" font-size="11" fill="#71717a">04:18</text>

      <!-- Tactile buttons -->
      <rect x="444" y="330" width="44" height="44" rx="22" fill="#1c1f26" stroke="#2e3340"/>
      <text x="466" y="357" text-anchor="middle" font-family="system-ui" font-size="14" fill="#d4d4d8">⏮</text>
      <rect x="500" y="326" width="52" height="52" rx="26" fill="#f4f4f5"/>
      <polygon points="522,343 536,352 522,361" fill="#0d0e11"/>
      <rect x="564" y="330" width="44" height="44" rx="22" fill="#1c1f26" stroke="#2e3340"/>
      <text x="586" y="357" text-anchor="middle" font-family="system-ui" font-size="14" fill="#d4d4d8">⏭</text>

      <!-- Subtle lyrics preview -->
      <rect x="444" y="404" width="292" height="56" rx="10" fill="#15171d" stroke="#242834"/>
      <text x="460" y="428" font-family="system-ui,sans-serif" font-size="12" fill="#f4f4f5">雨声落过木檐，像旧磁带轻微的底噪</text>
      <text x="460" y="447" font-family="system-ui,sans-serif" font-size="11" fill="#71717a">Soft rain taps along the cedar eaves...</text>
    </svg>
  `);

  const playerEditorial = svgUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 500" width="800" height="500">
      <rect width="800" height="500" fill="#f4efe6"/>
      <!-- Editorial bold poster typography -->
      <text x="48" y="54" font-family="monospace" font-size="12" fill="#6b5e4c">ISSUE 09 · EVENING LISTENING ROOM</text>
      <line x1="48" y1="68" x2="752" y2="68" stroke="#1f1d1a" stroke-width="1.5"/>

      <text x="48" y="138" font-family="Georgia,serif" font-size="48" font-weight="700" fill="#1f1d1a">Midnight Rain</text>
      <text x="48" y="188" font-family="Georgia,serif" font-size="48" font-style="italic" fill="#236047">in Kyoto.</text>

      <rect x="48" y="220" width="320" height="224" rx="4" fill="#236047"/>
      <circle cx="208" cy="332" r="72" fill="#f4efe6" opacity="0.18"/>
      <circle cx="208" cy="332" r="46" fill="#f4efe6"/>
      <polygon points="200,318 224,332 200,346" fill="#236047"/>

      <!-- Tracklist editorial column -->
      <text x="404" y="238" font-family="monospace" font-size="11" fill="#6b5e4c">TRACKLIST</text>
      <line x1="404" y1="248" x2="752" y2="248" stroke="#d9d1c3"/>
      <text x="404" y="280" font-family="system-ui,sans-serif" font-size="15" font-weight="600" fill="#236047">01  Midnight Rain in Kyoto</text>
      <text x="752" y="280" text-anchor="end" font-family="monospace" font-size="12" fill="#236047">04:18</text>
      <line x1="404" y1="296" x2="752" y2="296" stroke="#e4ddd0"/>

      <text x="404" y="328" font-family="system-ui,sans-serif" font-size="15" fill="#1f1d1a">02  Morning Coffee &amp; Lo-Fi Tape</text>
      <text x="752" y="328" text-anchor="end" font-family="monospace" font-size="12" fill="#6b5e4c">03:54</text>
      <line x1="404" y1="344" x2="752" y2="344" stroke="#e4ddd0"/>

      <text x="404" y="376" font-family="system-ui,sans-serif" font-size="15" fill="#1f1d1a">03  Paper Lanterns by the Canal</text>
      <text x="752" y="376" text-anchor="end" font-family="monospace" font-size="12" fill="#6b5e4c">05:02</text>
      <line x1="404" y1="392" x2="752" y2="392" stroke="#e4ddd0"/>

      <text x="404" y="424" font-family="system-ui,sans-serif" font-size="15" fill="#1f1d1a">04  Last Train to Arashiyama</text>
      <text x="752" y="424" text-anchor="end" font-family="monospace" font-size="12" fill="#6b5e4c">04:41</text>
    </svg>
  `);

  const playerSplitCard = svgUri(`
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 500" width="800" height="500">
      <rect width="800" height="500" fill="#eef3f7"/>
      <!-- Soft bento cards -->
      <rect x="36" y="36" width="444" height="316" rx="24" fill="#ffffff"/>
      <rect x="64" y="64" width="160" height="160" rx="18" fill="#1d4ed8"/>
      <circle cx="144" cy="144" r="46" fill="#93c5fd" opacity="0.45"/>
      <circle cx="144" cy="144" r="24" fill="#ffffff"/>
      <text x="248" y="108" font-family="system-ui,sans-serif" font-size="22" font-weight="700" fill="#0f172a">Midnight Rain</text>
      <text x="248" y="136" font-family="system-ui,sans-serif" font-size="14" fill="#64748b">Haruka Nakamura</text>
      <rect x="248" y="156" width="94" height="26" rx="13" fill="#eff6ff"/>
      <text x="295" y="173" text-anchor="middle" font-family="monospace" font-size="11" fill="#1d4ed8">96kHz FLAC</text>

      <rect x="64" y="256" width="388" height="6" rx="3" fill="#e2e8f0"/>
      <rect x="64" y="256" width="164" height="6" rx="3" fill="#1d4ed8"/>
      <rect x="64" y="286" width="112" height="40" rx="20" fill="#0f172a"/>
      <text x="120" y="311" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#ffffff">暂停播放</text>
      <rect x="188" y="286" width="84" height="40" rx="20" fill="#f1f5f9"/>
      <text x="230" y="311" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" fill="#334155">下一首</text>

      <!-- Right stacked bento -->
      <rect x="498" y="36" width="266" height="150" rx="24" fill="#ffffff"/>
      <text x="524" y="72" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">实时声学曲线</text>
      <polyline points="524,148 564,122 604,136 644,96 684,114 736,88" fill="none" stroke="#1d4ed8" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>

      <rect x="498" y="202" width="266" height="150" rx="24" fill="#0f172a"/>
      <text x="524" y="238" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#ffffff">氛围定时关闭</text>
      <text x="524" y="282" font-family="monospace" font-size="34" font-weight="600" fill="#93c5fd">25:00</text>
      <text x="524" y="316" font-family="system-ui,sans-serif" font-size="12" fill="#94a3b8">渐弱淡出 · 结束后暂停</text>

      <!-- Bottom dock -->
      <rect x="36" y="370" width="728" height="94" rx="24" fill="#ffffff"/>
      <text x="64" y="406" font-family="system-ui,sans-serif" font-size="13" font-weight="600" fill="#0f172a">接下来播放</text>
      <text x="64" y="436" font-family="system-ui,sans-serif" font-size="14" fill="#475569">02 Morning Coffee · 03 Paper Lanterns · 04 Last Train to Arashiyama</text>
    </svg>
  `);

  // 4 个可真实交互的网页/React 原型方案（演示多网页原型同台比选，支持混合 URL 与本地 HTML 路径）
  function makeInteractiveProto(accent, bg, cardBg, text, layoutName, desc) {
    return `<!doctype html>
<html lang="zh-CN">
<head><meta charset="utf-8" /><style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  body { font-family: system-ui, -apple-system, sans-serif; background: ${bg}; color: ${text}; padding: 24px; min-height: 100vh; }
  .wrap { max-width: 560px; margin: 0 auto; }
  .head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
  .tag { font-size: 11px; padding: 3px 9px; border-radius: 99px; background: ${accent}22; color: ${accent}; font-weight: 600; }
  .search { width: 100%; height: 44px; padding: 0 14px; border-radius: 12px; border: 1.5px solid ${accent}55; background: ${cardBg}; color: ${text}; font-size: 14px; outline: none; margin-bottom: 14px; }
  .list { display: flex; flex-direction: column; gap: 8px; }
  .row { display: flex; justify-content: space-between; align-items: center; padding: 12px 14px; border-radius: 12px; background: ${cardBg}; border: 1px solid rgba(128,128,128,0.16); cursor: pointer; transition: transform 0.1s; }
  .row:hover { border-color: ${accent}; transform: translateY(-1px); }
  .row.picked { border-color: ${accent}; background: ${accent}18; }
  .k { font-family: monospace; font-size: 11px; opacity: 0.65; }
  .hint { margin-top: 14px; font-size: 12px; opacity: 0.7; }
</style></head>
<body>
  <div class="wrap">
    <div class="head"><strong>${layoutName}</strong><span class="tag">可点击交互</span></div>
    <input class="search" placeholder="输入关键词实时筛选命令（试试输入 git 或 spec）…" oninput="f(this.value)" />
    <div class="list" id="l">
      <div class="row picked" data-k="spec audit" onclick="p(this)"><span>运行 Spec 健康体检</span><span class="k">task spec audit</span></div>
      <div class="row" data-k="git push" onclick="p(this)"><span>推送当前需求分支</span><span class="k">task push</span></div>
      <div class="row" data-k="stats telemetry" onclick="p(this)"><span>查看近 90 天调用统计</span><span class="k">task stats</span></div>
      <div class="row" data-k="review diff" onclick="p(this)"><span>推送 4 组截图到对比台</span><span class="k">abench push</span></div>
    </div>
    <div class="hint">${desc}</div>
  </div>
  <script>
    function f(q){q=q.toLowerCase();document.querySelectorAll('.row').forEach(r=>r.style.display=(r.innerText+r.dataset.k).toLowerCase().includes(q)?'flex':'none');}
    function p(el){document.querySelectorAll('.row').forEach(r=>r.classList.remove('picked'));el.classList.add('picked');}
  </script>
</body></html>`;
  }

  const sessions = [
    {
      id: "cmp-player-4way",
      type: "visual",
      title: "Melo 播放器首页 · 4 套风格方案海选",
      subtitle: "4 个候选方案 · 看看哪套视觉气质最顺眼，也可以任选 2 套拉卷帘细抠",
      project: "apps/melo",
      source: "claude-code · MCP",
      createdAt: "刚刚",
      waiting: true,
      status: "pending",
      candidates: [
        {
          id: "opt-1",
          label: "方案 1 · 极简纯白画廊",
          tag: "留白通透",
          refType: "path",
          ref: "/tmp/melo-shots/01-minimal-gallery.png",
          size: "1600 × 1000",
          img: playerClean,
          note: "大留白 + 精细声波条 + 底部轻盈下一首卡片，适合白天长看。"
        },
        {
          id: "opt-2",
          label: "方案 2 · 深夜黑胶唱盘",
          tag: "沉浸暗调",
          refType: "path",
          ref: "/tmp/melo-shots/02-dark-vinyl.png",
          size: "1600 × 1000",
          img: playerDarkVinyl,
          note: "实体黑胶质感 + 暖陶红点缀 + 歌词软预览，夜间听歌氛围强。"
        },
        {
          id: "opt-3",
          label: "方案 3 · 独立杂志海报",
          tag: "衬线编辑感",
          refType: "path",
          ref: "/tmp/melo-shots/03-editorial-poster.png",
          size: "1600 × 1000",
          img: playerEditorial,
          note: "暖米纸面 + 醒目衬线大标题 + 森林绿曲目单，辨识度最高。"
        },
        {
          id: "opt-4",
          label: "方案 4 · 轻盈 Bento 拼图",
          tag: "信息聚合",
          refType: "url",
          ref: "http://127.0.0.1:5173/preview/bento-player.png",
          size: "1600 × 1000",
          img: playerSplitCard,
          note: "圆角模块化卡片，顺带容纳声学曲线与番茄定时，功能密度更高。"
        }
      ]
    },
    {
      id: "cmp-palette-4proto",
      type: "prototype",
      title: "快捷命令面板 · 4 个可交互原型比选",
      subtitle: "混合本地 HTML 与 React Dev Server URL，可直接在卡片/全屏里输入测试交互",
      project: "agents/agent-bench",
      source: "abench push --manifest",
      createdAt: "12 分钟前",
      waiting: true,
      status: "pending",
      candidates: [
        {
          id: "proto-1",
          label: "原型 A · 冰雾青清爽版",
          tag: "URL · Vite React",
          refType: "url",
          ref: "http://127.0.0.1:5173/protos/cmd-frost",
          size: "React HMR",
          html: makeInteractiveProto("#0f766e", "#f7f9fa", "#ffffff", "#18181b", "原型 A · 冰雾青清爽版", "来源：本地 Vite React Dev Server URL（带热更新）"),
          note: "默认高亮第一项，输入实时过滤，视觉克制干净。"
        },
        {
          id: "proto-2",
          label: "原型 B · 曜石暗夜版",
          tag: "URL · Vite React",
          refType: "url",
          ref: "http://127.0.0.1:5173/protos/cmd-obsidian",
          size: "React HMR",
          html: makeInteractiveProto("#34d399", "#111318", "#181c24", "#f4f4f5", "原型 B · 曜石暗夜版", "适合深色 IDE / 终端党，与 Raycast 手感接近。"),
          note: "暗色沉浸面板，快捷键标签清晰不刺眼。"
        },
        {
          id: "proto-3",
          label: "原型 C · 暖纸书房版",
          tag: "本地 HTML 目录",
          refType: "path",
          ref: "/tmp/protos/cmd-warm/index.html",
          size: "Static HTML",
          html: makeInteractiveProto("#b45309", "#f8f4ec", "#fffdf9", "#1f1d1a", "原型 C · 暖纸书房版", "来源：本地静态 HTML 引用，零拷贝直出。"),
          note: "温润纸张色调，长时间阅读不疲劳。"
        },
        {
          id: "proto-4",
          label: "原型 D · 靛蓝高对比版",
          tag: "本地 HTML 目录",
          refType: "path",
          ref: "/tmp/protos/cmd-cobalt/index.html",
          size: "Static HTML",
          html: makeInteractiveProto("#2563eb", "#f1f5f9", "#ffffff", "#0f172a", "原型 D · 靛蓝高对比版", "高对比焦点框，适合键盘盲打快速定位。"),
          note: "干净现代的冷色系高对比交互反馈。"
        }
      ]
    },
    {
      id: "cmp-fix-2way",
      type: "visual",
      title: "结算页改前 vs 改后快速核对",
      subtitle: "经典 2 方案场景：直接并排或拉卷帘验收修复效果",
      project: "apps/portal-web",
      source: "codex · CLI",
      createdAt: "38 分钟前",
      waiting: false,
      status: "pending",
      candidates: [
        {
          id: "before",
          label: "改前 · Before",
          tag: "基准",
          refType: "path",
          ref: "/tmp/verify/checkout-before.png",
          size: "1280 × 840",
          img: window.AGENT_BENCH_DATA ? window.AGENT_BENCH_DATA.items[0].pairs[0].beforeImg : playerClean,
          note: "金额未右对齐、主按钮文字折行溢出。"
        },
        {
          id: "after",
          label: "改后 · After",
          tag: "修复版",
          refType: "path",
          ref: "/tmp/verify/checkout-after.png",
          size: "1280 × 840",
          img: window.AGENT_BENCH_DATA ? window.AGENT_BENCH_DATA.items[0].pairs[0].afterImg : playerSplitCard,
          note: "tabular-nums 右对齐、按钮单行清爽。"
        }
      ]
    }
  ];

  return { sessions };
})();
