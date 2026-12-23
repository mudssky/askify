#!/usr/bin/env node
/**
 * Stages the main @<scope>/askify wrapper package and all 6 native platform
 * optionalDependencies packages from cross-compiled Go binaries or release archives.
 *
 * Usage:
 *   node npm/scripts/stage-packages.mjs \
 *     --version 0.4.0 \
 *     --scope @mudssky \
 *     --binaries-dir ./dist-cli \
 *     --out-dir ./dist-npm
 */
import { chmodSync, copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const require = createRequire(import.meta.url)
const { PLATFORM_TARGETS, normalizeScope, platformPackageName } = require('../askify/lib/resolve.js')

const SCRIPT_DIR = dirname(fileURLToPath(import.meta.url))
const ROOT_DIR = resolve(SCRIPT_DIR, '..', '..')
const TEMPLATE_DIR = resolve(SCRIPT_DIR, '..', 'askify')

function parseArgs(argv) {
  const opts = {
    version: '',
    scope: '@mudssky',
    binariesDir: '',
    outDir: '',
    allowMissing: false,
  }
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]
    if (arg === '--version') opts.version = argv[++i] ?? ''
    else if (arg === '--scope') opts.scope = argv[++i] ?? opts.scope
    else if (arg === '--binaries-dir') opts.binariesDir = argv[++i] ?? ''
    else if (arg === '--out-dir') opts.outDir = argv[++i] ?? ''
    else if (arg === '--allow-missing') opts.allowMissing = true
    else throw new Error(`Unknown flag: ${arg}`)
  }
  opts.version = opts.version.replace(/^v/, '').trim()
  if (!opts.version) throw new Error('--version is required (e.g. 0.4.0)')
  if (!opts.outDir) throw new Error('--out-dir is required')
  opts.scope = normalizeScope(opts.scope)
  return opts
}

function findBinaryForTarget(binariesDir, target) {
  if (!binariesDir) return null
  const ext = target.goos === 'windows' ? '.exe' : ''
  const candidates = [
    join(binariesDir, `askify_${target.goos}_${target.goarch}${ext}`),
    join(binariesDir, `${target.goos}_${target.goarch}`, `askify${ext}`),
    join(binariesDir, `${target.nodePlatform}-${target.nodeArch}`, `askify${ext}`),
  ]
  for (const cand of candidates) {
    if (existsSync(cand)) return cand
  }
  return null
}

function writeJson(filePath, obj) {
  writeFileSync(filePath, `${JSON.stringify(obj, null, 2)}\n`, 'utf8')
}

function main() {
  const opts = parseArgs(process.argv.slice(2))
  const outDir = resolve(opts.outDir)
  rmSync(outDir, { recursive: true, force: true })
  mkdirSync(outDir, { recursive: true })

  const templatePkg = JSON.parse(readFileSync(join(TEMPLATE_DIR, 'package.json'), 'utf8'))
  const optionalDependencies = {}
  const stagedPlatforms = []

  for (const target of PLATFORM_TARGETS) {
    const pkgName = platformPackageName(target, opts.scope)
    optionalDependencies[pkgName] = opts.version

    const binSource = findBinaryForTarget(opts.binariesDir, target)
    if (!binSource && !opts.allowMissing) {
      throw new Error(
        `Missing binary for ${target.goos}/${target.goarch} in ${opts.binariesDir || '(unset)'}`,
      )
    }

    const dirName = `askify-${target.nodePlatform}-${target.nodeArch}`
    const pkgDir = join(outDir, 'platforms', dirName)
    const binDest = join(pkgDir, target.bin)
    mkdirSync(dirname(binDest), { recursive: true })

    if (binSource) {
      copyFileSync(binSource, binDest)
      if (target.goos !== 'windows') {
        chmodSync(binDest, 0o755)
      }
    }

    const platformPkg = {
      name: pkgName,
      version: opts.version,
      description: `Prebuilt native askify binary for ${target.nodePlatform}/${target.nodeArch}`,
      license: templatePkg.license,
      os: [target.nodePlatform],
      cpu: [target.nodeArch],
      files: ['bin/', 'LICENSE'],
      repository: templatePkg.repository,
      homepage: templatePkg.homepage,
      bugs: templatePkg.bugs,
      publishConfig: templatePkg.publishConfig ?? {
        registry: 'https://registry.npmjs.org',
        access: 'public',
      },
      preferUnplugged: true,
    }
    writeJson(join(pkgDir, 'package.json'), platformPkg)
    copyFileSync(join(ROOT_DIR, 'LICENSE'), join(pkgDir, 'LICENSE'))
    stagedPlatforms.push({ name: pkgName, dir: pkgDir, hasBinary: Boolean(binSource) })
  }

  // Stage main wrapper package
  const mainDir = join(outDir, 'askify')
  mkdirSync(join(mainDir, 'bin'), { recursive: true })
  mkdirSync(join(mainDir, 'lib'), { recursive: true })
  copyFileSync(join(TEMPLATE_DIR, 'bin', 'askify.js'), join(mainDir, 'bin', 'askify.js'))
  chmodSync(join(mainDir, 'bin', 'askify.js'), 0o755)
  copyFileSync(join(TEMPLATE_DIR, 'lib', 'resolve.js'), join(mainDir, 'lib', 'resolve.js'))
  copyFileSync(join(ROOT_DIR, 'README.md'), join(mainDir, 'README.md'))
  copyFileSync(join(ROOT_DIR, 'LICENSE'), join(mainDir, 'LICENSE'))

  const mainPkg = {
    ...templatePkg,
    name: `${opts.scope}/askify`,
    version: opts.version,
    optionalDependencies,
  }
  writeJson(join(mainDir, 'package.json'), mainPkg)

  console.log(
    JSON.stringify(
      {
        version: opts.version,
        mainPackage: { name: mainPkg.name, dir: mainDir },
        platforms: stagedPlatforms,
      },
      null,
      2,
    ),
  )
}

main()
