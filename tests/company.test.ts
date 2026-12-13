import assert from 'node:assert/strict';
import test from 'node:test';
import { type CompanyRequest, changeCompany } from '../lib/company.ts';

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
