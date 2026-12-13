import { spawnSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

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
  if (result.status !== 0) process.exit(result.status ?? 1);
}
function npm(argv: string[], cwd: string) {
  if (!process.env.npm_execpath)
    throw new Error('Run via npm run company:build or npm run company:test');
  invoke(process.execPath, [process.env.npm_execpath, ...argv], cwd);
}
if (action === 'build' || action === 'test') {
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
  mkdirSync(path.dirname(bin), { recursive: true });
  for (const name of ['LICENSE', 'NOTICE']) {
    copyFileSync(path.join(hub, name), path.join(path.dirname(bin), name));
  }
  invoke('go', ['build', '-trimpath', '-o', bin, './cmd/agent-chat'], hub);
  if (action === 'test') {
    invoke('go', ['test', '-count=1', './...'], hub);
    invoke(process.execPath, ['--test', 'tests/company-room.e2e.ts'], root);
  }
} else if (action === 'start') {
  if (!existsSync(bin)) throw new Error('Build first with npm run company:build');
  invoke(bin, ['serve', ...args], root);
} else throw new Error('Use build, start or test.');
