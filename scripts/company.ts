import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';

const root = fileURLToPath(new URL('../', import.meta.url));
const hub = path.join(root, 'apps', 'agent-chat');
const web = path.join(hub, 'web');
const bin = path.join(
  root,
  'dist',
  process.platform === 'win32' ? 'hakengaisya.exe' : 'hakengaisya',
);
const [action, ...args] = process.argv.slice(2);
function invoke(command: string, argv: string[], cwd: string) {
  const result = spawnSync(command, argv, {
    cwd,
    stdio: 'inherit',
    env: { ...process.env, CGO_ENABLED: '0' },
  });
  if (result.error) throw result.error;
  if (result.status !== 0)
    throw new Error(`${command} failed with status ${result.status ?? result.signal}`);
}
const digest = (file: string) => createHash('sha256').update(readFileSync(file)).digest('hex');
// The update manifest pins the archive and every file the installer receives from it.
function writeRelease(outDir: string) {
  const release = path.join(outDir, 'release');
  rmSync(release, { recursive: true, force: true });
  mkdirSync(release);
  const probe = spawnSync(bin, ['version', '--json'], { encoding: 'utf8' });
  if (probe.status !== 0) throw new Error(`version --json failed: ${probe.stderr}`);
  const build = JSON.parse(probe.stdout) as Record<string, string | boolean>;
  if (build.modified || !build.commit || !build.built_at)
    throw new Error('Release only a build of a committed, unmodified tree.');
  const files = ['hakengaisya.exe', 'runtime/node.exe', 'runtime/LICENSE'];
  const archive = 'hakengaisya-windows-x64.zip';
  const appArchive = 'hakengaisya-app-windows-x64.zip';
  const tar = path.join(process.env.SystemRoot ?? 'C:\\Windows', 'System32', 'tar.exe');
  invoke(tar, ['-a', '-c', '-f', path.join(release, archive), ...files], outDir);
  invoke(tar, ['-a', '-c', '-f', path.join(release, appArchive), 'hakengaisya.exe'], outDir);
  const entry = (name: string, file: string) => ({
    name,
    size: statSync(file).size,
    sha256: digest(file),
  });
  const manifest = {
    schema: 1,
    platform: 'windows-x64',
    version: build.version,
    commit: build.commit,
    built_at: build.built_at,
    build_id: build.build_id,
    archive: entry(archive, path.join(release, archive)),
    app_archive: entry(appArchive, path.join(release, appArchive)),
    files: files.map((name) => entry(name, path.join(outDir, name))),
  };
  writeFileSync(path.join(release, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
  copyFileSync(
    path.join(outDir, 'Hakengaisya-Setup.exe'),
    path.join(release, 'Hakengaisya-Setup.exe'),
  );
}
function npm(argv: string[], cwd: string) {
  if (!process.env.npm_execpath)
    throw new Error('Run via npm run company:build or npm run company:test');
  invoke(process.execPath, [process.env.npm_execpath, ...argv], cwd);
}
// Build with the controller runtime so Go and Node use the same Unicode data.
function writePolicyPathCase() {
  const lower: Record<number, number[]> = {};
  const cased: number[] = [];
  const ignorable: number[] = [];
  for (let code = 0; code <= 0x10ffff; code++) {
    const ch = String.fromCodePoint(code);
    const mapped = ch.toLowerCase();
    if (ch !== mapped) lower[code] = Array.from(mapped, (r) => r.codePointAt(0) ?? code);
    if (/\p{Case_Ignorable}/u.test(ch)) ignorable.push(code);
    else if (/\p{Cased}/u.test(ch)) cased.push(code);
  }
  writeFileSync(
    path.join(hub, 'internal/hub/policy/path-case.json'),
    JSON.stringify({ lower, cased, ignorable }),
  );
}
async function stageWindowsRuntime() {
  const [major, minor] = process.versions.node.split('.').map(Number);
  if (major !== 24 || minor < 13)
    throw new Error('Build the Windows bundle with Node 24.13 or newer in the 24.x series.');
  const dir = path.join(root, 'dist', 'runtime');
  mkdirSync(dir, { recursive: true });
  const cached = path.join(root, 'dist', `node-${process.version}-LICENSE`);
  const local =
    process.env.HAKENGAISYA_NODE_LICENSE || path.join(path.dirname(process.execPath), 'LICENSE');
  let notice: string;
  if (existsSync(local)) notice = readFileSync(local, 'utf8');
  else if (existsSync(cached)) notice = readFileSync(cached, 'utf8');
  else {
    const url = `https://raw.githubusercontent.com/nodejs/node/${process.version}/LICENSE`;
    const response = await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(20000) });
    if (!response.ok)
      throw new Error(
        'Set HAKENGAISYA_NODE_LICENSE to the matching Node distribution LICENSE for an offline build.',
      );
    notice = await response.text();
  }
  if (!notice.includes('Node.js is licensed for use as follows') || notice.length < 20000)
    throw new Error('Missing the complete Node distribution LICENSE');
  if (!existsSync(local) && !existsSync(cached)) writeFileSync(cached, notice);
  writeFileSync(path.join(dir, 'LICENSE'), notice);
  const runtime = path.join(dir, 'node.exe');
  if (!existsSync(runtime) || digest(runtime) !== digest(process.execPath)) {
    copyFileSync(process.execPath, runtime);
  }
}
if (action === 'build' || action === 'test' || action === 'package' || action === 'release') {
  if (!existsSync(path.join(web, 'node_modules', 'esbuild', 'bin', 'esbuild')))
    npm(['ci', '--no-audit', '--no-fund'], web);
  npm(['run', 'build'], web);
  const esbuild = createRequire(path.join(web, 'package.json'))('esbuild');
  esbuild.buildSync({
    absWorkingDir: root,
    entryPoints: ['scripts/company-policy.ts'],
    platform: 'node',
    format: 'cjs',
    bundle: true,
    target: 'node24',
    outfile: 'apps/agent-chat/internal/hub/policy/company.cjs',
  });
  esbuild.buildSync({
    absWorkingDir: root,
    entryPoints: ['scripts/arena-runner.ts'],
    platform: 'node',
    format: 'cjs',
    bundle: true,
    target: 'node24',
    outfile: 'apps/agent-chat/internal/hub/policy/arena-runner.cjs',
  });
  writePolicyPathCase();
  mkdirSync(path.dirname(bin), { recursive: true });
  for (const name of ['LICENSE', 'NOTICE']) {
    copyFileSync(path.join(hub, name), path.join(path.dirname(bin), name));
  }
  const linker = process.platform === 'win32' ? ['-ldflags=-s -w'] : [];
  invoke('go', ['build', '-trimpath', ...linker, '-o', bin, './cmd/agent-chat'], hub);
  if (process.platform === 'win32') {
    const { buildWindowsIcon } = await import('./windows/icon.ts');
    buildWindowsIcon(path.join(web, 'public', 'hakengaisya.svg'), bin);
    await stageWindowsRuntime();
  }
  if (action === 'package' || action === 'release') {
    if (process.platform !== 'win32')
      throw new Error('The desktop installer requires a Windows build host.');
    const outDir = path.dirname(bin);
    const compiler = path.join(
      process.env.SystemRoot ?? 'C:\\Windows',
      'Microsoft.NET',
      'Framework64',
      'v4.0.30319',
      'csc.exe',
    );
    const payloadDir = mkdtempSync(path.join(outDir, '.setup-payload-'));
    try {
      const resources = ['hakengaisya.exe', 'runtime/node.exe', 'runtime/LICENSE'].map(
        (name, index) => {
          const payload = path.join(payloadDir, `payload-${index}.gz`);
          writeFileSync(payload, gzipSync(readFileSync(path.join(outDir, name)), { level: 6 }));
          return `/resource:${payload},bundle${index}`;
        },
      );
      invoke(
        compiler,
        [
          '/nologo',
          '/target:winexe',
          `/win32icon:${path.join(outDir, 'hakengaisya.ico')}`,
          `/resource:${path.join(outDir, 'hakengaisya.ico')},brand.ico`,
          `/resource:${path.join(outDir, 'setup-logo.png')},brand.png`,
          '/platform:x64',
          '/optimize+',
          '/reference:System.Windows.Forms.dll',
          '/reference:System.Drawing.dll',
          '/reference:System.Web.Extensions.dll',
          `/out:${path.join(outDir, 'Hakengaisya-Setup.exe')}`,
          ...resources,
          path.join(root, 'scripts', 'windows', 'Setup.cs'),
        ],
        root,
      );
      const { verifyWindowsIcon } = await import('./windows/icon.ts');
      verifyWindowsIcon(path.join(outDir, 'Hakengaisya-Setup.exe'));
    } finally {
      rmSync(payloadDir, { recursive: true, force: true });
    }
    if (action === 'release') writeRelease(outDir);
  }
  if (action === 'test') {
    invoke(
      process.execPath,
      [
        '--test',
        'scripts/verify-mentions.ts',
        'scripts/verify-server-activity.ts',
        'scripts/verify-work-topology.ts',
        'scripts/verify-project-views.ts',
        'scripts/verify-model-directory.ts',
        'scripts/verify-work-comparison.ts',
        'scripts/verify-upcoming-work.ts',
        'scripts/verify-roadmap-checks.ts',
        'scripts/verify-roadmap-move.ts',
        'scripts/verify-message-privacy.ts',
        'scripts/verify-disputes.ts',
        'scripts/verify-usage.ts',
        'scripts/verify-assignment-evidence.ts',
        'scripts/verify-reply-mode.ts',
        'scripts/verify-mention-delivery.ts',
        'scripts/verify-watch-commands.ts',
        'scripts/verify-task-questions.ts',
        'scripts/verify-speech.ts',
        'scripts/verify-work-roles.ts',
      ],
      web,
    );
    invoke(process.execPath, ['scripts/verify-backdrop-dismiss.ts'], web);
    invoke(process.execPath, ['scripts/verify-room-socket.ts'], web);
    invoke(process.execPath, ['scripts/verify-markdown-links.ts'], web);
    invoke('go', ['test', '-count=1', './...'], hub);
    invoke(process.execPath, ['--test', 'tests/company-room.e2e.ts'], root);
  }
} else if (action === 'start') {
  if (!existsSync(bin)) throw new Error('Build first with npm run company:build');
  invoke(bin, ['serve', ...args], root);
} else throw new Error('Use build, package, release, start or test.');
