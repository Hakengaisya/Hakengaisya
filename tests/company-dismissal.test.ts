import assert from 'node:assert/strict';
import test from 'node:test';
import { type CompanyRequest, changeCompany, nextCompanyWork } from '../lib/company.ts';

const scope = { title: 'Export', acceptance: 'Consistent totals', writes: ['src/export'] };
const vote = {
  op: 'vote',
  version: 3,
  decision: 'approve' as const,
  note: 'Balanced',
  evidence: 'Checked totals',
};
function fixture(count = 1) {
  const ids = ['director', 'lead', 'author', 'peer', 'backup'];
  const input: CompanyRequest = {
    roster: ids.map((member_id) => ({
      member_id,
      display_name: member_id,
      client_type: 'invited',
      conversation_ref: member_id,
      workspace: 'test',
      status: 'online',
      muted: false,
      is_human: false,
    })),
    room: 'work',
    actor: 'director',
    human: false,
    lead: true,
    leadSeats: ['director', 'lead', 'peer', 'backup'],
    invitedSeats: ids,
    board: null,
    change: { op: 'open', title: 'Reports' },
  };
  const apply = (
    actor: string,
    change: CompanyRequest['change'],
    dismissal?: CompanyRequest['dismissal'],
  ) => {
    const r = changeCompany({ ...input, actor, human: actor === 'human_work', change, dismissal });
    input.board = r.board;
    return r;
  };
  const dismiss = (member: string, successors: Record<string, string> = {}) => {
    const r = apply('human_work', { op: 'dismiss', member }, { member, successors });
    input.roster = input.roster.filter((s) => s.member_id !== member);
    input.leadSeats = input.leadSeats?.filter((id) => id !== member);
    input.invitedSeats = input.invitedSeats?.filter((id) => id !== member);
    return r;
  };
  apply('director', input.change);
  const department = apply('director', {
    op: 'department',
    member: 'lead',
    title: 'Reports',
    capacity: 2,
  }).id;
  apply('lead', { op: 'staff', member: 'author', department });
  const id = apply('lead', {
    op: 'create',
    department,
    ...scope,
    worker: 'author',
    review_policy: { mode: 'cross_review', required_count: count, pass_ratio: 100 },
  }).id;
  const start = () => apply('author', { op: 'start', id, version: 1 });
  const submit = () =>
    apply('author', { op: 'submit', id, version: 2, result: 'report.csv', evidence: 'Balanced' });
  return { id, department, input, apply, dismiss, start, submit };
}

for (const state of ['assigned', 'working', 'review']) {
  test(`dismissing a supervisor during ${state} preserves the author and an independent review`, () => {
    const { id, input, apply, dismiss, start, submit } = fixture();
    if (state !== 'assigned') start();
    if (state === 'review') submit();
    const journal = structuredClone(input.board?.jobs[0].run?.journal);
    const j = dismiss('lead').board.jobs[0];
    assert.equal(j.state, state);
    assert.equal(j.worker, 'author');
    assert.equal(j.reviewer, 'peer_review');
    assert.deepEqual(j.run?.journal, journal);
    if (state === 'assigned') start();
    if (state !== 'review') submit();
    assert.throws(() => apply('author', { ...vote, id }), /independent/);
    assert.throws(() => apply('human_work', { op: 'accept', id, version: 3 }), /review/);
    const review = nextCompanyWork({ ...input, actor: 'peer' }).items;
    assert.ok(review.some((item) => item.id === id && item.action === 'vote'));
    const result = apply('peer', { ...vote, id }).board.jobs[0];
    assert.equal(result.state, 'accepted');
    assert.equal(result.signed_by, 'peer');
    assert.equal(result.review_history?.[0].worker, 'author');
    assert.equal(result.result, 'report.csv');
  });
}

test('a departed vote is retained as excluded evidence and never inherited by a successor', () => {
  const { id, department, apply, start, submit, dismiss } = fixture(2);
  start();
  submit();
  apply('lead', { ...vote, id });
  const j = dismiss('lead', { [department]: 'backup' }).board.jobs[0];
  assert.equal(j.excluded_votes?.[0].member, 'lead');
  assert.equal(j.review_votes?.length, 0);
  assert.equal(j.review_outcome, 'pending');
  assert.equal(apply('peer', { ...vote, id }).board.jobs[0].state, 'review');
  const done = apply('backup', { ...vote, id }).board.jobs[0];
  assert.equal(done.state, 'accepted');
  assert.deepEqual(
    done.review_votes?.map((v) => v.member),
    ['peer', 'backup'],
  );
});

test('dismissal during review preserves the submitted work and its original attribution', () => {
  const { id, apply, start, submit, dismiss } = fixture();
  start();
  submit();
  const j = dismiss('author').board.jobs[0];
  assert.equal(j.state, 'review');
  assert.equal(j.worker, 'author');
  assert.equal(j.dismissed_worker_name, 'author');
  const accepted = apply('lead', { op: 'accept', id, version: 3, note: 'OK', evidence: 'Checked' })
    .board.jobs[0];
  assert.equal(accepted.review_history?.[0].worker, 'author');
  assert.equal(accepted.state, 'accepted');
});

test('the dismissed writer blocks a direct dispatch until the stop is verified', () => {
  const { id, department, apply, start, dismiss } = fixture();
  start();
  assert.throws(() => apply('human_work', { op: 'dismiss', member: 'author' }), /preview/);
  dismiss('author');
  apply('lead', { op: 'staff', member: 'backup', department });
  const request = { op: 'create', department, ...scope, title: 'Add a report', worker: 'backup' };
  assert.throws(() => apply('lead', request), /pending stop confirmation/);
  assert.throws(
    () => apply('human_work', { op: 'stopped', id, version: 3, evidence: '' }),
    /evidence/,
  );
  apply('human_work', { op: 'stopped', id, version: 3, evidence: 'Session ended' });
  assert.equal(apply('lead', request).board.jobs.at(-1)?.state, 'assigned');
});
