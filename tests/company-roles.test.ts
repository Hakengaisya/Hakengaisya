import assert from 'node:assert/strict';
import test from 'node:test';
import {
  type CompanyRequest,
  changeCompany,
  nextCompanyWork,
  type WorkRole,
} from '../lib/company.ts';

// D50: invitation seats hold the work roles the Hub resolved from their access groups. Leads are
// director, manager and narrowed (a group took planning and dispatch away from it); planner,
// producer and auditor are worker-level invitations, planner widened by a group; local has no
// invitation.
const leads = ['director', 'manager', 'narrowed'];
const invited = [...leads, 'planner', 'producer', 'auditor'];
const every: WorkRole[] = ['plan', 'execute', 'review', 'dispatch'];

function fixture() {
  const seat = (member_id: string) => ({
    member_id,
    display_name: member_id,
    client_type: member_id === 'local' ? 'omp' : 'invited',
    conversation_ref: member_id,
    workspace: 'fixture',
    status: 'online',
    muted: false,
    is_human: false,
  });
  const workRoles: Record<string, WorkRole[]> = {
    director: every,
    manager: every,
    narrowed: ['execute', 'review'],
    planner: every,
    producer: ['execute', 'review'],
    auditor: ['review'],
  };
  const input: CompanyRequest = {
    roster: [...invited, 'local'].map(seat),
    room: 'work',
    actor: 'director',
    human: false,
    invitedSeats: invited,
    leadSeats: leads,
    workRoles,
    board: null,
    change: { op: 'open', title: 'Finance' },
  };
  // The Hub derives lead and workerOnly from the actor's invitation role.
  const as = (actor: string) => ({
    ...input,
    actor,
    lead: leads.includes(actor),
    workerOnly: invited.includes(actor) && !leads.includes(actor),
  });
  const act = (actor: string, change: CompanyRequest['change']) => {
    const result = changeCompany({ ...as(actor), change });
    input.board = result.board;
    return result;
  };
  const inbox = (actor: string) => nextCompanyWork(as(actor)).items.map((i) => i.action);
  return { workRoles, act, inbox };
}

const scope = { acceptance: 'Totals match', writes: ['src/export'] };
const ledger = { acceptance: 'Balanced', writes: ['src/ledger'] };

test('work roles widen a worker-level invitation and narrow a Lead', () => {
  const { act, workRoles, inbox } = fixture();
  act('director', { op: 'open', title: 'Finance' });

  // Planner is a worker-level invitation whose group lets it lead a team; narrowed is a Lead
  // whose group took planning and dispatch away, so it cannot hold a position.
  const team = act('director', {
    op: 'department',
    member: 'planner',
    title: 'Reports',
    capacity: 3,
  }).id;
  assert.throws(
    () => act('director', { op: 'department', member: 'narrowed', title: 'Audit', capacity: 1 }),
    /allow planning or dispatching work/,
  );
  for (const member of ['producer', 'narrowed', 'auditor'])
    act('planner', { op: 'staff', department: team, member });
  const task = act('planner', { op: 'create', department: team, title: 'Export', ...scope }).id;
  assert.throws(
    () => act('narrowed', { op: 'create', department: team, title: 'Audit', ...ledger }),
    /allow planning work/,
  );

  // Work goes only to a seat that may start it, and claiming needs the execute role.
  assert.throws(
    () => act('planner', { op: 'assign', id: task, version: 1, worker: 'auditor' }),
    /allow taking work/,
  );
  act('planner', { op: 'assign', id: task, version: 1, worker: 'producer' });
  const second = act('planner', { op: 'create', department: team, title: 'Ledger', ...ledger }).id;
  assert.throws(() => act('auditor', { op: 'claim', id: second, version: 1 }), /allow taking work/);
  act('narrowed', { op: 'claim', id: second, version: 1 });

  const accept = {
    op: 'accept',
    id: task,
    version: 4,
    note: 'Balanced',
    evidence: 'Replayed the export',
  };
  assert.throws(() => act('planner', { ...accept, version: 2 }), /direct lead/);
  act('producer', { op: 'start', id: task, version: 2 });
  act('producer', {
    op: 'submit',
    id: task,
    version: 3,
    result: 'rows.csv',
    evidence: 'Checks pass',
  });
  assert.throws(() => act('auditor', accept), /direct lead/);
  workRoles.planner = ['plan', 'dispatch'];
  assert.equal(inbox('planner').includes('review'), false);
  assert.throws(() => act('planner', accept), /allow reviewing work/);
  workRoles.planner = every;
  assert.ok(inbox('planner').includes('review'));
  assert.equal(act('planner', accept).board.jobs[0].signed_by, 'planner');
});

test('the inbox offers only the work a seat may do', () => {
  const { act, inbox, workRoles } = fixture();
  act('director', { op: 'open', title: 'Finance' });
  const team = act('director', {
    op: 'department',
    member: 'manager',
    title: 'Reports',
    capacity: 2,
  }).id;
  act('manager', { op: 'staff', department: team, member: 'producer' });
  act('manager', { op: 'staff', department: team, member: 'auditor' });
  const task = act('manager', { op: 'create', department: team, title: 'Export', ...scope }).id;
  assert.deepEqual(inbox('manager'), ['assign']);
  assert.deepEqual(inbox('producer'), ['claim']);
  assert.deepEqual(inbox('auditor'), []);

  // A lead whose groups lose dispatch keeps its position but is no longer offered assignments.
  workRoles.manager = ['plan', 'execute', 'review'];
  assert.deepEqual(inbox('manager'), []);
  assert.throws(
    () => act('manager', { op: 'assign', id: task, version: 1, worker: 'producer' }),
    /allow dispatching work/,
  );
});

test('a lead without the review role is not offered the review and cannot sign it off', () => {
  const { act, inbox, workRoles } = fixture();
  workRoles.manager = ['plan', 'execute', 'dispatch'];
  act('director', { op: 'open', title: 'Finance' });
  const team = act('director', {
    op: 'department',
    member: 'manager',
    title: 'Reports',
    capacity: 1,
  }).id;
  act('manager', { op: 'staff', department: team, member: 'producer' });
  const id = act('manager', {
    op: 'create',
    department: team,
    title: 'Export',
    ...scope,
    worker: 'producer',
  }).id;
  act('producer', { op: 'start', id, version: 1 });
  act('producer', { op: 'submit', id, version: 2, result: 'export.log', evidence: 'Totals match' });
  const accept = { op: 'accept', id, version: 3, note: 'Checked', evidence: 'Replayed' };
  assert.deepEqual(inbox('manager'), []);
  assert.throws(() => act('manager', accept), /allow reviewing work/);

  workRoles.manager = every;
  assert.deepEqual(inbox('manager'), ['review']);
  assert.equal(act('manager', accept).board.jobs[0].state, 'accepted');
});

test('a planning-only seat opens and organizes while a dispatch-only lead staffs and assigns', () => {
  const { act, workRoles } = fixture();
  workRoles.planner = ['plan'];
  workRoles.producer = ['dispatch'];
  act('planner', { op: 'open', title: 'Finance' });
  const team = act('planner', {
    op: 'department',
    member: 'producer',
    title: 'Reports',
    capacity: 1,
  }).id;
  assert.throws(
    () => act('planner', { op: 'department', member: 'auditor', title: 'Audit', capacity: 1 }),
    /allow planning or dispatching work/,
  );
  // The planner writes the brief for the lead's team but does not hand it to anyone.
  assert.throws(
    () =>
      act('planner', {
        op: 'create',
        department: team,
        title: 'Export',
        ...scope,
        worker: 'narrowed',
      }),
    /allow dispatching work/,
  );
  const id = act('planner', { op: 'create', department: team, title: 'Export', ...scope }).id;
  assert.throws(
    () => act('producer', { op: 'create', department: team, title: 'Ledger', ...ledger }),
    /allow planning work/,
  );
  act('producer', { op: 'staff', department: team, member: 'narrowed' });
  const assigned = act('producer', { op: 'assign', id, version: 1, worker: 'narrowed' });
  assert.equal(assigned.board.jobs[0].worker, 'narrowed');
});

test('intake registers and takes the work, so it needs plan and execute', () => {
  const solo = fixture();
  solo.workRoles.planner = ['plan', 'execute'];
  const registered = solo.act('planner', { op: 'intake', title: 'Close the books', ...scope });
  assert.equal(registered.board.director, 'planner');
  assert.equal(registered.board.jobs[0].worker, 'planner');

  const other = fixture();
  other.workRoles.planner = ['plan', 'dispatch'];
  assert.throws(
    () => other.act('planner', { op: 'intake', title: 'Close the books', ...scope }),
    /allow taking work/,
  );
  assert.throws(() => other.act('narrowed', { op: 'open', title: 'Audit' }), /allow planning work/);
});

test('a seat outside an invitation is not limited by roles but still cannot open a project', () => {
  const { act } = fixture();
  assert.throws(() => act('local', { op: 'open', title: 'Side project' }), /invited Lead/);
  act('director', { op: 'open', title: 'Finance' });
  const team = act('director', { op: 'department', member: 'local', title: 'Ops', capacity: 1 }).id;
  act('local', { op: 'create', department: team, title: 'Rotate keys', ...scope });
});
