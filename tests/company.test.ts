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

test('a follow-up addresses one assigned conversation without replacing its dispatch', () => {
  const { input, apply } = fixture();
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Reports',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const id = apply('manager', { op: 'create', department, ...scope, worker: 'producer' }).id;
  const follow = {
    op: 'follow_up',
    id,
    version: 1,
    worker: 'producer',
    goal_version: 1,
    request_id: 'item-01',
    note: 'Where is the sample?',
  };
  const act = (args: Partial<CompanyRequest>) =>
    changeCompany({ ...input, actor: 'manager', change: follow, ...args });
  assert.throws(() => act({ actor: 'director' }), /direct supervisor/);
  assert.throws(() => act({ actor: 'producer' }), /direct supervisor/);
  assert.throws(() => act({ workerOnly: true }), /Only a Lead/);
  assert.throws(() => act({ workRoles: { manager: ['review'] } }), /allow dispatching work/);
  assert.deepEqual(act({ workerOnly: true, workRoles: { manager: ['dispatch'] } }).targets, [
    'producer',
  ]);
  assert.throws(() => act({ held: true }), /Resume the channel/);
  assert.throws(() => act({ change: { ...follow, request_id: undefined } }), /request ID/);
  assert.throws(() => act({ change: { ...follow, worker: 'director' } }), /target or goal/);
  assert.throws(() => act({ change: { ...follow, goal_version: 2 } }), /target or goal/);
  assert.throws(() => act({ change: { ...follow, note: ' ' } }), /question/);
  assert.throws(() => act({ change: { ...follow, note: 'a'.repeat(1201) } }), /1200/);
  for (const delta of [{ status: 'offline' }, { muted: true }, { conversation_ref: 'other' }]) {
    assert.throws(
      () =>
        act({
          roster: input.roster.map((s) => (s.member_id === 'producer' ? { ...s, ...delta } : s)),
        }),
      /offline or muted|conversation changed/,
    );
  }
  const former = structuredClone(input.board);
  const asked = apply('manager', follow);
  assert.deepEqual(asked.targets, ['producer']);
  assert.deepEqual(asked.board.jobs, former?.jobs);
  assert.equal('dispatch' in asked && !!asked.dispatch, false);
  assert.match(asked.message, /Follow-up .*Goal v1/);
  assert.equal(JSON.stringify(asked.board).includes(follow.note), false);
  const initial = apply('producer', { op: 'start', id, version: 1 });
  assert.throws(() => act({}), /task changed/);
  const previousFollowUp = { ...follow, revision: asked.revision };
  const replay = act({ previousFollowUp });
  assert.ok(replay.reused);
  assert.equal(replay.revision, asked.revision);
  assert.deepEqual(replay.targets, []);
  assert.throws(
    () => act({ previousFollowUp, change: { ...follow, note: 'Another note' } }),
    /already used/,
  );
  const live = { ...follow, version: 2, request_id: 'live-02' };
  const message = act({ actor: 'human_work', human: true, change: live });
  assert.deepEqual(message.board.jobs, initial.board.jobs);
  assert.deepEqual(message.targets, ['producer']);
  assert.equal(message.board.jobs[0].version, 2);
  const stopped = apply('manager', { op: 'cancel', id, version: 2 });
  assert.throws(
    () => act({ change: { ...live, version: stopped.board.jobs[0].version } }),
    /assigned or active/,
  );
});

const updatedGoal = {
  version: 1,
  objective: 'Finance with rollback',
  reason: 'Restore prior reports',
  constraints: ['Keep customer data local'],
  criteria: ['Totals match'],
  decisions: ['Use the prior schema'],
};

test('only the owner can revise a goal and existing assignments stay pinned to their version', () => {
  const { input, apply } = fixture();
  const owner = (change: CompanyRequest['change']) => {
    const result = changeCompany({ ...input, actor: 'human_work', human: true, change });
    input.board = result.board;
    return result;
  };
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Reports',
    capacity: 1,
  }).id;
  const create = { op: 'create', department, ...scope, request_id: 'prior-request' };
  const first = apply('manager', create);
  const prior = structuredClone(first.board.jobs);
  const revise = { op: 'revise_goal', goal: updatedGoal };
  for (const actor of ['director', 'manager', 'producer'])
    assert.throws(() => apply(actor, revise), /project owner/);
  assert.throws(() => owner({ ...revise, id: first.id }), /task revision/);
  assert.throws(() => owner({ ...revise, goal: { ...updatedGoal, reason: '' } }), /reason/);
  assert.throws(
    () => owner({ ...revise, goal: { ...updatedGoal, decisions: ['x', 'x'] } }),
    /duplicate/,
  );
  assert.throws(
    () => owner({ ...revise, goal: { ...updatedGoal, criteria: Array(13).fill('x') } }),
    /up to 12/,
  );
  const updated = owner(revise);
  assert.equal(updated.board.goals?.length, 2);
  assert.equal(updated.board.goals?.[0].actor, 'director');
  assert.equal(updated.board.goals?.[0].objective, 'Finance');
  assert.deepEqual(updated.board.goals?.[1], {
    ...updatedGoal,
    version: 2,
    actor: 'human_work',
    revision: updated.revision,
  });
  assert.deepEqual(updated.board.jobs, prior);
  assert.deepEqual(updated.targets, ['director']);
  assert.throws(() => owner(revise), /goal changed/);
  assert.throws(() => owner({ ...revise, goal: { ...updatedGoal, version: 2 } }), /before saving/);
  assert.equal(apply('manager', create).reused, true);
  assert.throws(() => apply('manager', { ...create, goal_version: 2 }), /different work/);
  const { request_id: _, ...missing } = create;
  assert.throws(() => apply('manager', missing), /goal changed/);
  assert.throws(() => apply('manager', { ...missing, goal_version: 2 }), /earlier goal/);
  const fresh = apply('manager', { ...missing, goal_version: 2, title: 'Check invoices' });
  assert.equal(fresh.board.jobs[1].goal_version, 2);
  assert.equal(nextCompanyWork({ ...input, actor: 'manager' }).goal?.version, 2);
  assert.equal(nextCompanyWork({ ...input, actor: 'producer', workerOnly: true }).goal, undefined);
  assert.equal(nextCompanyWork({ ...input, actor: 'manager' }).items[0].goal_version, 1);
});

test('a combined goal and task change commits together and freezes the replacement while stopping', () => {
  const { input, apply } = fixture();
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Sales',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const task = apply('manager', { op: 'create', department, ...scope, worker: 'producer' });
  const started = apply('producer', { op: 'start', id: task.id, version: 1 });
  const change = {
    op: 'revise',
    goal: updatedGoal,
    id: task.id,
    version: 2,
    ...scope,
    acceptance: 'Both versions match',
    worker: 'producer',
  };
  const owner = { ...input, actor: 'human_work', human: true };
  assert.throws(() => apply('manager', change), /project owner/);
  assert.throws(
    () => changeCompany({ ...owner, change: { ...change, worker: 'director' } }),
    /department/,
  );
  assert.throws(
    () => changeCompany({ ...owner, change: { ...change, version: 1 } }),
    /task changed/,
  );
  assert.equal(started.board.objective, 'Finance');
  assert.equal(started.board.goals?.length, 1);
  const stop = changeCompany({ ...owner, change });
  assert.equal(stop.board.jobs[0].goal_version, 1);
  assert.equal(stop.board.jobs[0].replacement?.goal_version, 2);
  assert.deepEqual(stop.board.goals?.[1].affected, { id: task.id, version: 2, department });
  input.board = changeCompany({
    ...owner,
    board: stop.board,
    change: {
      op: 'revise_goal',
      goal: { ...updatedGoal, version: 2, objective: 'New requests use CSV' },
    },
  }).board;
  const replacement = apply('producer', {
    op: 'stopped',
    id: task.id,
    version: 3,
    evidence: 'Closed the writer',
  }).board.jobs[1];
  assert.equal(replacement.goal_version, 2);
  const next = apply('producer', { op: 'start', id: replacement.id, version: 1 });
  assert.ok('dispatch' in next);
  assert.equal(next.dispatch?.inputs.find((i) => i.id === 'goal_version')?.external, 2);
  assert.equal(JSON.stringify(next.dispatch).includes('customer data'), false);
  assert.equal(next.board.goals?.at(-1)?.version, 3);
  assert.throws(
    () => apply('producer', { op: 'submit', id: task.id, version: 2 }),
    new RegExp(`replacement ${replacement.id}`),
  );
});

test('a work brief carries the declared discipline and difficulty through review and rework', () => {
  const { apply, input } = fixture();
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Planning',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const requirements = { task_type: 'technical-product-design', difficulty: 'routine' } as const;
  const spec = {
    ...scope,
    op: 'create',
    department,
    requirements,
    worker: 'producer',
    request_id: 'plan-a',
  };
  for (const invalid of [{ task_type: 'unknown' }, { difficulty: 'fast' }, { model: 'premium' }]) {
    assert.throws(
      () =>
        apply('manager', {
          ...spec,
          requirements: { ...requirements, ...invalid } as typeof requirements,
        }),
      /task type/,
    );
  }
  const { id } = apply('manager', spec);
  assert.equal(apply('manager', spec).reused, true);
  assert.throws(() => apply('manager', { ...spec, requirements: undefined }), /different work/);
  assert.throws(
    () => apply('manager', { ...spec, request_id: undefined, requirements: undefined }),
    /different work requirements/,
  );
  const start = { op: 'start', id, version: 1 };
  assert.throws(() => apply('producer', { ...start, requirements }), /on the task brief/);
  const active = apply('producer', start);
  const run = active.board.jobs[0].run;
  assert.ok(run);
  assert.equal(run.domain, 'technical-product-design');
  const delivery = run.packets.work_delivery;
  assert.equal(delivery.task_type, requirements.task_type);
  assert.equal(delivery.difficulty, requirements.difficulty);
  assert.deepEqual(delivery.skills, ['technical-product-design']);
  assert.equal(delivery.assignment?.reviewer_context, 'manager');
  assert.ok('dispatch' in active);
  assert.deepEqual(active.dispatch?.inputs.find((i) => i.id === 'work_requirements')?.external, {
    ...requirements,
    skills: ['technical-product-design'],
  });
  const revision = apply('manager', {
    op: 'revise',
    id,
    version: 2,
    ...scope,
    worker: 'producer',
    title: 'Revised design',
  });
  assert.deepEqual(revision.board.jobs[0].replacement?.requirements, requirements);
  const next = apply('producer', { op: 'stopped', id, version: 3, evidence: 'Stopped' }).board
    .jobs[1];
  assert.deepEqual(next.requirements, requirements);
  const changed = apply('manager', {
    op: 'revise',
    id: next.id,
    version: 1,
    ...scope,
    worker: 'producer',
    requirements: { task_type: 'testing', difficulty: 'complex' },
  }).board.jobs[2];
  const worker = nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.equal(worker.items[0].requirements?.task_type, 'testing');
  apply('producer', { op: 'start', id: changed.id, version: 1 });
  const result = apply('producer', {
    op: 'submit',
    id: changed.id,
    version: 2,
    result: 'check.log',
    evidence: 'Verified',
  });
  const review = {
    op: 'accept',
    id: changed.id,
    version: 3,
    note: 'Independent check',
    evidence: 'Replayed',
  };
  const altered = structuredClone(result.board);
  altered.jobs[2].requirements = requirements;
  assert.throws(
    () => changeCompany({ ...input, board: altered, actor: 'manager', change: review }),
    /brief differs/,
  );
  assert.equal(apply('manager', review).board.jobs[2].state, 'accepted');
});

test('dependencies hold claims and carry only accepted same-team inputs into dispatch', () => {
  const { apply, input } = fixture();
  const department = apply('director', {
    op: 'department',
    title: 'Build',
    member: 'manager',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const other = apply('director', {
    op: 'department',
    title: 'Other',
    member: 'director',
    capacity: 1,
  }).id;
  const make = (title: string, depends_on?: string[]) => ({
    op: 'create',
    department,
    title,
    acceptance: 'Correct',
    writes: [],
    depends_on,
  });
  const first = apply('manager', make('First'));
  const second = apply('manager', make('Second'));
  const spec = { ...make('Final', [second.id, first.id]), request_id: 'final' };
  const final = apply('manager', spec);
  const sorted = [first.id, second.id].sort();
  assert.deepEqual(final.board.jobs[2].depends_on, sorted);
  assert.equal(apply('manager', { ...spec, depends_on: sorted }).reused, true);
  assert.throws(() => apply('manager', { ...spec, depends_on: [first.id] }), /different work/);
  assert.throws(() => apply('manager', make('Final', [first.id])), /different inputs/);
  assert.throws(() => apply('manager', make('Another', [first.id, first.id])), /once/);
  assert.throws(() => apply('manager', make('Unknown', ['T400'])), /different task/);
  assert.throws(
    () => apply('director', { ...make('Outside', [first.id]), department: other }),
    /handoff/,
  );
  assert.throws(
    () => apply('manager', { ...make('Reserve', [first.id]), worker: 'producer' }),
    /Waiting for accepted/,
  );
  const claim = { op: 'claim', id: final.id, version: 1 };
  const work = () => nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.throws(() => apply('producer', claim), /Waiting for accepted/);
  assert.throws(
    () => apply('manager', { ...claim, op: 'assign', worker: 'producer' }),
    /Waiting for accepted/,
  );
  const lead = nextCompanyWork({ ...input, actor: 'manager' }).items.find((j) => j.id === final.id);
  assert.equal(lead?.action, 'wait');
  assert.ok(lead && 'waiting_for' in lead);
  assert.deepEqual(lead.waiting_for, sorted);
  assert.deepEqual(
    work().items.map((j) => j.id),
    [first.id, second.id],
  );
  for (const id of [first.id, second.id]) {
    apply('producer', { op: 'claim', id, version: 1 });
    apply('producer', { op: 'start', id, version: 2 });
    apply('producer', {
      op: 'submit',
      id,
      version: 3,
      result: `${id}.csv`,
      evidence: 'Worker checked',
    });
    assert.throws(() => apply('manager', claim), /Waiting for accepted/);
    const accepted = apply('manager', {
      op: 'accept',
      id,
      version: 4,
      note: 'Pass',
      evidence: 'Reviewer checked',
    });
    assert.equal(
      work().items.some((j) => j.id === final.id),
      id === second.id,
    );
    if (id === second.id) assert.match(accepted.message, /More work available/);
  }
  apply('producer', claim);
  const active = apply('producer', { op: 'start', id: final.id, version: 2 });
  assert.ok('dispatch' in active);
  assert.deepEqual(
    active.dispatch?.inputs.find((i) => i.id === 'accepted_inputs')?.external,
    sorted.map((task) => ({
      task,
      version: 5,
      goal_version: 1,
      reference: `${task}.csv`,
      evidence: 'Worker checked',
    })),
  );
});

test('replacing an input requires a deliberate new dependency and cannot create a cycle', () => {
  const { apply, input } = fixture();
  const department = apply('director', {
    op: 'department',
    title: 'Delivery',
    member: 'manager',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const create = { op: 'create', title: 'A', acceptance: 'Valid', writes: [], department };
  const a = apply('manager', create);
  const b = apply('manager', { ...create, title: 'B', depends_on: [a.id] });
  const c = apply('manager', { ...create, title: 'C', depends_on: [b.id] });
  const revise = { ...create, op: 'revise', id: a.id, version: 1, title: 'Updated A' };
  assert.throws(() => apply('manager', { ...revise, depends_on: [a.id] }), /different task/);
  assert.throws(() => apply('manager', { ...revise, depends_on: [c.id] }), /predecessor/);
  const updated = apply('manager', revise);
  const lead = nextCompanyWork({ ...input, actor: 'manager' });
  const waiting = lead.items.find((i) => i.id === b.id);
  assert.ok(waiting && 'waiting_for' in waiting);
  assert.deepEqual(waiting.waiting_for, [a.id]);
  assert.ok('retired_inputs' in waiting);
  assert.deepEqual(waiting.retired_inputs, [{ id: a.id, replacement: updated.id }]);
  assert.ok(updated.message.includes(`Review inputs in Work for ${b.id}`));
  assert.equal(
    nextCompanyWork({ ...input, actor: 'manager', held: true }).items.some(
      (row) => 'retired_inputs' in row,
    ),
    false,
  );
  assert.throws(
    () => apply('producer', { op: 'claim', id: b.id, version: 1 }),
    /Waiting for accepted/,
  );
  assert.throws(
    () => apply('manager', { ...revise, id: b.id, title: 'B' }),
    /retired prerequisite/,
  );
  const retarget = apply('manager', { ...revise, id: b.id, title: 'B', depends_on: [updated.id] });
  assert.deepEqual(retarget.board.jobs.at(-1)?.depends_on, [updated.id]);
  const cleared = apply('manager', { ...revise, id: c.id, title: 'C', depends_on: [] });
  assert.equal(cleared.board.jobs.at(-1)?.depends_on, undefined);
  assert.equal(
    apply('producer', { op: 'claim', id: cleared.id, version: 1 }).board.jobs.at(-1)?.state,
    'assigned',
  );
});

test('a failed check survives reassignment without handing out prior peer votes', () => {
  const { input, apply } = fixture();
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Delivery',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const constraints = ['Keep both columns', 'Preserve tax codes'];
  const { id } = apply('manager', {
    op: 'create',
    ...scope,
    department,
    worker: 'producer',
    constraints,
  });
  apply('producer', { op: 'start', id, version: 1 });
  const submitted = apply('producer', {
    op: 'submit',
    id,
    version: 2,
    result: 'before.csv',
    evidence: 'Two rows',
  });
  const change = {
    op: 'return',
    id,
    version: 3,
    note: 'Use the original code',
    evidence: 'Compare row 2 with the fixture',
    failed_constraint: 1,
  };
  assert.throws(() => apply('producer', change), /direct lead/);
  for (const failed_constraint of [-1, 2, 0.5])
    assert.throws(() => apply('manager', { ...change, failed_constraint }), /failed constraint/);
  assert.throws(() => apply('manager', { ...change, op: 'accept' }), /Only a return/);
  for (const drift of [
    { title: 'Different' },
    { acceptance: 'Rewritten' },
    { constraints: [] },
    { writes: [] },
    { goal_version: 3 },
    { result: 'wrong file' },
    { evidence: 'new text' },
  ]) {
    const board = structuredClone(submitted.board);
    Object.assign(board.jobs[0], drift);
    assert.throws(() => changeCompany({ ...input, board, actor: 'manager', change }), /differs/);
  }
  const peerVote = apply('director', {
    op: 'vote',
    id,
    version: 3,
    decision: 'changes',
    evidence: 'Private peer check',
    note: 'Previous version',
  });
  const returned = apply('manager', { ...change, review_revision: peerVote.revision });
  const first = returned.board.jobs[0].review_history?.[0];
  assert.ok(first);
  assert.equal(first.criterion, constraints[1]);
  assert.equal(first.result, 'before.csv');
  assert.equal(first.submitted_evidence, 'Two rows');
  assert.equal(first.evidence, change.evidence);
  assert.equal(first.version, 3);
  assert.equal(first.worker, 'producer');
  assert.equal(first.reviewer, 'manager');
  assert.equal(first.votes?.[0].decision, 'changes');
  assert.equal(first.decision, 'returned');
  assert.equal(
    nextCompanyWork({ ...input, actor: 'manager' }).items[0].correction?.criterion,
    constraints[1],
  );
  const inbox = () => nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.equal(inbox().items[0].correction, undefined);
  apply('producer', { op: 'claim', id, version: 4 });
  assert.equal(inbox().items[0].correction?.evidence, change.evidence);
  assert.equal(
    nextCompanyWork({ ...input, actor: 'producer', held: true }).items[0].correction,
    undefined,
  );
  const started = apply('producer', { op: 'start', id, version: 5 });
  assert.ok('dispatch' in started);
  const correction = started.dispatch?.inputs.find((i) => i.id === 'correction')?.external;
  assert.deepEqual(correction, {
    version: 3,
    revision: returned.revision,
    goal_version: 1,
    criterion: constraints[1],
    result: first.result,
    note: first.note,
    evidence: first.evidence,
  });
  assert.doesNotMatch(JSON.stringify(started.dispatch), /Private peer check/);
  assert.equal(
    started.dispatch?.inputs.find((i) => i.id === 'review_feedback')?.external,
    change.note,
  );
  apply('producer', {
    op: 'submit',
    id,
    version: 6,
    result: 'fixed.csv',
    evidence: 'Codes restored',
  });
  const accepted = apply('manager', {
    op: 'accept',
    id,
    version: 7,
    note: 'Confirmed',
    evidence: 'Compared all rows',
  });
  const history = accepted.board.jobs[0].review_history;
  assert.equal(history?.length, 2);
  assert.deepEqual(history?.[0], first);
  assert.equal(history?.[1].decision, 'accepted');
  assert.equal(history?.[1].criterion, scope.acceptance);
  assert.equal(history?.[1].evidence, 'Compared all rows');
  assert.equal(history?.[1].votes, undefined);
});

test('a legacy board preserves the original goal without inventing an author', () => {
  const { input, board } = fixture();
  delete board.goals;
  const updated = changeCompany({
    ...input,
    board,
    human: true,
    actor: 'human_work',
    change: { op: 'revise_goal', goal: updatedGoal },
  });
  assert.deepEqual(updated.board.goals?.[0], {
    version: 1,
    revision: 1,
    objective: 'Finance',
    constraints: [],
    criteria: [],
    decisions: [],
  });
});

test('seat requests are local to the reporting line, versioned, and do not add staff', () => {
  const { input, apply } = fixture();
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Sales',
    capacity: 1,
  }).id;
  const request = {
    op: 'request_capacity',
    department,
    capacity: 3,
    version: 0,
    note: 'Two more exports',
  };
  for (const actor of ['director', 'producer'])
    assert.throws(() => apply(actor, request), /department lead/);
  for (const capacity of [1, 2.2, 1001])
    assert.throws(() => apply('manager', { ...request, capacity }));
  assert.throws(() => apply('manager', { ...request, note: ' ' }), /a reason/);
  const pending = apply('manager', request);
  assert.deepEqual(pending.targets, ['director']);
  assert.equal(pending.board.departments[0].capacity, 1);
  const again = apply('manager', request);
  assert.equal(again.reused, true);
  assert.equal(again.revision, pending.revision);
  assert.throws(() => apply('manager', { ...request, capacity: 4 }), /already pending/);
  const approve = { op: 'approve_capacity', department, version: pending.revision };
  assert.throws(() => apply('manager', approve), /direct supervisor/);
  assert.throws(() => apply('director', { ...approve, capacity: 4 }), /requested total/);
  assert.throws(() => apply('director', { op: 'capacity', department, capacity: 2 }), /pending/);
  assert.throws(() => apply('director', { op: 'remove_department', department }), /pending/);
  assert.throws(() => apply('director', { ...approve, op: 'decline_capacity' }), /a reason/);
  for (const overrides of [
    { held: true },
    { workerOnly: true },
    { actor: 'producer' },
    { actor: 'manager' },
  ]) {
    assert.equal(nextCompanyWork({ ...input, ...overrides }).capacity_requests, undefined);
  }
  assert.deepEqual(nextCompanyWork(input).capacity_requests, [
    {
      department,
      name: 'Sales',
      revision: pending.revision,
      requested_by: 'manager',
      supervisor: 'director',
      current: 1,
      requested: 3,
      reason: request.note,
    },
  ]);
  apply('director', { op: 'department', title: 'Other', member: 'director', capacity: 3 });
  const approved = apply('director', approve);
  assert.deepEqual(approved.targets, ['manager']);
  const d = approved.board.departments[0];
  assert.equal(d.capacity_request, undefined);
  assert.equal(d.capacity_decision?.decision, 'approved');
  assert.equal(d.capacity, 3);
  assert.deepEqual(d.staff, []);
  assert.throws(() => apply('director', approve), /request changed/);
  assert.throws(() => apply('manager', request), /Capacity changed/);
  assert.throws(
    () => apply('director', { op: 'capacity', department, version: 0, capacity: 1 }),
    /Capacity changed/,
  );
});

test('changing supervisors retires the exact request and leaves other teams alone', () => {
  const { input, apply } = fixture();
  for (const member_id of ['parent', 'incoming']) {
    input.leadSeats?.push(member_id);
    input.roster.push({ ...input.roster[0], member_id, conversation_ref: member_id });
  }
  const parent = apply('director', {
    op: 'department',
    member: 'parent',
    title: 'Sales',
    capacity: 1,
  }).id;
  const department = apply('parent', {
    op: 'department',
    member: 'manager',
    parent,
    title: 'Reporting',
    capacity: 1,
  }).id;
  const ask = {
    op: 'request_capacity',
    department,
    version: 0,
    capacity: 2,
    note: 'Two independent checks',
  };
  const top = apply('parent', { ...ask, department: parent });
  const sub = apply('manager', ask);
  assert.deepEqual(sub.targets, ['parent']);
  assert.deepEqual(
    nextCompanyWork(input).capacity_requests?.map((x) => x.department),
    [parent],
  );
  const approve = { op: 'approve_capacity', department, version: sub.revision };
  assert.throws(() => apply('director', approve), /direct supervisor/);
  const moved = changeCompany({
    ...input,
    actor: 'human_work',
    human: true,
    change: { op: 'director', previous: 'director', member: 'incoming' },
  });
  input.board = moved.board;
  assert.equal(moved.board.departments[0].capacity_decision?.decision, 'superseded');
  assert.equal(moved.board.departments[0].capacity_decision?.revision, top.revision);
  assert.equal(moved.board.departments[1].capacity_request?.revision, sub.revision);
  const replaced = changeCompany({
    ...input,
    actor: 'human_work',
    human: true,
    change: { op: 'lead', department: parent, previous: 'parent', member: 'director' },
  });
  input.board = replaced.board;
  assert.equal(replaced.board.departments[1].capacity_decision?.decision, 'superseded');
  assert.throws(() => apply('director', approve), /request changed/);
  assert.throws(() => apply('manager', ask), /Capacity changed/);
  const updated = apply('manager', { ...ask, version: replaced.revision });
  assert.deepEqual(updated.targets, ['director']);
  const withdrawn = apply('manager', {
    op: 'withdraw_capacity',
    department,
    version: updated.revision,
  });
  assert.equal(withdrawn.board.departments[1].capacity_decision?.decision, 'withdrawn');
  assert.throws(() => apply('manager', { ...ask, version: replaced.revision }), /Capacity changed/);
});

test('dedicated chat sessions stay out of work, including assignment and review', () => {
  for (const client of ['codex-worker', 'omp-worker', 'claude-worker', 'antigravity-worker']) {
    const { input, apply } = fixture();
    const producer = input.roster.find((seat) => seat.member_id === 'producer');
    assert.ok(producer);
    producer.client_type = client;
    assert.throws(
      () =>
        apply('director', { op: 'department', member: 'producer', title: 'Review', capacity: 1 }),
      /chat-only/,
    );
    apply('director', { op: 'department', member: 'manager', title: 'Export', capacity: 2 });
    assert.throws(
      () => apply('manager', { op: 'staff', department: 'D2', member: 'producer' }),
      /chat-only/,
    );
    assert.throws(() => nextCompanyWork({ ...input, actor: 'producer' }), /connected work seat/);
    assert.throws(
      () =>
        apply('manager', {
          op: 'create',
          department: 'D2',
          ...scope,
          review_policy: {
            mode: 'cross_review',
            required_count: 1,
            pass_ratio: 100,
            reviewers: ['producer'],
          },
        }),
      /chat-only/,
    );
    producer.client_type =
      client === 'antigravity-worker'
        ? 'antigravity'
        : client === 'omp-worker'
          ? 'omp'
          : client === 'claude-worker'
            ? 'claude-code'
            : 'codex';
    apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
    const queued = apply('manager', { op: 'create', department: 'D2', ...scope });
    assert.deepEqual(queued.targets, ['producer']);
    producer.client_type = client;
    assert.throws(
      () => apply('manager', { op: 'assign', id: queued.id, version: 1, worker: 'producer' }),
      /chat-only/,
    );
  }
});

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

test('dispatch keeps the task brief separate from the project goal across roles and revisions', () => {
  const { input, apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Reports', capacity: 1 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const constraints = ['Keep formulas intact', 'Use schema 2'];
  const request = {
    op: 'create',
    department: 'D2',
    worker: 'producer',
    ...scope,
    request_id: 'export-2',
    constraints,
  };
  const { id } = apply('manager', request);
  assert.equal(apply('manager', request).reused, true);
  assert.throws(
    () => apply('manager', { ...request, constraints: ['A conflicting rule'] }),
    /different work/,
  );
  assert.throws(
    () => apply('manager', { ...request, request_id: undefined, constraints: [] }),
    /different constraints/,
  );
  const inbox = () => nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.equal(inbox().objective, null);
  assert.equal(nextCompanyWork({ ...input, actor: 'manager' }).objective, 'Finance');
  assert.equal(nextCompanyWork({ ...input, actor: 'director' }).objective, 'Finance');
  assert.equal(nextCompanyWork({ ...input, actor: 'producer' }).objective, null);
  assert.deepEqual(inbox().items[0].constraints, constraints);
  const started = apply('producer', { op: 'start', id, version: 1 });
  assert.ok('dispatch' in started);
  const first = started.dispatch;
  assert.ok(first);
  assert.equal(first.task_objective, scope.title);
  assert.equal(first.inputs.find((i) => i.id === 'task_brief')?.external, scope.title);
  assert.deepEqual(first.constraints, constraints);
  assert.deepEqual(first.prefix_cache_contract.layers?.l1_task_header.constraints, constraints);
  assert.equal(JSON.stringify(inbox()).includes('Finance'), false);
  const revise = {
    op: 'revise',
    id,
    version: 2,
    ...scope,
    worker: 'producer',
    acceptance: 'Rows sorted',
  };
  apply('manager', revise);
  assert.equal(inbox().items[0].action, 'stopped');
  const next = apply('producer', { op: 'stopped', id, version: 3, evidence: 'Stopped' }).board
    .jobs[1];
  assert.deepEqual(next.constraints, constraints);
  const revised = apply('manager', {
    ...revise,
    id: next.id,
    version: next.version,
    constraints: ['Use schema 3'],
  }).board.jobs[2];
  const changed = apply('producer', {
    op: 'start',
    id: revised.id,
    version: revised.version,
  });
  assert.ok('dispatch' in changed);
  const updated = changed.dispatch;
  assert.ok(updated);
  assert.deepEqual(updated.constraints, ['Use schema 3']);
  assert.equal(JSON.stringify(inbox()).includes('Use schema 2'), false);
  assert.deepEqual(first.constraints, constraints);
  assert.notEqual(
    first.prefix_cache_contract.frozen_prefix_sha256,
    updated.prefix_cache_contract.frozen_prefix_sha256,
  );
});

test('invalid task constraints are rejected and explicitly clearing them requires a revision', () => {
  const { apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Review', capacity: 1 });
  const request = { op: 'create', department: 'D2', ...scope };
  for (const constraints of [
    [''],
    ['a', ' a '],
    ['x'.repeat(501)],
    Array.from({ length: 13 }, (_, i) => String(i)),
  ]) {
    assert.throws(() => apply('manager', { ...request, constraints }), /constraint/i);
  }
  const { id } = apply('manager', { ...request, constraints: ['Keep columns'] });
  const cleared = apply('manager', { ...request, op: 'revise', id, version: 1, constraints: [] });
  assert.deepEqual(cleared.board.jobs[0].constraints, ['Keep columns']);
  assert.equal(cleared.board.jobs[1].constraints, undefined);
});

function handedOff() {
  const { input, apply } = fixture();
  apply('director', { op: 'department', member: 'director', title: 'Build', capacity: 1 });
  apply('director', { op: 'department', member: 'manager', title: 'Checks', capacity: 1 });
  apply('manager', { op: 'staff', department: 'D3', member: 'producer' });
  const original = apply('director', {
    op: 'create',
    department: 'D2',
    worker: 'director',
    ...scope,
  });
  const id = original.id;
  apply('director', { op: 'start', id, version: 1 });
  apply('director', {
    op: 'submit',
    id,
    version: 2,
    result: 'totals.csv',
    evidence: 'Checked sums',
  });
  apply('manager', {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve',
    note: 'Verified',
    evidence: 'Checked output',
  });
  const handoff = apply('director', {
    op: 'handoff',
    id,
    version: 4,
    department: 'D3',
    title: 'Audit results',
    acceptance: 'No duplicate invoices',
    writes: [],
  });
  const available = () => nextCompanyWork({ ...input, actor: 'producer', workerOnly: true }).items;
  return { input, apply, handoff, available };
}

test('the receiving lead controls when a cross-team handoff enters the claim queue', () => {
  const { input, apply, handoff, available } = handedOff();
  assert.deepEqual(handoff.targets, ['manager']);
  assert.deepEqual(available(), []);
  const [item] = nextCompanyWork({ ...input, actor: 'manager' }).items;
  assert.equal(item.action, 'assign');
  assert.equal('source' in item && item.source, 'totals.csv');
  assert.equal('can_offer' in item && item.can_offer, true);
  const claim = { op: 'claim', id: handoff.id, version: 1 };
  const offer = { ...claim, op: 'offer_handoff' };
  assert.throws(() => apply('producer', claim), /receiving lead/);
  assert.throws(() => apply('director', offer), /department lead/);
  assert.throws(() => apply('producer', offer), /department lead/);
  const opened = apply('manager', offer);
  assert.deepEqual(opened.targets, ['producer']);
  assert.deepEqual(opened.board.jobs[1].handoff_offer, {
    actor: 'manager',
    revision: opened.revision,
    version: 1,
  });
  assert.deepEqual(
    available().map((t) => [t.id, t.action, t.version]),
    [[handoff.id, 'claim', 2]],
  );
  assert.throws(() => apply('manager', offer), /task changed/);
  assert.throws(() => apply('manager', { ...offer, version: 2 }), /pending handoff/);
  assert.throws(() => apply('producer', claim), /task changed/);
  const result = apply('producer', { ...claim, version: 2 });
  assert.equal(result.board.jobs[1].worker, 'producer');
  assert.equal(result.board.jobs[1].reviewer, 'manager');
  assert.equal(result.board.jobs[1].state, 'assigned');
  assert.equal(result.board.jobs[1].source, 'totals.csv');
  apply('producer', { op: 'start', id: handoff.id, version: 3 });
  apply('producer', {
    op: 'submit',
    id: handoff.id,
    version: 4,
    result: 'review',
    evidence: 'Manual check',
  });
  const returned = apply('manager', {
    op: 'return',
    id: handoff.id,
    version: 5,
    evidence: 'Second pass',
    note: 'Repeat the audit',
  });
  assert.equal(returned.board.jobs[1].handoff_offer, undefined);
  assert.deepEqual(available(), []);
  assert.throws(() => apply('producer', { ...claim, version: 6 }), /receiving lead/);
});

test('a replacement needs a fresh handoff decision and a receiving lead may take it directly', () => {
  const { apply, handoff, available } = handedOff();
  apply('manager', { op: 'offer_handoff', id: handoff.id, version: 1 });
  const next = apply('manager', {
    op: 'revise',
    id: handoff.id,
    version: 2,
    title: 'Inspect all items',
    acceptance: 'Amounts reconcile',
    writes: [],
  });
  assert.equal(next.board.jobs[2].from, handoff.board.jobs[1].from);
  assert.equal(next.board.jobs[2].handoff_offer, undefined);
  assert.deepEqual(available(), []);
  const own = apply('manager', { op: 'claim', id: next.id, version: 1 });
  assert.equal(own.board.jobs[2].worker, 'manager');
  assert.equal(own.board.jobs[2].reviewer, 'director');
  const ordinary = apply('manager', { op: 'create', department: 'D3', ...scope });
  assert.equal(available()[0].action, 'claim');
  assert.throws(
    () => apply('manager', { op: 'offer_handoff', id: ordinary.id, version: 1 }),
    /pending handoff/,
  );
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

test('review frees execution but keeps the submission, path and dependency gates intact', () => {
  const { input, apply } = fixture();
  const department = apply('director', {
    op: 'department',
    member: 'manager',
    title: 'Work',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', department, member: 'producer' });
  const create = { op: 'create', department, ...scope };
  const first = apply('manager', { ...create, worker: 'producer' }).id;
  apply('producer', { op: 'start', id: first, version: 1 });
  const conflict = apply('manager', { ...create, title: 'Nested', writes: ['SRC/export/sub'] }).id;
  const dependent = apply('manager', {
    ...create,
    title: 'Verify',
    writes: ['proof'],
    depends_on: [first],
  }).id;
  const independent = apply('manager', { ...create, title: 'Report', writes: ['docs'] }).id;
  const submission = {
    op: 'submit',
    id: first,
    version: 2,
    result: 'First export',
    evidence: 'First evidence',
  };
  const submitted = apply('producer', submission);
  assert.ok('nextClaim' in submitted);
  assert.deepEqual(submitted.nextClaim, { id: independent, version: 1 });
  const original = structuredClone(submitted.board.jobs[0]);
  const inbox = () => nextCompanyWork({ ...input, actor: 'producer', workerOnly: true });
  assert.deepEqual(inbox().pending_reviews, [
    { id: first, version: 3, department, reviewer: 'manager' },
  ]);
  assert.deepEqual(
    inbox().items.map((j) => [j.id, j.action]),
    [[independent, 'claim']],
  );
  assert.deepEqual(nextCompanyWork({ ...input, actor: 'manager' }).pending_reviews, undefined);
  assert.throws(() => apply('producer', { op: 'claim', id: conflict, version: 1 }), /overlaps/);
  assert.throws(
    () => apply('manager', { op: 'assign', id: conflict, version: 1, worker: 'producer' }),
    /overlaps/,
  );
  assert.throws(
    () => apply('producer', { op: 'claim', id: dependent, version: 1 }),
    /accepted inputs/,
  );
  assert.throws(() => apply('producer', { op: 'accept', id: first, version: 3 }), /direct lead/);
  const assigned = apply('producer', { op: 'claim', id: independent, version: 1 });
  assert.equal(assigned.board.jobs[3].reuse, true);
  assert.deepEqual(assigned.board.jobs[0], original);
  const newer = apply('producer', { op: 'start', id: independent, version: 2 }).board.jobs[3];
  assert.throws(() => apply('producer', submission), /task changed/);
  assert.throws(
    () =>
      apply('manager', { ...create, title: 'Third task', writes: ['other'], worker: 'producer' }),
    /still assigned/,
  );
  assert.throws(
    () =>
      apply('manager', {
        ...create,
        op: 'revise',
        id: independent,
        version: 3,
        worker: 'producer',
        title: 'Clashing replacement',
        writes: ['src/export'],
      }),
    /overlaps/,
  );
  const returned = apply('manager', {
    op: 'return',
    id: first,
    version: 3,
    note: 'Check totals',
    evidence: 'One row missing',
  });
  assert.deepEqual(returned.board.jobs[3], newer);
  assert.equal(returned.board.jobs[0].state, 'queued');
  assert.equal(returned.board.jobs[0].review_history?.[0].worker, 'producer');
  assert.equal(inbox().pending_reviews, undefined);
  assert.deepEqual(
    inbox().items.map((j) => [j.id, j.action]),
    [[independent, 'submit']],
  );
  assert.throws(() => apply('producer', { op: 'claim', id: first, version: 4 }), /still assigned/);
  const second = apply('producer', {
    ...submission,
    id: independent,
    version: 3,
    result: 'Revised report',
  });
  assert.ok('nextClaim' in second);
  assert.deepEqual(second.nextClaim, { id: first, version: 4 });
  apply('producer', { op: 'claim', id: first, version: 4 });
  const active = apply('producer', { op: 'start', id: first, version: 5 });
  assert.ok('dispatch' in active);
  assert.deepEqual(active.dispatch?.inputs.find((i) => i.id === 'correction')?.external, {
    version: 3,
    revision: returned.revision,
    goal_version: 1,
    criterion: scope.acceptance,
    result: submission.result,
    note: 'Check totals',
    evidence: 'One row missing',
  });
  const last = apply('manager', {
    op: 'accept',
    id: independent,
    version: 4,
    note: 'OK',
    evidence: 'Verified',
  });
  assert.deepEqual(last.board.jobs[0], active.board.jobs[0]);
  assert.equal(inbox().items[0].id, first);
});

test('a director may register another task while the original independent panel keeps its vote', () => {
  const { input, apply } = fixture();
  const register: CompanyRequest['change'] = {
    op: 'intake',
    ...scope,
    review_policy: {
      mode: 'cross_review',
      required_count: 1,
      pass_ratio: 100,
      reviewers: ['manager'],
    },
  };
  const first = apply('director', { ...register, request_id: 'first' }).id;
  apply('director', { op: 'start', id: first, version: 1 });
  const submitted = apply('director', {
    op: 'submit',
    id: first,
    version: 2,
    result: 'Report',
    evidence: 'Passed checks',
  });
  assert.match(submitted.message, /Vote in Work.*op=vote.*chat reply/);
  assert.throws(
    () => apply('director', { ...register, request_id: 'overlap', title: 'Other' }),
    /overlaps/,
  );
  const second = apply('director', {
    ...register,
    request_id: 'second',
    title: 'Other report',
    writes: ['assets'],
  }).id;
  const current = apply('director', { op: 'start', id: second, version: 1 }).board.jobs[1];
  const vote: CompanyRequest['change'] = {
    op: 'vote',
    id: first,
    version: 3,
    decision: 'approve',
    note: 'Verified',
    evidence: 'Checked output',
  };
  assert.throws(() => apply('director', vote), /eligible independent/);
  assert.throws(() => apply('producer', vote), /eligible independent/);
  const closed = apply('manager', vote);
  assert.equal(closed.board.jobs[0].state, 'accepted');
  assert.deepEqual(closed.board.jobs[1], current);
  assert.equal(nextCompanyWork(input).items[0].action, 'submit');
});

test('a worker finishing the last write can find unrelated queued work in the stop receipt', () => {
  const { input, apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Build', capacity: 2 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const job = apply('manager', { op: 'create', department: 'D2', ...scope, worker: 'producer' });
  apply('producer', { op: 'start', id: job.id, version: 1 });
  const queued = apply('manager', {
    op: 'create',
    department: 'D2',
    title: 'Report',
    acceptance: 'Check ready',
    writes: ['docs'],
  });
  assert.deepEqual(queued.targets, []);
  const stop = apply('manager', { op: 'cancel', id: job.id, version: 2 });
  assert.doesNotMatch(stop.message, /More work available/);
  const ack = apply('producer', {
    op: 'stopped',
    id: job.id,
    version: 3,
    evidence: 'No pending writes',
  });
  assert.match(ack.message, /More work available/);
  assert.ok('nextClaim' in ack);
  assert.deepEqual(ack.nextClaim, { id: queued.id, version: 1 });
  assert.deepEqual(ack.targets, ['manager']);
  const items = nextCompanyWork({ ...input, actor: 'producer', workerOnly: true }).items;
  assert.deepEqual(
    items.map((i) => [i.id, i.action]),
    [[queued.id, 'claim']],
  );
  assert.equal(ack.board.jobs[1].version, 1);
});

test('finishing one assignment does not suggest work reserved for another role', () => {
  const { apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Build', capacity: 1 });
  apply('manager', { op: 'staff', department: 'D2', member: 'producer' });
  const job = apply('manager', { op: 'create', department: 'D2', ...scope, worker: 'producer' });
  apply('producer', { op: 'start', id: job.id, version: 1 });
  const excluded = apply('manager', {
    op: 'create',
    department: 'D2',
    title: 'Read',
    acceptance: 'Check ready',
    writes: ['docs'],
    review_policy: {
      mode: 'cross_review',
      required_count: 1,
      pass_ratio: 100,
      reviewers: ['producer'],
    },
  });
  assert.deepEqual(excluded.targets, []);
  apply('manager', { op: 'cancel', id: job.id, version: 2 });
  const ack = apply('producer', {
    op: 'stopped',
    id: job.id,
    version: 3,
    evidence: 'No pending writes',
  });
  assert.doesNotMatch(ack.message, /More work available/);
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

test('revising queued work records its original version without inventing a stop receipt', () => {
  const { apply } = fixture();
  apply('director', { op: 'department', member: 'manager', title: 'Export', capacity: 1 });
  const { id } = apply('manager', { op: 'create', department: 'D2', ...scope });
  const revised = apply('manager', {
    op: 'revise',
    id,
    version: 1,
    ...scope,
    acceptance: 'Line items match',
  });
  const [old, next] = revised.board.jobs;
  assert.equal(old.state, 'cancelled');
  assert.equal(old.acceptance, scope.acceptance);
  assert.equal(old.stop_receipt, undefined);
  assert.equal(old.superseded_by, next.id);
  assert.deepEqual(old.change_request, {
    actor: 'manager',
    revision: revised.revision,
    version: 1,
  });
  assert.deepEqual(next.supersedes, { id, revision: revised.revision, version: 1 });
  assert.equal(next.acceptance, 'Line items match');
  assert.equal(next.from, undefined);
  assert.equal(next.source, undefined);
  assert.throws(() => apply('manager', { op: 'revise', id, version: 1, ...scope }), /task changed/);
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

test('a director delivery can be signed by an independent channel lead without an owner card', () => {
  const { input, apply } = fixture();
  const id = apply('director', { ...scope, op: 'intake' }).id;
  const started = apply('director', { op: 'start', id, version: 1 });
  assert.ok('dispatch' in started);
  assert.equal(started.dispatch?.supervision?.acceptance_authority, 'peer_review');
  const posted = apply('director', {
    op: 'submit',
    id,
    version: 2,
    result: 'rows.csv',
    evidence: 'Test output',
  });
  assert.deepEqual(posted.targets, ['manager']);
  const vote = {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve' as const,
    note: 'Looks good',
    evidence: 'Recounted rows',
  };
  assert.equal(nextCompanyWork({ ...input, actor: 'manager' }).items[0].action, 'vote');
  assert.deepEqual(nextCompanyWork({ ...input, actor: 'producer' }).items, []);
  assert.deepEqual(nextCompanyWork({ ...input, actor: 'manager', reviewSeats: [] }).items, []);
  assert.throws(
    () => changeCompany({ ...input, actor: 'manager', change: vote, reviewSeats: [] }),
    /eligible independent/,
  );
  assert.throws(() => apply('director', vote), /eligible independent/);
  assert.throws(() => apply('producer', vote), /eligible independent/);
  assert.throws(() => apply('manager', { ...vote, note: '' }), /review note/);
  assert.throws(() => apply('manager', { ...vote, evidence: '' }), /review evidence/);
  assert.throws(
    () =>
      changeCompany({
        ...input,
        actor: 'human_work',
        human: true,
        change: { op: 'accept', id, version: 3 },
      }),
    /direct lead/,
  );
  const cloned = structuredClone(input.roster);
  cloned[1].conversation_ref = cloned[0].conversation_ref;
  assert.throws(
    () => changeCompany({ ...input, roster: cloned, actor: 'manager', change: vote }),
    /eligible independent/,
  );
  const drift = structuredClone(posted.board);
  drift.jobs[0].result = 'another.csv';
  assert.throws(
    () => changeCompany({ ...input, board: drift, actor: 'manager', change: vote }),
    /differs/,
  );
  const closed = apply('manager', vote).board.jobs[0];
  assert.equal(closed.state, 'accepted');
  assert.equal(closed.signed_by, 'manager');
  assert.equal(closed.review_history?.[0].reviewer, 'manager');
  assert.equal(closed.run?.packets.work_delivery.review?.reviewer_context, 'peer_review');
  assert.throws(() => apply('manager', vote), /task changed/);
});

test('an already submitted director review can finish after upgrade without changing its original journal', () => {
  const { apply } = fixture();
  const id = apply('director', {
    op: 'intake',
    ...scope,
    review_policy: { mode: 'human_only', required_count: 1, pass_ratio: 100 },
  }).id;
  apply('director', { op: 'start', id, version: 1 });
  const { board } = apply('director', {
    op: 'submit',
    id,
    version: 2,
    result: 'old.csv',
    evidence: 'before upgrade',
  });
  const job = board.jobs[0];
  assert.equal(job.reviewer, 'human_work');
  job.review_policy = { mode: 'cross_review', required_count: 1, pass_ratio: 100 };
  job.review_votes = [];
  job.review_outcome = 'pending';
  const oldJournal = structuredClone(job.run?.journal);
  const vote = {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve' as const,
    evidence: 'verified old file',
    note: 'Recounted',
  };
  const final = apply('manager', vote).board.jobs[0];
  assert.equal(final.state, 'accepted');
  assert.equal(final.signed_by, 'manager');
  assert.equal(final.previous_review_authority, 'human_work');
  assert.deepEqual(final.run?.journal.slice(0, -1), oldJournal);
  assert.equal(final.run?.journal.at(-1)?.event.actor_context, 'peer_review');
});

test('a pre-upgrade full ballot asks an existing peer to confirm once without counting a second vote', () => {
  const { input, apply } = fixture();
  const policy = {
    mode: 'cross_review' as const,
    required_count: 2,
    pass_ratio: 100,
    reviewers: ['manager', 'producer'],
  };
  const id = apply('director', { op: 'intake', ...scope, review_policy: policy }).id;
  apply('director', { op: 'start', id, version: 1 });
  apply('director', {
    op: 'submit',
    id,
    version: 2,
    result: 'records.csv',
    evidence: 'Sample matches',
  });
  const vote = {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve' as const,
    note: 'Balanced',
    evidence: 'Checked sum',
  };
  const first = apply('manager', vote);
  const job = first.board.jobs[0];
  job.review_policy = { mode: 'cross_review', required_count: 1, pass_ratio: 100 };
  job.review_outcome = 'passed';
  const before = structuredClone(first.board);
  const [check] = nextCompanyWork({ ...input, actor: 'manager' }).items;
  assert.deepEqual(first.board, before);
  assert.ok('vote_revision' in check);
  assert.equal(check.vote_revision, first.revision);
  assert.equal(check.action, 'vote');
  assert.throws(() => apply('manager', vote), /vote changed/);
  const closed = apply('manager', { ...vote, vote_revision: check.vote_revision }).board.jobs[0];
  assert.equal(closed.state, 'accepted');
  assert.equal(closed.review_votes?.length, 1);
  assert.equal(closed.signed_by, 'manager');
});

for (const change of ['muted', 'removed', 'lost review', 'demoted', 'rebound', 'offline']) {
  test(`peer ballot after a first voter change: ${change}`, () => {
    const { input, apply } = fixture();
    const first = input.roster.find((s) => s.member_id === 'manager');
    assert.ok(first);
    const alternate = {
      ...first,
      member_id: 'alternate',
      display_name: 'New reviewer',
      conversation_ref: 'alternate',
    };
    input.roster.push(alternate);
    input.leadSeats = input.roster.map((s) => s.member_id);
    input.reviewSeats = [...input.leadSeats];
    const id = apply('director', {
      op: 'intake',
      ...scope,
      review_policy: { mode: 'cross_review', required_count: 2, pass_ratio: 100 },
    }).id;
    apply('director', { op: 'start', id, version: 1 });
    apply('director', { op: 'submit', id, version: 2, result: 'proof', evidence: '1+2=3' });
    const vote = {
      op: 'vote',
      id,
      version: 3,
      decision: 'approve' as const,
      evidence: 'Recounted',
      note: 'OK',
    };
    const initial = apply('manager', vote);
    if (change === 'muted') first.muted = true;
    if (change === 'removed') input.roster = input.roster.filter((s) => s !== first);
    if (change === 'lost review')
      input.reviewSeats = input.reviewSeats.filter((id) => id !== 'manager');
    if (change === 'demoted') input.leadSeats = input.leadSeats.filter((id) => id !== 'manager');
    if (change === 'rebound') first.conversation_ref = 'new-identity';
    if (change === 'offline') first.status = 'offline';
    const before = structuredClone(input.board);
    const [offer] = nextCompanyWork({ ...input, actor: 'producer' }).items;
    assert.equal(offer.action, 'vote');
    assert.deepEqual(input.board, before);
    const second = apply('producer', vote);
    const pending = second.board.jobs[0];
    if (change === 'offline') {
      assert.equal(pending.state, 'accepted');
      assert.equal(pending.review_votes?.length, 2);
      assert.equal(pending.excluded_votes, undefined);
      return;
    }
    assert.equal(pending.state, 'review');
    assert.equal(pending.review_outcome, 'pending');
    assert.deepEqual(
      pending.review_votes?.map((v) => v.member),
      ['producer'],
    );
    assert.equal(pending.review_bindings?.manager, undefined);
    assert.equal(pending.excluded_votes?.[0].revision, initial.revision);
    assert.equal(pending.excluded_votes?.[0].excluded_at, second.revision);
    assert.ok(second.targets.some((id) => id === 'alternate'));
    assert.equal(nextCompanyWork({ ...input, actor: 'alternate' }).items[0].action, 'vote');
    const closed = apply('alternate', vote).board.jobs[0];
    assert.equal(closed.state, 'accepted');
    assert.deepEqual(
      closed.review_history?.at(-1)?.votes?.map((v) => v.member),
      ['producer', 'alternate'],
    );
    assert.deepEqual(closed.review_history?.at(-1)?.excluded_votes, pending.excluded_votes);
    assert.equal(closed.review_history?.at(-1)?.peer_signoff, true);
  });
}

test('a rebound voter can withdraw the superseded vote with its original revision only once', () => {
  const { input, apply } = fixture();
  const id = apply('director', {
    op: 'intake',
    ...scope,
    review_policy: { mode: 'cross_review', required_count: 2, pass_ratio: 100 },
  }).id;
  apply('director', { op: 'start', id, version: 1 });
  apply('director', { op: 'submit', id, version: 2, result: 'file', evidence: 'test' });
  const vote = {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve' as const,
    note: 'OK',
    evidence: 'recount',
  };
  const prior = apply('manager', vote);
  const reviewer = input.roster.find((s) => s.member_id === 'manager');
  assert.ok(reviewer);
  reviewer.conversation_ref = 'rejoined';
  const [request] = nextCompanyWork({ ...input, actor: 'manager' }).items;
  assert.ok('vote_revision' in request && request.vote_revision === prior.revision);
  const withdraw = {
    op: 'vote',
    id,
    version: 3,
    decision: 'withdraw' as const,
    vote_revision: prior.revision,
  };
  assert.throws(() => apply('manager', { ...withdraw, vote_revision: undefined }), /vote changed/);
  const result = apply('manager', withdraw);
  const job = result.board.jobs[0];
  assert.equal(job.state, 'review');
  assert.equal(job.review_revision, result.revision);
  assert.equal(job.review_outcome, 'pending');
  assert.deepEqual(job.review_votes, []);
  assert.equal(job.excluded_votes?.[0].revision, prior.revision);
  assert.throws(() => apply('manager', withdraw), /vote changed/);
});

test('an old full ballot with a revoked vote makes space for an eligible replacement', () => {
  const { input, apply } = fixture();
  input.leadSeats?.push('producer');
  const id = apply('director', {
    op: 'intake',
    ...scope,
    review_policy: { mode: 'cross_review', required_count: 2, pass_ratio: 100 },
  }).id;
  apply('director', { op: 'start', id, version: 1 });
  apply('director', { op: 'submit', id, version: 2, result: 'file', evidence: 'test' });
  const vote = {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve' as const,
    note: 'OK',
    evidence: 'rechecked',
  };
  const first = apply('manager', vote);
  const job = first.board.jobs[0];
  job.review_policy = { mode: 'cross_review', required_count: 1, pass_ratio: 100 };
  job.review_outcome = 'passed';
  const manager = input.roster.find((s) => s.member_id === 'manager');
  assert.ok(manager);
  manager.muted = true;
  assert.equal(nextCompanyWork({ ...input, actor: 'producer' }).items[0].action, 'vote');
  const closed = apply('producer', { ...vote, decision: 'changes' }).board.jobs[0];
  assert.equal(closed.state, 'queued');
  assert.equal(closed.review_history?.at(-1)?.decision, 'returned');
  assert.equal(closed.review_history?.at(-1)?.excluded_votes?.[0].member, 'manager');
});

test('ten independent peers need ten decisions and eight approvals to close director work', () => {
  const { input, apply } = fixture();
  const peers = Array.from({ length: 11 }, (_, i) => `reviewer-${i}`);
  for (const member_id of peers)
    input.roster.push({
      ...input.roster[0],
      member_id,
      conversation_ref: member_id,
      display_name: member_id,
    });
  const policy = {
    mode: 'cross_review' as const,
    required_count: 10,
    pass_ratio: 80,
    reviewers: peers.slice(0, 10),
  };
  const open = { op: 'intake', ...scope, review_policy: policy, request_id: 'export-review' };
  const id = apply('director', open).id;
  assert.throws(
    () => apply('director', { ...open, review_policy: { ...policy, pass_ratio: 50 } }),
    /different work/,
  );
  apply('director', { op: 'start', id, version: 1 });
  const submitted = apply('director', {
    op: 'submit',
    id,
    version: 2,
    result: 'output.csv',
    evidence: 'sum=24',
  });
  assert.equal(submitted.targets.length, 10);
  const review = { id, version: 3, evidence: 'verified', note: 'Independent check' };
  const sign = (revision?: number) =>
    changeCompany({
      ...input,
      actor: 'human_work',
      human: true,
      change: { op: 'accept', ...review, review_revision: revision },
    });
  const cast = (
    who: string,
    decision: 'approve' | 'changes' | 'withdraw',
    vote_revision?: number,
  ) => apply(who, { ...review, op: 'vote', decision, vote_revision });
  assert.throws(() => cast('director', 'approve'), /eligible independent/);
  assert.throws(() => cast('reviewer-10', 'approve'), /eligible independent/);
  const first = cast('reviewer-0', 'approve');
  assert.throws(() => cast('reviewer-0', 'approve'), /vote changed/);
  const second = cast('reviewer-0', 'changes', first.revision);
  assert.throws(() => cast('reviewer-0', 'withdraw', first.revision), /vote changed/);
  const withdrawn = cast('reviewer-0', 'withdraw', second.revision);
  assert.equal(withdrawn.board.jobs[0].review_votes?.length, 0);
  for (let i = 0; i < 9; i++) cast(peers[i], i < 8 ? 'approve' : 'changes');
  const incomplete = input.board?.jobs[0];
  assert.equal(incomplete?.review_outcome, 'pending');
  assert.throws(() => sign(incomplete?.review_revision), /direct lead/);
  const beforeFinal = structuredClone(input.board);
  assert.ok(beforeFinal);
  const complete = cast('reviewer-9', 'changes').board.jobs[0];
  assert.equal(complete.review_outcome, 'passed');
  assert.equal(complete.review_votes?.length, 10);
  assert.equal(complete.state, 'accepted');
  assert.ok(
    complete.review_votes?.some((v) => v.member === complete.signed_by && v.decision === 'approve'),
  );
  assert.equal(complete.review_history?.[0].votes?.length, 10);
  assert.throws(() => sign(incomplete?.review_revision), /task changed/);
  input.board = beforeFinal;
  cast(
    'reviewer-0',
    'changes',
    beforeFinal.jobs[0].review_votes?.find((v) => v.member === 'reviewer-0')?.revision,
  );
  const failed = cast('reviewer-9', 'changes').board.jobs[0];
  assert.equal(failed.review_outcome, 'failed');
  assert.equal(failed.state, 'queued');
  assert.equal(failed.review_history?.[0].decision, 'returned');
  assert.equal(failed.worker, '');
});

test('human-only tasks bypass peer review and keep the owner as the sole signatory', () => {
  const { input, apply } = fixture();
  const d = apply('director', {
    op: 'department',
    title: 'Reports',
    member: 'manager',
    capacity: 1,
  }).id;
  apply('manager', { op: 'staff', member: 'producer', department: d });
  const policy = { mode: 'human_only' as const, required_count: 1, pass_ratio: 100 };
  const id = apply('manager', {
    op: 'create',
    department: d,
    worker: 'producer',
    ...scope,
    review_policy: policy,
  }).id;
  const working = apply('producer', { op: 'start', id, version: 1 });
  assert.ok('dispatch' in working);
  assert.equal(working.dispatch?.supervision?.acceptance_authority, 'human_work');
  apply('producer', { op: 'submit', id, version: 2, result: 'file', evidence: 'checks' });
  const review = { id, version: 3, note: 'Read file', evidence: 'Checked' };
  assert.throws(
    () => apply('manager', { op: 'vote', ...review, decision: 'approve' }),
    /eligible independent/,
  );
  assert.throws(() => apply('manager', { op: 'accept', ...review }), /direct lead/);
  assert.throws(
    () =>
      apply('manager', {
        op: 'revise',
        ...scope,
        id,
        version: 3,
        review_policy: { ...policy, mode: 'cross_review' },
      }),
    /Only the owner/,
  );
  const approved = changeCompany({
    ...input,
    human: true,
    actor: 'human_work',
    change: { op: 'accept', ...review },
  });
  assert.equal(approved.board.jobs[0].signed_by, 'human_work');
});

test('an unchanged review policy survives a reviewer disconnect during owner revisions', () => {
  const { input, apply } = fixture();
  const review_policy = {
    mode: 'cross_review' as const,
    required_count: 1,
    pass_ratio: 100,
    reviewers: ['manager'],
  };
  const id = apply('director', { ...scope, op: 'intake', review_policy }).id;
  input.roster[1].status = 'offline';
  const owner = { ...input, actor: 'human_work', human: true };
  const edit = {
    ...scope,
    op: 'revise',
    id,
    version: 1,
    title: 'Updated export',
    worker: 'director',
    review_policy,
  };
  const revised = changeCompany({ ...owner, change: edit });
  assert.deepEqual(revised.board.jobs.at(-1)?.review_policy, review_policy);
  assert.throws(
    () =>
      changeCompany({
        ...owner,
        change: {
          ...edit,
          review_policy: { ...review_policy, reviewers: ['manager', 'producer'] },
        },
      }),
    /offline/,
  );
});

test('legacy owner acceptance without extra fields preserves the actual decision and clears earlier feedback', () => {
  const { input, apply } = fixture();
  const id = apply('director', {
    ...scope,
    op: 'intake',
    review_policy: { mode: 'human_only', required_count: 1, pass_ratio: 100 },
  }).id;
  apply('director', { op: 'start', id, version: 1 });
  apply('director', { op: 'submit', id, version: 2, result: 'report', evidence: 'worker check' });
  const job = input.board?.jobs[0];
  assert.ok(job);
  delete job.review_policy;
  job.feedback = 'Prior correction';
  const result = changeCompany({
    ...input,
    actor: 'human_work',
    human: true,
    change: { op: 'accept', id, version: 3 },
  });
  const accepted = result.board.jobs[0];
  assert.equal(accepted.state, 'accepted');
  assert.equal(accepted.feedback, undefined);
  assert.equal(accepted.review_history?.[0].evidence, undefined);
  assert.equal(accepted.review_history?.[0].note, undefined);
  assert.equal(accepted.evidence, 'worker check');
  assert.equal(result.message.includes('undefined'), false);
  const checkpoint = accepted.run?.packets.work_delivery.review?.checks[0];
  assert.equal(checkpoint?.evidence_reference, `company-event:work/${result.revision}`);
  assert.equal(checkpoint?.note, 'Owner accepted without a separate note.');
});
