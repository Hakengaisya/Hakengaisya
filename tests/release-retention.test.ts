import assert from 'node:assert/strict';
import test from 'node:test';
import { retiredBuilds } from '../scripts/release-retention.ts';

const builds = Array.from({ length: 7 }, (_, i) => ({
  tagName: `build-2026010${i + 1}-122000-abcd00${i}`,
  publishedAt: `2026-01-0${i + 1}T12:20:00Z`,
  isLatest: i === 6,
}));

test('keep the current release and four newest previous builds, ignoring unrelated tags', () => {
  const latest = builds[6].tagName;
  const list = [
    ...builds,
    { ...builds[1], tagName: 'legacy-0.8.8' },
    { ...builds[0], tagName: 'build-manual' },
  ];
  assert.deepEqual(retiredBuilds(list, latest), [builds[1].tagName, builds[0].tagName]);
  assert.deepEqual(retiredBuilds(builds.slice(2), latest), []);
  assert.deepEqual(retiredBuilds([builds[6]], latest), []);
});

test('skip cleanup on a stale index, duplicate tags, invalid dates or a missing publication', () => {
  assert.throws(() => retiredBuilds(builds, builds[0].tagName));
  assert.throws(() => retiredBuilds(builds, 'main'));
  assert.throws(() =>
    retiredBuilds([{ ...builds[0], isLatest: true }, builds[6]], builds[6].tagName),
  );
  assert.throws(() => retiredBuilds(builds.slice(0, 5), builds[6].tagName));
  assert.throws(() => retiredBuilds([...builds, builds[0]], builds[6].tagName));
  assert.throws(() => retiredBuilds([{ ...builds[6], publishedAt: 'unknown' }], builds[6].tagName));
});
