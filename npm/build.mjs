import { execFileSync } from 'node:child_process'
import { copyFileSync, mkdirSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { platforms } from './platforms.mjs'

const usage = 'Usage: node npm/build.mjs <version> <output folder> [--test-package]'
const repo = realpathSync.native(fileURLToPath(new URL('..', import.meta.url)))
const launcherFiles = ['veto.mjs', 'platforms.mjs']
const versionPattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-(0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)(\.(0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*)?$/

function manifest(version) {
  return {
    name: '@leveragesoftware/veto',
    version,
    description: 'Check text for prohibited words and patterns.',
    license: 'MIT',
    homepage: 'https://github.com/LeverageSoftwareGroup/veto',
    repository: { type: 'git', url: 'git+https://github.com/LeverageSoftwareGroup/veto.git' },
    bin: { veto: 'veto.mjs' },
    files: [...launcherFiles, ...platforms.map(({ program }) => `programs/${program}`)],
    engines: { node: '>=22' },
    publishConfig: { access: 'public' },
  }
}

function realPath(file) {
  try {
    return realpathSync.native(file)
  } catch (error) {
    if (error.code !== 'ENOENT' || path.dirname(file) === file) throw error
    return path.join(realPath(path.dirname(file)), path.basename(file))
  }
}

function contains(folder, file) {
  const relative = path.relative(folder, file)
  return relative !== '..' && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative)
}

function build(version, output) {
  rmSync(output, { recursive: true, force: true })
  mkdirSync(path.join(output, 'programs'), { recursive: true })
  for (const { goos, goarch, program } of platforms) {
    execFileSync(
      'go',
      ['build', '-trimpath', '-ldflags', `-s -w -X main.version=${version}`, '-o', path.join(output, 'programs', program), './cmd/veto'],
      { cwd: repo, env: { ...process.env, CGO_ENABLED: '0', GOOS: goos, GOARCH: goarch }, stdio: 'inherit' },
    )
  }
  for (const file of launcherFiles) copyFileSync(path.join(repo, 'npm', file), path.join(output, file))
  for (const file of ['README.md', 'LICENSE']) copyFileSync(path.join(repo, file), path.join(output, file))
  writeFileSync(path.join(output, 'package.json'), `${JSON.stringify(manifest(version), null, 2)}\n`)
}

function main() {
  const { values, positionals } = parseArgs({ allowPositionals: true, options: { 'test-package': { type: 'boolean' } } })
  const [version, folder] = positionals
  if (positionals.length !== 2) throw new Error(usage)
  if (!versionPattern.test(version)) {
    throw new Error(`bad version "${version}". Use a version without "v", such as 1.2.3 or 1.2.3-rc.1.`)
  }
  if (process.platform === 'win32' && !values['test-package']) {
    throw new Error('a package from Windows loses the executable permission. Use macOS or Linux, or add --test-package for a test.')
  }
  const output = realPath(path.resolve(folder))
  if (contains(output, repo)) {
    throw new Error(`the build deletes the output folder, and ${output} contains this repository. Name another folder.`)
  }
  if (contains(repo, output) && path.relative(repo, output) !== 'npm-package') {
    throw new Error(`the build deletes the output folder, and ${output} is in this repository. Use npm-package or a folder outside the repository.`)
  }
  build(version, output)
  console.log(`Built @leveragesoftware/veto ${version} in ${output}`)
}

try {
  main()
} catch (error) {
  console.error(`build: ${error.message}`)
  process.exitCode = 1
}
