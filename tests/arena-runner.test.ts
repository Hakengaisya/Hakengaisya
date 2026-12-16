import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';
import {
  prepareWorktree,
  runCheck,
  runnerEnvironment,
  worktreePath,
} from '../scripts/arena-runner.ts';

const node = process.execPath;

function git(cwd: string, ...args: string[]) {
  return execFileSync(
    'git',
    ['-C', cwd, '-c', 'user.name=Arena', '-c', 'user.email=arena@example.invalid', ...args],
    { encoding: 'utf8', windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'] },
  ).trim();
}

// A live checkout with one commit and a proposal worktree prepared from it.
function setup(t: test.TestContext) {
  const dir = mkdtempSync(path.join(tmpdir(), 'arena-runner-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const repo = path.join(dir, 'live');
  execFileSync('git', ['init', '-q', '-b', 'main', repo], { windowsHide: true });
  writeFileSync(
    path.join(repo, 'check.js'),
    "process.stdout.write('x'.repeat(10000) + '\\nMETRIC ops=1234.5\\nMETRIC bad=abc\\n');\n",
  );
  git(repo, 'add', '.');
  git(repo, 'commit', '-q', '-m', 'base');
  const base = git(repo, 'rev-parse', 'HEAD');
  const request = { repo, root: path.join(dir, '.hakengaisya-arena', 'work') };
  const prepared = prepareWorktree(request, {
    path_key: 'x7-t7a',
    branch: 'arena/X7/T7a',
    base,
  });
  return { dir, repo, base, request, worktree: prepared.path, prepared };
}

// By default the base is the submitted commit itself, so no file changed and the scope is moot.
const run = (
  commit: string,
  argv: string[],
  timeout_s = 30,
  base = commit,
  writes: string[] = [],
) => ({
  run: 'R1',
  path_key: 'x7-t7a',
  commit,
  base,
  writes,
  argv,
  timeout_s,
});

test('a proposal worktree is created once on its own branch outside the live checkout', (t) => {
  const s = setup(t);
  assert.equal(s.prepared.created, true);
  assert.equal(git(s.worktree, 'rev-parse', '--abbrev-ref', 'HEAD'), 'arena/X7/T7a');
  assert.equal(git(s.worktree, 'rev-parse', 'HEAD'), s.base);
  const again = prepareWorktree(s.request, {
    path_key: 'x7-t7a',
    branch: 'arena/X7/T7a',
    base: s.base,
  });
  assert.equal(again.created, false);
  if (process.platform === 'win32') {
    // Windows paths ignore case; a workspace typed in another case is the same checkout.
    const differentCase = prepareWorktree(
      { repo: s.repo.toUpperCase(), root: s.request.root.toLowerCase() },
      { path_key: 'x7-t7a', branch: 'arena/X7/T7a', base: s.base },
    );
    assert.equal(differentCase.created, false);
  }
  assert.throws(
    () =>
      prepareWorktree(
        { repo: s.repo, root: path.join(s.repo, 'inside') },
        { path_key: 'x7-t7b', branch: 'arena/X7/T7b', base: s.base },
      ),
    /outside the live checkout/,
  );
  assert.throws(
    () => prepareWorktree(s.request, { path_key: '../escape', branch: 'b', base: s.base }),
    /Invalid worktree key/,
  );
});

test('a root that only looks outside the checkout is refused', (t) => {
  const s = setup(t);
  // "<repo>/..foo" is a folder inside the checkout whose name starts with two dots.
  assert.throws(
    () => worktreePath({ repo: s.repo, root: path.join(s.repo, '..foo') }, 'x7-t7b'),
    /outside the live checkout/,
  );
  // A link beside the checkout that points into it.
  mkdirSync(path.join(s.repo, 'nested'));
  const link = path.join(s.dir, 'link');
  symlinkSync(path.join(s.repo, 'nested'), link, 'junction');
  assert.throws(
    () => worktreePath({ repo: s.repo, root: path.join(link, 'work') }, 'x7-t7b'),
    /outside the live checkout/,
  );
  assert.equal(worktreePath(s.request, 'x7-t7b'), path.join(s.request.root, 'x7-t7b'));
});

test('a check runs in the worktree, hashes all output and reads metrics past 4 KiB', async (t) => {
  const s = setup(t);
  const { observed, note } = await runCheck(s.request, run(s.base.slice(0, 7), [node, 'check.js']));
  assert.equal(note, undefined);
  assert.equal(observed.exit, 0);
  assert.equal(observed.timed_out, false);
  assert.deepEqual(observed.metrics, { ops: 1234.5 });
  const full = readFileSync(path.join(s.request.root, '.logs', 'x7-t7a-R1.out'));
  assert.equal(full.length > 10000, true);
  const failing = await runCheck(s.request, run(s.base, [node, '-e', 'process.exit(3)']));
  assert.equal(failing.observed.exit, 3);
  assert.equal(failing.observed.stale, undefined);
});

test('a dirty or moved worktree is stale, not a pass or a fail', async (t) => {
  const s = setup(t);
  writeFileSync(path.join(s.worktree, 'scratch.txt'), 'local change');
  const dirty = await runCheck(s.request, run(s.base, [node, 'check.js']));
  assert.equal(dirty.observed.stale, true);
  assert.match(dirty.note ?? '', /uncommitted/);
  git(s.worktree, 'add', '.');
  git(s.worktree, 'commit', '-q', '-m', 'moved');
  const moved = await runCheck(s.request, run(s.base, [node, 'check.js']));
  assert.equal(moved.observed.stale, true);
  assert.match(moved.note ?? '', /HEAD is/);
  const missing = await runCheck(s.request, { ...run(s.base, [node]), path_key: 'x7-t7z' });
  assert.equal(missing.observed.stale, true);
});

test('a commit that changes files outside the write scope verifies nothing', async (t) => {
  const s = setup(t);
  const commit = (message: string) => {
    git(s.worktree, 'add', '-A');
    git(s.worktree, 'commit', '-q', '-m', message);
    return git(s.worktree, 'rev-parse', 'HEAD');
  };
  // Scope matching ignores case, as on Windows.
  mkdirSync(path.join(s.worktree, 'Src'));
  writeFileSync(path.join(s.worktree, 'Src', 'impl.js'), 'module.exports = 1;\n');
  const inScope = commit('impl');
  const ok = await runCheck(s.request, run(inScope, [node, 'check.js'], 30, s.base, ['src']));
  assert.equal(ok.observed.stale, undefined);
  assert.equal(ok.observed.exit, 0);
  assert.equal(ok.note, undefined);
  // A read-only proposal may change nothing at all.
  const readOnly = await runCheck(s.request, run(inScope, [node, 'check.js'], 30, s.base, []));
  assert.equal(readOnly.observed.stale, true);
  assert.equal(readOnly.note, 'changes outside the write scope: Src/impl.js');
  // The team rewrites the owner's check script; a sibling folder sharing the prefix is outside too.
  writeFileSync(path.join(s.worktree, 'check.js'), 'process.exit(0);\n');
  mkdirSync(path.join(s.worktree, 'srcfoo'));
  writeFileSync(path.join(s.worktree, 'srcfoo', 'x.js'), '\n');
  const graded = await runCheck(
    s.request,
    run(commit('lenient check'), [node, 'check.js'], 30, s.base, ['src']),
  );
  assert.equal(graded.observed.stale, true);
  assert.equal(graded.note, 'changes outside the write scope: check.js, srcfoo/x.js');
});

test('a run without a valid commit is stale', async (t) => {
  const s = setup(t);
  const result = await runCheck(s.request, run('', [node, 'check.js']));
  assert.equal(result.observed.stale, true);
  assert.match(result.note ?? '', /invalid commit/);
});

test('a command that cannot start verifies nothing', async (t) => {
  const s = setup(t);
  const { observed, note } = await runCheck(s.request, run(s.base, ['arena-no-such-command-x1']));
  assert.equal(observed.stale, true);
  assert.match(note ?? '', /could not start/);
});

test('a timeout kills the whole process tree', async (t) => {
  const s = setup(t);
  const pidFile = path.join(s.dir, 'grandchild.pid');
  const script = [
    "const { spawn } = require('node:child_process');",
    `const g = spawn(process.execPath, ['-e', 'setTimeout(() => {}, 60000)'], { stdio: 'inherit' });`,
    `require('node:fs').writeFileSync(${JSON.stringify(pidFile)}, String(g.pid));`,
    'setTimeout(() => {}, 60000);',
  ].join('\n');
  const started = Date.now();
  const { observed, note } = await runCheck(s.request, run(s.base, [node, '-e', script], 1));
  assert.equal(observed.timed_out, true);
  assert.match(note ?? '', /timed out/);
  assert.equal(Date.now() - started < 30000, true);
  const grandchild = Number(readFileSync(pidFile, 'utf8'));
  // Real time on purpose: the operating system reaps the killed process asynchronously,
  // and no event reports the exit of a process this test did not spawn.
  let alive = true;
  for (let i = 0; i < 40 && alive; i++) {
    try {
      process.kill(grandchild, 0);
      await sleep(100);
    } catch {
      alive = false;
    }
  }
  assert.equal(alive, false, 'the grandchild survived the timeout');
});

test('checks run without Hub credentials in their environment', () => {
  const previous = process.env.HAKENGAISYA_TOKEN;
  process.env.HAKENGAISYA_TOKEN = 'secret';
  process.env.AGENTCHAT_OWNER_KEY = 'secret';
  try {
    const env = runnerEnvironment();
    assert.equal(env.HAKENGAISYA_TOKEN, undefined);
    assert.equal(env.AGENTCHAT_OWNER_KEY, undefined);
    assert.equal(env.PATH ?? env.Path, process.env.PATH ?? process.env.Path);
  } finally {
    if (previous === undefined) delete process.env.HAKENGAISYA_TOKEN;
    else process.env.HAKENGAISYA_TOKEN = previous;
    delete process.env.AGENTCHAT_OWNER_KEY;
  }
});
