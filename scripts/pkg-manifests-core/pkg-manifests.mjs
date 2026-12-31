// Synced from modules/modules/release-scripts/pkg-manifests; edit upstream and re-sync.
/**
 * 零第三方依赖的跨渠道包管理清单生成核心（Spec v1）：
 * - 解析标准 `SHA256SUMS` / `SHA256SUMS.txt`
 * - 渲染 Homebrew Formula（`.rb`）
 * - 渲染 Homebrew Cask（`.rb`）
 * - 渲染 Scoop Manifest（`.json`）
 */

import path from 'node:path'

/**
 * 解析标准 `sha256sum` 输出文本（`<64-hex>  [*]<filename>`）。
 *
 * @param {string} raw
 * @returns {Record<string, string>}
 */
export function parseSha256Sums(raw) {
  /** @type {Record<string, string>} */
  const map = {}
  for (const line of String(raw).split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const match = trimmed.match(/^([a-fA-F0-9]{64})\s+\*?(.+)$/)
    if (!match) continue
    const hash = match[1].toLowerCase()
    const file = path.basename(match[2].trim())
    map[file] = hash
  }
  return map
}

/**
 * 查找指定资产的 SHA-256 校验和；缺失时立即抛错（fail closed）。
 *
 * @param {Record<string, string> | Map<string, string>} sums
 * @param {string} filename
 * @returns {string}
 */
export function requireSum(sums, filename) {
  const hash = sums instanceof Map ? sums.get(filename) : sums?.[filename]
  if (!hash) {
    throw new Error(`Missing sha256 entry for "${filename}" in SHA256SUMS`)
  }
  return hash
}

/**
 * 渲染 Homebrew Formula（`.rb`）。
 *
 * @param {object} opts
 * @param {string} opts.className Formula Ruby 类名（如 `Melo` / `Askify`）
 * @param {string} opts.binName 安装后的可执行文件名（如 `melo` / `askify`）
 * @param {string} opts.version 版本号（可带或不带 `v` 前缀）
 * @param {string} opts.repo GitHub 仓库（`<owner>/<repo>`）
 * @param {string} opts.description 项目简介
 * @param {string} [opts.license='MIT'] 开源许可证
 * @param {{ darwinIntel?: string, darwinArm?: string, linuxIntel?: string, linuxArm?: string }} opts.assets 各平台归档文件名
 * @param {Record<string, string> | Map<string, string>} opts.sums 校验和映射
 * @param {string} [opts.headerComment] 可选文件头注释
 * @returns {string}
 */
export function renderHomebrewFormula({
  className,
  binName,
  version,
  repo,
  description,
  license = 'MIT',
  assets,
  sums,
  headerComment = '',
}) {
  const ver = version.replace(/^v/, '')
  const tag = `v${ver}`
  const base = `https://github.com/${repo}/releases/download/${tag}`

  /** @type {string[]} */
  const lines = []
  if (headerComment) {
    lines.push(headerComment.trimEnd(), '')
  }
  lines.push(
    `class ${className} < Formula`,
    `  desc "${description}"`,
    `  homepage "https://github.com/${repo}"`,
    `  version "${ver}"`,
    `  license "${license}"`,
    '',
  )

  if (assets.darwinIntel || assets.darwinArm) {
    lines.push('  on_macos do')
    if (assets.darwinIntel && assets.darwinArm) {
      lines.push(
        '    if Hardware::CPU.intel?',
        `      url "${base}/${assets.darwinIntel}"`,
        `      sha256 "${requireSum(sums, assets.darwinIntel)}"`,
        '    elsif Hardware::CPU.arm?',
        `      url "${base}/${assets.darwinArm}"`,
        `      sha256 "${requireSum(sums, assets.darwinArm)}"`,
        '    end',
      )
    } else if (assets.darwinArm) {
      lines.push(
        '    if Hardware::CPU.arm?',
        `      url "${base}/${assets.darwinArm}"`,
        `      sha256 "${requireSum(sums, assets.darwinArm)}"`,
        '    end',
      )
    } else if (assets.darwinIntel) {
      lines.push(
        '    if Hardware::CPU.intel?',
        `      url "${base}/${assets.darwinIntel}"`,
        `      sha256 "${requireSum(sums, assets.darwinIntel)}"`,
        '    end',
      )
    }
    lines.push('  end', '')
  }

  if (assets.linuxIntel || assets.linuxArm) {
    lines.push('  on_linux do')
    if (assets.linuxIntel && assets.linuxArm) {
      lines.push(
        '    if Hardware::CPU.intel?',
        `      url "${base}/${assets.linuxIntel}"`,
        `      sha256 "${requireSum(sums, assets.linuxIntel)}"`,
        '    elsif Hardware::CPU.arm?',
        `      url "${base}/${assets.linuxArm}"`,
        `      sha256 "${requireSum(sums, assets.linuxArm)}"`,
        '    end',
      )
    } else if (assets.linuxIntel) {
      lines.push(
        '    if Hardware::CPU.intel?',
        `      url "${base}/${assets.linuxIntel}"`,
        `      sha256 "${requireSum(sums, assets.linuxIntel)}"`,
        '    end',
      )
    } else if (assets.linuxArm) {
      lines.push(
        '    if Hardware::CPU.arm?',
        `      url "${base}/${assets.linuxArm}"`,
        `      sha256 "${requireSum(sums, assets.linuxArm)}"`,
        '    end',
      )
    }
    lines.push('  end', '')
  }

  lines.push(
    '  def install',
    `    bin.install "${binName}"`,
    '  end',
    '',
    '  test do',
    `    assert_match "${ver}", shell_output("#{bin}/${binName} --version")`,
    '  end',
    'end',
    '',
  )

  return lines.join('\n')
}

/**
 * 渲染 Homebrew Cask（`.rb`，适用于 macOS `.dmg` 桌面端）。
 *
 * @param {object} opts
 * @param {string} opts.token Cask 标识符（如 `melo`）
 * @param {string} opts.name 展示名称（如 `Melo`）
 * @param {string} opts.appBundle `.app` 目录名（如 `Melo.app`）
 * @param {string} opts.version 版本号
 * @param {string} opts.repo GitHub 仓库
 * @param {string} opts.description 项目简介
 * @param {string} opts.dmgName `.dmg` 资产文件名
 * @param {Record<string, string> | Map<string, string>} opts.sums 校验和映射
 * @param {string} [opts.arch='aarch64'] 架构标记
 * @param {string} [opts.caveats] 可选安装提示
 * @returns {string}
 */
export function renderHomebrewCask({
  token,
  name,
  appBundle,
  version,
  repo,
  description,
  dmgName,
  sums,
  arch = 'aarch64',
  caveats = '',
}) {
  const ver = version.replace(/^v/, '')
  const tag = `v${ver}`
  const sha = requireSum(sums, dmgName)
  const lines = [
    `cask "${token}" do`,
    `  arch arm: "${arch}"`,
    '',
    `  version "${ver}"`,
    `  sha256 "${sha}"`,
    '',
    `  url "https://github.com/${repo}/releases/download/${tag}/${dmgName}"`,
    `  name "${name}"`,
    `  desc "${description}"`,
    `  homepage "https://github.com/${repo}"`,
    '',
    '  depends_on arch: :arm64',
    '',
    `  app "${appBundle}"`,
  ]
  if (caveats) {
    lines.push('', '  caveats <<~EOS')
    for (const line of caveats.trimEnd().split('\n')) {
      lines.push(`    ${line}`)
    }
    lines.push('  EOS')
  }
  lines.push('end', '')
  return lines.join('\n')
}

/**
 * 渲染 Scoop Manifest（`.json`）。
 *
 * @param {object} opts
 * @param {string} opts.version 版本号
 * @param {string} opts.repo GitHub 仓库
 * @param {string} opts.description 项目简介
 * @param {string} [opts.license='MIT'] 许可证
 * @param {string[]} opts.bin 可执行文件列表（如 `['melo.exe']`）
 * @param {boolean} [opts.binPerArch=false] 为 true 时将 `bin` 写入每个 `architecture.<arch>.bin`，否则写入顶层 `bin`
 * @param {{ win64: string, arm64?: string }} opts.assets Windows 压缩包文件名
 * @param {{ win64: string, arm64?: string }} opts.autoupdateTemplates `autoupdate` URL 模板（含 `$version` 占位符）
 * @param {string} [opts.autoupdateHashUrl='$baseurl/SHA256SUMS.txt'] `autoupdate.hash.url` 模板
 * @param {Record<string, string> | Map<string, string>} opts.sums 校验和映射
 * @returns {string}
 */
export function renderScoopManifest({
  version,
  repo,
  description,
  license = 'MIT',
  bin,
  binPerArch = false,
  assets,
  autoupdateTemplates,
  autoupdateHashUrl = '$baseurl/SHA256SUMS.txt',
  sums,
}) {
  const ver = version.replace(/^v/, '')
  const tag = `v${ver}`
  const base = `https://github.com/${repo}/releases/download/${tag}`

  /** @type {Record<string, { url: string, hash: string, bin?: string[] }>} */
  const architecture = {
    '64bit': {
      url: `${base}/${assets.win64}`,
      ...(binPerArch ? { bin } : {}),
      hash: requireSum(sums, assets.win64),
    },
  }
  /** @type {Record<string, { url: string }>} */
  const autoupdateArch = {
    '64bit': {
      url: autoupdateTemplates.win64,
    },
  }

  if (assets.arm64) {
    architecture.arm64 = {
      url: `${base}/${assets.arm64}`,
      ...(binPerArch ? { bin } : {}),
      hash: requireSum(sums, assets.arm64),
    }
    if (autoupdateTemplates?.arm64) {
      autoupdateArch.arm64 = {
        url: autoupdateTemplates.arm64,
      }
    }
  }

  /** @type {Record<string, unknown>} */
  const payload = {
    version: ver,
    description,
    homepage: `https://github.com/${repo}`,
    license,
    architecture,
    ...(binPerArch ? {} : { bin }),
    checkver: 'github',
    autoupdate: {
      architecture: autoupdateArch,
      ...(autoupdateHashUrl ? { hash: { url: autoupdateHashUrl } } : {}),
    },
  }
  return `${JSON.stringify(payload, null, 2)}\n`
}
