#!/usr/bin/env node
'use strict'

const { spawnSync } = require('node:child_process')
const pkg = require('../package.json')
const { resolveBinaryPath } = require('../lib/resolve')

function deriveScope(pkgName) {
  if (typeof pkgName === 'string' && pkgName.startsWith('@') && pkgName.includes('/')) {
    return pkgName.slice(0, pkgName.indexOf('/'))
  }
  return undefined
}

let binPath
try {
  binPath = resolveBinaryPath({ scope: deriveScope(pkg.name) })
} catch (err) {
  console.error(err instanceof Error ? err.message : String(err))
  process.exit(1)
}

const result = spawnSync(binPath, process.argv.slice(2), {
  stdio: 'inherit',
  windowsHide: false,
})

if (result.error) {
  console.error(`askify: failed to execute ${binPath}: ${result.error.message}`)
  process.exit(1)
}

if (result.signal) {
  process.kill(process.pid, result.signal)
}

process.exit(result.status ?? 1)
