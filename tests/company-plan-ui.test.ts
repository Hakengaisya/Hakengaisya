import assert from 'node:assert/strict';
import test from 'node:test';
import {
  beginPlan,
  checkDraft,
  makeTask,
  makeTeam,
  nextRef,
  type PlanContext,
  planAction,
} from '../apps/agent-chat/web/src/projectPlan.ts';

function planFixture() {
  const ctx: PlanContext = {
    version: 1,
    director: 'lead',
    actor: 'lead',
    owner: false,
    objective: 'Prepare an exhibition',
    teams: [],
    jobs: [],
    leads: ['lead', 'second', 'third'],
    held: false,
  };
  const plan = beginPlan(ctx);
  plan.departments[0].title = 'Editorial';
  const team = { ...makeTeam('team2', 'second'), title: 'Production', parent: 'team1' };
  plan.departments.push(team);
  const first = plan.tasks[0];
  first.title = 'Write cards';
  first.acceptance = 'All works covered';
  first.writes = 'Guide';
  const second = {
    ...makeTask('task2', 'team1'),
    title: 'Check copy',
    acceptance: 'Approved',
    writes: 'guide/labels',
    depends_on: ['task1'],
  };
  const third = {
    ...makeTask('task3', 'team2'),
    title: 'Install',
    acceptance: 'Walk through',
    writes: 'room',
    ownerReview: true,
  };
  plan.tasks.push(second, third);
  return { ctx, plan, first, second, third, team };
}

test('a plan creates queue requests with local links and no worker or execution fields', () => {
  const { ctx, plan } = planFixture();
  const snapshot = structuredClone(plan);
  assert.deepEqual(checkDraft(plan, ctx), []);
  const a = planAction(plan, 'request-1', false, false);
  assert.deepEqual(plan, snapshot);
  assert.deepEqual(planAction(plan, 'request-1', false, false), a);
  assert.equal(a.title, undefined);
  assert.equal(a.departments[1].parent, 'team1');
  assert.deepEqual(a.tasks[1].depends_on, ['task1']);
  assert.equal(a.tasks[2].review_policy?.mode, 'human_only');
  assert.ok(a.tasks.every((t) => !('worker' in t) && !('state' in t)));
  assert.equal(nextRef('task', [{ ref: 'task1' }, { ref: 'task3' }]), 'task2');
});

test('parent references are sent before children without changing draft order', () => {
  const { plan, ctx } = planFixture();
  plan.departments.reverse();
  assert.deepEqual(checkDraft(plan, ctx), []);
  const request = planAction(plan, 'parent-first', false, false);
  assert.deepEqual(
    request.departments.map((d) => d.ref),
    ['team1', 'team2'],
  );
  assert.deepEqual(
    plan.departments.map((d) => d.ref),
    ['team2', 'team1'],
  );
  plan.tasks.push({ ...plan.tasks[0], ref: 'task4' });
  assert.ok(checkDraft(plan, ctx).some((i) => i.message.includes('duplicates')));
});

test('an oversized draft must be split before sending it to the Hub', () => {
  const { ctx, plan, first } = planFixture();
  for (let i = 4; i <= 20; i++)
    plan.tasks.push({
      ...first,
      ref: `task${i}`,
      title: `Brief ${i}`,
      writes: `area${i}`,
      constraints: ['a', 'b', 'c', 'd', 'e'].map((x) => x.repeat(490)).join('\n'),
    });
  assert.ok(checkDraft(plan, ctx).some((i) => i.message.includes('32 KiB')));
});

test('draft checks cycles, write collisions, stale goals and changes in reporting lines', () => {
  const { ctx, plan, first, second, team } = planFixture();
  const errors = () =>
    checkDraft(plan, ctx)
      .map((i) => i.message)
      .join(' ');
  second.depends_on = [];
  assert.match(errors(), /Writes overlap/);
  second.depends_on = [first.ref];
  first.depends_on = [second.ref];
  assert.match(errors(), /cycle/);
  first.depends_on = [];
  team.parent = 'team2';
  assert.match(errors(), /itself/);
  team.parent = 'team1';
  team.member = 'lead';
  assert.match(errors(), /reporting line/);
  team.member = 'second';
  ctx.version = 2;
  assert.match(errors(), /updated project goal/);
  ctx.version = 1;
  ctx.leads = ['lead'];
  assert.match(errors(), /connected lead/);
  ctx.held = true;
  assert.match(errors(), /Resume/);
});

test('dependencies stay local and paths compare by component through indirect inputs', () => {
  const { ctx, plan, first, second, third } = planFixture();
  third.depends_on = ['task2'];
  assert.match(checkDraft(plan, ctx)[0].message, /handoff/);
  third.department = first.department;
  third.writes = 'Guide/sub';
  assert.deepEqual(checkDraft(plan, ctx), []);
  third.depends_on = [];
  third.writes = 'guides';
  assert.deepEqual(checkDraft(plan, ctx), []);
  third.writes = '../shared';
  assert.match(checkDraft(plan, ctx)[0].message, /relative/);
  third.writes = '';
  second.depends_on = ['T18'];
  ctx.jobs.push({ id: 'T18', department: first.department, state: 'cancelled', title: 'Retired' });
  assert.match(checkDraft(plan, ctx)[0].message, /missing input/);
});

test('owner opening a project chooses a director and planning never silently changes an existing goal', () => {
  const { ctx, plan } = planFixture();
  const opening = { ...ctx, owner: true, director: '', actor: 'human_general', objective: '' };
  const blank = beginPlan(opening);
  assert.equal(blank.director, '');
  assert.ok(checkDraft(blank, opening).length > 0);
  const action = planAction(plan, 'request-2', true, true);
  assert.equal(action.member, 'lead');
  assert.equal(planAction(plan, 'lead-request', true, false).member, undefined);
  assert.equal(action.title, plan.objective);
  assert.equal(action.goal_version, 1);
  assert.deepEqual(planAction(plan, 'request-2', true, true), action);
  assert.deepEqual(checkDraft(plan, opening), []);
  const changed = { ...ctx, director: 'second' };
  assert.match(checkDraft(plan, changed)[0].message, /director/);
});
