import assert from 'node:assert/strict';
import test from 'node:test';
import { type CompanyRequest, changeCompany, nextCompanyWork } from '../lib/company.ts';

type Change = CompanyRequest['change'];

function setup() {
  const ids = ['director', 'lead', 'qa', 'writer', 'editor'];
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
    leadSeats: ['director', 'lead', 'qa'],
    workRoles: {
      director: ['plan', 'dispatch', 'execute', 'review'],
      lead: ['plan', 'dispatch', 'review'],
      qa: ['plan', 'dispatch', 'review'],
      writer: ['execute'],
      editor: ['execute'],
    },
    change: { op: 'open', title: 'Exhibition' },
  };
  const run = (actor: string, change: Change) =>
    changeCompany({ ...input, actor, change, human: actor === 'human_studio' });
  const act = (actor: string, change: Change) => {
    const result = run(actor, change);
    input.board = result.board;
    return result;
  };
  return { input, run, act };
}

const site = {
  op: 'plan',
  request_id: 'brief-1',
  goal_version: 1,
  title: 'Exhibition site',
  departments: [
    { ref: 'build', title: 'Build', member: 'lead', capacity: 2 },
    { ref: 'check', title: 'Checks', member: 'qa', capacity: 1, parent: 'build' },
  ],
  tasks: [
    {
      ref: 'layout',
      department: 'build',
      title: 'Lay out pages',
      acceptance: 'Pages render',
      writes: ['site/pages'],
    },
    {
      ref: 'copy',
      department: 'build',
      title: 'Write copy',
      acceptance: 'Copy reviewed',
      writes: ['site/pages/copy.md'],
      depends_on: ['layout'],
      requirements: { task_type: 'technical-product-design', difficulty: 'routine' },
    },
    {
      ref: 'links',
      department: 'check',
      title: 'Check links',
      acceptance: 'No broken links',
      writes: ['reports/links'],
    },
  ],
} satisfies Change;

test('a lead opens a project and commits departments and queued tasks in one revision', () => {
  const { input, act } = setup();
  const result = act('director', site);
  const board = input.board;
  assert.ok(board);
  assert.equal(result.revision, 1);
  assert.equal(result.id, 'project');
  assert.equal(board.director, 'director');
  assert.equal(board.objective, 'Exhibition site');
  assert.deepEqual(
    board.departments.map((d) => [d.id, d.name, d.lead, d.parent, d.capacity]),
    [
      ['D1a', 'Build', 'lead', '', 2],
      ['D1b', 'Checks', 'qa', 'D1a', 1],
    ],
  );
  assert.deepEqual(
    board.jobs.map((j) => [
      j.id,
      j.department,
      j.state,
      j.worker,
      j.depends_on ?? [],
      j.request_id,
    ]),
    [
      ['T1a', 'D1a', 'queued', '', [], 'brief-1#layout'],
      ['T1b', 'D1a', 'queued', '', ['T1a'], 'brief-1#copy'],
      ['T1c', 'D1b', 'queued', '', [], 'brief-1#links'],
    ],
  );
  assert.equal(board.jobs[1]?.requirements?.task_type, 'technical-product-design');
  assert.deepEqual(board.plans?.[0]?.departments, { build: 'D1a', check: 'D1b' });
  assert.deepEqual(board.plans?.[0]?.tasks, { layout: 'T1a', copy: 'T1b', links: 'T1c' });
  assert.deepEqual(result.targets.sort(), ['lead', 'qa']);
  const inbox = nextCompanyWork({ ...input, actor: 'lead' }).items;
  assert.equal(inbox.find((j) => j.id === 'T1a')?.action, 'assign');
  const waiting = inbox.find((j) => j.id === 'T1b');
  assert.ok(waiting && 'waiting_for' in waiting);
  assert.deepEqual(waiting.waiting_for, ['T1a']);
  // Registering the same work again points to the planned task and its creating revision.
  const again = changeCompany({
    ...input,
    actor: 'lead',
    change: {
      op: 'create',
      department: 'D1a',
      title: 'Lay out pages',
      acceptance: 'Pages render',
      writes: ['site/pages'],
    },
  });
  assert.deepEqual([again.reused, again.id, again.revision], [true, 'T1a', 1]);
});

test('a retried plan returns the original and a changed plan under the same ID is refused', () => {
  const { input, act, run } = setup();
  act('director', site);
  const replay = run('director', site);
  assert.equal(replay.reused, true);
  assert.equal(replay.revision, 1);
  assert.equal(replay.board.jobs.length, 3);
  assert.throws(
    () => run('director', { ...site, tasks: site.tasks.slice(0, 1) }),
    /different plan/,
  );
  assert.equal(input.board?.revision, 1);
});

test('a rejected plan writes nothing', () => {
  const { input, act, run } = setup();
  act('director', { op: 'open', title: 'Exhibition' });
  const before = structuredClone(input.board);
  const plan = (patch: Partial<typeof site>) => ({ ...site, title: undefined, ...patch });
  const task = (ref: string, extra: Record<string, unknown> = {}) => ({
    ref,
    department: 'build',
    title: `Task ${ref}`,
    acceptance: `${ref} done`,
    writes: [`out/${ref}`],
    ...extra,
  });
  const refused: [Change, RegExp][] = [
    [
      plan({ tasks: [task('a', { depends_on: ['b'] }), task('b', { depends_on: ['a'] })] }),
      /depends on itself/,
    ],
    [
      plan({ tasks: [task('a'), task('b', { department: 'check', depends_on: ['a'] })] }),
      /another department/,
    ],
    [
      plan({ tasks: [task('a', { writes: ['site'] }), task('b', { writes: ['site/pages'] })] }),
      /write the same paths/,
    ],
    [
      plan({
        tasks: [
          task('a', { writes: ['site'] }),
          task('b', { department: 'check', writes: ['site/x'] }),
        ],
      }),
      /write the same paths/,
    ],
    [plan({ tasks: [task('a', { worker: 'writer' })] }), /Use only/],
    [plan({ goal_version: 2 }), /goal changed/],
    [plan({ tasks: [task('A')] }), /ref of up to 32/],
    [plan({ tasks: [task('a'), task('a')] }), /each ref once/],
    [
      plan({
        tasks: [
          task('a'),
          { ...task('b'), title: 'Task a', acceptance: 'a done', writes: ['out/a'] },
        ],
      }),
      /same work/,
    ],
    [
      plan({
        departments: [
          { ref: 'check', title: 'Checks', member: 'qa', capacity: 1, parent: 'build' },
          { ref: 'build', title: 'Build', member: 'lead', capacity: 1 },
        ],
      }),
      /parent department before/,
    ],
    [
      plan({
        departments: [
          { ref: 'build', title: 'Build', member: 'lead', capacity: 1 },
          { ref: 'check', title: 'Checks', member: 'lead', capacity: 1 },
        ],
      }),
      /reporting line/,
    ],
    [
      plan({ departments: [{ ref: 'build', title: 'Build', member: 'writer', capacity: 1 }] }),
      /planning or dispatching/,
    ],
    [plan({ tasks: [] }), /1 to 26 tasks/],
    [{ ...plan({}), request_id: undefined }, /stable request ID/],
    [{ ...plan({}), title: 'Again' }, /already open/],
  ];
  for (const [change, reason] of refused) {
    assert.throws(() => run('director', change), reason, String(reason));
    assert.deepEqual(input.board, before);
  }
  assert.throws(() => run('lead', plan({})), /Only the project lead or the owner/);
  assert.throws(() => run('writer', plan({})), /planning/);
  assert.deepEqual(input.board, before);
});

test('ordered overlaps, existing inputs and the owner extend an open project', () => {
  const { input, act, run } = setup();
  const opened = act('director', site);
  const first = opened.board.plans?.[0]?.tasks.layout;
  assert.equal(first, 'T1a');
  const more = act('human_studio', {
    op: 'plan',
    request_id: 'brief-2',
    goal_version: 1,
    tasks: [
      {
        ref: 'styles',
        department: 'D1a',
        title: 'Style pages',
        acceptance: 'Styles applied',
        writes: ['site/pages/style.css'],
        depends_on: [first],
      },
      {
        ref: 'polish',
        department: 'D1a',
        title: 'Polish styles',
        acceptance: 'Contrast checked',
        writes: ['site/pages'],
        depends_on: ['styles'],
      },
    ],
  });
  assert.equal(more.revision, 2);
  assert.deepEqual(
    input.board?.jobs.slice(3).map((j) => [j.id, j.depends_on]),
    [
      ['T2a', ['T1a']],
      ['T2b', ['T2a']],
    ],
  );
  assert.equal(input.board?.plans?.[1]?.actor, 'human_studio');
  assert.throws(
    () =>
      run('director', {
        op: 'plan',
        request_id: 'brief-3',
        goal_version: 1,
        tasks: [
          {
            ref: 'again',
            department: 'D1a',
            title: 'Lay out pages',
            acceptance: 'Pages render',
            writes: ['site/pages'],
          },
        ],
      }),
    /already exists as T1a/,
  );
});

test('the owner opens a project by naming its lead', () => {
  const { input, act, run } = setup();
  assert.throws(() => run('human_studio', { ...site, member: undefined }), /room employee/);
  act('human_studio', { ...site, member: 'director' });
  assert.equal(input.board?.director, 'director');
  assert.equal(input.board?.plans?.[0]?.actor, 'human_studio');
  assert.throws(
    () => run('lead', { ...site, request_id: 'brief-9', title: undefined, member: undefined }),
    /Only the project lead or the owner/,
  );
});
