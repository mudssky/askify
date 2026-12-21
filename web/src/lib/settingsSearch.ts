export interface SettingsSectionMeta {
  id: string
  label: string
  desktopOnly?: boolean
  keywords: readonly string[]
}

/**
 * 统一设置页全部区块的目录与检索索引（支持中英文、功能别名与常见参数词）。
 */
export const SETTINGS_SECTIONS_CATALOG: readonly SettingsSectionMeta[] = [
  {
    id: 'sec-overview',
    label: '服务概览',
    keywords: [
      '服务',
      '状态',
      '健康',
      'health',
      '版本',
      'version',
      '数据库',
      'sqlite',
      's3',
      'rustfs',
      '鉴权',
      'auth',
      '工作区',
    ],
  },
  {
    id: 'sec-desktop-conn',
    label: '连接与缓存',
    desktopOnly: true,
    keywords: [
      '桌面',
      '连接',
      '远端',
      'remote',
      'local',
      '单机',
      'token',
      '缓存',
      'cache',
      'lru',
      '磁盘',
      '更新',
      'update',
      '升级',
    ],
  },
  {
    id: 'sec-desktop-popup',
    label: '桌面弹窗',
    desktopOnly: true,
    keywords: [
      '弹窗',
      'popup',
      '浮窗',
      '置顶',
      'alwaysontop',
      '托盘',
      'tray',
      '通知',
      'notify',
      '位置',
      '九宫格',
      '测试弹窗',
      '关闭到托盘',
      '勿扰',
      'dnd',
      '静默',
      '锁屏',
      '多设备',
      '设备',
      '接管',
      '自动跟随',
      'follow_active',
      'single_device',
      'mute',
    ],
  },
  {
    id: 'sec-desktop-memory',
    label: '内存策略',
    desktopOnly: true,
    keywords: [
      '内存',
      'memory',
      'webview',
      '休眠',
      '释放',
      'release',
      'idle',
      'keep',
      'aggressive',
      '低内存',
      '后台',
      '白屏',
    ],
  },
  {
    id: 'sec-theme',
    label: '外观皮肤',
    keywords: [
      '外观',
      '皮肤',
      '主题',
      'theme',
      '明暗',
      '深色',
      '暗色',
      '浅色',
      'dark',
      'light',
      'sheet',
      'sepia',
      'darkroom',
      '跟随系统',
      '强调色',
      'accent',
      '主题色',
      '紧凑',
      '密度',
      'density',
      '动效',
      '动画',
      'motion',
      '侧栏',
      '画布',
      '底色',
      '预览',
    ],
  },
  {
    id: 'sec-typography',
    label: '字体排版',
    keywords: [
      '字体',
      'font',
      '排版',
      '字号',
      '缩放',
      'scale',
      '正文',
      '等宽',
      'mono',
      '自定义字体',
      'markdown',
      '行高',
      '列宽',
      '76ch',
      '代码换行',
      'wrap',
      '阅读',
      '预览',
    ],
  },
  {
    id: 'sec-shortcuts',
    label: '提交快捷键',
    keywords: ['快捷键', 'shortcut', '键盘', 'keyboard', 'enter', 'ctrl', 'cmd', '提交', '发送'],
  },
  {
    id: 'sec-sounds',
    label: '提示音效',
    keywords: [
      '音效',
      '声音',
      'sound',
      'audio',
      '提示音',
      '铃声',
      '静音',
      '音量',
      'mp3',
      'wav',
      '上传',
      '自定义音效',
    ],
  },
  {
    id: 'sec-task-sources',
    label: '外部任务源',
    keywords: [
      '任务源',
      '外部',
      'gitlab',
      'gitea',
      'github',
      'issue',
      '同步',
      'sync',
      'token',
      'pat',
      '标签映射',
      '看板列',
      '项目',
      '群组',
      '清理',
      '测试连接',
      '轮询',
    ],
  },
  {
    id: 'sec-routing',
    label: '决策路由',
    keywords: [
      '路由',
      'routing',
      'responder',
      '人工',
      'manual',
      '自动',
      'auto',
      '自动回复',
      '托管',
      'supervisor',
      '项目模式',
    ],
  },
  {
    id: 'sec-queue',
    label: '队列调度',
    keywords: [
      '队列',
      'queue',
      '排序',
      'fifo',
      'lifo',
      '优先级',
      'priority',
      '自动下一条',
      'auto_advance',
      '提权',
      'escalated',
    ],
  },
  {
    id: 'sec-prompt',
    label: 'Agent 模板',
    keywords: ['模板', 'prompt', '提示词', 'askify', 'agent', 'claude', 'codex', '复制', '指令'],
  },
]

/**
 * 返回当前环境（桌面壳 vs 浏览器）下可见的设置区块列表。
 */
export function getAvailableSettingsSections(isDesktop: boolean): SettingsSectionMeta[] {
  return SETTINGS_SECTIONS_CATALOG.filter((sec) => isDesktop || !sec.desktopOnly)
}

/**
 * 对设置区块列表执行空格分词多条件实时检索（大小写不敏感）。
 */
export function filterSettingsSections(
  sections: readonly SettingsSectionMeta[],
  query: string,
): SettingsSectionMeta[] {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean)
  if (tokens.length === 0) {
    return [...sections]
  }
  return sections.filter((sec) => {
    const haystack = [sec.id, sec.label, ...sec.keywords].join(' ').toLowerCase()
    return tokens.every((tk) => haystack.includes(tk))
  })
}
