/*! SPDX-License-Identifier: GPL-3.0-only */
// Adversarial-mode check runner (D11, docs/adversarial-mode.md). The Hub bundles this file
// and runs it per request, outside the policy process and outside the board write lock.
// It prepares proposal worktrees and executes one owner-defined check in one worktree.
// It never talks to the Hub API: the Hub records each returned observation itself.
import { type ChildProcess, execFileSync, spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { createWriteStream, existsSync, mkdirSync, realpathSync } from 'node:fs';
import path from 'node:path';
import { finished } from 'node:stream/promises';

export interface PrepareRequest {
  path_key: string;
  branch: string;
  base: string;
}
export interface RunRequest {
  run: string;
  path_key: string;
  commit: string;
  /** Dispute base commit and the proposal's write scope: a check verifies only in-scope changes. */
  base: string;
  writes: string[];
  argv: string[];
  timeout_s: number;
}
export interface RunnerRequest {
  /** Live checkout the dispute's base commit belongs to. */
  repo: string;
  /** Folder holding this room's proposal worktrees, outside the live checkout. */
  root: string;
  prepare?: PrepareRequest[];
  run?: RunRequest;
}
export interface Observation {
  exit: number;
  timed_out: boolean;
  metrics: Record<string, number>;
  stdout_sha256: string;
  duration_ms: number;
  stale?: boolean;
}
export interface RunnerResult {
  prepared: { path_key: string; path: string; created: boolean; error?: string }[];
  result?: { run: string; observed: Observation; note?: string };
}

const pathKeyPattern = /^[a-z0-9][a-z0-9-]{0,63}$/;
const metricLine =
  /^METRIC\s+([A-Za-z][A-Za-z0-9_.-]{0,63})=(-?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?)\s*$/;
const MAX_METRICS = 32;
const emptyDigest = createHash('sha256').digest('hex');

function git(cwd: string, args: string[]) {
  return execFileSync('git', ['-C', cwd, ...args], {
    encoding: 'utf8',
    windowsHide: true,
    stdio: ['ignore', 'pipe', 'pipe'],
  }).trim();
}

// The native variant also restores the on-disk letter case on Windows, where Git writes
// canonical paths but a channel workspace may be typed in any case.
const realPath = realpathSync.native;

/** The real location of a path whose tail may not exist yet, so links cannot hide where it is. */
function realLocation(location: string): string {
  const parent = path.dirname(location);
  if (existsSync(location) || parent === location) return realPath(location);
  return path.join(realLocation(parent), path.basename(location));
}

/** Resolves a proposal worktree and refuses any location inside the live checkout. */
export function worktreePath(request: Pick<RunnerRequest, 'repo' | 'root'>, pathKey: string) {
  if (!pathKeyPattern.test(pathKey)) throw new Error(`Invalid worktree key ${pathKey}`);
  const target = path.resolve(request.root, pathKey);
  const relative = path.relative(realLocation(path.resolve(request.repo)), realLocation(target));
  // "..foo" is a child named "..foo"; only ".." itself or a "../" prefix leaves the checkout.
  const outside =
    relative === '..' || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative);
  if (!outside) throw new Error('Proposal worktrees must lie outside the live checkout');
  return target;
}

/** Creates the proposal worktree on its own branch at the frozen base, once. */
export function prepareWorktree(request: Pick<RunnerRequest, 'repo' | 'root'>, p: PrepareRequest) {
  const target = worktreePath(request, p.path_key);
  if (existsSync(target)) {
    // An existing folder must already be a worktree of this repository on the expected branch.
    const common = path.resolve(target, git(target, ['rev-parse', '--git-common-dir']));
    const expected = path.resolve(
      request.repo,
      git(request.repo, ['rev-parse', '--git-common-dir']),
    );
    if (realPath(common) !== realPath(expected))
      throw new Error(`${p.path_key} is not a worktree of this repository`);
    if (git(target, ['rev-parse', '--abbrev-ref', 'HEAD']) !== p.branch)
      throw new Error(`${p.path_key} is not on ${p.branch}`);
    return { path_key: p.path_key, path: target, created: false };
  }
  mkdirSync(path.dirname(target), { recursive: true });
  const branchExists =
    git(request.repo, ['branch', '--list', p.branch]).replace(/^[*+ ]+/, '') === p.branch;
  git(
    request.repo,
    branchExists
      ? ['worktree', 'add', target, p.branch]
      : ['worktree', 'add', '-b', p.branch, target, `${p.base}^{commit}`],
  );
  return { path_key: p.path_key, path: target, created: true };
}

function staleObservation(): Observation {
  return {
    exit: -1,
    timed_out: false,
    metrics: {},
    stdout_sha256: emptyDigest,
    duration_ms: 0,
    stale: true,
  };
}

/** Whether the worktree sits exactly on the submitted commit with no local changes. */
export function worktreeMatches(target: string, commit: string) {
  if (!/^[0-9a-f]{7,64}$/.test(commit)) return `invalid commit ${JSON.stringify(commit)}`;
  const head = git(target, ['rev-parse', 'HEAD']);
  if (!head.startsWith(commit)) return `HEAD is ${head.slice(0, 12)}, not ${commit}`;
  const dirty = git(target, ['status', '--porcelain=v2', '--untracked-files=all', '--ignored=no']);
  return dirty ? 'the worktree has uncommitted changes' : '';
}

/**
 * Names the files the submitted commit changes outside the proposal's write scope. Checks run the
 * worktree's own files, so a change to a check script or fixture would let a team grade itself.
 * Scope matching follows `scopesConflict` in lib/planning.ts: a write path covers itself and
 * everything below it, case-insensitively. Deleted and renamed files count on both sides.
 */
export function outsideWriteScope(target: string, base: string, commit: string, writes: string[]) {
  const scope = writes.map((w) => w.toLowerCase());
  const outside = git(target, ['diff', '--name-only', '--no-renames', '-z', base, commit])
    .split('\0')
    .filter((file) => {
      const lower = file.toLowerCase();
      return file && !scope.some((w) => lower === w || lower.startsWith(`${w}/`));
    });
  if (!outside.length) return '';
  const more = outside.length > 5 ? ` and ${outside.length - 5} more` : '';
  return `changes outside the write scope: ${outside.slice(0, 5).join(', ')}${more}`;
}

function killTree(child: ChildProcess) {
  if (child.pid === undefined) return;
  if (process.platform === 'win32') {
    try {
      execFileSync('taskkill', ['/pid', String(child.pid), '/T', '/F'], {
        windowsHide: true,
        stdio: 'ignore',
      });
    } catch {
      child.kill('SIGKILL');
    }
  } else {
    try {
      process.kill(-child.pid, 'SIGKILL');
    } catch {
      child.kill('SIGKILL');
    }
  }
}

/** Runs one check in its worktree. Full output goes to the log files; the board gets a digest. */
export async function runCheck(
  request: Pick<RunnerRequest, 'repo' | 'root'>,
  r: RunRequest,
  env: NodeJS.ProcessEnv = process.env,
): Promise<{ observed: Observation; note?: string }> {
  const target = worktreePath(request, r.path_key);
  if (!existsSync(target)) return { observed: staleObservation(), note: 'worktree missing' };
  let mismatch: string;
  try {
    mismatch =
      worktreeMatches(target, r.commit) || outsideWriteScope(target, r.base, r.commit, r.writes);
  } catch (error) {
    mismatch = `git failed: ${(error as Error).message.split('\n')[0]}`;
  }
  if (mismatch) return { observed: staleObservation(), note: mismatch };
  if (!Array.isArray(r.argv) || r.argv.length === 0) throw new Error('Missing argv');
  const logs = path.join(path.resolve(request.root), '.logs');
  mkdirSync(logs, { recursive: true });
  const stdoutLog = createWriteStream(path.join(logs, `${r.path_key}-${r.run}.out`));
  const stderrLog = createWriteStream(path.join(logs, `${r.path_key}-${r.run}.err`));
  // A log that cannot be written must not crash the runner; the digest is still exact.
  let logError = '';
  for (const log of [stdoutLog, stderrLog])
    log.on('error', (error) => {
      logError ||= `log not written: ${error.message}`;
    });
  const hash = createHash('sha256');
  const metrics: Record<string, number> = {};
  let pending = '';
  const scan = (line: string) => {
    const match = metricLine.exec(line.replace(/\r$/, ''));
    if (!match) return;
    const value = Number(match[2]);
    if (
      Number.isFinite(value) &&
      (match[1] in metrics || Object.keys(metrics).length < MAX_METRICS)
    )
      metrics[match[1]] = value;
  };
  const started = performance.now();
  const { promise, resolve } = Promise.withResolvers<{ observed: Observation; note?: string }>();
  let timedOut = false;
  let settled = false;
  const finish = (exit: number, reason?: string, stale = false) => {
    if (settled) return;
    settled = true;
    clearTimeout(timer);
    if (pending) scan(pending);
    const observed: Observation = stale
      ? staleObservation()
      : {
          exit,
          timed_out: timedOut,
          metrics,
          stdout_sha256: hash.digest('hex'),
          duration_ms: Math.round(performance.now() - started),
        };
    // Resolve once both logs are closed, so the files are complete when the Hub records the run.
    const closed = [stdoutLog, stderrLog].map((log) => finished(log.end()).catch(() => {}));
    void Promise.all(closed).then(() => {
      const note = [reason, logError].filter(Boolean).join('; ');
      resolve(note ? { observed, note } : { observed });
    });
  };
  const child = spawn(r.argv[0], r.argv.slice(1), {
    cwd: target,
    env,
    shell: false,
    windowsHide: true,
    detached: process.platform !== 'win32',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  const timer = setTimeout(() => {
    timedOut = true;
    killTree(child);
  }, r.timeout_s * 1000);
  child.stdout.on('data', (chunk: Buffer) => {
    hash.update(chunk);
    stdoutLog.write(chunk);
    const lines = (pending + chunk.toString('utf8')).split('\n');
    pending = lines.pop() ?? '';
    for (const line of lines) scan(line);
  });
  child.stderr.on('data', (chunk: Buffer) => stderrLog.write(chunk));
  // A command that cannot start verifies nothing; it is neither a pass nor a fail.
  child.on('error', (error) => finish(-1, `could not start ${r.argv[0]}: ${error.message}`, true));
  child.on('close', (code, signal) =>
    finish(
      code ?? -1,
      timedOut ? `timed out after ${r.timeout_s}s` : signal ? `signal ${signal}` : undefined,
    ),
  );
  return promise;
}

export async function handle(request: RunnerRequest): Promise<RunnerResult> {
  const prepared: RunnerResult['prepared'] = [];
  for (const p of request.prepare ?? []) {
    try {
      prepared.push(prepareWorktree(request, p));
    } catch (error) {
      prepared.push({
        path_key: p.path_key,
        path: '',
        created: false,
        error: (error as Error).message.split('\n')[0],
      });
    }
  }
  if (!request.run) return { prepared };
  const { observed, note } = await runCheck(request, request.run, runnerEnvironment());
  return { prepared, result: { run: request.run.run, observed, ...(note ? { note } : {}) } };
}

/** Checks inherit the host environment without Hub credentials. */
export function runnerEnvironment() {
  const env: NodeJS.ProcessEnv = {};
  for (const [key, value] of Object.entries(process.env))
    if (!/^(HAKENGAISYA|AGENTCHAT)_/i.test(key)) env[key] = value;
  return env;
}

declare global {
  var arenaRequest: RunnerRequest | undefined;
}
if (globalThis.arenaRequest) {
  handle(globalThis.arenaRequest).then(
    (result) => process.stdout.write(JSON.stringify(result)),
    (error: Error) => process.stdout.write(JSON.stringify({ error: error.message })),
  );
}
