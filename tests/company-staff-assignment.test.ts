import assert from 'node:assert/strict';
import test from 'node:test';
import { type CompanyRequest, changeCompany, nextCompanyWork } from '../lib/company.ts';

const scope = { title: 'Review copy', acceptance: 'All labels agree', writes: ['copy'] };
function setup() {
  const ids = ['director', 'lead', 'editor', 'illustrator'];
  const input: CompanyRequest = {
    actor: 'director',
    room: 'studio',
    human: false,
    lead: true,
    board: null,
    roster: ids.map((member_id) => ({
      member_id,
      display_name: member_id,
      conversation_ref: member_id,
      workspace: 'fixture',
      muted: false,
      status: 'online',
      is_human: false,
      client_type: 'fixture',
    })),
    invitedSeats: ids,
    leadSeats: ['director', 'lead'],
    workRoles: {
      director: ['plan', 'dispatch', 'execute', 'review'],
      lead: ['plan', 'dispatch', 'review'],
      editor: ['execute'],
      illustrator: ['execute'],
    },
    change: { op: 'open', title: 'Exhibition' },
  };
  const act = (actor: string, change: CompanyRequest['change']) => {
    const result = changeCompany({ ...input, actor, change, human: actor === 'human_studio' });
    input.board = result.board;
    return result;
  };
  act('director', input.change);
  const art = act('director', {
    op: 'department',
    member: 'director',
    title: 'Illustration',
    capacity: 1,
  }).id;
  const department = act('director', {
    op: 'department',
    member: 'lead',
    title: 'Copy',
    capacity: 1,
  }).id;
  act('director', { op: 'staff', member: 'illustrator', department: art });
  const id = act('lead', { op: 'create', department, ...scope }).id;
  const change = {
    op: 'staff_assign',
    id,
    version: 1,
    department,
    goal_version: 1,
    capacity_revision: 0,
    worker: 'editor',
  };
  const inbox = () => nextCompanyWork({ ...input, actor: 'lead' }).items.find((j) => j.id === id);
  return { input, act, art, department, change, inbox, id };
}

test('receiving lead fills one vacancy and assigns one existing task without starting it', () => {
  const { input, act, change, inbox, id } = setup();
  const current = inbox();
  assert.ok(current && 'staff_assign' in current);
  assert.deepEqual(current.staff_assign, { capacity_revision: 0, vacancies: 1 });
  const old = structuredClone(input.board);
  assert.ok(old);
  const assigned = act('lead', change);
  assert.equal(assigned.revision, old.revision + 1);
  assert.ok('dispatch' in assigned);
  assert.equal(assigned.dispatch, undefined);
  assert.equal(assigned.id, id);
  assert.deepEqual(assigned.targets, ['editor']);
  const team = assigned.board.departments[1];
  assert.deepEqual(team.staff, ['editor']);
  assert.equal(team.capacity, 1);
  assert.equal(assigned.board.jobs.length, 1);
  assert.equal(assigned.board.jobs[0].state, 'assigned');
  assert.equal(assigned.board.jobs[0].reviewer, 'lead');
  assert.equal(assigned.board.jobs[0].version, 2);
  assert.throws(() => act('lead', change), /changed/);
  const todo = nextCompanyWork({ ...input, actor: 'editor' }).items[0];
  assert.deepEqual(todo.writes, []);
  assert.equal(todo.action, 'start');
  const started = act('editor', { op: 'start', id, version: 2 });
  assert.ok('dispatch' in started && started.dispatch);
});

test('capacity approval and actual staffing remain distinct across teams', () => {
  const { input, act, change, department, inbox } = setup();
  const requested = act('lead', {
    op: 'request_capacity',
    department,
    capacity: 2,
    version: 0,
    note: 'Two jobs',
  });
  const approved = act('director', {
    op: 'approve_capacity',
    department,
    version: requested.revision,
  });
  assert.deepEqual(approved.board.departments[1].staff, []);
  const before = structuredClone(input.board);
  assert.throws(() => act('lead', change), /team changed/);
  assert.deepEqual(input.board, before);
  const after = inbox();
  assert.ok(after && 'staff_assign' in after);
  assert.deepEqual(after.staff_assign, { capacity_revision: approved.revision, vacancies: 2 });
  const saved = act('human_studio', { ...change, capacity_revision: approved.revision });
  assert.deepEqual(saved.board.departments[1].staff, ['editor']);
  assert.equal(saved.board.departments[1].capacity, 2);
  assert.deepEqual(saved.targets.sort(), ['editor', 'lead']);
});

test('failed combined placement leaves no reporting line or partial assignment', () => {
  const { input, act, change, art, department } = setup();
  input.actor = 'lead';
  const before = structuredClone(input);
  const refuse = (override: Partial<CompanyRequest>, reason: RegExp) => {
    assert.throws(() => changeCompany({ ...input, change, ...override }), reason);
    assert.deepEqual(input, before);
  };
  refuse({ actor: 'director' }, /department lead/);
  refuse({ held: true }, /Resume/);
  refuse({ change: { ...change, department: art } }, /receiving/);
  refuse({ change: { ...change, capacity_revision: undefined } }, /team changed/);
  refuse({ change: { ...change, capacity: 4 } }, /vacancy/);
  refuse({ change: { ...change, goal_version: 2 } }, /goal changed/);
  refuse({ change: { ...change, worker: 'illustrator' } }, /reporting line/);
  refuse({ workRoles: { ...input.workRoles, lead: ['plan'] } }, /dispatch/);
  refuse({ workRoles: { ...input.workRoles, editor: ['review'] } }, /taking work/);
  for (const delta of [
    { muted: true },
    { status: 'offline' },
    { client_type: 'codex-worker' },
    { conversation_ref: 'lead' },
  ]) {
    refuse(
      { roster: input.roster.map((s) => (s.member_id === 'editor' ? { ...s, ...delta } : s)) },
      /offline|chat-only|company position/,
    );
  }
  assert.throws(() => act('lead', { ...change, op: 'assign' }), /within your department/);
  act('director', { op: 'release', department: art, member: 'illustrator' });
  act('lead', { op: 'staff', department, member: 'illustrator' });
  assert.throws(() => act('lead', change), /No available seats/);
  assert.deepEqual(input.board?.departments[1].staff, ['illustrator']);
});

test('another writer or a pending input prevents placement while independent team work continues', () => {
  const { input, act, art, change, department, inbox } = setup();
  const other = act('director', {
    ...scope,
    department: art,
    op: 'create',
    worker: 'illustrator',
  }).id;
  const active = act('illustrator', { op: 'start', id: other, version: 1 });
  const waiting = act('lead', {
    op: 'create',
    department,
    ...scope,
    title: 'Other copy',
    writes: ['labels'],
    depends_on: [change.id],
  }).id;
  const before = structuredClone(input.board);
  assert.throws(() => act('lead', change), /overlaps/);
  assert.throws(() => act('lead', { ...change, id: waiting }), /Waiting for accepted inputs/);
  assert.deepEqual(input.board, before);
  assert.ok(!('staff_assign' in (inbox() ?? {})));
  const work = nextCompanyWork({ ...input, actor: 'illustrator' }).items[0];
  assert.ok('dispatch' in work);
  assert.ok('dispatch' in active);
  assert.deepEqual(work.dispatch, active.dispatch);
});

test('a named reviewer cannot become the producer by filling a vacancy', () => {
  const { input, act, change, department } = setup();
  input.workRoles = { ...input.workRoles, editor: ['execute', 'review'] };
  const id = act('lead', {
    ...scope,
    op: 'create',
    department,
    title: 'Another task',
    writes: ['photos'],
    review_policy: {
      mode: 'cross_review',
      required_count: 1,
      pass_ratio: 100,
      reviewers: ['editor'],
    },
  }).id;
  assert.throws(() => act('lead', { ...change, id }), /own work/);
  assert.deepEqual(input.board?.departments[1].staff, []);
});
