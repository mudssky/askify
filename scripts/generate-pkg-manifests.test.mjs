import assert from 'node:assert/strict'
import test from 'node:test'
import {
  parseChecksums,
  renderHomebrewFormula,
  renderScoopManifest,
} from './generate-pkg-manifests.mjs'

const SAMPLE_SUMS = [
  `${'a'.repeat(64)}  askify_0.7.3_darwin_amd64.tar.gz`,
  `${'b'.repeat(64)}  askify_0.7.3_darwin_arm64.tar.gz`,
  `${'c'.repeat(64)}  askify_0.7.3_linux_amd64.tar.gz`,
  `${'d'.repeat(64)}  askify_0.7.3_linux_arm64.tar.gz`,
  `${'e'.repeat(64)}  askify_0.7.3_windows_amd64.zip`,
  `${'f'.repeat(64)}  askify_0.7.3_windows_arm64.zip`,
].join('\n')

test('parseChecksums parses standard sha256sum output', () => {
  const map = parseChecksums(SAMPLE_SUMS)
  assert.equal(map.size, 6)
  assert.equal(map.get('askify_0.7.3_darwin_arm64.tar.gz'), 'b'.repeat(64))
  assert.equal(map.get('askify_0.7.3_windows_amd64.zip'), 'e'.repeat(64))
})

test('renderHomebrewFormula emits valid multi-arch formula', () => {
  const checksums = parseChecksums(SAMPLE_SUMS)
  const rb = renderHomebrewFormula({ version: 'v0.7.3', repo: 'mudssky/askify', checksums })
  assert.match(rb, /class Askify < Formula/)
  assert.match(rb, /version "0\.7\.3"/)
  assert.match(
    rb,
    /https:\/\/github\.com\/mudssky\/askify\/releases\/download\/v0\.7\.3\/askify_0\.7\.3_darwin_arm64\.tar\.gz/,
  )
  assert.match(rb, new RegExp(`sha256 "${'b'.repeat(64)}"`))
  assert.match(rb, /bin\.install "askify"/)
  assert.match(rb, /shell_output\("#\{bin\}\/askify --version"\)/)
})

test('renderScoopManifest emits valid 64bit + arm64 manifest with autoupdate', () => {
  const checksums = parseChecksums(SAMPLE_SUMS)
  const raw = renderScoopManifest({ version: '0.7.3', repo: 'mudssky/askify', checksums })
  const parsed = JSON.parse(raw)
  assert.equal(parsed.version, '0.7.3')
  assert.equal(parsed.license, 'MIT')
  assert.equal(parsed.architecture['64bit'].hash, 'e'.repeat(64))
  assert.equal(parsed.architecture.arm64.hash, 'f'.repeat(64))
  assert.deepEqual(parsed.architecture['64bit'].bin, ['askify.exe'])
  assert.equal(parsed.autoupdate.hash.url, '$baseurl/SHA256SUMS.txt')
})

test('throws when required platform checksum is missing', () => {
  const partial = parseChecksums(`${'a'.repeat(64)}  askify_0.7.3_darwin_amd64.tar.gz`)
  assert.throws(
    () => renderHomebrewFormula({ version: '0.7.3', repo: 'mudssky/askify', checksums: partial }),
    /Missing SHA256/,
  )
  assert.throws(
    () => renderScoopManifest({ version: '0.7.3', repo: 'mudssky/askify', checksums: partial }),
    /Missing SHA256/,
  )
})
