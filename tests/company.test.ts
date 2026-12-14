import assert from 'node:assert/strict';
import test from 'node:test';
import { type CompanyRequest, changeCompany, nextCompanyWork } from '../lib/company.ts';

function fixture() {
  const roster = ['director', 'manager', 'producer'].map((member_id) => ({
    member_id,
    display_name: member_id,
    client_type: 'invited',
    conversation_ref: member_id,
    workspace: 'fixture',
    status: 'online',
    muted: false,
    is_human: false,
  }));
  const input: CompanyRequest = {
    roster,
    room: 'work',
    actor: 'director',
    human: false,
    lead: true,
    leadSeats: ['director', 'manager'],
    board: null,
    change: { op: 'open', title: 'Finance' },
  };
  const apply = (actor: string, change: CompanyRequest['change']) => {
    const result = changeCompany({ ...input, actor, change });
    input.board = result.board;
    return result;
  };
  const board = apply('director', input.change).board;
  return { input, board, apply };
}

const scope = { title: 'Export', acceptance: 'Consistent totals', writes: ['src/export'] };

test('old queued duplicates keep history and the first card remains assignable', () => {
  const { apply } = fixture();
  const { board } = apply('director', {
    op: 'department',
    member: 'director',
    title: 'Export',
    capacity: 1,
  });
  board.revision = 4;
  for (const id of ['T3', 'T4'])
    board.jobs.push({ ...scope, id, worker: '', department: 'D2', state: 'queued', version: 1 });
  const repeat = apply('director', { op: 'create', department: 'D2', ...scope });
  assert.equal(repeat.reused, true);
  assert.equal(repeat.id, 'T3');
  assert.equal(repeat.revision, 3);
  assert.equal(repeat.board.revision, 4);
  assert.deepEqual(
    repeat.board.jobs.map((j) => j.id),
    ['T3', 'T4'],
  );
  const assign = { op: 'assign', version: 1, worker: 'director' };
  assert.throws(() => apply('director', { ...assign, id: 'T4' }), /existing card T3/);
  const assigned = apply('director', { ...assign, id: 'T3' });
  assert.equal(assigned.board.jobs[0].reviewer, 'human_work');
  assert.equal(assigned.board.jobs[1].state, 'queued');
});

test('a department requires a granted Lead and cannot be removed around staff or child teams', () => {
  const { input, apply } = fixture();
  const create = { op: 'department', title: 'Development', capacity: 1 };
  assert.throws(() => apply('director', { ...create, member: 'producer' }), /Lead access/);
  apply('director', { ...create, member: 'director' });
  apply('director', { ...create, title: 'Export', parent: 'D2', member: 'manager' });
  const remove = { op: 'remove_department', department: 'D2' };
  assert.throws(() => apply('director', remove), /empty departments/);
  assert.throws(
    () => apply('manager', { op: 'rename_department', department: 'D3', title: 'development' }),
    /already used/,
  );
  assert.throws(() => apply('manager', { ...remove, department: 'D3' }), /supervising lead/);
  apply('manager', { op: 'staff', department: 'D3', member: 'producer' });
  assert.throws(() => apply('director', { ...remove, department: 'D3' }), /empty departments/);
  assert.throws(
    () => apply('director', { op: 'staff', department: 'D2', member: 'producer' }),
    /reporting line/,
  );
  apply('manager', { op: 'release', department: 'D3', member: 'producer' });
  apply('director', { ...remove, department: 'D3' });
  apply('director', remove);
  assert.equal(input.board?.departments.length, 0);
});

test('a worker invitation that bound its own client still cannot lead a department', () => {
  const { input, apply } = fixture();
  const producer = input.roster.find((s) => s.member_id === 'producer');
  assert.ok(producer);
  producer.client_type = 'codex';
  input.invitedSeats = ['director', 'manager', 'producer'];
  const create = { op: 'department', title: 'Development', capacity: 1 };
  assert.throws(() => apply('director', { ...create, member: 'producer' }), /Lead access/);
  input.invitedSeats = ['director', 'manager'];
  apply('director', { ...create, member: 'producer' });
});

test('a free employee claims a queued task once and its own supervisor reviews it', () => {
  const { input, apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Export', capacity: 2 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const created = apply('manager', { op: 'create', department: 'D2', ...scope });
  assert.deepEqual(created.targets, ['producer']);
  const task = created.board.jobs.at(-1);
  assert.ok(task);
  const inbox = nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.deepEqual(
    inbox.items.map((item) => [item.id, item.action]),
    [[task.id, 'claim']],
  );

  input.workerOnly = true;
  const claimed = apply('producer', { op: 'claim', id: task.id, version: task.version });
  const job = claimed.board.jobs.find((j) => j.id === task.id);
  assert.equal(job?.worker, 'producer');
  assert.equal(job?.state, 'assigned');
  assert.equal(job?.reviewer, 'manager');
  assert.deepEqual(claimed.targets, ['manager']);
  input.workerOnly = false;
  assert.throws(
    () => apply('manager', { op: 'claim', id: task.id, version: task.version }),
    /Already claimed by producer/,
  );

  const overlap = apply('manager', {
    op: 'create',
    department: 'D2',
    title: 'Nested write',
    acceptance: 'Check row',
    writes: ['SRC/export/row'],
  }).board.jobs.at(-1);
  assert.ok(overlap);
  assert.throws(
    () => apply('manager', { op: 'claim', id: overlap.id, version: overlap.version }),
    /Write scope overlaps/,
  );
  // A busy employee is neither woken for new work nor able to claim a second task.
  const next = {
    op: 'create',
    department: 'D2',
    title: 'Import',
    acceptance: 'Rows match',
    writes: [],
  };
  const second = apply('manager', next);
  assert.deepEqual(second.targets, []);
  const queued = second.board.jobs.at(-1);
  assert.ok(queued);
  assert.throws(
    () => apply('producer', { op: 'claim', id: queued.id, version: queued.version }),
    /still assigned/,
  );
  // Only members of the task's department may claim it.
  assert.throws(
    () => apply('director', { op: 'claim', id: queued.id, version: queued.version }),
    /own department/,
  );
});

test('queued work wakes free employees when the last conflicting reservation ends', () => {
  const { input, apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Export', capacity: 1 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const create = { op: 'create', department: 'D2', ...scope };
  const first = apply('manager', { ...create, worker: 'manager' }).board.jobs[0];
  const blocked = apply('manager', { ...create, title: 'Check row', writes: ['SRC/export/row'] });
  assert.deepEqual(blocked.targets, []);
  const available = () => nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.deepEqual(available().items, []);
  const unrelated = apply('manager', { ...create, title: 'Other', writes: ['docs'] });
  assert.deepEqual(unrelated.targets, ['producer']);
  const cancel = (index: number) => {
    const task = input.board?.jobs[index];
    assert.ok(task);
    return apply('manager', { op: 'cancel', id: task.id, version: task.version });
  };
  assert.deepEqual(cancel(2).targets, []);
  const release = cancel(0);
  assert.equal(release.id, first.id);
  assert.deepEqual(release.targets, ['producer']);
  assert.equal(available().items[0].action, 'claim');
  assert.equal(available().items[0].id, blocked.id);
});

test('a stop request keeps the conflicting queue quiet until writes actually stop', () => {
  const { apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Export', capacity: 1 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const create = { op: 'create', department: 'D2', ...scope };
  const { id } = apply('manager', { ...create, worker: 'manager' });
  apply('manager', { op: 'start', id, version: 1 });
  const queued = apply('manager', { ...create, title: 'Check row' });
  assert.deepEqual(queued.targets, []);
  const stopping = apply('manager', { op: 'cancel', id, version: 2 });
  assert.equal(stopping.board.jobs[0].state, 'stopping');
  assert.deepEqual(stopping.targets, []);
  const stopped = apply('manager', { op: 'stopped', id, version: 3, evidence: 'Writes ceased' });
  assert.deepEqual(stopped.targets, ['producer']);
});

test('a claim retry only reuses the original receipt for the same seat and version', () => {
  const { input, apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Export', capacity: 1 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const { id } = apply('manager', { op: 'create', department: 'D2', ...scope });
  const claim = { op: 'claim', id, version: 1 };
  const first = apply('producer', claim);
  const other = apply('manager', { op: 'create', department: 'D2', ...scope, title: 'Other' });
  const retry = apply('producer', claim);
  assert.equal(retry.reused, true);
  assert.deepEqual(retry.targets, []);
  assert.equal(retry.revision, first.revision);
  assert.deepEqual(retry.board, other.board);
  assert.throws(() => apply('producer', { ...claim, version: 2 }), /Already claimed/);
  assert.throws(() => apply('manager', claim), /Already claimed/);
  const seat = input.roster.find((s) => s.member_id === 'producer');
  assert.ok(seat);
  seat.conversation_ref = 'different';
  assert.throws(() => apply('producer', claim), /Already claimed|session/);
  seat.conversation_ref = 'producer';
  apply('producer', { op: 'start', id, version: 2 });
  assert.throws(() => apply('producer', claim), /Already claimed/);
});

test('an empty channel opens one department and queues the first task without self-assigning', () => {
  const { input } = fixture();
  const create = { ...scope, op: 'create', request_id: 'roadmap:card:0' };
  const result = changeCompany({ ...input, board: null, change: create });
  assert.equal(result.board.director, 'director');
  assert.equal(result.board.departments.length, 1);
  assert.equal(result.board.jobs[0].worker, '');
  assert.equal(result.board.jobs[0].state, 'queued');
  assert.equal(changeCompany({ ...input, board: result.board, change: create }).reused, true);
  assert.throws(
    () =>
      changeCompany({
        ...input,
        board: null,
        actor: 'producer',
        lead: false,
        workerOnly: true,
        change: create,
      }),
    /Only a Lead/,
  );
  assert.throws(
    () =>
      changeCompany({
        ...input,
        board: null,
        actor: 'director',
        change: { ...create, member: 'manager' },
      }),
    /themselves/,
  );
  assert.throws(
    () => changeCompany({ ...input, board: null, human: true, change: create }),
    /Choose a room employee/,
  );
  const owner = changeCompany({
    ...input,
    board: null,
    human: true,
    change: { ...create, member: 'manager' },
  });
  assert.equal(owner.board.director, 'manager');
  assert.equal(owner.board.jobs[0].state, 'queued');
});

test('an intake retry remains bound to its original department as more teams join', () => {
  const { input, apply } = fixture();
  const intake = { ...scope, op: 'intake', request_id: 'work/123/export' };
  const first = apply('director', intake);
  apply('director', { op: 'department', member: 'manager', title: 'QA', capacity: 1 });
  const retry = apply('manager', intake);
  assert.equal(retry.reused, true);
  assert.equal(retry.id, first.id);
  assert.equal(retry.board.jobs[0].worker, 'director');
  assert.throws(() => apply('manager', { ...intake, department: 'D3' }), /Request ID/);
  assert.equal(input.board?.revision, 3);
});
