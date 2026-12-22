'use strict'

const test = require('node:test')
const assert = require('node:assert/strict')
const { execFileSync } = require('node:child_process')
const { mkdtempSync, readFileSync, rmSync, writeFileSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join, resolve } = require('node:path')

const {
  PLATFORM_TARGETS,
  normalizeScope,
  platformPackageName,
  resolveBinaryPath,
} = require('../lib/resolve')

test('normalizeScope ensures leading @ and defaults to @mudssky', () => {
  assert.equal(normalizeScope(''), '@mudssky')
  assert.equal(normalizeScope('askify'), '@askify')
  assert.equal(normalizeScope('@mudssky'), '@mudssky')
})

test('resolveBinaryPath honors ASKIFY_BINARY_PATH override', () => {
  const got = resolveBinaryPath({
    platform: 'linux',
    arch: 'x64',
    env: { ASKIFY_BINARY_PATH: '/custom/bin/askify' },
    resolveFn: () => {
      throw new Error('should not call resolveFn')
    },
  })
  assert.equal(got, '/custom/bin/askify')
})

test('resolveBinaryPath maps all 6 supported platforms cleanly', () => {
  for (const target of PLATFORM_TARGETS) {
    let seen = ''
    const resolved = resolveBinaryPath({
      platform: target.nodePlatform,
      arch: target.nodeArch,
      env: {},
      scope: '@mudssky',
      resolveFn: (specifier) => {
        seen = specifier
        return `/node_modules/${specifier}`
      },
    })
    const expected = `${platformPackageName(target, '@mudssky')}/${target.bin}`
    assert.equal(seen, expected)
    assert.equal(resolved, `/node_modules/${expected}`)
  }
})

test('resolveBinaryPath gives actionable error when optional package is missing', () => {
  assert.throws(
    () =>
      resolveBinaryPath({
        platform: 'win32',
        arch: 'x64',
        env: {},
        scope: '@mudssky',
        resolveFn: () => {
          throw new Error('MODULE_NOT_FOUND')
        },
      }),
    (err) => {
      assert.match(err.message, /@mudssky\/askify-win32-x64/)
      assert.match(err.message, /registry\.npmmirror\.com/)
      return true
    },
  )
})

test('stage-packages.mjs generates valid main and 6 platform manifests', () => {
  const tmp = mkdtempSync(join(tmpdir(), 'askify-npm-stage-'))
  try {
    const binDir = join(tmp, 'bins')
    const outDir = join(tmp, 'out')
    execFileSync('mkdir', ['-p', binDir])
    for (const target of PLATFORM_TARGETS) {
      const ext = target.goos === 'windows' ? '.exe' : ''
      writeFileSync(join(binDir, `askify_${target.goos}_${target.goarch}${ext}`), 'fake-bin')
    }

    const script = resolve(__dirname, '..', '..', 'scripts', 'stage-packages.mjs')
    execFileSync(
      process.execPath,
      [script, '--version', 'v0.4.0-rc.1', '--scope', '@mudssky', '--binaries-dir', binDir, '--out-dir', outDir],
      { stdio: 'pipe' },
    )

    const mainPkg = JSON.parse(readFileSync(join(outDir, 'askify', 'package.json'), 'utf8'))
    assert.equal(mainPkg.name, '@mudssky/askify')
    assert.equal(mainPkg.version, '0.4.0-rc.1')
    assert.equal(Object.keys(mainPkg.optionalDependencies).length, 6)
    assert.equal(mainPkg.optionalDependencies['@mudssky/askify-win32-x64'], '0.4.0-rc.1')

    const linuxPkg = JSON.parse(
      readFileSync(join(outDir, 'platforms', 'askify-linux-x64', 'package.json'), 'utf8'),
    )
    assert.deepEqual(linuxPkg.os, ['linux'])
    assert.deepEqual(linuxPkg.cpu, ['x64'])
    assert.equal(linuxPkg.version, '0.4.0-rc.1')
  } finally {
    rmSync(tmp, { recursive: true, force: true })
  }
})
