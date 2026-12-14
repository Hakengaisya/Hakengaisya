import assert from 'node:assert/strict';
import test from 'node:test';
import {
  mergeMessages,
  missingAfter,
  timelineAuthors,
  upsertMessage,
} from '../apps/agent-chat/web/src/timeline.ts';
import type { Member, Message } from '../apps/agent-chat/web/src/types/domain.ts';

function msg(seq: number, content = 'sample'): Message {
  return {
    seq,
    id: seq,
    room_slug: 'general',
    member_id: 'sender',
    content,
    mentions: [],
  } as unknown as Message;
}

test('presence order and read receipts leave the message authors stable', () => {
  const a = {
    member_id: 'one',
    agent_id: 'member1',
    display_name: 'One',
    status: 'online',
  } as Member;
  const b = { ...a, member_id: 'two', display_name: 'Two' };
  const original = timelineAuthors([a, b], []);
  assert.equal(
    timelineAuthors([b, { ...a, status: 'working', last_read_seq: 6 }], original),
    original,
  );
  for (const patch of [
    { display_name: 'Changed' },
    { role: 'Editor' },
    { removed: true },
    { agent_id: 'changed' },
    { client_type: 'new' },
  ]) {
    assert.notEqual(timelineAuthors([{ ...a, ...patch }, b], original), original);
  }
});

test('overlapping pages and repeated frames preserve unchanged rows and newer edits', () => {
  const row = { ...msg(30, 'current'), edited_at: '2026-12-14T09:43:01.010Z' };
  const later = { ...msg(31, ''), recalled_at: '2026-12-14T09:43:05Z' };
  const entries = [row, later];
  assert.equal(upsertMessage(entries, { ...row }), entries);
  assert.equal(
    upsertMessage(entries, { ...row, content: 'original', edited_at: '2026-12-14T09:43:00Z' }),
    entries,
  );
  assert.equal(mergeMessages(entries, [msg(30), msg(31)]), entries);
  const combined = mergeMessages(entries, [msg(28), msg(29), msg(30), msg(31), msg(32)]);
  assert.deepEqual(
    combined.map((m) => m.seq),
    [28, 29, 30, 31, 32],
  );
  assert.equal(combined[2], row);
  assert.equal(combined[3], later);
  assert.equal(upsertMessage(entries, { ...row, is_decision: true })[0].is_decision, true);
});

test('detect gaps inside the loaded range and at its tail without fetching unseen history', () => {
  const page = [msg(123), { ...msg(124), timeline_hidden: true }, msg(126)];
  assert.equal(missingAfter(page, 126), 124);
  assert.equal(missingAfter(upsertMessage(page, msg(125)), 126), null);
  assert.equal(missingAfter(upsertMessage(page, msg(125)), 127), 126);
  assert.equal(missingAfter([], 0), null);
  assert.equal(missingAfter([], 1), 0);
});
