import assert from 'node:assert/strict'
import { execFileSync, execSync, spawn, spawnSync } from 'node:child_process'
import { once } from 'node:events'
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, realpathSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { after, before, test } from 'node:test'
import { setTimeout as sleep } from 'node:timers/promises'
import { fileURLToPath, pathToFileURL } from 'node:url'

const windows = process.platform === 'win32'
const builder = fileURLToPath(new URL('build.mjs', import.meta.url))
const tmp = realpathSync.native(mkdtempSync(path.join(tmpdir(), 'veto-npm-')))
const built = path.join(tmp, 'package')
const home = path.join(tmp, 'home')
const project = path.join(tmp, 'project')
const work = path.join(project, 'work')
const installed = path.join(project, 'node_modules', '@leveragesoftware', 'veto')
const npmCli = execSync('npm exec -c "node -p process.env.npm_execpath"', { cwd: tmp, encoding: 'utf8' }).trim()
const npxCli = path.join(path.dirname(npmCli), 'npx-cli.js')
const searchPath = cleanSearchPath()
const env = cleanEnv()

const programs = [
  ['veto-darwin-arm64', 'darwin', 'arm64'],
  ['veto-darwin-x64', 'darwin', 'amd64'],
  ['veto-linux-arm64', 'linux', 'arm64'],
  ['veto-linux-x64', 'linux', 'amd64'],
  ['veto-win32-arm64.exe', 'windows', 'arm64'],
  ['veto-win32-x64.exe', 'windows', 'amd64'],
]
const currentProgram = `veto-${process.platform}-${process.arch}${windows ? '.exe' : ''}`

function findCommand(name, folders) {
  const file = windows ? `${name}.exe` : name
  return folders.map((folder) => path.join(folder, file)).find((candidate) => existsSync(candidate))
}

function cleanSearchPath() {
  const git = findCommand('git', process.env.PATH.split(path.delimiter))
  assert.ok(git, 'git must be on PATH')
  if (windows) {
    return [path.dirname(process.execPath), path.join(process.env.SystemRoot, 'System32'), path.dirname(git)]
  }
  const tools = path.join(tmp, 'tools')
  mkdirSync(tools)
  symlinkSync(process.execPath, path.join(tools, 'node'))
  symlinkSync('/bin/sh', path.join(tools, 'sh'))
  symlinkSync(git, path.join(tools, 'git'))
  return [tools]
}

function cleanEnv() {
  const inherited = windows ? Object.entries(process.env).filter(([name]) => name.toUpperCase() !== 'PATH') : []
  return {
    ...Object.fromEntries(inherited),
    PATH: searchPath.join(path.delimiter),
    HOME: home,
    npm_config_cache: path.join(tmp, 'cache'),
    npm_config_userconfig: path.join(home, 'npmrc'),
    npm_config_update_notifier: 'false',
  }
}

function node(args, options = {}) {
  const result = spawnSync(process.execPath, args, { cwd: work, env, encoding: 'utf8', maxBuffer: Infinity, timeout: 120_000, ...options })
  assert.ifError(result.error)
  return { code: result.status, stdout: result.stdout, stderr: result.stderr }
}

function npm(args, cwd) {
  const result = node([npmCli, ...args], { cwd })
  assert.equal(result.code, 0, result.stderr)
}

function npxVeto(args, options) {
  return node([npxCli, 'veto', ...args], options)
}

function listFiles(folder) {
  return readdirSync(folder, { recursive: true, withFileTypes: true })
    .filter((entry) => !entry.isDirectory())
    .map((entry) => path.relative(folder, path.join(entry.parentPath, entry.name)).replaceAll(path.sep, '/'))
    .sort()
}

function copyInstalled(name) {
  const copy = path.join(tmp, name)
  cpSync(installed, copy, { recursive: true })
  return { launcher: path.join(copy, 'veto.mjs'), program: path.join(copy, 'programs', currentProgram) }
}

function write(name, text) {
  writeFileSync(path.join(work, name), text)
}

before(() => {
  mkdirSync(path.join(home, '.config', 'git'), { recursive: true })
  writeFileSync(path.join(home, '.config', 'git', 'ignore'), 'global.txt\n')
  mkdirSync(work, { recursive: true })
  execFileSync(process.execPath, [builder, '10.0.7-rc.10', built, ...(windows ? ['--test-package'] : [])], { stdio: ['ignore', 'ignore', 'inherit'] })
  npm(['pack', '--pack-destination', tmp], built)
  const [packed] = readdirSync(tmp).filter((name) => name.endsWith('.tgz'))
  writeFileSync(path.join(project, 'package.json'), '{}')
  npm(['install', '--ignore-scripts', '--offline', '--no-audit', '--no-fund', path.join(tmp, packed)], project)
  write('rules.json', '{"version": 1, "rules": [{"id": "b", "title": "No bar", "literals": ["bar"]}]}')
})

after(() => rmSync(tmp, { recursive: true, force: true, maxRetries: 10 }))

test('R1 R8 npx runs the packed version with no Go and no other veto', () => {
  assert.equal(findCommand('go', searchPath), undefined)
  assert.equal(findCommand('veto', searchPath), undefined)
  assert.deepEqual(npxVeto(['--version']), { code: 0, stdout: 'veto 10.0.7-rc.10\n', stderr: '' })
  assert.equal(JSON.parse(readFileSync(path.join(installed, 'package.json'), 'utf8')).version, '10.0.7-rc.10')
})

test('R2 standard input reaches the program and only the program writes output', () => {
  const result = npxVeto(['-c', 'rules.json', '--stdin', '--format', 'json'], { input: 'bar' })
  assert.equal(result.stderr, '')
  const report = JSON.parse(result.stdout)
  assert.equal(report.findings.length, 1)
  assert.equal(report.findings[0].matched_text, 'bar')
  assert.equal(result.code, 1)
})

test('R2 a relative target with a space and a non-ASCII letter names the file', () => {
  write('my file é.txt', 'bar')
  const result = npxVeto(['-c', 'rules.json', '--format', 'json', 'my file é.txt'])
  assert.equal(result.stderr, '')
  const report = JSON.parse(result.stdout)
  assert.deepEqual(report.findings.map(({ file }) => file), [path.join(work, 'my file é.txt')])
})

test('R2 a Windows path without a drive or relative to a drive names the file', { skip: !windows }, (t) => {
  write('drive.txt', 'bar')
  write('drive-rules.json', '{"version": 1, "rules": [{"id": "b", "title": "No bar", "files": ["*.txt"], "literals": ["bar"]}]}')
  const file = path.join(work, 'drive.txt')
  const drive = file.slice(0, 2)
  const otherDrive = [...'ZYXWVUTSRQP'].map((letter) => `${letter}:`).find((candidate) => !existsSync(`${candidate}\\`))
  assert.ok(otherDrive, 'a drive letter must be free')
  execFileSync('subst', [otherDrive, work])
  t.after(() => execFileSync('subst', [otherDrive, '/D']))
  const targets = [
    [file.slice(2), file],
    [file.slice(2).replaceAll('\\', '/'), file],
    [`${drive}drive.txt`, file],
    [`${otherDrive}drive.txt`, `${otherDrive}\\drive.txt`],
  ]
  for (const [target, expected] of targets) {
    const result = node([path.join(installed, 'veto.mjs'), '-c', 'drive-rules.json', '--format', 'json', target])
    assert.equal(result.stderr, '', target)
    assert.deepEqual(JSON.parse(result.stdout).findings.map((finding) => finding.file), [expected], target)
  }
})

test('R2 errors stay on stderr', () => {
  const result = npxVeto(['-c', 'rules.json', 'missing.txt'])
  assert.equal(result.stdout, '')
  assert.match(result.stderr, /missing\.txt/)
})

test('R2 JSON output larger than 1 MB arrives complete', () => {
  const result = npxVeto(['-c', 'rules.json', '--stdin', '--format', 'json'], { input: 'bar\n'.repeat(20_000) })
  assert.ok(Buffer.byteLength(result.stdout) > 1024 * 1024)
  assert.equal(JSON.parse(result.stdout).findings.length, 20_000)
})

test('R3 exit codes pass through', () => {
  write('clean.txt', 'foo')
  write('prohibited.txt', 'bar')
  assert.equal(npxVeto(['-c', 'rules.json', 'clean.txt']).code, 0)
  assert.equal(npxVeto(['-c', 'rules.json', 'prohibited.txt']).code, 1)
  assert.equal(npxVeto(['-c', 'rules.json', 'missing.txt']).code, 2)
})

test('R4 --gitignore skips a file that the repository or the user ignores', () => {
  const repo = path.join(work, 'repo')
  mkdirSync(repo)
  execFileSync(findCommand('git', searchPath), ['init', '--quiet'], { cwd: repo, env })
  write('repo/.gitignore', 'skip.txt\n')
  write('repo/skip.txt', 'bar')
  write('repo/global.txt', 'bar')
  write('repo/keep.txt', 'bar')
  write('repo/rules.json', readFileSync(path.join(work, 'rules.json')))
  const result = npxVeto(['-c', 'rules.json', '--gitignore', '--format', 'json', '.'], { cwd: repo })
  assert.equal(result.stderr, '')
  const found = JSON.parse(result.stdout).files.flatMap(({ findings }) => findings.map(({ file }) => file))
  assert.deepEqual(found, [path.join(repo, 'keep.txt')])
})

test('R5 an unsupported platform gives a clear error', () => {
  const preload = path.join(tmp, 'freebsd.mjs')
  writeFileSync(preload, `
    Object.defineProperty(process, 'platform', { value: 'freebsd' })
    Object.defineProperty(process, 'arch', { value: 'x64' })
  `)
  const result = node(['--import', pathToFileURL(preload).href, path.join(installed, 'veto.mjs'), '--version'])
  assert.equal(result.code, 2)
  assert.equal(result.stdout, '')
  assert.match(result.stderr, /freebsd x64/)
  for (const supported of ['darwin arm64', 'darwin x64', 'linux arm64', 'linux x64', 'win32 arm64', 'win32 x64']) {
    assert.ok(result.stderr.includes(supported), `${supported} is not in: ${result.stderr}`)
  }
})

test('R5 each program is built for its platform and needs no C library', () => {
  for (const [file, goos, goarch] of programs) {
    const info = execFileSync('go', ['version', '-m', path.join(installed, 'programs', file)], { encoding: 'utf8' })
    for (const setting of ['CGO_ENABLED=0', `GOOS=${goos}`, `GOARCH=${goarch}`]) {
      assert.match(info, new RegExp(`\\s${setting}\\s`), file)
    }
  }
})

test('R6 a missing program gives exit code 2 and names the file', () => {
  const { launcher, program } = copyInstalled('without-program')
  rmSync(program)
  const result = node([launcher, '--version'])
  assert.equal(result.code, 2)
  assert.equal(result.stdout, '')
  assert.ok(result.stderr.includes(program), result.stderr)
  assert.match(result.stderr, /ENOENT/)
})

for (const [name, content] of [['an empty', ''], ['a damaged', 'damaged']]) {
  test(`R6 ${name} program gives exit code 2 and names the file`, () => {
    const { launcher, program } = copyInstalled(name)
    writeFileSync(program, content)
    const result = node([launcher, '--version'])
    assert.equal(result.code, 2)
    assert.equal(result.stdout, '')
    assert.ok(result.stderr.includes(program), result.stderr)
  })
}

function programIds() {
  return execFileSync('ps', ['-Awwo', 'pid=,command='], { encoding: 'utf8' })
    .split('\n')
    .filter((line) => line.includes(path.join(installed, 'programs', currentProgram)))
    .map((line) => Number.parseInt(line, 10))
}

async function startWaiting(t) {
  const command = path.join(project, 'node_modules', '.bin', 'veto')
  const launcher = spawn(command, ['-c', 'rules.json', '--stdin'], { cwd: work, env, stdio: ['pipe', 'ignore', 'inherit'] })
  t.after(() => launcher.stdin.destroy())
  const exit = once(launcher, 'exit', { signal: AbortSignal.timeout(30_000) })
  let ids = []
  for (let tries = 0; ids.length === 0 && tries < 200; tries++) {
    await sleep(50)
    ids = programIds()
  }
  assert.equal(ids.length, 1, 'the program must run one time')
  return { launcher, program: ids[0], exit }
}

for (const [signal, code] of [['SIGTERM', 143], ['SIGINT', 130], ['SIGHUP', 129]]) {
  test(`R6 ${signal} to the launcher stops the program`, { skip: windows }, async (t) => {
    const { launcher, exit } = await startWaiting(t)
    launcher.kill(signal)
    assert.deepEqual(await exit, [code, null])
    assert.deepEqual(programIds(), [])
  })
}

test('R6 a signal to the program gives 128 plus its number', { skip: windows }, async (t) => {
  const { launcher, program, exit } = await startWaiting(t)
  process.kill(program, 'SIGKILL')
  assert.deepEqual(await exit, [137, null])
})

test('R6 the launcher waits for a program that does not stop at once', { skip: windows }, async (t) => {
  const { launcher, program, exit } = await startWaiting(t)
  t.after(() => {
    if (programIds().includes(program)) process.kill(program, 'SIGKILL')
  })
  process.kill(program, 'SIGSTOP')
  launcher.kill('SIGTERM')
  await sleep(500)
  launcher.kill('SIGTERM')
  await sleep(500)
  process.kill(program, 'SIGKILL')
  assert.deepEqual(await exit, [137, null])
})

test('R6 a signal during the start of the program stops the program', { skip: windows }, async (t) => {
  const preload = path.join(tmp, 'early-signal.mjs')
  writeFileSync(preload, `
    import childProcess from 'node:child_process'
    import { syncBuiltinESMExports } from 'node:module'
    const { spawn } = childProcess
    childProcess.spawn = (...args) => {
      const child = spawn(...args)
      process.kill(process.pid, 'SIGTERM')
      return child
    }
    syncBuiltinESMExports()
  `)
  const args = ['--import', pathToFileURL(preload).href, path.join(installed, 'veto.mjs'), '-c', 'rules.json', '--stdin']
  const launcher = spawn(process.execPath, args, { cwd: work, env, stdio: ['pipe', 'ignore', 'inherit'] })
  t.after(() => launcher.stdin.destroy())
  assert.deepEqual(await once(launcher, 'exit', { signal: AbortSignal.timeout(30_000) }), [143, null])
  assert.deepEqual(programIds(), [])
})

test('R7 the package holds only the listed files and no dependency or script', () => {
  const expected = ['LICENSE', 'README.md', 'package.json', 'platforms.mjs', ...programs.map(([file]) => `programs/${file}`), 'veto.mjs']
  assert.deepEqual(listFiles(installed), expected)
  assert.deepEqual(listFiles(built), expected)
  const manifest = JSON.parse(readFileSync(path.join(installed, 'package.json'), 'utf8'))
  for (const field of ['dependencies', 'optionalDependencies', 'peerDependencies', 'bundleDependencies', 'scripts']) {
    assert.equal(manifest[field], undefined, field)
  }
})

test('R8 the builder refuses bad arguments and a version that npm changes or refuses', () => {
  const refused = path.join(tmp, 'refused')
  const versions = ['v1.2.3', '01.2.3', '1.02.3', '1.2.03', '1.2.3-01', '1.2.3-rc.01', '1.2.3-a..b', '1.2.3+b1', '1.2.3junk']
  for (const args of [[refused], ['1.2.3', refused, 'extra'], ...versions.map((version) => [version, refused])]) {
    const result = node([builder, ...args, '--test-package'])
    assert.equal(result.code, 1, args[0])
    assert.equal(result.stdout, '')
    assert.equal(existsSync(refused), false, args[0])
  }
})

test('the builder on Windows refuses to build without --test-package', { skip: !windows }, () => {
  const refused = path.join(tmp, 'refused-windows')
  assert.equal(node([builder, '1.2.3', refused]).code, 1)
  assert.equal(existsSync(refused), false)
})

test('a failed Go build gives exit code 1 and no package.json', () => {
  const output = path.join(tmp, 'failed')
  const result = node([builder, '1.2.3', output, '--test-package'])
  assert.equal(result.code, 1)
  assert.equal(result.stdout, '')
  assert.equal(existsSync(path.join(output, 'package.json')), false)
})

test('the builder deletes no folder of its repository except npm-package', () => {
  const parent = path.join(tmp, 'guard')
  const copy = path.join(parent, 'copy')
  const link = path.join(tmp, 'link')
  const otherCase = path.join(parent, 'COPY')
  cpSync(path.dirname(builder), path.join(copy, 'npm'), { recursive: true })
  mkdirSync(path.join(copy, 'npm-package'))
  writeFileSync(path.join(copy, 'marker.txt'), '')
  writeFileSync(path.join(copy, 'npm-package', 'old.txt'), '')
  symlinkSync(parent, link, 'junction')
  const buildCopy = (output) => node([path.join(copy, 'npm', 'build.mjs'), '1.2.3', output, '--test-package'])
  const contents = () => readdirSync(copy, { recursive: true }).sort()
  const original = contents()
  const outputs = [copy, parent, path.join(link, 'copy'), path.join(copy, 'npm'), path.join(link, 'copy', 'new'), path.join(copy, 'npm-package-old'), path.join(copy, '..keep')]
  if (existsSync(otherCase)) outputs.push(otherCase)
  for (const output of outputs) {
    assert.equal(buildCopy(output).code, 1, output)
    assert.deepEqual(contents(), original, output)
  }
  if (existsSync(otherCase)) {
    assert.equal(node([path.join(otherCase, 'npm', 'build.mjs'), '1.2.3', copy, '--test-package']).code, 1)
    assert.deepEqual(contents(), original)
  }
  buildCopy(path.join(copy, 'npm-package'))
  assert.equal(existsSync(path.join(copy, 'npm-package', 'old.txt')), false)
})
