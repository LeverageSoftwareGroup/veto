#!/usr/bin/env node
import { spawn } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { constants } from 'node:os'
import { fileURLToPath } from 'node:url'
import { platforms } from './platforms.mjs'

const forwardedSignals = ['SIGINT', 'SIGTERM', 'SIGHUP']

function fail(message) {
  console.error(`veto: ${message}`)
  process.exitCode = 2
}

function requireElf(program) {
  if (readFileSync(program).toString('latin1', 0, 4) !== '\x7fELF') throw new Error('the file is not a Linux program')
}

function run(program) {
  const failStart = (error) => fail(`could not start ${program}: ${error.message}`)
  let child
  if (process.platform !== 'win32') {
    for (const signal of forwardedSignals) process.on(signal, () => child?.kill(signal))
  }
  try {
    if (process.platform === 'linux') requireElf(program)
    child = spawn(program, process.argv.slice(2), { stdio: 'inherit' })
  } catch (error) {
    failStart(error)
    return
  }
  child.on('error', failStart)
  child.on('exit', (code, signal) => {
    process.exitCode = signal ? 128 + constants.signals[signal] : code
  })
}

const current = platforms.find(({ platform, arch }) => platform === process.platform && arch === process.arch)
if (current) {
  run(fileURLToPath(new URL(`programs/${current.program}`, import.meta.url)))
} else {
  const supported = platforms.map(({ platform, arch }) => `${platform} ${arch}`).join(', ')
  fail(`this package has no program for ${process.platform} ${process.arch}. Supported platforms: ${supported}.`)
}
