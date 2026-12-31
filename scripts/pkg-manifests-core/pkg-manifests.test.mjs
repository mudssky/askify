// Synced from modules/modules/release-scripts/pkg-manifests; edit upstream and re-sync.
import assert from 'node:assert/strict'
import test from 'node:test'

import {
  parseSha256Sums,
  renderHomebrewCask,
  renderHomebrewFormula,
  renderScoopManifest,
  requireSum,
} from './pkg-manifests.mjs'

const SHA_A = 'a'.repeat(64)
const SHA_B = 'b'.repeat(64)
const SHA_C = 'c'.repeat(64)
const SHA_D = 'd'.repeat(64)
const SHA_E = 'e'.repeat(64)

test('parseSha256Sums parses standard and asterisk-prefixed entries', () => {
  const raw = [
    `${SHA_A.toUpperCase()}  dist/demo-v1.2.3-darwin-arm64.tar.gz`,
    `${SHA_B} *demo-v1.2.3-linux-amd64.tar.gz`,
    'invalid line ignored',
  ].join('\n')
  const sums = parseSha256Sums(raw)
  assert.equal(sums['demo-v1.2.3-darwin-arm64.tar.gz'], SHA_A)
  assert.equal(sums['demo-v1.2.3-linux-amd64.tar.gz'], SHA_B)
  assert.throws(() => requireSum(sums, 'missing.zip'), /Missing sha256 entry/)
})

test('renderHomebrewFormula, Cask, and ScoopManifest produce valid artifacts', () => {
  const sums = {
    'demo-v1.2.3-darwin-arm64.tar.gz': SHA_A,
    'demo-v1.2.3-linux-amd64.tar.gz': SHA_B,
    'demo-v1.2.3-linux-arm64.tar.gz': SHA_C,
    'Demo_1.2.3_aarch64.dmg': SHA_D,
    'demo-v1.2.3-windows-amd64.zip': SHA_E,
  }

  const formula = renderHomebrewFormula({
    className: 'Demo',
    binName: 'demo',
    version: 'v1.2.3',
    repo: 'example/demo',
    description: 'Demo CLI tool',
    assets: {
      darwinArm: 'demo-v1.2.3-darwin-arm64.tar.gz',
      linuxIntel: 'demo-v1.2.3-linux-amd64.tar.gz',
      linuxArm: 'demo-v1.2.3-linux-arm64.tar.gz',
    },
    sums,
  })
  assert.match(formula, /class Demo < Formula/)
  assert.match(formula, new RegExp(`sha256 "${SHA_A}"`))
  assert.match(formula, /bin\.install "demo"/)

  const cask = renderHomebrewCask({
    token: 'demo',
    name: 'Demo',
    appBundle: 'Demo.app',
    version: '1.2.3',
    repo: 'example/demo',
    description: 'Demo desktop app',
    dmgName: 'Demo_1.2.3_aarch64.dmg',
    sums,
    caveats: 'Run xattr -cr /Applications/Demo.app',
  })
  assert.match(cask, /cask "demo" do/)
  assert.match(cask, new RegExp(`sha256 "${SHA_D}"`))
  assert.match(cask, /xattr -cr/)

  const scoopRaw = renderScoopManifest({
    version: '1.2.3',
    repo: 'example/demo',
    description: 'Demo CLI tool',
    bin: ['demo.exe'],
    assets: { win64: 'demo-v1.2.3-windows-amd64.zip' },
    autoupdateTemplates: {
      win64:
        'https://github.com/example/demo/releases/download/v$version/demo-v$version-windows-amd64.zip',
    },
    sums,
  })
  const scoop = JSON.parse(scoopRaw)
  assert.equal(scoop.version, '1.2.3')
  assert.equal(scoop.architecture['64bit'].hash, SHA_E)
  assert.deepEqual(scoop.bin, ['demo.exe'])
  assert.equal(scoop.autoupdate.hash.url, '$baseurl/SHA256SUMS.txt')
})
