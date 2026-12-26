export type SiteLang = 'zh' | 'en'
export type SiteTheme = 'sepia' | 'sheet' | 'darkroom'

export interface SiteCopy {
  nav: {
    playground: string
    video: string
    screenshots: string
    skills: string
    features: string
    quickstart: string
    github: string
    themes: Record<SiteTheme, string>
  }
  video: {
    kicker: string
    title: string
    subtitle: string
    badge: string
    editionLabel: string
    caption: string
    downloadMp4: string
    downloadVtt: string
  }
  hero: {
    eyebrow: string
    titlePrefix: string
    titleEmphasis: string
    titleSuffix: string
    subtitle: string
    ctaDesktop: string
    ctaPlay: string
    meta: string[]
  }
  theater: {
    tabs: { ask: string; wipe: string; anno: string }
    hint: string
    ask: {
      agents: Array<{ name: string; sub: string; badge: string }>
      popupTop: string
      question: string
      desc: string
      options: string[]
      waitHint: string
      repliedPrefix: string
      repliedSuffix: string
      agentResumedPrefix: string
      agentDoneBadge: string
      reset: string
    }
    wipe: {
      beforeBadge: string
      afterBadge: string
      beforeTitle: string
      beforeDesc: string
      afterTitle: string
      afterDesc: string
      dragHint: string
    }
    anno: {
      canvasPrompt: string
      sideTitle: string
      seed1: string
      seed2: string
      addedLabel: string
      footHint: string
      clear: string
    }
  }
  screenshots: {
    kicker: string
    title: string
    subtitle: string
    zoomHint: string
    close: string
    items: Array<{
      id: string
      tab: string
      caption: string
      src: string
      alt: string
    }>
  }
  skills: {
    kicker: string
    title: string
    subtitle: string
    cards: Array<{
      badge: string
      name: string
      title: string
      desc: string
      tags: string[]
    }>
    demoBadge: string
    demoHint: string
    demoTitle: string
    demoCaption: string
    openFullscreen: string
    installCmd: string
  }
  features: {
    kicker: string
    title: string
    subtitle: string
    cards: Array<{
      num: string
      title: string
      desc: string
      tags: string[]
    }>
  }
  quickstart: {
    kicker: string
    title: string
    subtitle: string
    copy: string
    copied: string
    tabs: Array<{
      id: 'mcp' | 'cli' | 'docker'
      label: string
      heading: string
      desc: string
      cta?: string
      code: string
    }>
  }
  oss: {
    kicker: string
    title: string
    desc: string
    repoBtn: string
    releaseBtn: string
    footerLeft: string
    footerRight: string
  }
}

export const SITE_COPY: Record<SiteLang, SiteCopy> = {
  zh: {
    nav: {
      playground: '互动体验',
      video: '产品视频',
      screenshots: '实机界面',
      skills: '内置 Skill',
      features: '核心能力',
      quickstart: '3 分钟上手',
      github: 'GitHub',
      themes: { sepia: '暖纸', sheet: '浅纸', darkroom: '暗房' },
    },
    video: {
      kicker: 'PRODUCT VIDEO · BILINGUAL TOUR',
      title: '两分钟看懂 Askify 如何接管多 Agent 的「最后一公里」',
      subtitle:
        '完整演示桌面托盘置顶快回、5 模视觉卷帘对比、画框坐标批注、交互 HTML 沙箱回传、对外分享投票拍板与多源任务看板，支持中英双语一键切换。',
      badge: 'V1 双语宣传片',
      editionLabel: '选择视频语言版本',
      caption: '自带内置字幕（静音浏览同样清晰），也可直接下载 720p MP4 或 WebVTT 字幕文件。',
      downloadMp4: '下载 MP4',
      downloadVtt: '下载字幕 (.vtt)',
    },
    hero: {
      eyebrow: '单文件纯 Go · 零 CGO · 100% MIT 开源 · 本地优先',
      titlePrefix: '给你的多个 AI Agent，配一张',
      titleEmphasis: '不费眼',
      titleSuffix: '的审阅与拍板桌。',
      subtitle:
        '无论你在用 Claude Desktop、Cursor、Claude Code 还是多个终端 Agent 并行工作，askify 把所有等待确认的提问、改前改后对比图与交互式 HTML 原型，收拢到一处安静、护眼、键盘秒回的桌面工作台。',
      ctaDesktop: '下载桌面端（Win / macOS · 内置服务端）',
      ctaPlay: '在下方直接试玩 ↓',
      meta: [
        'CLI ~11 MB (.tar.gz)',
        'Desktop macOS 11 MB / Win 30 MB',
        '原生支持 MCP + CLI',
        '试着切换右上角「暖纸 / 浅纸 / 暗房」',
      ],
    },
    theater: {
      tabs: {
        ask: '① 置顶弹窗秒回',
        wipe: '② 改前 / 改后卷帘对比',
        anno: '③ 截图画框坐标批注',
      },
      hint: '真实交互 · 直接点按、按键 1–3 或拖动',
      ask: {
        agents: [
          { name: 'Claude Code · 前端重构', sub: 'askify_ask 等待拍板中…', badge: '等待你决定' },
          { name: 'Cursor Agent · 页面微调', sub: '已推送 2 张改前/改后对比图', badge: '待审阅' },
          { name: 'Claude Desktop · 方案整理', sub: '通过本机 /mcp 零终端直连', badge: '在线' },
        ],
        popupTop: 'Askify 置顶快回窗 · 键盘 1 / 2 / 3 秒回',
        question: '本次文档导出默认采用哪种排版风格？',
        desc: '点击任意选项即可即时回执给后台挂起的 Agent，无需来回切换窗口或终端。',
        options: ['暖纸护眼长文版（推荐）', '紧凑双栏摘要版', '保留原 Markdown 结构'],
        waitHint: '等待点击或按键盘 1–3…',
        repliedPrefix: '✓ 已回执「',
        repliedSuffix: '」· Agent 在 18ms 内恢复执行',
        agentResumedPrefix: '已收到选择 #',
        agentDoneBadge: '已唤醒执行',
        reset: '重置试玩',
      },
      wipe: {
        beforeBadge: '改前 · 高反差杂乱终端风',
        afterBadge: '改后 · 暖纸克制工作台',
        beforeTitle: '未整理的密集按钮与终端墙',
        beforeDesc: '长时间盯着高反差密排界面容易视觉疲劳，UI 细微改动也很难肉眼核对。',
        afterTitle: '收拢后的主次清晰顶栏',
        afterDesc: '左右拖动中间滑块，直接体验 Askify 内置的 1v1 PK 卷帘对比手感。',
        dragHint: '← 拖动中间分隔线对比 →',
      },
      anno: {
        canvasPrompt: '点击画布任意处新增标号批注框',
        sideTitle: '结构化坐标回传给 Agent',
        seed1: '顶栏高度再收紧 4px',
        seed2: '卡片圆角对齐 10px',
        addedLabel: '自定义视觉批注',
        footHint: '同时自动合成带编号 PNG 上传',
        clear: '清空新增框',
      },
    },
    screenshots: {
      kicker: 'REAL SCREENSHOTS',
      title: '零滤镜实机界面：打开就是这样。',
      subtitle:
        '以下全部截取自真实运行的 askify 应用（使用离线 Demo 数据），点击任意截图可放大细看。',
      zoomHint: '点击放大查看高清原图',
      close: '关闭预览',
      items: [
        {
          id: 'compare-sepia',
          tab: '暖纸 · 改前/改后对比',
          caption:
            '暖纸护眼（sepia）主题下的改前/改后并排审阅台，右上角一键切换卷帘、底色与画框批注。',
          src: 'screenshots/workbench-compare-sepia.png',
          alt: 'Askify 暖纸护眼主题下的改前改后对比审阅台',
        },
        {
          id: 'compare-darkroom',
          tab: '暗房 · 低眩光深色模式',
          caption: '暗房（darkroom）低眩光深色模式，深夜审图与夜间研发不刺眼。',
          src: 'screenshots/workbench-compare-darkroom.png',
          alt: 'Askify 暗房低眩光主题下的对比审阅台',
        },
        {
          id: 'prototype-sepia',
          tab: 'HTML 交互原型多视口',
          caption:
            '静态 HTML 目录与交互原型原生沙箱预览，支持铺满 / 1280 / 820 / 390 视口与真全屏。',
          src: 'screenshots/workbench-prototype-sepia.png',
          alt: 'Askify 交互式 HTML 原型多视口预览',
        },
        {
          id: 'artifacts-sepia',
          tab: '统一 Artifact 产物中心',
          caption:
            '按类型与项目检索所有历史推送的截图、原型与文档，支持跨条目对比与一键跳回原提问。',
          src: 'screenshots/artifacts-library-sepia.png',
          alt: 'Askify 统一 Artifact 产物中心',
        },
      ],
    },
    skills: {
      kicker: 'EMBEDDED AGENT SKILLS · LIVE HTML',
      title: '开箱内置两套官方 Skill，直接生成可交互架构图解。',
      subtitle:
        '无需额外插件仓库，一条 askify skill install 即可给 Claude Code / Codex / OpenCode 装上离线官方 Skill；下方就是 askify-explainer 生成的真实交互式单文件 HTML，可直接悬停节点、点击卡片和单步推演。',
      cards: [
        {
          badge: 'CORE · DEFAULT',
          name: 'askify',
          title: '极薄 HITL 发现入口 Skill',
          desc: '不往上下文塞大段参数手册，只教 Agent 何时把提问、改前改后对比、交互式微应用或对外拍板链接交给 askify，需要细节时按需运行 askify guide 拉取与当前二进制一致的真源操作卡。',
          tags: ['零上下文膨胀', 'discuss 暂停纪律', '自动回执闭环'],
        },
        {
          badge: 'OPTIONAL · INTERACTIVE EXPLAINER',
          name: 'askify-explainer',
          title: '离线单文件交互图解生成器',
          desc: '让 Agent 把复杂代码架构、协议状态机或 Diff 压缩成 0 外网依赖的单文件 HTML：首屏 SVG 全景图、图文双向悬停高亮、单步推演器（Stepper），并自动联动暖纸 / 浅纸 / 暗房三套护眼皮肤。',
          tags: ['首屏见图', '图文双向高亮', '单步推演器'],
        },
      ],
      demoBadge: 'REAL HTML · askify-architecture-explainer.html',
      demoHint: '直接悬停 SVG 节点、点击卡片或切到「6 步唤醒推演」，右上角三套主题实时联动',
      demoTitle: 'Askify 项目架构交互图解（由 askify-explainer Skill 实战生成）',
      demoCaption:
        '这份 50 KB 零外网依赖的单文件 HTML 由内置 askify-explainer Skill 直接基于源码生成，可离线双击打开或推送进 Askify 产物库长期复看。',
      openFullscreen: '新窗口全屏打开',
      installCmd: 'askify skill install --all',
    },
    features: {
      kicker: 'WHY ASKIFY',
      title: '把注意力留给人类判断，而不是在 8 个窗口里找谁在等你回复。',
      subtitle: '为同时驱动多个 AI Agent 的个人创作者与工程师设计，零云端绑定、零订阅付费墙。',
      cards: [
        {
          num: '01 / SMART WINDOW ROUTING',
          title: '小事置顶小窗秒回，复杂原型直开全屏',
          desc: '极简纯文字单选走无边框 AlwaysOnTop 置顶快回窗，键盘 1–4 瞬间唤醒 Agent；HTML 原型、多图对比可按配置直开最大化桌面主窗或浏览器标签页，支持开机自启动与 Windows 通知接管。',
          tags: ['3 套一键预设', '多设备互斥弹窗', '开机自启 / 锁屏静默'],
        },
        {
          num: '02 / VISUAL COMPARE & ANNOTATE',
          title: '5 种并排对比视图 + 截图画框坐标批注',
          desc: '支持网格、翻页、上下、左右与 1v1 卷帘滑块 PK；在截图上拖框标号 1/2/3 直接回传精确坐标与合成图，告别“左上角那个按钮往右挪一点”。',
          tags: ['HTML 多视口沙箱', '真全屏预览', 'PDF / DOCX / 表格'],
        },
        {
          num: '03 / SHARE LINKS & MICRO-APP BRIDGE',
          title: '对外分享投票拍板 & 交互式微应用双向回传',
          desc: '生成免登录 /s/{code} 投票与一次性拍板链接（可选提取码与二维码），让产品或客户点选即可直接唤醒终端 Agent；HTML 原型内置 window.askify.submit 桥接，拖滑块调完参数把 JSON 直接送回代码。',
          tags: ['一次性拍板让渡', 'window.askify.submit', '收藏微工具'],
        },
        {
          num: '04 / EYE-FRIENDLY & ARTIFACT DESK',
          title: '暖纸护眼长文阅读 & 统一产物中心',
          desc: '为高频审阅 AI 长方案打造低眩光暖纸（sepia）、浅纸与暗房三套皮肤；所有推送过的截图、原型和报告自动归档进统一产物库，支持虚拟文件夹、跨实例复制与打包下载。',
          tags: ['KaTeX / Mermaid', '中英双语', 'SHA-256 本地缓存'],
        },
        {
          num: '05 / SOLO OR TEAM · DUAL DB & AUDIT',
          title: '个人零配置 / 团队多用户，双库迁移与审计闭环',
          desc: '既可个人单机免配置开箱即用，也可在开局向导切到团队多用户模式（Argon2id 账号、邀请链接、钉钉 OAuth）；支持 SQLite 与 PostgreSQL 双驱动及 24 表原子迁移，内置零正文 Agent 遥测与敏感操作审计台。',
          tags: ['SQLite / PostgreSQL', 'askify db migrate', '零正文遥测与审计'],
        },
        {
          num: '06 / ZERO LOCK-IN',
          title: 'MCP 零终端直连，也原生支持 CLI 与内置 Skill',
          desc: '桌面端内置本机服务端，非程序员装完贴一段 MCP 配置即可接入主流 AI 客户端；开发者可用单二进制 CLI 接入 Claude Code / Codex / OpenCode，一键安装内置 Skill 并按需启用多源任务看板。',
          tags: ['Streamable HTTP /mcp', 'askify skill install', '可选 S3 / OSS'],
        },
      ],
    },
    quickstart: {
      kicker: '3-MINUTE START',
      title: '按你的使用方式选一条路，3 分钟跑起来。',
      subtitle: '单机免配置开箱即用，自托管也只需一条 Docker Compose 命令。',
      copy: '复制',
      copied: '已复制 ✓',
      tabs: [
        {
          id: 'mcp',
          label: '桌面端 + MCP（零终端推荐）',
          heading: '双击打开桌面端，把本机 MCP 地址填进你的 AI 客户端',
          desc: 'Askify Desktop 内置本机服务端（默认监听 127.0.0.1:4173），无需命令行、无需对象存储，本机图片与 HTML 原型直接安全预览。',
          cta: '前往 Releases 下载桌面端 ↗',
          code: `{
  "mcpServers": {
    "askify": {
      "url": "http://127.0.0.1:4173/mcp"
    }
  }
}`,
        },
        {
          id: 'cli',
          label: '开发者 CLI（npm / 预编译单文件）',
          heading: '一条 npm 命令安装纯 Go 单二进制，零 CGO 跨平台即用',
          desc: '通过 optionalDependencies 仅拉取当前系统架构的原生二进制（零 postinstall 脚本，原生兼容 npmmirror）；也可前往 GitHub Releases 下载离线压缩包。',
          cta: '前往 Releases 下载 CLI ↗',
          code: `# 通过 npm 一键安装（支持 Linux / macOS / Windows 的 amd64 & arm64）
npm i -g @mudssky/askify
# 国内镜像加速：npm i -g @mudssky/askify --registry=https://registry.npmmirror.com

# 安装内置 Agent Skill 并启动本机工作台
askify skill install && askify serve`,
        },
        {
          id: 'docker',
          label: '自托管（Docker / GHCR）',
          heading: '常驻 NAS / 局域网 / 云主机，支持个人或团队多用户',
          desc: '提供 GHCR 多架构镜像（linux/amd64 + arm64），首次打开可按向导选择个人单人或团队多用户模式，原生支持 SQLite / PostgreSQL 与 S3 / OSS 预签名直传。',
          code: `# 直接拉取 GHCR 多架构正式镜像
docker pull ghcr.io/mudssky/askify:latest

# 或使用仓库自带的 compose.example.yml 一键编排
cp compose.example.yml compose.yml && docker compose up -d`,
        },
      ],
    },
    oss: {
      kicker: '100% OPEN SOURCE · MIT LICENSE',
      title: '完全免费、完全本地、无商业套路。',
      desc: '全部服务端、前端与 Wails v3 桌面壳源码 100% 以 MIT 协议公开，数据留在你自己的 SQLite / PostgreSQL 与本地或自有 S3 存储里。',
      repoBtn: 'GitHub 仓库 ↗',
      releaseBtn: '查看全部 Releases',
      footerLeft: 'askify · 独立多 Agent 审阅与集中 Ask 工作台',
      footerRight: 'MIT License · Pure Go + React + Wails v3',
    },
  },
  en: {
    nav: {
      playground: 'Playground',
      video: 'Video',
      screenshots: 'Screenshots',
      skills: 'Skills',
      features: 'Features',
      quickstart: 'Quick Start',
      github: 'GitHub',
      themes: { sepia: 'Warm', sheet: 'Light', darkroom: 'Dark' },
    },
    video: {
      kicker: 'PRODUCT VIDEO · BILINGUAL TOUR',
      title: 'See how Askify solves the last mile of multi-agent review in 2 minutes',
      subtitle:
        'Walk through AlwaysOnTop tray quick replies, 5-mode wipe comparison, bounding-box annotations, live HTML micro-apps, shareable voting sign-off, and multi-source task boards.',
      badge: 'V1 Bilingual Tour',
      editionLabel: 'Select video language edition',
      caption:
        'Includes burned-in + WebVTT subtitles for silent browsing, plus direct 720p MP4 downloads.',
      downloadMp4: 'Download MP4',
      downloadVtt: 'Subtitles (.vtt)',
    },
    hero: {
      eyebrow: 'Single Go Binary · Zero CGO · 100% MIT Open Source · Local-First',
      titlePrefix: 'One ',
      titleEmphasis: 'eye-friendly',
      titleSuffix: ' review & decision desk for all your AI agents.',
      subtitle:
        'Whether you run Claude Desktop, Cursor, Claude Code, or parallel terminal agents, askify gathers every pending question, visual before/after diff, and interactive HTML prototype into one calm desktop workspace.',
      ctaDesktop: 'Download Desktop (Win / macOS · Built-in Server)',
      ctaPlay: 'Try Interactive Demo Below ↓',
      meta: [
        '~11 MB CLI (.tar.gz)',
        'Desktop 11 MB macOS / 30 MB Win',
        'Native MCP + CLI',
        'Try Warm / Light / Dark themes top-right',
      ],
    },
    theater: {
      tabs: {
        ask: '1. Quick-Reply Popup',
        wipe: '2. Before / After Wipe',
        anno: '3. Box Annotations',
      },
      hint: 'Live interactive · Click, press 1–3, or drag',
      ask: {
        agents: [
          {
            name: 'Claude Code · UI Refactor',
            sub: 'askify_ask waiting for sign-off…',
            badge: 'Needs you',
          },
          {
            name: 'Cursor Agent · Layout Pass',
            sub: 'Pushed 2 before/after screenshots',
            badge: 'Review',
          },
          { name: 'Claude Desktop · Spec Draft', sub: 'Connected via local /mcp', badge: 'Online' },
        ],
        popupTop: 'Askify Quick-Reply Popup · Keys 1 / 2 / 3',
        question: 'Which reading layout should be the default export?',
        desc: 'Click any option to send structured JSON back to the waiting agent without switching windows.',
        options: [
          'Warm-paper long-form (recommended)',
          'Compact two-column brief',
          'Keep raw Markdown structure',
        ],
        waitHint: 'Click an option or press 1–3…',
        repliedPrefix: '✓ Sent "',
        repliedSuffix: '" · Agent resumed in 18ms',
        agentResumedPrefix: 'Received choice #',
        agentDoneBadge: 'Resumed',
        reset: 'Reset demo',
      },
      wipe: {
        beforeBadge: 'Before · High-contrast clutter',
        afterBadge: 'After · Calm warm-paper desk',
        beforeTitle: 'Cramped toolbar & terminal walls',
        beforeDesc:
          'Staring at dense high-contrast consoles strains your eyes and hides subtle UI regressions.',
        afterTitle: 'Clean hierarchy & split primary action',
        afterDesc:
          'Drag the center handle left and right to feel the built-in 1v1 PK wipe comparator.',
        dragHint: '← Drag divider to compare →',
      },
      anno: {
        canvasPrompt: 'Click anywhere on the canvas to drop a numbered box',
        sideTitle: 'Structured coordinates sent to agent',
        seed1: 'Tighten header height by 4px',
        seed2: 'Align card radius to 10px',
        addedLabel: 'Custom visual note',
        footHint: 'Also exports a composited annotated PNG',
        clear: 'Clear added boxes',
      },
    },
    screenshots: {
      kicker: 'REAL SCREENSHOTS',
      title: 'Unretouched app captures: what you see is what ships.',
      subtitle:
        'Captured directly from a live askify instance using clean offline demo fixtures. Click any image to zoom.',
      zoomHint: 'Click to inspect full resolution',
      close: 'Close',
      items: [
        {
          id: 'compare-sepia',
          tab: 'Warm Paper · Visual Diff',
          caption:
            'Before/After review workbench in Warm Paper (sepia) mode with one-click wipe, backdrop, and box annotations.',
          src: 'screenshots/workbench-compare-sepia.png',
          alt: 'Askify before/after visual comparison in warm paper theme',
        },
        {
          id: 'compare-darkroom',
          tab: 'Darkroom · Low-Glare Dark',
          caption:
            'Low-glare Darkroom theme tuned for late-night visual inspection and long specs.',
          src: 'screenshots/workbench-compare-darkroom.png',
          alt: 'Askify comparison workbench in darkroom theme',
        },
        {
          id: 'prototype-sepia',
          tab: 'Interactive HTML Prototypes',
          caption:
            'Sandboxed HTML prototype preview with Full / 1280 / 820 / 390 viewport presets and true fullscreen.',
          src: 'screenshots/workbench-prototype-sepia.png',
          alt: 'Askify interactive HTML prototype multi-viewport preview',
        },
        {
          id: 'artifacts-sepia',
          tab: 'Unified Artifact Library',
          caption:
            'Searchable gallery and table of every pushed screenshot, prototype, and report with cross-item compare.',
          src: 'screenshots/artifacts-library-sepia.png',
          alt: 'Askify unified artifact library view',
        },
      ],
    },
    skills: {
      kicker: 'EMBEDDED AGENT SKILLS · LIVE HTML',
      title: 'Two built-in Agent Skills—including interactive HTML explainers.',
      subtitle:
        'Run askify skill install offline to equip Claude Code, Codex, or OpenCode. Below is a live, zero-dependency HTML architecture explainer generated by askify-explainer—hover SVG nodes, click cards, or step through the wakeup flow right here.',
      cards: [
        {
          badge: 'CORE · DEFAULT',
          name: 'askify',
          title: 'Ultra-thin HITL discovery skill',
          desc: 'Avoids bloating agent context with giant flag manuals. Teaches agents when to route questions, visual diffs, interactive micro-apps, or shareable sign-off links to askify, pulling exact CLI syntax on demand via askify guide.',
          tags: ['Minimal prompt budget', 'discuss pause guard', 'Closed-loop wait'],
        },
        {
          badge: 'OPTIONAL · INTERACTIVE EXPLAINER',
          name: 'askify-explainer',
          title: 'Single-file interactive visual explainer kit',
          desc: 'Turns complex codebases, protocols, or diffs into zero-CDN standalone HTML pages with figure-first SVG diagrams, bidirectional hover highlighting, an interactive stepper, and live sepia / sheet / darkroom theme sync.',
          tags: ['Figure-first SVG', 'Linked hover', 'Interactive stepper'],
        },
      ],
      demoBadge: 'LIVE HTML · askify-architecture-explainer.html',
      demoHint:
        'Hover SVG nodes, click cards, or switch to the 6-step flow—synced with top-right themes',
      demoTitle: 'Askify Interactive Architecture Explainer generated by askify-explainer',
      demoCaption:
        'A real 50 KB zero-CDN single-file HTML generated directly from the codebase by askify-explainer—works offline in any browser or inside Askify’s Artifact Library.',
      openFullscreen: 'Open Fullscreen',
      installCmd: 'askify skill install --all',
    },
    features: {
      kicker: 'WHY ASKIFY',
      title:
        'Keep your focus on judgment—not hunting across 8 windows to see which agent is blocked.',
      subtitle:
        'Built for solo builders and engineers running multiple AI agents in parallel. Zero cloud lock-in, zero paywalls.',
      cards: [
        {
          num: '01 / SMART WINDOW ROUTING',
          title: 'Quick popup for simple asks, fullscreen for prototypes',
          desc: 'Short text-only choices land in a frameless AlwaysOnTop quick-reply popup (keys 1–4); rich HTML prototypes and visual diffs open directly in a maximized desktop window or browser tab, with launch-at-login and Windows notification capture.',
          tags: ['3 one-click presets', 'Multi-device exclusive', 'Autostart & lock mute'],
        },
        {
          num: '02 / VISUAL COMPARE & ANNOTATE',
          title: '5 comparison modes + numbered box annotations',
          desc: 'Switch between Grid, Flip, Vertical, Horizontal, and 1v1 Wipe slider views. Draw numbered boxes (1/2/3) on screenshots to send structured coordinates and composited PNGs back to your agent.',
          tags: ['Multi-viewport HTML', 'True fullscreen', 'PDF / DOCX / Tables'],
        },
        {
          num: '03 / SHARE LINKS & MICRO-APP BRIDGE',
          title: 'Shareable vote/sign-off links & two-way micro-apps',
          desc: 'Share auth-free /s/{code} links (optional passcode & QR) so teammates or clients can vote or sign off and wake your waiting agent directly. Sandboxed HTML micro-apps send structured JSON back via window.askify.submit.',
          tags: ['Delegated sign-off', 'window.askify.submit', 'Pinned micro-tools'],
        },
        {
          num: '04 / EYE-FRIENDLY & ARTIFACT DESK',
          title: 'Warm-paper long-form reading & unified Artifact Library',
          desc: 'Three tuned themes (sepia, sheet, darkroom) prevent terminal eye strain. Every screenshot, prototype, and report stays organized in a unified Artifact Library with virtual folders, archive downloads, and cross-instance copy.',
          tags: ['KaTeX / Mermaid', 'Bilingual UI', 'SHA-256 LRU cache'],
        },
        {
          num: '05 / SOLO OR TEAM · DUAL DB & AUDIT',
          title: 'Solo zero-config or team multi-user with dual DB & audit',
          desc: 'Run zero-config standalone or choose Multi-User Team mode in the first-run wizard (Argon2id accounts, invite links, DingTalk OAuth). Ships with SQLite & PostgreSQL dual drivers, 24-table atomic migration, zero-content telemetry, and audit logs.',
          tags: ['SQLite / PostgreSQL', 'askify db migrate', 'Local telemetry & audit'],
        },
        {
          num: '06 / ZERO LOCK-IN',
          title: 'Zero-terminal MCP setup, plus native CLI & embedded skills',
          desc: 'Askify Desktop embeds the local control plane so anyone connects via MCP in seconds. Engineers get a single-binary CLI for Claude Code, Codex, OpenCode, offline skill installation, and multi-source task boards.',
          tags: ['Streamable HTTP /mcp', 'askify skill install', 'Optional S3 / OSS'],
        },
      ],
    },
    quickstart: {
      kicker: '3-MINUTE START',
      title: 'Pick the path that fits your workflow.',
      subtitle:
        'Zero-config locally on your desktop, or one Docker Compose command for an always-on hub.',
      copy: 'Copy',
      copied: 'Copied ✓',
      tabs: [
        {
          id: 'mcp',
          label: 'Desktop + MCP (No Terminal)',
          heading: 'Launch Askify Desktop and point your AI client to local /mcp',
          desc: 'Askify Desktop ships with a built-in local server on 127.0.0.1:4173. No terminal or object storage required—local screenshots and HTML folders preview directly.',
          cta: 'Download Desktop Releases ↗',
          code: `{
  "mcpServers": {
    "askify": {
      "url": "http://127.0.0.1:4173/mcp"
    }
  }
}`,
        },
        {
          id: 'cli',
          label: 'Developer CLI (npm / Prebuilt Binary)',
          heading: 'One-line npm install for a zero-CGO single Go binary',
          desc: 'Downloads only the native binary for your OS/arch via optionalDependencies (zero postinstall scripts), or grab standalone archives with SHA256SUMS from GitHub Releases.',
          cta: 'Download CLI Releases ↗',
          code: `# Install globally via npm (Linux / macOS / Windows · amd64 & arm64)
npm i -g @mudssky/askify

# Install embedded Agent skills and start the local workbench
askify skill install && askify serve`,
        },
        {
          id: 'docker',
          label: 'Self-Hosted (Docker / GHCR)',
          heading: 'Run an always-on solo or multi-user hub on your NAS or VPS',
          desc: 'Multi-arch Alpine image on GHCR (linux/amd64 + arm64). Choose Single-User or Multi-User Team mode in the first-run wizard, backed by SQLite or PostgreSQL plus optional S3/OSS direct upload.',
          code: `# Pull the multi-arch release image from GHCR
docker pull ghcr.io/mudssky/askify:latest

# Or start with the bundled compose.example.yml
cp compose.example.yml compose.yml && docker compose up -d`,
        },
      ],
    },
    oss: {
      kicker: '100% OPEN SOURCE · MIT LICENSE',
      title: 'Free, local-first, and openly built—no paywalls.',
      desc: 'The Go control plane, React frontend, and Wails v3 desktop client are 100% MIT-licensed. Your history and assets stay on your own SQLite or PostgreSQL database and local/S3 storage.',
      repoBtn: 'GitHub Repository ↗',
      releaseBtn: 'Browse Releases',
      footerLeft: 'askify · Standalone Multi-Agent Review & Ask Desk',
      footerRight: 'MIT License · Pure Go + React + Wails v3',
    },
  },
}
