import assert from 'node:assert/strict';
import test from 'node:test';
import {
  canInstall,
  observeUpdate,
  parseInfo,
  type UpdateInfo,
} from '../apps/agent-chat/web/src/updateState.ts';

const current = { build_id: 'a'.repeat(64), version: '0.8.8-company.1' };
const latest = { build_id: 'b'.repeat(64), version: current.version };
const checked = '2026-01-01T12:00:00Z';
const info: UpdateInfo = {
  current,
  latest,
  available: true,
  supported: true,
  checked_at: checked,
  state: 'idle',
};

test('offer only the eligible build, including when two versions have the same label', () => {
  assert.ok(canInstall(parseInfo(info)));
  assert.equal(canInstall({ ...info, supported: false }), false);
  assert.equal(canInstall({ ...info, available: false }), false);
  assert.equal(canInstall({ ...info, latest: current }), false);
  assert.equal(canInstall({ ...info, state: 'installing' }), false);
  assert.equal(canInstall({ ...info, error: 'Offline' }), false);
  assert.throws(() => parseInfo({ ...info, latest: null }), /incomplete/);
  assert.throws(
    () => parseInfo({ ...info, latest: { ...latest, build_id: 'invalid' } }),
    /incomplete/,
  );
  assert.throws(
    () => parseInfo({ ...info, latest: { ...latest, notes: {} } } as UpdateInfo),
    /incomplete/,
  );
});

test('compact transfer estimates require a smaller size and keep the full package fallback readable', () => {
  const small = { ...latest, size: 8, full_size: 42, reuse_runtime: true };
  assert.equal(parseInfo({ ...info, latest: small }).latest?.size, 8);
  assert.equal(
    parseInfo({ ...info, latest: { ...small, size: 42, reuse_runtime: false } }).latest?.size,
    42,
  );
  for (const invalid of [
    { full_size: 8 },
    { size: 0 },
    { size: -1 },
    { full_size: NaN },
    { full_size: undefined },
  ]) {
    assert.throws(() => parseInfo({ ...info, latest: { ...small, ...invalid } }), /incomplete/);
  }
});

test('verify the running build after restart and ignore stale outcomes', () => {
  const to = latest.build_id;
  const start = Date.parse(checked);
  const failure = {
    from: current.build_id,
    to,
    status: 'rolled_back' as const,
    finished_at: '2026-01-01T11:59:00Z',
  };
  const previous = { ...info, last_result: failure };
  assert.equal(observeUpdate(previous), 'idle');
  assert.equal(observeUpdate(previous, to, start), 'reconnecting');
  assert.equal(observeUpdate({ ...previous, current: latest }, to, start), 'updated');
  assert.equal(
    observeUpdate({ ...info, last_result: { ...failure, finished_at: checked } }, to, start),
    'rolled_back',
  );
  assert.equal(observeUpdate({ ...info, state: 'restarting' }, to, start), 'restarting');
  assert.equal(
    observeUpdate({ ...info, state: 'failed', error: 'Checksum mismatch' }, to, start),
    'failed',
  );
  assert.equal(
    observeUpdate(
      { ...info, last_result: { ...failure, status: 'updated', finished_at: checked } },
      to,
      start,
    ),
    'reconnecting',
  );
});
