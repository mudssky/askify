import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { MarkdownView as MarkdownRenderer } from '../components/MarkdownRenderer'
import { preprocessGitLabMarkdown } from './markdown'

describe('GitLab markdown preprocessing & rendering', () => {
  it('strips single-line and multi-line HTML comments outside code blocks', () => {
    const raw = [
      '<!-- sync:controls:start:v1 -->',
      '',
      '> 当前状态：待处理',
      '',
      '<!--',
      'multi-line hidden metadata',
      '-->',
      '',
      '行内代码示例：`<!-- keep-inline -->`',
      '',
      '```html',
      '<!-- keep-fenced-comment -->',
      '<details><summary>code</summary></details>',
      '```',
    ].join('\n')

    const processed = preprocessGitLabMarkdown(raw)
    expect(processed).not.toContain('sync:controls:start:v1')
    expect(processed).not.toContain('multi-line hidden metadata')
    expect(processed).toContain('`<!-- keep-inline -->`')
    expect(processed).toContain('<!-- keep-fenced-comment -->')
    expect(processed).toContain('> 当前状态：待处理')
  })

  it('separates details/summary blocks so nested GFM checklists parse cleanly', () => {
    const raw = [
      '<details>',
      '<summary>🛠 修改状态</summary>',
      '<!-- sync:controls:status-list -->',
      '- [ ] 处理中',
      '- [x] 开发完成',
      '</details>',
      '<details>',
      '<summary>🤖 处理须知</summary>',
      '- 第一条说明',
      '</details>',
    ].join('\n')

    const html = renderToStaticMarkup(
      createElement(MarkdownRenderer, { content: raw, flavor: 'gitlab' }),
    )

    expect(html).not.toContain('sync:controls:status-list')
    expect(html).not.toContain('&lt;details&gt;')
    expect(html).not.toContain('&lt;summary&gt;')
    expect(html).toContain('<details>')
    expect(html).toContain('<summary>🛠 修改状态</summary>')
    expect(html).toContain('<summary>🤖 处理须知</summary>')
    expect(html).toContain('type="checkbox"')
    expect(html).toContain('处理中')
    expect(html).toContain('开发完成')
    expect(html).toContain('第一条说明')
  })

  it('sanitizes dangerous HTML/scripts in gitlab flavor while keeping safe tags & default flavor unchanged', () => {
    const raw = [
      '正常文本 <sub>注脚</sub>',
      '',
      '<script>alert(1)</script>',
      '<img src="https://example.com/a.png" onerror="alert(2)" />',
      '<a href="javascript:alert(3)">bad</a>',
    ].join('\n')

    const gitlabHtml = renderToStaticMarkup(
      createElement(MarkdownRenderer, { content: raw, flavor: 'gitlab' }),
    )
    expect(gitlabHtml).toContain('<sub>注脚</sub>')
    expect(gitlabHtml).not.toContain('<script')
    expect(gitlabHtml).not.toContain('onerror')
    expect(gitlabHtml).not.toContain('javascript:alert')

    // 默认 flavor 保持原管道不变，不解析原始 HTML
    const defaultHtml = renderToStaticMarkup(
      createElement(MarkdownRenderer, {
        content: '<details><summary>原始文本</summary></details>',
        flavor: 'default',
      }),
    )
    expect(defaultHtml).not.toContain('<details>')
    expect(defaultHtml).toContain('&lt;details&gt;')
  })
})
