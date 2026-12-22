'use strict'

const DEFAULT_SCOPE = '@mudssky'

/**
 * 平台与架构到 npm optionalDependencies 原生二进制子包的映射表。
 * 与 Go 交叉编译矩阵（linux/darwin/windows × amd64/arm64）一一对应。
 */
const PLATFORM_TARGETS = Object.freeze([
  { nodePlatform: 'linux', nodeArch: 'x64', goos: 'linux', goarch: 'amd64', bin: 'bin/askify' },
  { nodePlatform: 'linux', nodeArch: 'arm64', goos: 'linux', goarch: 'arm64', bin: 'bin/askify' },
  { nodePlatform: 'darwin', nodeArch: 'arm64', goos: 'darwin', goarch: 'arm64', bin: 'bin/askify' },
  { nodePlatform: 'darwin', nodeArch: 'x64', goos: 'darwin', goarch: 'amd64', bin: 'bin/askify' },
  { nodePlatform: 'win32', nodeArch: 'x64', goos: 'windows', goarch: 'amd64', bin: 'bin/askify.exe' },
  { nodePlatform: 'win32', nodeArch: 'arm64', goos: 'windows', goarch: 'arm64', bin: 'bin/askify.exe' },
])

function normalizeScope(scope) {
  const s = String(scope || DEFAULT_SCOPE).trim()
  if (!s) return DEFAULT_SCOPE
  return s.startsWith('@') ? s : `@${s}`
}

function platformPackageName(target, scope = DEFAULT_SCOPE) {
  return `${normalizeScope(scope)}/askify-${target.nodePlatform}-${target.nodeArch}`
}

function findPlatformTarget(platform, arch) {
  return (
    PLATFORM_TARGETS.find((t) => t.nodePlatform === platform && t.nodeArch === arch) || null
  )
}

function resolveBinaryPath(options = {}) {
  const platform = options.platform ?? process.platform
  const arch = options.arch ?? process.arch
  const env = options.env ?? process.env
  const scope = normalizeScope(options.scope)
  const resolveFn = options.resolveFn ?? ((specifier) => require.resolve(specifier))

  const override = env && typeof env.ASKIFY_BINARY_PATH === 'string' ? env.ASKIFY_BINARY_PATH.trim() : ''
  if (override) {
    return override
  }

  const target = findPlatformTarget(platform, arch)
  if (!target) {
    throw new Error(
      `askify: unsupported platform ${platform}/${arch}. Download a binary or build from source at https://github.com/mudssky/askify/releases`,
    )
  }

  const pkgName = platformPackageName(target, scope)
  const specifier = `${pkgName}/${target.bin}`
  try {
    return resolveFn(specifier)
  } catch (err) {
    const mainPkg = `${scope}/askify`
    throw new Error(
      [
        `askify: could not locate native binary package "${pkgName}" for ${platform}/${arch}.`,
        'This usually happens if optionalDependencies were skipped (e.g. --no-optional) or installed on a different OS/CPU.',
        `Reinstall with: npm i -g ${mainPkg} (China mirror: npm i -g ${mainPkg} --registry=https://registry.npmmirror.com)`,
        `Underlying error: ${err instanceof Error ? err.message : String(err)}`,
      ].join('\n'),
    )
  }
}

module.exports = {
  DEFAULT_SCOPE,
  PLATFORM_TARGETS,
  normalizeScope,
  platformPackageName,
  findPlatformTarget,
  resolveBinaryPath,
}
