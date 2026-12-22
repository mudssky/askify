import { readdirSync, readFileSync, statSync, unlinkSync, writeFileSync } from 'node:fs'
import { extname, join, resolve } from 'node:path'
import { gzipSync } from 'node:zlib'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

/**
 * 面向单二进制内嵌发布的零依赖构建优化插件：
 * 1. KaTeX 字体瘦身：同族字体有 .woff2 时移除冗余 .woff/.ttf（无 .woff2 时保留 .woff、移除 .ttf），
 *    并同步清理 CSS @font-face 中指向已移除字体的回退声明，避免 404；
 * 2. 将 assets/ 下大于 1KB 的文本类静态资源（.js/.css/.svg）预压缩为 .gz 并移除未压缩副本，
 *    配合 Go 侧 handleWebUI 按 Accept-Encoding 直出或透明解压，兼顾零重排与约 2.5MB 二进制瘦身。
 */
function optimizeEmbeddedAssetsPlugin(): Plugin {
  let outDir = resolve(__dirname, 'dist')

  return {
    name: 'askify-optimize-embedded-assets',
    apply: 'build',
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir)
    },
    generateBundle(_options, bundle) {
      const katexGroups = new Map<string, { woff2?: string; woff?: string; ttf?: string }>()
      for (const fileName of Object.keys(bundle)) {
        const match = /^assets\/(KaTeX_[A-Za-z0-9]+-[A-Za-z0-9]+)-[^./]+\.(woff2|woff|ttf)$/.exec(
          fileName,
        )
        if (!match) continue
        const [, stem, ext] = match
        const entry = katexGroups.get(stem) ?? {}
        entry[ext as 'woff2' | 'woff' | 'ttf'] = fileName
        katexGroups.set(stem, entry)
      }

      const removedUrls = new Set<string>()
      for (const group of katexGroups.values()) {
        if (group.woff2) {
          if (group.woff) {
            delete bundle[group.woff]
            removedUrls.add(`/${group.woff}`)
          }
          if (group.ttf) {
            delete bundle[group.ttf]
            removedUrls.add(`/${group.ttf}`)
          }
        } else if (group.woff && group.ttf) {
          delete bundle[group.ttf]
          removedUrls.add(`/${group.ttf}`)
        }
      }

      if (removedUrls.size === 0) return

      for (const output of Object.values(bundle)) {
        if (output.type !== 'asset' || !output.fileName.endsWith('.css')) continue
        let css =
          typeof output.source === 'string'
            ? output.source
            : Buffer.from(output.source).toString('utf8')
        for (const removedUrl of removedUrls) {
          const escaped = removedUrl.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
          css = css
            .replace(new RegExp(`,\\s*url\\(["']?${escaped}["']?\\)\\s*format\\([^)]*\\)`, 'g'), '')
            .replace(new RegExp(`url\\(["']?${escaped}["']?\\)\\s*format\\([^)]*\\)\\s*,`, 'g'), '')
        }
        output.source = css
      }
    },
    closeBundle() {
      const assetsDir = join(outDir, 'assets')
      let entries: string[]
      try {
        entries = readdirSync(assetsDir)
      } catch {
        return
      }
      const compressibleExts = new Set(['.js', '.css', '.svg'])
      for (const name of entries) {
        const fullPath = join(assetsDir, name)
        const ext = extname(name).toLowerCase()
        if (!compressibleExts.has(ext)) continue
        const st = statSync(fullPath)
        if (!st.isFile() || st.size <= 1024) continue
        const raw = readFileSync(fullPath)
        const gz = gzipSync(raw, { level: 9 })
        if (gz.length < raw.length) {
          writeFileSync(`${fullPath}.gz`, gz)
          unlinkSync(fullPath)
        }
      }
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), optimizeEmbeddedAssetsPlugin()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:4173',
        changeOrigin: true,
      },
      '/mcp': {
        target: 'http://127.0.0.1:4173',
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: {
      input: {
        main: resolve(__dirname, 'index.html'),
        popup: resolve(__dirname, 'popup.html'),
        share: resolve(__dirname, 'share.html'),
      },
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) {
            return undefined
          }
          if (id.includes('/katex/')) {
            return 'vendor-katex'
          }
          if (id.includes('/highlight.js/') || id.includes('/lowlight/')) {
            return 'vendor-highlight'
          }
          if (
            id.includes('/react-markdown/') ||
            id.includes('/remark-') ||
            id.includes('/rehype-') ||
            id.includes('/micromark') ||
            id.includes('/mdast-') ||
            id.includes('/hast-') ||
            id.includes('/unist-')
          ) {
            return 'vendor-markdown'
          }
          if (id.includes('/@tanstack/')) {
            return 'vendor-tanstack'
          }
          if (id.includes('/react-dom/') || id.includes('/react/') || id.includes('/scheduler/')) {
            return 'vendor-react'
          }
          return undefined
        },
      },
    },
  },
})
