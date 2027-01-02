import assert from 'node:assert/strict';
import { execFileSync, spawn, spawnSync } from 'node:child_process';
import { once } from 'node:events';
import {
  copyFile,
  mkdir,
  mkdtemp,
  readdir,
  readFile,
  rename,
  rm,
  stat,
  writeFile,
} from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { createInterface } from 'node:readline';
import test from 'node:test';
import type { Summary } from '../apps/agent-chat/web/src/usage.ts';

type WorkDispatch = {
  task_objective: string;
  constraints: string[];
  run_id: string;
  packet_id: string;
  actor_context: string;
  writes: string[];
  acceptance: string[];
  inputs: { id: string; external: unknown }[];
  supervision: { acceptance_authority: string };
};
type Board = {
  unanswered_follow_ups?: Record<
    string,
    { seq: number; read: boolean; worker: string; version: number }[]
  >;
  follow_ups?: Record<
    string,
    {
      seq: number;
      worker: string;
      sender: string;
      version: number;
      goal_version: number;
      delivered: boolean;
      read: boolean;
      reply_seq?: number;
    }[]
  >;
  dispatch?: WorkDispatch;
  revision: number;
  receipt?: {
    id: string;
    seq: number;
    revision: number;
    reused: boolean;
    version?: number;
    goal_version?: number;
    state?: string;
  };
  board: {
    director: string;
    objective: string;
    goal_version: number;
    plans?: {
      request_id: string;
      tasks: Record<string, string>;
      departments: Record<string, string>;
    }[];
    goals?: {
      version: number;
      objective: string;
      actor?: string;
      affected?: { id: string; version: number; department: string };
      reason?: string;
      decisions: string[];
      criteria: string[];
      constraints: string[];
    }[];
    departments: {
      id: string;
      name: string;
      lead: string;
      staff: string[];
      capacity: number;
      capacity_request?: { revision: number };
      capacity_decision?: { decision: string; note?: string };
    }[];
    jobs: {
      id: string;
      version: number;
      goal_version?: number;
      review_history?: {
        version: number;
        criterion: string;
        reviewer: string;
        worker: string;
        result: string;
        decision: string;
        note?: string;
        evidence?: string;
      }[];
      correction?: { version: number; criterion: string; evidence: string };
      constraints?: string[];
      worker: string;
      reviewer?: string;
      state: string;
      waiting_for?: string[];
      blocked_by?: string;
      review_holds?: Record<string, string>;
      duplicate_of?: string;
      reuse?: boolean;
      change_request?: { actor: string; version: number; revision: number };
      supersedes?: { id: string; version: number; revision: number };
      superseded_by?: string;
      message_source?: { seq: number; id: number; created_at: string; edited_at?: string };
      stop_receipt?: { actor: string; evidence: string; revision: number };
      title: string;
      source?: string;
      from?: string;
    }[];
  };
};

type Wait = {
  for: string;
  on?: string;
  reason: string;
  notice?: string;
  notice_seq?: number;
  next: string;
};

async function launch(
  db: string,
  installed?: { binary: string; env: NodeJS.ProcessEnv },
  retries = 12,
): Promise<ReturnType<typeof connectFixture>> {
  const cmd = spawn(
    installed?.binary ??
      path.resolve('dist', process.platform === 'win32' ? 'hakengaisya.exe' : 'hakengaisya'),
    ['serve', '--addr', '127.0.0.1:0', '--db', db],
    {
      windowsHide: true,
      env: { ...(installed?.env ?? process.env), HAKENGAISYA_TOKEN: 'local-company-owner' },
      stdio: ['ignore', 'ignore', 'pipe'],
    },
  );
  const lines = createInterface({ input: cmd.stderr });
  const startup = await new Promise<string>((resolve, reject) => {
    const timeout = setTimeout(() => {
      cmd.kill();
      reject(new Error('Test hub startup timeout'));
    }, 8000);
    cmd.once('error', reject);
    cmd.once('exit', () => {
      clearTimeout(timeout);
      reject(new Error('Test hub exited'));
    });
    lines.on('line', (line) => {
      const address = line.match(/listening on (http:\/\/127\.0\.0\.1:\d+)/);
      if (address) {
        clearTimeout(timeout);
        resolve(address[1]);
      }
    });
  });
  // Some OS-assigned ephemeral ports are reserved by the Fetch standard.
  try {
    const check = await fetch(`${startup}/healthz`, { signal: AbortSignal.timeout(2500) });
    if (!check.ok) throw new Error('Fixture health check failed');
  } catch (error) {
    const done = once(cmd, 'exit');
    cmd.kill();
    await done;
    lines.close();
    if (
      retries > 0 &&
      error instanceof TypeError &&
      error.cause instanceof Error &&
      error.cause.message === 'bad port'
    ) {
      await new Promise((resolve) => setTimeout(resolve, 30));
      return launch(db, installed, retries - 1);
    }
    throw error;
  }
  return connectFixture(startup, async () => {
    const done = once(cmd, 'exit');
    cmd.kill();
    await done;
    lines.close();
  });
}

function connectFixture(startup: string, stop: () => Promise<void>) {
  const boardPath = `${startup}/api/v1/rooms/general/company`;
  const owner = async (change?: object): Promise<Board> => {
    const response = await fetch(
      boardPath,
      change
        ? {
            method: 'POST',
            headers: {
              authorization: 'Bearer local-company-owner',
              'content-type': 'application/json',
              'X-Hakengaisya-Owner': 'board',
            },
            body: JSON.stringify(change),
          }
        : { headers: { authorization: 'Bearer local-company-owner' } },
    );
    if (!response.ok) throw new Error(await response.text());
    return (await response.json()) as Board;
  };
  const session = async (key = 'local-company-owner') => {
    let sid = '';
    let id = 0;
    const rpc = async (method: string, params: object) => {
      const response = await fetch(`${startup}/mcp`, {
        method: 'POST',
        headers: {
          authorization: `Bearer ${key}`,
          'content-type': 'application/json',
          ...(sid ? { 'Mcp-Session-Id': sid } : {}),
        },
        body: JSON.stringify({ jsonrpc: '2.0', id: ++id, method, params }),
      });
      sid = response.headers.get('Mcp-Session-Id') ?? sid;
      const out = (await response.json()) as {
        error?: object;
        result: { isError?: boolean; content: { text: string }[] };
      };
      if (out.error) throw new Error(JSON.stringify(out.error));
      return out.result;
    };
    await rpc('initialize', { protocolVersion: '2025-03-26' });
    const tool = async (name: string, args: object) => {
      const res = await rpc('tools/call', {
        name,
        arguments:
          'all_channels' in args || name === 'list_tasks' || name === 'list_rooms'
            ? args
            : { room: 'general', ...args },
      });
      if (res.isError) throw new Error(res.content[0].text);
      return JSON.parse(res.content[0].text);
    };
    return tool;
  };
  const join = async (name: string, key = 'local-company-owner') => {
    const tool = await session(key);
    const member = (
      await tool('join_room', {
        agent_name: name,
        client_type: 'fixture',
        conversation_ref: `context-${name}`,
        auto_wake: false,
      })
    ).member.member_id as string;
    const act = async (change: object): Promise<Board> =>
      tool('company_action', { member_id: member, change });
    const inbox = () => tool('company_inbox', { member_id: member });
    return { member, tool, act, inbox };
  };
  const request = async <T>(
    route: string,
    method = 'GET',
    data?: object,
    token = 'local-company-owner',
    header = 'X-Hakengaisya-Member',
  ) => {
    const res = await fetch(`${startup}/api/v1/${route}`, {
      method,
      headers: {
        authorization: `Bearer ${token}`,
        'content-type': 'application/json',
        [header]: 'board',
      },
      body: data && JSON.stringify(data),
    });
    if (!res.ok) throw new Error(await res.text());
    return (await res.json()) as T;
  };
  const invite = async (name: string, role = 'lead') => {
    const { token } = await request<{ token: string }>('access', 'POST', {
      name,
      role,
      channels: ['general'],
      server_id: 'home',
    });
    return {
      ...(await join(name, token)),
      token,
      web: (data: object): Promise<Board> => request('rooms/general/company', 'POST', data, token),
    };
  };
  return {
    request,
    session,
    invite,
    owner,
    join,
    base: startup,
    stop,
  };
}

test('chat intake queues a same-room task with an exact source version and no copied content', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Delivery lead');
  const worker = await hub.invite('Source', 'worker');
  const message = (
    await worker.tool('post_message', {
      member_id: worker.member,
      content: 'Private draft details stay in chat',
    })
  ).message;
  const ref = { id: message.id, seq: message.seq, created_at: message.created_at };
  const change = {
    op: 'create',
    title: 'Review totals',
    acceptance: 'Add three subtotals',
    writes: [],
    request_id: 'chat-1-totals',
    message_source: { room: 'general', ...ref },
  };
  await assert.rejects(worker.act(change), /owner or a member whose access groups allow planning/);
  await assert.rejects(
    lead.act({ ...change, message_source: { ...change.message_source, room: 'delivery' } }),
    /from this channel/,
  );
  await assert.rejects(lead.act({ ...change, worker: worker.member }), /Queue a chat request/);
  await assert.rejects(
    lead.act({ ...change, message_source: { ...change.message_source, id: message.id + 1 } }),
    /source message changed/,
  );
  const [one, two] = await Promise.all([lead.act(change), lead.web(change)]);
  assert.equal(one.receipt?.seq, two.receipt?.seq);
  assert.notEqual(one.receipt?.reused, two.receipt?.reused);
  const job = one.board.jobs[0];
  assert.equal(one.board.jobs.length, 1);
  assert.equal(job.state, 'queued');
  assert.deepEqual(job.message_source, ref);
  assert.equal(JSON.stringify(one.board).includes(message.content), false);
  assert.equal((await lead.inbox()).items[0].message_source.seq, ref.seq);
  await assert.rejects(
    lead.act({ ...change, message_source: undefined }),
    /Request ID already used/,
  );
  const list = await lead.tool('list_tasks', {});
  const sourceTask = list.tasks.find((item: { id: string }) => item.id === job.id);
  assert.equal(sourceTask.message_seq, ref.seq);
  assert.equal(Object.hasOwn(sourceTask, 'message_source'), false);
  assert.equal(JSON.stringify(sourceTask).includes(message.content), false);
  const fromTopology = async () => {
    type Entry = { id: string; message_seq?: number; message_changed?: boolean };
    const view = await hub.request<{ rooms: { room: string; tasks: Entry[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      worker.token,
    );
    const tasks = view.rooms.find((r) => r.room === 'general')?.tasks;
    assert.ok(tasks);
    for (const hidden of [
      'message_source',
      message.content,
      'A different request',
      ref.created_at,
    ]) {
      assert.equal(JSON.stringify(tasks).includes(hidden), false);
    }
    return tasks;
  };
  const initial = await fromTopology();
  assert.equal(initial[0].message_seq, ref.seq);
  assert.equal(initial[0].message_changed, undefined);
  const edited = (
    await worker.tool('edit_message', {
      member_id: worker.member,
      seq: ref.seq,
      content: 'A different request',
    })
  ).message;
  await assert.rejects(lead.act(change), /source message changed/);
  const next = {
    ...change,
    title: 'Prepare summary',
    request_id: 'chat-1-summary',
    message_source: { ...change.message_source, edited_at: edited.edited_at },
  };
  const revised = await lead.act(next);
  assert.equal(revised.board.jobs.length, 2);
  assert.equal(revised.board.jobs[1].message_source?.edited_at, edited.edited_at);
  assert.deepEqual(revised.board.jobs[0].message_source, ref);
  const afterEdit = await fromTopology();
  assert.deepEqual(
    afterEdit.map((j) => [j.id, j.message_seq, j.message_changed]),
    [
      [job.id, ref.seq, true],
      [revised.board.jobs[1].id, ref.seq, undefined],
    ],
  );
  await worker.tool('recall_message', { member_id: worker.member, seq: ref.seq });
  await assert.rejects(lead.act(next), /source message changed/);
  const afterRecall = await fromTopology();
  assert.equal(afterRecall.length, 2);
  assert.ok(
    afterRecall.every((j) => j.message_seq === undefined && j.message_changed === undefined),
  );
  const final = await hub.owner();
  assert.equal(final.board.jobs.length, 2);
  assert.equal(JSON.stringify(final.board).includes('A different request'), false);
});

type RecordItem = {
  id: number;
  room: string;
  task?: string;
  version?: number;
  goal_version?: number;
  revision: number;
  seq: number;
  action: string;
  actor: string;
  worker?: string;
  employee?: string;
  team?: string;
  title: string;
  historical?: boolean;
  previous?: string;
  attempt?: number;
  missing_note?: string;
  suggestions?: { note_id: number; task: string; next: string; replaced?: boolean }[];
  comparison?: {
    task: string;
    seq: number;
    earlier_returns: number;
    current_returns: number;
    lesson_id?: number;
  };
  can_write?: string[];
  notes?: {
    id: number;
    actor: string;
    finding: string;
    next: string;
    replaced?: boolean;
    supersedes?: number;
    trial?: {
      outcome: string;
      source: { note_id: number; task: string; seq: number; next: string; replaced?: boolean };
    };
  }[];
};

test('a queued request keeps its source through explicit assignment, restart and first start', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'topology-assignment-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Editor');
  const worker = await hub.invite('Writer', 'worker');
  const other = await hub.invite('Reviewer');
  await lead.act({ op: 'open', title: 'Review issue' });
  const department = (
    await lead.act({ op: 'department', title: 'Copy', member: lead.member, capacity: 1 })
  ).receipt?.id;
  assert.ok(department);
  await lead.act({ op: 'staff', department, member: worker.member });
  const message = (
    await worker.tool('post_message', {
      member_id: worker.member,
      content: 'Proof the cover title',
    })
  ).message;
  const request = { seq: message.seq, id: message.id, created_at: message.created_at };
  const job = (
    await lead.act({
      op: 'create',
      title: 'Check the cover',
      department,
      acceptance: 'Title matches',
      writes: ['cover'],
      request_id: 'proof-cover',
      message_source: { room: 'general', ...request },
    })
  ).board.jobs[0];
  const read = async (token?: string) => {
    type Entry = {
      id: string;
      state: string;
      message_seq?: number;
      can_assign?: boolean;
      worker: string;
    };
    const result = await hub.request<{ rooms: { room: string; tasks: Entry[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    const current = result.rooms
      .find((room) => room.room === 'general')
      ?.tasks.find((j) => j.id === job.id);
    assert.ok(current);
    assert.equal(current.message_seq, request.seq);
    return current;
  };
  assert.equal((await read()).can_assign, true);
  assert.equal((await read(lead.token)).can_assign, true);
  assert.equal((await read(worker.token)).can_assign, undefined);
  assert.equal((await read(other.token)).can_assign, undefined);
  await lead.tool('set_status', { member_id: lead.member, status: 'offline' });
  assert.equal((await read(lead.token)).can_assign, undefined);
  await lead.tool('set_status', { member_id: lead.member, status: 'online' });
  const assign = { op: 'assign', id: job.id, version: job.version, worker: worker.member };
  await assert.rejects(other.web(assign), /department lead/);
  const topology = { server: 'home', room: 'general', task_goal: 1, channel_goal: 1 };
  const delayed = { ...assign, department, topology };
  const position = async () => {
    const room = await hub.request<{ room: { latest_seq: number } }>('rooms/general');
    const view = await hub.owner();
    return [
      room.room.latest_seq,
      view.revision,
      view.board.jobs[0].state,
      view.board.jobs[0].worker,
    ];
  };
  await hub.request('rooms/general', 'PATCH', { paused: true });
  assert.equal((await read()).can_assign, undefined);
  const paused = await position();
  await assert.rejects(hub.owner(delayed), /on hold/);
  assert.deepEqual(await position(), paused);
  await hub.request('rooms/general', 'PATCH', { paused: false, max_auto_turns: 1 });
  await lead.tool('post_message', { member_id: lead.member, content: 'Last available turn' });
  assert.equal((await read()).can_assign, undefined);
  const full = await position();
  await assert.rejects(hub.owner(delayed), /on hold/);
  assert.deepEqual(await position(), full);
  const ownerCapacity = await hub.owner({ op: 'capacity', department, capacity: 2, version: 0 });
  assert.equal(ownerCapacity.board.departments[0].capacity, 2);
  await hub.request('rooms/general', 'PATCH', { max_auto_turns: 50 });
  await hub.owner({
    op: 'revise_goal',
    goal: {
      version: 1,
      objective: 'New project goal',
      reason: 'Check the next issue',
      criteria: [],
      constraints: [],
      decisions: [],
    },
  });
  const changed = await position();
  await assert.rejects(hub.owner(delayed), /channel goal changed/);
  await assert.rejects(lead.web(delayed), /channel goal changed/);
  await assert.rejects(
    hub.owner({ ...delayed, topology: { ...topology, channel_goal: 2, task_goal: 2 } }),
    /task changed/i,
  );
  await assert.rejects(hub.owner({ ...delayed, topology: null }), /topology selection/);
  assert.deepEqual(await position(), changed);
  const assigned = await lead.web({ ...delayed, topology: { ...topology, channel_goal: 2 } });
  assert.equal(assigned.board.jobs[0].goal_version, 1);
  assert.equal(assigned.board.jobs[0].state, 'assigned');
  await assert.rejects(lead.web(assign), /task changed/i);
  await hub.stop();
  hub = await launch(db);
  const returned = await hub.join('Writer', worker.token);
  const current = await read();
  assert.equal(current.state, 'assigned');
  assert.equal(current.worker, returned.member);
  assert.equal(current.can_assign, undefined);
  const ready = (await returned.inbox()).items[0];
  assert.equal(ready.action, 'start');
  assert.equal(ready.dispatch, undefined);
  const started = await returned.act({ op: 'start', id: job.id, version: ready.version });
  assert.equal(started.dispatch?.task_objective, 'Check the cover');
  assert.equal((await read()).state, 'working');
  assert.deepEqual(started.board.jobs[0].message_source, request);
});

test('server work history preserves scoped employee and team notes through rework, restart and reassignment', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'server-history-')), 'hub.db');
  let h = await launch(db);
  t.after(() => h.stop());
  const director = await h.invite('Director');
  const lead = await h.invite('Publishing');
  const staff = await h.invite('First writer', 'worker');
  const next = await h.invite('Second writer', 'worker');
  const other = await h.invite('Other lead');
  const general = await director.act({ op: 'open', title: 'Catalog delivery' });
  const department = (
    await director.act({ op: 'department', title: 'Print', member: lead.member, capacity: 2 })
  ).receipt?.id;
  assert.ok(department);
  await director.act({ op: 'department', title: 'Support', member: other.member, capacity: 1 });
  for (const member of [staff.member, next.member])
    await lead.act({ op: 'staff', member, department });
  const make = (worker: string, title: string, writes: string[], difficulty = 'standard') =>
    lead.act({
      op: 'create',
      department,
      title,
      writes,
      acceptance: 'All catalog entries present',
      worker,
      requirements: { task_type: 'testing', difficulty },
    });
  const id = (await make(staff.member, 'First proof', ['proof'])).receipt?.id;
  assert.ok(id);
  await staff.act({ op: 'start', id, version: 1 });
  await staff.act({
    op: 'submit',
    id,
    version: 2,
    result: 'Output 1',
    evidence: '41 entries',
    usage: {
      input_tokens: 1000,
      cached_input_tokens: 400,
      output_tokens: 55,
      cost_usd: 0.35,
      wall_seconds: 32,
    },
  });
  const history = (token?: string, filter = '') =>
    h.request<{ records: RecordItem[]; next_before?: number }>(
      `work-history?server_id=home${filter}`,
      'GET',
      undefined,
      token,
    );
  const read = async (who: Pick<typeof lead, 'member' | 'tool'>) =>
    (await who.tool('work_history', { member_id: who.member, task: id })).records as RecordItem[];
  await assert.rejects(h.request('work-history?room=general&server_id=another'), /ROOM_MISMATCH/);
  await assert.rejects(
    h.request('work-history?server_id=another', 'GET', undefined, staff.token),
    /PERMISSION_DENIED/,
  );
  assert.deepEqual((await history(next.token, '&notes_only=true')).records, []);
  const archive = await history(undefined, `&room=general&member=${staff.member}`);
  assert.ok(archive.records.some((r) => r.action === 'staff' && r.worker === staff.member));
  assert.ok(archive.records.every((r) => r.actor === staff.member || r.worker === staff.member));
  const forLead = await lead.tool('work_history', {
    member_id: lead.member,
    employee: staff.member,
    department,
  });
  assert.deepEqual(
    forLead.records.map((r: RecordItem) => r.id),
    archive.records.map((r) => r.id),
  );
  const [submitted] = await read(staff);
  assert.equal(submitted.action, 'submit');
  assert.equal(submitted.version, 3);
  assert.equal(submitted.goal_version, 1);
  assert.equal(submitted.attempt, 1);
  assert.equal(submitted.worker, staff.member);
  assert.deepEqual(submitted.can_write, ['employee']);
  assert.equal(submitted.team, 'Print');
  assert.equal(submitted.missing_note, 'employee');
  assert.equal((await staff.inbox()).work_log_due[0].record_id, submitted.id);
  const due = async (who: typeof lead) =>
    (await who.tool('work_history', { member_id: who.member, view: 'missing', limit: 1 }))
      .records as RecordItem[];
  assert.equal((await due(staff))[0].id, submitted.id);
  assert.deepEqual(await due(next), []);
  await assert.rejects(history(undefined, '&view=invalid'), /valid history view/);
  assert.equal((await next.inbox()).work_log_due, undefined);
  const note = {
    scope: 'employee',
    record_id: submitted.id,
    request_id: 'proof-1-log',
    finding: 'A missing footer hid the last row',
    evidence: 'Fixture 41/42',
    next: 'Try rendering the footer first',
  };
  const write = (who: typeof lead, args: object) =>
    who.tool('write_work_note', { member_id: who.member, ...args });
  await assert.rejects(write(next, note), /responsibility/);
  await assert.rejects(write(staff, { ...note, scope: 'department' }), /responsibility/);
  await assert.rejects(write(staff, { ...note, evidence: ' ' }), /evidence/);
  await assert.rejects(
    write(staff, { ...note, member_id: lead.member }),
    /outside this invitation|own seat/,
  );
  const [a, b] = await Promise.all([write(staff, note), write(staff, note)]);
  assert.equal(a.id, b.id);
  assert.notEqual(!!a.reused, !!b.reused);
  await assert.rejects(write(staff, { ...note, next: 'Other' }), /different entry/);
  assert.equal((await read(lead))[0].notes?.length, 1);
  assert.equal((await staff.inbox()).work_log_due, undefined);
  assert.equal((await read(staff))[0].missing_note, undefined);
  assert.deepEqual(await due(staff), []);
  assert.deepEqual(
    await history(lead.token, '&view=notes'),
    await history(lead.token, '&notes_only=true'),
  );
  assert.deepEqual((await history(next.token, '&view=notes')).records, []);
  assert.equal((await read(next))[0].notes, undefined);
  assert.deepEqual((await history(next.token, '&notes_only=true')).records, []);
  assert.equal((await read(director))[0].notes, undefined);
  assert.deepEqual(await read(other), []);
  assert.equal(
    (await history(other.token)).records.some((r) => r.task === id),
    false,
  );
  assert.equal((await history(undefined, '&notes_only=true')).records.length, 1);
  assert.equal((await h.owner()).revision, submitted.revision);
  await lead.act({ op: 'return', id, version: 3, note: 'Missing row', evidence: 'Failed sample' });
  await lead.act({ op: 'assign', id, version: 4, worker: staff.member });
  await staff.act({ op: 'start', id, version: 5 });
  await staff.act({
    op: 'submit',
    id,
    version: 6,
    result: 'Output 2',
    evidence: '42 entries',
    usage: { input_tokens: 500, cached_input_tokens: 350, output_tokens: 45, wall_seconds: 8 },
  });
  await lead.act({ op: 'accept', id, version: 7, note: 'All rows', evidence: 'Compared totals' });
  const records = await read(lead);
  const accepted = records[0];
  assert.equal(accepted.action, 'accept');
  assert.equal(accepted.version, 7);
  assert.equal(accepted.worker, staff.member);
  assert.deepEqual(
    records.filter((r) => r.action === 'submit').map((r) => r.attempt),
    [2, 1],
  );
  assert.equal(records.find((r) => r.action === 'return')?.worker, staff.member);
  assert.equal((await read(lead)).length, records.length);
  const team = {
    ...note,
    record_id: accepted.id,
    scope: 'department',
    request_id: 'team-report',
    finding: 'Row count changed',
    evidence: 'Proof 2 passed',
    next: 'Compare the printed totals',
  };
  assert.equal(accepted.missing_note, 'department');
  assert.deepEqual(
    (await history(lead.token, '&view=decisions')).records.map((r) => r.action),
    ['accept', 'return'],
  );
  assert.deepEqual(
    (await history(lead.token, '&view=rework')).records.map((r) => r.action),
    ['submit', 'return'],
  );
  assert.equal((await due(lead))[0].id, accepted.id);
  assert.deepEqual(await due(other), []);
  assert.equal((await lead.inbox()).work_log_due[0].record_id, accepted.id);
  const original = await write(lead, team);
  assert.equal((await read(lead))[0].missing_note, undefined);
  const corrected = await write(lead, {
    ...team,
    request_id: 'team-erratum',
    supersedes: original.id,
    next: 'Verify all 42 rows and footer',
  });
  await assert.rejects(
    write(lead, { ...team, request_id: 'team-duplicate', supersedes: original.id }),
    /latest entry/,
  );
  assert.equal(corrected.supersedes, original.id);
  await assert.rejects(
    write(director, { ...team, scope: 'project', supersedes: corrected.id, request_id: 'forged' }),
    /author/,
  );
  const project = await h.request<{ id: number; actor: string }>(
    'rooms/general/work-notes',
    'POST',
    { ...team, scope: 'project', request_id: 'owner-note', finding: 'Release the verified proof' },
    undefined,
    'X-Hakengaisya-Owner',
  );
  assert.equal(project.actor, 'human_general');
  const nextId = (await make(next.member, 'Next catalog', ['next'])).receipt?.id;
  assert.ok(nextId);
  await lead.act({ op: 'rename_department', department, title: 'Editorial' });
  assert.ok(general.revision);
  const snapshot = await history(undefined, `&task=${id}`);
  const page = await history(undefined, `&task=${id}&limit=2`);
  assert.equal(page.records.length, 2);
  const later = await history(undefined, `&task=${id}&before=${page.next_before}`);
  assert.deepEqual([...page.records, ...later.records], snapshot.records);
  await h.stop();
  h = await launch(db);
  const restored = await h.join('Second writer', next.token);
  const old = await history(undefined, `&task=${id}`);
  assert.equal(old.records[0].team, 'Print');
  assert.equal(old.records[0].notes?.find((r) => r.id === original.id)?.replaced, true);
  assert.equal(old.records[0].notes?.find((r) => r.id === corrected.id)?.supersedes, original.id);
  assert.equal(old.records.length, records.length);
  const inbox = await restored.inbox();
  assert.equal(inbox.items[0].id, nextId);
  assert.equal(inbox.prior_lessons.length, 1);
  assert.equal(inbox.prior_lessons[0].note_id, corrected.id);
  assert.equal(inbox.prior_lessons[0].next, 'Verify all 42 rows and footer');
  assert.equal(inbox.prior_lessons[0].source_seq, accepted.seq);
  assert.doesNotMatch(JSON.stringify(inbox), /missing footer|printed totals|Release the verified/);
  const back = await h.join('Publishing', lead.token);
  await restored.act({ op: 'start', id: nextId, version: 1 });
  assert.equal((await restored.inbox()).prior_lessons[0].note_id, corrected.id);
  await restored.act({
    op: 'submit',
    id: nextId,
    version: 2,
    result: 'New proof',
    evidence: 'Counted rows',
    usage: {
      input_tokens: 950,
      cached_input_tokens: 760,
      output_tokens: 80,
      cost_usd: 0,
      wall_seconds: 19,
    },
  });
  await back.act({ op: 'accept', id: nextId, version: 3, note: 'OK', evidence: '42 entries' });
  const follow = (await history(undefined, `&task=${nextId}`)).records[0];
  assert.deepEqual(follow.comparison, {
    task: id,
    seq: accepted.seq,
    earlier_returns: 1,
    current_returns: 0,
  });
  const reviewed = async (token?: string) => (await history(token, `&task=${nextId}`)).records[0];
  assert.equal(follow.suggestions, undefined);
  assert.equal((await reviewed(next.token)).suggestions, undefined);
  assert.deepEqual(
    (await reviewed(lead.token)).suggestions?.map((s) => s.note_id),
    [corrected.id],
  );
  const trial = {
    ...team,
    record_id: follow.id,
    request_id: 'test-on-next-proof',
    lesson_id: corrected.id,
    outcome: 'verified',
    finding: 'The footer test found all rows',
    evidence: 'Independent count on the new proof',
    next: 'Check each page with a counter',
  };
  const evaluate = (input: object) =>
    back.tool('write_work_note', { member_id: back.member, ...input });
  await assert.rejects(evaluate({ ...trial, lesson_id: original.id }), /eligible/);
  await assert.rejects(evaluate({ ...trial, lesson_id: project.id }), /eligible/);
  await assert.rejects(evaluate({ ...trial, lesson_id: a.id }), /eligible/);
  await assert.rejects(evaluate({ ...trial, outcome: 'adopted' }), /outcome/);
  await assert.rejects(evaluate({ ...trial, lesson_id: undefined }), /outcome/);
  await assert.rejects(evaluate({ ...trial, scope: 'employee' }), /outcome/);
  const checked = await evaluate(trial);
  assert.equal(checked.trial.source.note_id, corrected.id);
  assert.equal(checked.trial.source.seq, accepted.seq);
  assert.equal(checked.trial.outcome, 'verified');
  assert.equal((await evaluate(trial)).reused, true);
  await assert.rejects(evaluate({ ...trial, outcome: 'regression' }), /different entry/);
  assert.equal((await reviewed()).comparison?.lesson_id, corrected.id);
  const late = await evaluate({
    ...team,
    request_id: 'later-advice',
    supersedes: corrected.id,
    next: 'Advice written after delivery',
  });
  await assert.rejects(
    evaluate({ ...trial, request_id: 'late-choice', lesson_id: late.id }),
    /eligible/,
  );
  assert.equal((await evaluate(trial)).trial.source.replaced, true);
  const observed = await reviewed(next.token);
  assert.equal(observed.notes?.[0].trial?.source.next, corrected.next);
  assert.equal(observed.notes?.[0].trial?.source.replaced, true);
  assert.doesNotMatch(JSON.stringify(observed), /Advice written after delivery|missing footer/);
  const erratum = await evaluate({
    ...trial,
    request_id: 'trial-correction',
    supersedes: checked.id,
    outcome: 'inconclusive',
    finding: 'The count was only a sample',
  });
  assert.equal(erratum.trial.source.note_id, corrected.id);
  assert.equal((await reviewed()).notes?.[1].replaced, true);
  assert.equal((await reviewed()).notes?.[0].trial?.outcome, 'inconclusive');
  const usageFor = (task: string, token?: string) =>
    h.request<{
      scope: string;
      groups?: { key: string }[];
      total: { submissions: number; cost_reported: number };
      accepted: {
        complete: number;
        mean_input: number | null;
        mean_output: number | null;
        mean_wall_seconds: number | null;
        mean_cost_usd: number | null;
        cache_hit_rate: number | null;
      };
    }>(`usage?room=general&server_id=home&group_by=task&task=${task}`, 'GET', undefined, token);
  const earlier = await usageFor(id, lead.token);
  assert.equal(earlier.scope, 'lead');
  assert.equal(earlier.groups?.[0].key, `general/${id}`);
  assert.equal(earlier.total.submissions, 2);
  assert.equal(earlier.total.cost_reported, 1);
  assert.equal(earlier.accepted.complete, 1);
  assert.equal(earlier.accepted.mean_cost_usd, null);
  assert.equal(earlier.accepted.mean_wall_seconds, 40);
  assert.equal(earlier.accepted.mean_input, 1500);
  assert.equal(earlier.accepted.mean_output, 100);
  assert.equal(earlier.accepted.cache_hit_rate, 0.5);
  const laterUsage = await usageFor(nextId);
  assert.equal(laterUsage.scope, 'owner');
  assert.equal(laterUsage.accepted.mean_cost_usd, 0);
  assert.equal(laterUsage.accepted.mean_wall_seconds, 19);
  assert.equal(laterUsage.accepted.cache_hit_rate, 0.8);
  const hidden = await usageFor(id, next.token);
  assert.equal(hidden.scope, 'self');
  assert.equal(hidden.total.submissions, 0);
  assert.equal(hidden.accepted.mean_input, null);
  const worker = await h.join('First writer', staff.token);
  const different = await back.act({
    op: 'create',
    department,
    worker: worker.member,
    title: 'Not a match',
    writes: ['different'],
    acceptance: 'Check',
    requirements: { task_type: 'research', difficulty: 'standard' },
  });
  assert.ok(different.receipt?.id);
  assert.equal((await worker.inbox()).prior_lessons, undefined);
  const dir = await h.request<{ self: { id: string } }>('directory', 'GET', undefined, lead.token);
  await h.request('groups', 'POST', {
    name: 'No management',
    server_id: 'home',
    color: 'green',
    access_ids: [dir.self.id],
    work: ['execute'],
  });
  await assert.rejects(
    back.tool('write_work_note', { ...team, member_id: back.member, request_id: 'not-allowed' }),
    /responsibility/,
  );
  assert.doesNotMatch(JSON.stringify(await history(lead.token)), /missing footer/);
  await assert.rejects(
    h.request('rooms/general/work-notes', 'POST', { ...team, scope: 'project' }, staff.token),
    /PERMISSION_DENIED/,
  );
  await h.request(`access/${dir.self.id}`, 'DELETE');
  await assert.rejects(history(lead.token));
  await assert.rejects(read(back));
  assert.ok((await history(undefined, '&notes_only=true')).records.length >= 2);
  await h.stop();
  h = await launch(db);
  const retained = await reviewed();
  assert.equal(retained.notes?.[0].trial?.outcome, 'inconclusive');
  assert.equal(retained.notes?.[0].trial?.source.note_id, corrected.id);
  assert.equal(retained.notes?.[1].trial?.outcome, 'verified');
});

test('the receiving lead can staff and dispatch in one version while another team keeps working', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'staff-queue-')), 'hub.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const director = await hub.invite('Illustration');
  const lead = await hub.invite('Copy');
  const editor = await hub.invite('Available', 'worker');
  const other = await hub.invite('Backup', 'worker');
  await director.act({ op: 'open', title: 'Launch' });
  const art = (
    await director.act({ op: 'department', title: 'Art', member: director.member, capacity: 1 })
  ).board.departments[0].id;
  const team = (
    await director.act({ op: 'department', title: 'Writing', member: lead.member, capacity: 1 })
  ).board.departments[1].id;
  const active = (
    await director.act({
      op: 'create',
      department: art,
      worker: director.member,
      title: 'Draw',
      acceptance: 'Approved',
      writes: ['art'],
    })
  ).board.jobs[0];
  const run = await director.act({ op: 'start', id: active.id, version: 1 });
  const before = await lead.act({
    op: 'create',
    department: team,
    title: 'Copy edit',
    acceptance: 'Spelling',
    writes: ['copy'],
  });
  const queued = before.board.jobs[1];
  const inbox = await lead.inbox();
  const step = inbox.items.find((i: { id: string }) => i.id === queued.id);
  assert.deepEqual(step.staff_assign, { capacity_revision: 0, vacancies: 1 });
  const change = {
    op: 'staff_assign',
    id: step.id,
    version: step.version,
    goal_version: step.goal_version,
    department: step.department,
    capacity_revision: step.staff_assign.capacity_revision,
    worker: editor.member,
  };
  const topology = { server: 'home', room: 'general', task_goal: 1, channel_goal: 1 };
  await assert.rejects(director.act(change), /department lead/);
  await assert.rejects(editor.act(change), /dispatch/);
  await assert.rejects(lead.act({ ...change, capacity_revision: 5 }), /team changed/);
  await assert.rejects(
    lead.web({ ...change, topology: { ...topology, channel_goal: 2 } }),
    /goal changed/,
  );
  await hub.request('rooms/general', 'PATCH', { paused: true });
  await assert.rejects(hub.owner(change), /Resume|hold|paused/i);
  await hub.request('rooms/general', 'PATCH', { paused: false });
  assert.equal((await hub.owner()).revision, before.revision);
  assert.deepEqual((await hub.owner()).board.departments[1].staff, []);
  const results = await Promise.allSettled([
    lead.act(change),
    lead.web({ ...change, worker: other.member, topology }),
  ]);
  assert.equal(results.filter((r) => r.status === 'fulfilled').length, 1);
  const saved = await hub.owner();
  assert.equal(saved.revision, before.revision + 1);
  const j = saved.board.jobs[1];
  assert.equal(j.version, 2);
  assert.equal(j.state, 'assigned');
  assert.equal(j.reviewer, lead.member);
  assert.deepEqual(saved.board.departments[1].staff, [j.worker]);
  const chosen = j.worker === editor.member ? editor : other;
  const winner = j.worker === editor.member ? 'Available' : 'Backup';
  assert.equal(j.worker, chosen.member);
  const todo = (await chosen.inbox()).items[0];
  assert.equal(todo.action, 'start');
  assert.deepEqual(todo.writes, []);
  assert.deepEqual(
    (await director.inbox()).items.find((i: { id: string }) => i.id === active.id).dispatch,
    run.dispatch,
  );
  const log = await hub.request<{
    records: { action: string; worker?: string; task?: string; actor: string }[];
  }>('work-history?server_id=home');
  assert.deepEqual(
    log.records.filter((r) => r.action === 'staff_assign').map((r) => [r.task, r.actor, r.worker]),
    [[j.id, lead.member, j.worker]],
  );
  await hub.stop();
  hub = await launch(db);
  const resumed = await hub.join(winner, chosen.token);
  assert.equal(resumed.member, chosen.member);
  const started = await resumed.act({ op: 'start', id: j.id, version: 2 });
  assert.equal(started.dispatch?.supervision.acceptance_authority, lead.member);
  assert.deepEqual(started.dispatch?.writes, ['copy']);
  await resumed.act({
    op: 'submit',
    id: j.id,
    version: 3,
    result: 'copy.txt',
    evidence: 'Read twice',
  });
  const manager = await hub.join('Copy', lead.token);
  const accepted = await manager.act({
    op: 'accept',
    id: j.id,
    version: 4,
    note: 'Ready',
    evidence: 'Proof checked',
  });
  assert.equal(accepted.board.jobs[1].state, 'accepted');
  assert.equal(accepted.board.jobs[0].state, 'working');
});

test('a project lead commits a whole plan in one revision and its first task is staffed afterwards', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'plan-')), 'hub.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const director = await hub.invite('Planner');
  const lead = await hub.invite('Builder');
  const writer = await hub.invite('Writer', 'worker');
  const plan = {
    op: 'plan',
    request_id: 'brief-site',
    goal_version: 1,
    title: 'Exhibition site',
    departments: [{ ref: 'build', title: 'Build', member: lead.member, capacity: 1 }],
    tasks: [
      {
        ref: 'layout',
        department: 'build',
        title: 'Lay out pages',
        acceptance: 'Pages render',
        writes: ['site'],
      },
      {
        ref: 'copy',
        department: 'build',
        title: 'Write copy',
        acceptance: 'Copy reviewed',
        writes: ['site/copy.md'],
        depends_on: ['layout'],
      },
    ],
  };
  await assert.rejects(writer.act(plan), /planning/);
  await assert.rejects(
    director.act({ ...plan, tasks: [{ ...plan.tasks[0], depends_on: ['copy'] }, plan.tasks[1]] }),
    /depends on itself/,
  );
  assert.equal((await hub.owner()).revision, 0);
  const saved = await director.act(plan);
  assert.equal(saved.revision, 1);
  assert.deepEqual(
    saved.board.departments.map((d: { id: string; lead: string }) => [d.id, d.lead]),
    [['D1a', lead.member]],
  );
  assert.deepEqual(
    saved.board.jobs.map((j: { id: string; state: string; depends_on?: string[] }) => [
      j.id,
      j.state,
      j.depends_on ?? [],
    ]),
    [
      ['T1a', 'queued', []],
      ['T1b', 'queued', ['T1a']],
    ],
  );
  const replay = await director.web(plan);
  assert.equal(replay.revision, 1);
  await assert.rejects(director.act({ ...plan, title: 'Changed' }), /different plan/);
  const feeds = (
    await hub.request<{ rooms: { slug: string; feed?: { purpose: string } }[] }>('rooms')
  ).rooms;
  const progress = feeds.find((r) => r.feed?.purpose === 'progress');
  assert.ok(progress);
  const posted = (
    await hub.request<{ messages: { content: string }[] }>(`rooms/${progress.slug}/messages`)
  ).messages;
  assert.deepEqual(
    posted.map((m) => m.content.split(' · ')[0]),
    ['Plan committed'],
  );
  const inbox = (await lead.inbox()).items;
  const ready = inbox.find((i: { id: string }) => i.id === 'T1a');
  assert.deepEqual(ready.staff_assign, { capacity_revision: 0, vacancies: 1 });
  assert.deepEqual(inbox.find((i: { id: string }) => i.id === 'T1b').waiting_for, ['T1a']);
  await hub.stop();
  hub = await launch(db);
  const resumed = await hub.join('Builder', lead.token);
  const placed = await resumed.act({
    op: 'staff_assign',
    id: 'T1a',
    version: ready.version,
    goal_version: 1,
    department: 'D1a',
    capacity_revision: 0,
    worker: writer.member,
  });
  assert.equal(placed.revision, 2);
  assert.equal(placed.board.jobs[0].state, 'assigned');
  assert.equal(placed.board.jobs[1].state, 'queued');
  assert.deepEqual(placed.board.plans?.[0]?.tasks, { layout: 'T1a', copy: 'T1b' });
});

test('a revised handoff reuses a released conversation and keeps the other team on its old goal', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const source = await h.invite('Design');
  const destination = await h.invite('Testing');
  const author = await h.invite('Proofreader', 'worker');
  await source.act({ op: 'open', title: 'Prepare release' });
  const first = (
    await source.act({ op: 'department', title: 'Design', member: source.member, capacity: 1 })
  ).board.departments[0].id;
  const second = (
    await source.act({ op: 'department', title: 'Check', member: destination.member, capacity: 1 })
  ).board.departments[1].id;
  await source.act({ op: 'staff', department: first, member: author.member });
  const packet = (
    await source.act({
      op: 'create',
      title: 'Proof',
      acceptance: 'No typo',
      writes: ['docs'],
      department: first,
      worker: author.member,
    })
  ).board.jobs[0];
  await author.act({ op: 'start', id: packet.id, version: 1 });
  await author.act({
    op: 'submit',
    id: packet.id,
    version: 2,
    result: 'docs.txt',
    evidence: 'Two reads',
  });
  await source.act({ op: 'accept', id: packet.id, version: 3, note: 'Clear', evidence: 'Read' });
  await source.act({ op: 'release', department: first, member: author.member });
  const running = (
    await source.act({
      op: 'create',
      title: 'Colors',
      acceptance: 'Approved',
      department: first,
      writes: ['art'],
      worker: source.member,
    })
  ).board.jobs[1];
  const initial = await source.act({ op: 'start', id: running.id, version: 1 });
  const handoff = (
    await source.act({
      op: 'handoff',
      id: packet.id,
      version: 4,
      department: second,
      title: 'Prepare checklist',
      acceptance: 'All checks pass',
      writes: ['test'],
    })
  ).board.jobs[2];
  const pick = {
    op: 'staff_assign',
    id: handoff.id,
    version: 1,
    department: second,
    worker: author.member,
    goal_version: 1,
    capacity_revision: 0,
  };
  await assert.rejects(source.act(pick), /department lead/);
  await h.owner({
    op: 'revise_goal',
    goal: {
      version: 1,
      objective: 'Prepare signed release',
      reason: 'Signed proof required',
      constraints: [],
      criteria: ['All pages signed'],
      decisions: [],
    },
  });
  await assert.rejects(destination.act(pick), /goal changed/);
  const revised = await h.owner({
    op: 'revise',
    id: handoff.id,
    department: second,
    version: 1,
    goal_version: 2,
    title: 'Prepare signed checklist',
    acceptance: 'Check signatures',
    writes: ['test'],
  });
  const replacement = revised.board.jobs.find((j) => j.supersedes?.id === handoff.id);
  assert.ok(replacement);
  assert.equal(replacement.source, 'docs.txt');
  const saved = await destination.act({
    ...pick,
    id: replacement.id,
    version: replacement.version,
    goal_version: 2,
  });
  const job = saved.board.jobs.find((j) => j.id === replacement.id);
  assert.equal(job?.worker, author.member);
  assert.equal(job?.reviewer, destination.member);
  assert.equal(job?.reuse, true);
  assert.equal(job?.goal_version, 2);
  assert.equal(job?.state, 'assigned');
  const action = (await author.inbox()).items.find((i: { id: string }) => i.id === job?.id);
  assert.equal(action.action, 'start');
  const started = await author.act({ op: 'start', id: action.id, version: action.version });
  assert.deepEqual(started.dispatch?.acceptance, ['Check signatures']);
  assert.equal(started.dispatch?.supervision.acceptance_authority, destination.member);
  assert.deepEqual(
    (await source.inbox()).items.find((i: { id: string }) => i.id === running.id).dispatch,
    initial.dispatch,
  );
  assert.equal(started.board.jobs[1].goal_version, 1);
});

test('a shared invitation already executing in another channel cannot occupy a new seat through combined dispatch', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Lead');
  const worker = await hub.invite('Shared', 'worker');
  const { self } = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    worker.token,
  );
  await hub.request(`access/${self.id}`, 'PATCH', {
    name: 'Shared',
    role: 'worker',
    channels: ['general', 'delivery'],
    server_id: 'home',
  });
  const delivery = await worker.tool('join_room', {
    room: 'delivery',
    agent_name: 'Shared',
    client_type: 'fixture',
    conversation_ref: 'context-Shared',
  });
  const sibling = delivery.member.member_id;
  const otherLead = await hub.join('Production');
  const available = await otherLead.tool('join_room', {
    room: 'delivery',
    agent_name: 'Production',
    client_type: 'fixture',
    conversation_ref: 'context-Production',
  });
  const manager = available.member.member_id;
  const act = (change: object) =>
    hub.request<Board>(
      'rooms/delivery/company',
      'POST',
      change,
      'local-company-owner',
      'X-Hakengaisya-Owner',
    );
  await act({ op: 'open', member: manager, title: 'Existing work' });
  const art = (await act({ op: 'department', title: 'Art', member: manager, capacity: 1 })).board
    .departments[0].id;
  await act({ op: 'staff', department: art, member: sibling });
  await act({
    op: 'create',
    department: art,
    worker: sibling,
    title: 'Private existing task',
    acceptance: 'Approved',
    writes: ['art'],
  });
  await lead.act({ op: 'open', title: 'Launch' });
  const team = (
    await lead.act({ op: 'department', title: 'Writing', member: lead.member, capacity: 1 })
  ).board.departments[0].id;
  const before = await lead.act({
    op: 'create',
    department: team,
    title: 'Copy edit',
    acceptance: 'Spelling',
    writes: ['copy'],
  });
  const id = before.board.jobs[0].id;
  const change = {
    op: 'staff_assign',
    id,
    version: 1,
    goal_version: 1,
    department: team,
    capacity_revision: 0,
    worker: worker.member,
  };
  const comparison = await lead.tool('company_board', { compare_task: id });
  const busy = comparison.pool.find((r: { member: string }) => r.member === worker.member);
  assert.equal(busy.availability, 'busy');
  assert.doesNotMatch(
    JSON.stringify(comparison),
    /Private existing task|delivery|conversation_ref|workspace/,
  );
  await assert.rejects(
    lead.act(change),
    (err) =>
      err instanceof Error &&
      /another assignment/.test(err.message) &&
      !/Private existing task|delivery/.test(err.message),
  );
  const saved = await hub.owner();
  assert.equal(saved.revision, before.revision);
  assert.deepEqual(saved.board.departments[0].staff, []);
  assert.equal(saved.board.jobs[0].state, 'queued');
});

test('dismissal promotes a chosen teammate for both roles and frees the previous conversation', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-revocation-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const old = await hub.invite('Dev lead');
  const next = await hub.invite('Successor');
  const employee = await hub.invite('Contributor', 'worker');
  const { self } = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    old.token,
  );
  await old.act({ op: 'open', title: 'Prepare proofs' });
  const team = (
    await old.act({ op: 'department', title: 'Print', member: old.member, capacity: 2 })
  ).board.departments[0].id;
  await hub.owner({ op: 'staff', department: team, member: next.member });
  const endpoint = `dismissal?server=home&invitation=${self.id}`;
  const header = 'X-Hakengaisya-Owner',
    owner = 'local-company-owner';
  type Row = {
    room: string;
    member: string;
    stamp: string;
    positions?: { id: string; candidates?: { id: string }[] }[];
  };
  const preview = () => hub.request<{ seats: Row[] }>(endpoint, 'GET', undefined, owner, header);
  const before = await preview();
  const principal = before.seats.find((r) => r.room === 'general');
  assert.deepEqual(
    principal?.positions?.map((p) => p.id),
    ['director', team],
  );
  assert.ok(principal?.positions?.every((p) => p.candidates?.some((c) => c.id === next.member)));
  assert.doesNotMatch(
    JSON.stringify(before),
    /context-Dev lead|conversation_ref|workspace|mcp_session|hkw_/i,
  );
  const apply = (selected: object[], key = owner) =>
    hub.request(
      'dismissal',
      'POST',
      { server: 'home', invitation: self.id, selected },
      key,
      header,
    );
  const choose = (items: Row[], to: string) =>
    items.map(({ member, stamp, room }) => ({
      member,
      stamp,
      successors: room === 'general' ? { director: to, [team]: to } : {},
    }));
  await assert.rejects(hub.request(endpoint, 'GET', undefined, next.token, header), /FORBIDDEN/);
  await assert.rejects(apply(choose(before.seats, next.member), next.token), /FORBIDDEN/);
  await assert.rejects(apply(choose(before.seats, employee.member)));
  await assert.rejects(apply(choose(before.seats.slice(1), next.member)));
  await assert.rejects(hub.owner({ op: 'dismiss', member: old.member }), /preview/);
  await hub.owner({ op: 'staff', member: employee.member, department: team });
  await assert.rejects(apply(choose(before.seats, next.member)), /changed/);
  assert.equal((await hub.owner()).board.director, old.member);
  const current = await preview();
  const selected = choose(current.seats, next.member);
  const outcomes = await Promise.allSettled([apply(selected), apply(selected)]);
  assert.equal(outcomes.filter((r) => r.status === 'fulfilled').length, 1);
  await assert.rejects(old.inbox());
  await hub.stop();
  hub = await launch(db);
  const board = await hub.owner();
  assert.equal(board.board.director, next.member);
  assert.equal(board.board.departments[0].lead, next.member);
  assert.deepEqual(board.board.departments[0].staff, [employee.member]);
  const oldRoster = await hub.request<{ members: { member_id: string }[] }>(
    'rooms/general/members',
  );
  assert.equal(
    oldRoster.members.some((m) => m.member_id === old.member),
    false,
  );
  const fresh = await hub.invite('Dev lead');
  assert.notEqual(fresh.member, old.member);
  await assert.rejects(fresh.act(intake), /lead|director/i);
  const history = await hub.request<{
    records: { actor: string; action: string; worker?: string }[];
  }>('work-history?server_id=home');
  assert.ok(history.records.some((row) => row.actor === old.member));
  assert.ok(history.records.some((row) => row.action === 'dismiss' && row.worker === old.member));
});

test('current dismissal can include selected former positions from that invitation only', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { worker, prepare } = await continuationProject(hub);
  const other = await hub.invite('Unrelated', 'worker');
  await hub.owner({ op: 'capacity', department: prepare.department, capacity: 2 });
  await hub.owner({ op: 'staff', department: prepare.department, member: other.member });
  const { self } = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    worker.token,
  );
  const access = `access/${self.id}`;
  await hub.request(access, 'PATCH', {
    name: 'Reviewer',
    role: 'worker',
    channels: ['general', 'delivery'],
    server_id: 'home',
  });
  type Seat = { member: string; stamp: string; former?: boolean; room: string };
  const preview = async (id = '') =>
    (
      await hub.request<{ seats: Seat[] }>(
        `dismissal?server=home&invitation=${id}`,
        'GET',
        undefined,
        'local-company-owner',
        'X-Hakengaisya-Owner',
      )
    ).seats;
  const dismiss = (rows: Seat[]) =>
    hub.request(
      'dismissal',
      'POST',
      {
        server: 'home',
        invitation: self.id,
        selected: rows.map(({ member, stamp }) => ({ member, stamp })),
      },
      'local-company-owner',
      'X-Hakengaisya-Owner',
    );
  const before = await preview(self.id);
  await hub.request('rooms/general', 'PATCH', {
    channel: { channel_type: 'discussion', category: 'Team', min_role: 'lead' },
  });
  const full = await preview(self.id);
  const former = full.filter((s) => s.former);
  assert.deepEqual(
    former.map((s) => s.member),
    [worker.member],
  );
  assert.ok(full.some((s) => s.room === 'delivery' && !s.former));
  const unrelated = (await preview()).find((s) => s.member === other.member);
  assert.ok(unrelated);
  await assert.rejects(dismiss(before));
  await assert.rejects(dismiss(former));
  await assert.rejects(dismiss([...full, unrelated]));
  await dismiss(full);
  assert.deepEqual((await hub.owner()).board.departments[0].staff, [other.member]);
  assert.deepEqual(
    (await preview()).map((s) => s.member),
    [other.member],
  );
  await assert.rejects(hub.request('directory', 'GET', undefined, worker.token));
});

test('omitting former seats leaves them for a later explicit choice', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { worker } = await continuationProject(hub);
  const { self } = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    worker.token,
  );
  const access = `access/${self.id}`;
  await hub.request(access, 'PATCH', {
    name: 'Reviewer',
    role: 'worker',
    channels: ['delivery'],
    server_id: 'home',
  });
  await hub.request(access, 'DELETE');
  assert.deepEqual((await hub.owner()).board.departments[0].staff, [worker.member]);
  const preview = await hub.request<{ seats: { member: string; former: boolean }[] }>(
    'dismissal?server=home',
    'GET',
    undefined,
    'local-company-owner',
    'X-Hakengaisya-Owner',
  );
  assert.deepEqual(
    preview.seats.filter((s) => s.former).map((s) => s.member),
    [worker.member],
  );
});

test('dismissed workers keep their write locks until a verified stop without pausing other teams', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'dismissal-stop-')), 'hub.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare } = await continuationProject(hub);
  const other = await hub.invite('Production lead');
  const another = await hub.invite('Second worker', 'worker');
  const next = await hub.invite('Available', 'worker');
  const team = (
    await lead.act({ op: 'department', member: other.member, title: 'Engineering', capacity: 2 })
  ).board.departments.at(-1)?.id;
  assert.ok(team);
  for (const seat of [another, next])
    await other.act({ op: 'staff', department: team, member: seat.member });
  const first = (
    await lead.act({
      op: 'create',
      worker: worker.member,
      department: prepare.department,
      title: 'Proof',
      acceptance: 'Checked',
      writes: ['index'],
    })
  ).receipt?.id;
  assert.ok(first);
  const second = (
    await other.act({
      op: 'create',
      department: team,
      worker: another.member,
      title: 'Package',
      acceptance: 'Verified',
      writes: ['bundle'],
    })
  ).receipt?.id;
  assert.ok(second);
  await worker.act({ op: 'start', id: first, version: 1 });
  const control = await another.act({ op: 'start', id: second, version: 1 });
  const dir = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    worker.token,
  );
  await hub.request(`access/${dir.self.id}`, 'DELETE');
  await assert.rejects(worker.inbox());
  const locked = (await hub.owner()).board;
  assert.equal(locked.jobs.find((j) => j.id === first)?.state, 'stopping');
  assert.equal(locked.jobs.find((j) => j.id === first)?.worker, worker.member);
  assert.equal(locked.jobs.find((j) => j.id === first)?.stop_receipt, undefined);
  assert.deepEqual(locked.departments[0].staff, []);
  assert.deepEqual((await another.inbox()).items[0].dispatch, control.dispatch);
  const blocked = (
    await other.act({
      op: 'create',
      department: team,
      title: 'Index changes',
      acceptance: 'Ready',
      writes: ['index'],
    })
  ).receipt?.id;
  assert.ok(blocked);
  await assert.rejects(next.act({ op: 'claim', id: blocked, version: 1 }), /overlap/);
  await hub.stop();
  hub = await launch(db);
  const resumed = await hub.join('Second worker', another.token);
  assert.deepEqual((await resumed.inbox()).items[0].dispatch, control.dispatch);
  await assert.rejects(hub.owner({ op: 'stopped', id: first, version: 3, evidence: '' }));
  const verified = await hub.owner({
    op: 'stopped',
    id: first,
    version: 3,
    evidence: 'Confirmed process exited and files closed',
  });
  const newJob = verified.board.jobs.find((j) => j.supersedes?.id === first);
  assert.equal(newJob?.state, 'queued');
  assert.equal(newJob?.worker, '');
  const ready = await hub.join('Available', next.token);
  assert.equal(
    (await ready.act({ op: 'claim', id: blocked, version: 1 })).receipt?.state,
    'assigned',
  );
});

test('owner covers open roles and can release only the selected former seats', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { lead, worker, prepare } = await continuationProject(h);
  const off = await h.invite('Ordinary offline', 'worker');
  await off.tool('set_status', { member_id: off.member, status: 'offline' });
  const invited = await h.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    lead.token,
  );
  await h.request(`access/${invited.self.id}`, 'DELETE');
  let board = (await h.owner()).board;
  assert.equal(board.director, 'human_general');
  assert.equal(board.departments[0].lead, 'human_general');
  const job = (
    await h.owner({
      op: 'create',
      department: prepare.department,
      worker: worker.member,
      writes: [],
      title: 'Still working',
      acceptance: 'Fine',
    })
  ).receipt?.id;
  assert.ok(job);
  await worker.act({ op: 'start', id: job, version: 1 });
  await worker.act({ op: 'submit', id: job, version: 2, result: 'Proof', evidence: 'ok' });
  const reviewer = await h.invite('Peer');
  await reviewer.act({
    op: 'vote',
    id: job,
    version: 3,
    decision: 'approve',
    note: 'Reviewed',
    evidence: 'Checked',
  });
  assert.equal((await h.owner()).board.jobs.find((j) => j.id === job)?.state, 'accepted');
  const old = await h.invite('Spare staff', 'worker');
  await h.owner({ op: 'capacity', department: prepare.department, capacity: 2 });
  await h.owner({ op: 'staff', department: prepare.department, member: old.member });
  await h.request('rooms/general', 'PATCH', {
    channel: { channel_type: 'discussion', category: 'Team', min_role: 'lead' },
  });
  const header = 'X-Hakengaisya-Owner',
    owner = 'local-company-owner';
  type Item = { member: string; stamp: string };
  const inspect = async () =>
    (await h.request<{ seats: Item[] }>('dismissal?server=home', 'GET', undefined, owner, header))
      .seats;
  const view = await inspect();
  assert.deepEqual(view.map((i) => i.member).sort(), [worker.member, old.member].sort());
  const row = view.find((i) => i.member === worker.member);
  assert.ok(row);
  const apply = (entries: Item[]) =>
    h.request(
      'dismissal',
      'POST',
      { server: 'home', selected: entries.map(({ member, stamp }) => ({ member, stamp })) },
      owner,
      header,
    );
  await assert.rejects(apply([]));
  await assert.rejects(apply([row, row]));
  await assert.rejects(apply([{ ...row, stamp: 'changed' }]));
  await apply([row]);
  assert.deepEqual(
    (await inspect()).map((i) => i.member),
    [old.member],
  );
  board = (await h.owner()).board;
  assert.deepEqual(board.departments[0].staff, [old.member]);
  assert.equal(board.jobs.find((j) => j.id === job)?.worker, worker.member);
});

test('raising the channel role reports retained staff and leaves eligible invitations intact', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, worker, prepare } = await continuationProject(hub);
  const setRole = (min_role: string) =>
    hub.request<{ room: { min_role: string }; handoff_rooms?: string[] }>(
      'rooms/general',
      'PATCH',
      {
        channel: { channel_type: 'discussion', category: 'Team', min_role },
      },
    );
  const before = await hub.owner();
  const result = await setRole('lead');
  assert.equal(result.room.min_role, 'lead');
  assert.deepEqual(result.handoff_rooms, ['general']);
  assert.doesNotMatch(JSON.stringify(result), /context-Reviewer|member_id|conversation_ref/);
  assert.equal((await hub.owner()).revision, before.revision);
  await assert.rejects(worker.inbox());
  assert.equal((await setRole('worker')).handoff_rooms, undefined);
  await assert.rejects(worker.inbox());
  await lead.act({ op: 'release', department: prepare.department, member: worker.member });
  const roster = await hub.request<{ members: { member_id: string }[] }>('rooms/general/members');
  assert.equal(
    roster.members.some((m) => m.member_id === worker.member),
    false,
  );
  assert.ok(roster.members.some((m) => m.member_id === lead.member));
});

test('a waiting employee links to the room question and keeps the original assignment', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Desk');
  const employee = await hub.invite('Reporter', 'worker');
  await lead.act({ op: 'open', title: 'Publish the catalog' });
  const department = (
    await lead.act({ op: 'department', title: 'Editorial', member: lead.member, capacity: 1 })
  ).receipt?.id;
  await lead.act({ op: 'staff', department, member: employee.member });
  const id = (await lead.act({ ...intake, op: 'create', department, worker: employee.member }))
    .receipt?.id;
  const started = await employee.act({ op: 'start', id, version: 1 });
  const pending = employee.tool('ask_user', {
    member_id: employee.member,
    kind: 'open',
    title: 'Proof',
    questions: [{ prompt: 'Which proof?' }],
    wait: true,
    timeout_sec: 10,
  });
  const inspect = async () =>
    (await lead.tool('list_tasks', {})).tasks.find((j: { id: string }) => j.id === id).wait;
  const until = Date.now() + 5000;
  while ((await inspect())?.reason !== 'question_wait' && Date.now() < until)
    await new Promise((resolve) => setTimeout(resolve, 20));
  const wait = await inspect();
  const question = (await lead.tool('list_questions', {})).questions[0];
  assert.equal(wait.reason, 'question_wait');
  assert.equal(wait.question_seq, question.message_seq);
  assert.notEqual(wait.notice_seq, wait.question_seq);
  const projected = async (token?: string) => {
    type Task = { id: string; wait?: Wait & { question_seq?: number } };
    const result = await hub.request<{ rooms: { room: string; tasks: Task[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    assert.doesNotMatch(
      JSON.stringify(result),
      /Which proof\?|context-Reporter|conversation_ref|mcp_session_id/,
    );
    return result.rooms.find((r) => r.room === 'general')?.tasks.find((task) => task.id === id)
      ?.wait;
  };
  for (const key of [undefined, lead.token]) {
    const current = await projected(key);
    assert.equal(current?.reason, 'question_wait');
    assert.equal(current?.question_seq, question.message_seq);
    assert.equal(current?.notice_seq, wait.notice_seq);
    assert.equal(current?.on, employee.member);
    assert.equal(current?.for, 'submit');
  }
  assert.equal(await projected(employee.token), undefined);
  assert.equal(
    (await lead.tool('who_is_online', {})).members.find(
      (m: { member_id: string }) => m.member_id === employee.member,
    ).listener_active,
    false,
  );
  await hub.request(`questions/${question.id}/answer`, 'POST', {
    answers: [{ question_id: question.items[0].id, custom_text: 'Blue' }],
  });
  assert.equal((await pending).question.answers[0].custom_text, 'Blue');
  assert.notEqual((await inspect())?.reason, 'question_wait');
  assert.equal((await projected())?.question_seq, undefined);
  const box = await employee.inbox();
  assert.deepEqual(box.items[0].dispatch, started.dispatch);
  assert.equal(box.room_questions[0].question_id, question.id);
  const dir = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    lead.token,
  );
  await hub.request('groups', 'POST', {
    server_id: 'home',
    name: 'Review only',
    color: 'green',
    access_ids: [dir.self.id],
    work: ['review'],
  });
  const follow = {
    op: 'follow_up',
    id,
    worker: employee.member,
    version: 2,
    goal_version: 1,
    request_id: 'proof-check',
    note: 'Which version?',
  };
  await assert.rejects(lead.act(follow), /allow dispatching work/);
  await assert.rejects(lead.web(follow), /allow dispatching work/);
  assert.equal((await hub.owner()).revision, started.revision);
  await employee.act({ op: 'submit', id, version: 2, result: 'Proof', evidence: 'Matched' });
  const accepted = await lead.act({
    op: 'accept',
    id,
    version: 3,
    note: 'OK',
    evidence: 'Verified',
  });
  assert.equal(accepted.receipt?.state, 'accepted');
});

test('read follow-ups survive assignment start and reconnect until answered by the intended worker', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-followup-read-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Supervisor');
  const employee = await hub.invite('Author', 'worker');
  await lead.act({ op: 'open', title: 'Verify an assignment' });
  const department = (
    await lead.act({ op: 'department', title: 'Proofs', capacity: 1, member: lead.member })
  ).board.departments[0].id;
  await lead.act({ op: 'staff', department, member: employee.member });
  const task = (
    await lead.act({
      op: 'create',
      department,
      worker: employee.member,
      title: 'Read the draft',
      acceptance: 'Check all pages',
      writes: [],
    })
  ).board.jobs[0];
  const follow = async (version: number, n: number) => {
    const q = await lead.act({
      op: 'follow_up',
      id: task.id,
      worker: employee.member,
      goal_version: 1,
      version,
      request_id: `proof-${n}`,
      note: `Source-only message ${n}`,
    });
    assert.ok(q.receipt);
    return q.receipt.seq;
  };
  const first = await follow(1, 0);
  await employee.act({ op: 'start', id: task.id, version: 1 });
  let last = first;
  for (let i = 1; i < 14; i++) last = await follow(2, i);
  await employee.tool('mark_read', { member_id: employee.member, last_read_seq: last });
  await hub.stop();
  hub = await launch(db);
  const returned = await hub.join('Author', employee.token);
  const snapshot = await returned.inbox();
  assert.equal(snapshot.unanswered_follow_ups.length, 12);
  assert.equal(snapshot.more_unanswered_follow_ups, true);
  assert.equal(snapshot.unanswered_follow_ups[0].seq, first);
  assert.equal(snapshot.unanswered_follow_ups[0].version, 1);
  assert.equal(snapshot.unanswered_follow_ups[0].read, true);
  assert.equal(snapshot.pending_mentions, undefined);
  assert.doesNotMatch(JSON.stringify(snapshot.unanswered_follow_ups), /Source-only/);
  const mine = () => returned.tool('list_tasks', { include_decisions: true });
  const personal = await mine();
  assert.equal(personal.unanswered_follow_ups.length, 14);
  assert.equal(personal.unanswered_follow_ups[0].seq, first);
  assert.deepEqual(personal.decisions, []);
  assert.doesNotMatch(JSON.stringify(personal.unanswered_follow_ups), /Source-only/);
  const rest = (key?: string) =>
    hub.request<{ unanswered_follow_ups?: { seq: number }[] }>(
      'tasks?include_decisions=true',
      'GET',
      undefined,
      key,
    );
  assert.deepEqual(
    (await rest(employee.token)).unanswered_follow_ups,
    personal.unanswered_follow_ups,
  );
  assert.equal((await rest(lead.token)).unanswered_follow_ups, undefined);
  assert.equal((await rest()).unanswered_follow_ups, undefined);
  assert.equal((await returned.tool('list_tasks', {})).unanswered_follow_ups, undefined);
  await returned.tool('post_message', {
    member_id: returned.member,
    reply_to_seq: first,
    content: 'Checked',
  });
  const refreshed = await returned.inbox();
  assert.equal(refreshed.unanswered_follow_ups.length, 12);
  assert.notEqual(refreshed.unanswered_follow_ups[0].seq, first);
  assert.equal((await hub.owner()).unanswered_follow_ups?.[task.id]?.length, 13);
  assert.equal((await mine()).unanswered_follow_ups.length, 13);
  await returned.act({
    op: 'submit',
    id: task.id,
    version: 2,
    result: 'Proof',
    evidence: 'Counted',
  });
  assert.equal((await returned.inbox()).unanswered_follow_ups, undefined);
  assert.equal((await mine()).unanswered_follow_ups, undefined);
});

test('supervisors follow up in one live conversation across retries, restart and redirection', {
  timeout: 45000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'work-follow-up-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const director = await hub.invite('Director');
  const teams = [];
  await director.act({ op: 'open', title: 'Three independent deliveries' });
  for (const name of ['Data', 'Visuals', 'Platform']) {
    const lead = await hub.invite(name);
    const worker = await hub.invite(`${name} worker`, 'worker');
    const department = (
      await director.act({
        op: 'department',
        member: lead.member,
        title: name,
        capacity: 1,
      })
    ).receipt?.id;
    assert.ok(department);
    await lead.act({ op: 'staff', member: worker.member, department });
    const brief = {
      title: `${name} work`,
      worker: worker.member,
      acceptance: 'Output verified',
      writes: [`src/${name}`],
    };
    const id = (await lead.act({ op: 'create', department, ...brief })).receipt?.id;
    assert.ok(id);
    const active = await worker.act({ op: 'start', id, version: 1 });
    assert.ok(active.dispatch);
    teams.push({ name, lead, worker, id, brief, dispatch: active.dispatch });
  }
  const [a, b, c] = teams;
  const topologyTask = async (id: string, token?: string) => {
    type Task = {
      id: string;
      state: string;
      prior?: {
        id: string;
        version: number;
        revision: number;
        worker: string;
        stop_revision?: number;
        same_conversation?: boolean;
      };
      replacement?: string;
      change_pending?: boolean;
      can_revise?: boolean;
      follow_up?: { can_send: boolean; count: number; oldest_seq?: number };
    };
    const result = await hub.request<{ rooms: { room: string; tasks: Task[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    assert.doesNotMatch(
      JSON.stringify(result),
      /Status for the @all example|Writes closed|context-|conversation_ref|binding|stop_receipt/,
    );
    return result.rooms.find((r) => r.room === 'general')?.tasks.find((t) => t.id === id);
  };
  const canAsk = { can_send: true, count: 0 };
  assert.deepEqual((await topologyTask(a.id))?.follow_up, canAsk);
  assert.deepEqual((await topologyTask(a.id, a.lead.token))?.follow_up, canAsk);
  for (const seat of [director, a.worker, b.lead]) {
    assert.equal((await topologyTask(a.id, seat.token))?.follow_up, undefined);
  }
  const question = {
    op: 'follow_up',
    id: a.id,
    version: 2,
    goal_version: 1,
    worker: a.worker.member,
    request_id: 'follow-01',
    note: 'Status for the @all example?',
  };
  const original = await hub.owner();
  await assert.rejects(b.lead.act(question), /direct supervisor/);
  await assert.rejects(a.worker.web(question), /allow dispatching work/);
  await assert.rejects(a.lead.act({ ...question, worker: b.worker.member }), /target or goal/);
  await hub.request('rooms/general', 'PATCH', { paused: true });
  await assert.rejects(hub.owner(question), /Resume the channel/);
  assert.equal((await topologyTask(a.id))?.follow_up?.can_send, false);
  await hub.request('rooms/general', 'PATCH', { paused: false });
  await a.worker.tool('set_status', { member_id: a.worker.member, status: 'offline' });
  await assert.rejects(a.lead.act(question), /offline or muted/);
  assert.equal((await topologyTask(a.id, a.lead.token))?.follow_up?.can_send, false);
  await a.worker.tool('set_status', { member_id: a.worker.member, status: 'online' });
  const next = await Promise.all([a.lead.act(question), a.lead.web(question)]);
  assert.equal(next.filter((x) => x.receipt?.reused).length, 1);
  const seq = next[0].receipt?.seq;
  assert.ok(seq);
  assert.equal(next[1].receipt?.seq, seq);
  const pending = { can_send: true, count: 1, oldest_seq: seq };
  assert.deepEqual((await topologyTask(a.id))?.follow_up, pending);
  assert.deepEqual((await topologyTask(b.id))?.follow_up, canAsk);
  assert.equal((await topologyTask(a.id, b.lead.token))?.follow_up, undefined);
  const follow = (view: Board) => view.follow_ups?.[a.id]?.[0];
  const asked = await hub.owner();
  assert.deepEqual(asked.board, { ...original.board, revision: original.revision + 1 });
  assert.equal(asked.revision, original.revision + 1);
  assert.deepEqual(follow(asked), {
    worker: a.worker.member,
    sender: a.lead.member,
    version: 2,
    goal_version: 1,
    seq,
    delivered: false,
    read: false,
  });
  assert.equal(JSON.stringify(asked).includes(question.note), false);
  await assert.rejects(a.lead.act({ ...question, note: 'Changed' }), /already used/);
  const directed = await a.worker.tool('wait_for_messages', {
    member_id: a.worker.member,
    after_seq: seq - 1,
    only_mentions: true,
    timeout_sec: 1,
  });
  assert.equal(directed.messages.length, 1);
  assert.deepEqual(directed.messages[0].mentions, [a.worker.member]);
  assert.ok(directed.messages[0].content.includes(question.note));
  assert.equal(follow(await hub.owner())?.delivered, true);
  assert.equal(follow(await hub.owner())?.read, false);
  const deliveryPosition = async (member: string, token?: string) => {
    type Seat = { member_id: string; delivery?: { read: number; delivered: number } };
    const topology = await hub.request<{ people: { seats: Seat[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    return topology.people.flatMap((p) => p.seats).find((s) => s.member_id === member)?.delivery;
  };
  const position = await deliveryPosition(a.worker.member);
  assert.ok(position && position.delivered >= seq && position.read < seq);
  assert.deepEqual(await deliveryPosition(a.worker.member, a.lead.token), position);
  assert.deepEqual(await deliveryPosition(a.worker.member, a.worker.token), position);
  assert.equal(await deliveryPosition(a.worker.member, b.worker.token), undefined);
  for (const team of teams) {
    const box = await team.worker.inbox();
    assert.deepEqual(box.items[0].dispatch, team.dispatch);
    assert.equal(box.items[0].version, 2);
    if (team === a) {
      assert.equal(box.unanswered_follow_ups.length, 1);
      assert.equal(box.unanswered_follow_ups[0].seq, seq);
      assert.equal(box.unanswered_follow_ups[0].after_seq, seq - 1);
      assert.equal(JSON.stringify(box.unanswered_follow_ups).includes(question.note), false);
      const ref = box.pending_mentions.find((x: { seq: number }) => x.seq === seq);
      assert.deepEqual(ref.follow_up, { task: a.id, version: 2, goal_version: 1 });
      assert.equal(JSON.stringify(ref).includes(question.note), false);
    }
    if (team !== a) assert.equal(box.unanswered_follow_ups, undefined);
    assert.equal(
      box.pending_mentions?.some((x: { seq: number }) => x.seq === seq) ?? false,
      team === a,
    );
  }
  await b.worker.tool('post_message', {
    member_id: b.worker.member,
    reply_to_seq: seq,
    content: 'Not the recipient',
  });
  assert.equal(follow(await hub.owner())?.reply_seq, undefined);
  await hub.stop();
  hub = await launch(db);
  const lead = await hub.join('Data', a.lead.token);
  const worker = await hub.join('Data worker', a.worker.token);
  const replay = await lead.act(question);
  assert.equal(replay.receipt?.reused, true);
  assert.equal(replay.receipt?.seq, seq);
  const recovered = await worker.inbox();
  assert.deepEqual(recovered.items[0].dispatch, a.dispatch);
  assert.equal(recovered.pending_mentions.filter((x: { seq: number }) => x.seq === seq).length, 1);
  await worker.tool('mark_read', { member_id: worker.member, last_read_seq: seq });
  assert.equal(follow(await hub.owner())?.read, true);
  const updatedPosition = await deliveryPosition(a.worker.member, a.worker.token);
  assert.ok(updatedPosition && updatedPosition.read >= seq);
  const marked = await worker.inbox();
  assert.equal(marked.unanswered_follow_ups[0].seq, seq);
  assert.equal(marked.unanswered_follow_ups[0].read, true);
  assert.deepEqual((await topologyTask(a.id, a.lead.token))?.follow_up, pending);
  assert.equal(
    marked.pending_mentions?.some((x: { seq: number }) => x.seq === seq) ?? false,
    false,
  );
  await worker.tool('post_message', { member_id: worker.member, content: 'Unrelated note' });
  assert.equal(follow(await hub.owner())?.reply_seq, undefined);
  const reply = await worker.tool('post_message', {
    member_id: worker.member,
    reply_to_seq: seq,
    content: 'Ready for inspection',
  });
  assert.equal(follow(await hub.owner())?.reply_seq, reply.message.seq);
  assert.deepEqual((await topologyTask(a.id))?.follow_up, canAsk);
  assert.equal((await worker.inbox()).unanswered_follow_ups, undefined);
  assert.equal((await hub.owner()).unanswered_follow_ups, undefined);
  await worker.tool('recall_message', { member_id: worker.member, seq: reply.message.seq });
  assert.equal(follow(await hub.owner())?.reply_seq, undefined);
  for (let n = 2; n <= 4; n++)
    await hub.owner({ ...question, request_id: `next-${n}`, note: `Question ${n}` });
  assert.equal((await hub.owner()).follow_ups?.[a.id]?.length, 3);
  const outstanding = (await hub.owner()).unanswered_follow_ups?.[a.id];
  assert.equal(outstanding?.length, 4);
  assert.deepEqual((await topologyTask(a.id))?.follow_up, { ...pending, count: 4 });
  assert.equal(outstanding?.[0].seq, seq);
  const waiting = await worker.inbox();
  assert.equal(waiting.unanswered_follow_ups.length, 4);
  assert.equal(waiting.unanswered_follow_ups[0].seq, seq);
  assert.equal((await lead.inbox()).unanswered_follow_ups, undefined);
  assert.equal((await lead.act(question)).receipt?.seq, seq);
  const change = await hub.owner({
    op: 'revise',
    id: a.id,
    version: 2,
    ...a.brief,
    acceptance: 'Check updated output',
  });
  assert.equal(change.board.jobs[0].state, 'stopping');
  const stopping = await topologyTask(a.id);
  assert.equal(stopping?.change_pending, true);
  assert.equal(stopping?.replacement, worker.member);
  assert.equal(stopping?.can_revise, undefined);
  assert.equal(stopping?.follow_up, undefined);
  assert.equal(stopping?.prior, undefined);
  assert.equal((await topologyTask(b.id))?.state, 'working');
  assert.equal((await worker.inbox()).unanswered_follow_ups, undefined);
  assert.equal((await hub.owner()).unanswered_follow_ups, undefined);
  await assert.rejects(lead.act({ ...question, request_id: 'stale' }), /task changed/);
  await assert.rejects(
    lead.act({ ...question, request_id: 'stopping', version: 3 }),
    /assigned or active/,
  );
  const replaced = await worker.act({
    op: 'stopped',
    id: a.id,
    version: 3,
    evidence: 'Writes closed',
  });
  const replacement = replaced.board.jobs.find((j) => j.supersedes?.id === a.id);
  assert.ok(replacement);
  assert.equal(replacement.worker, worker.member);
  assert.equal(replacement.reuse, true);
  assert.equal(replaced.follow_ups?.[replacement.id], undefined);
  const current = await topologyTask(replacement.id);
  assert.equal(current?.can_revise, true);
  assert.deepEqual(current?.follow_up, canAsk);
  assert.deepEqual(current?.prior, {
    id: a.id,
    version: 2,
    revision: change.revision,
    worker: worker.member,
    stop_revision: replaced.revision,
    same_conversation: true,
  });
  assert.equal(await topologyTask(a.id), undefined);
  for (const key of [a.lead.token, a.worker.token]) {
    const scoped = await topologyTask(replacement.id, key);
    assert.equal(scoped?.can_revise, undefined);
    assert.deepEqual(scoped?.prior, current?.prior);
  }
  await assert.rejects(
    worker.act({ op: 'submit', id: a.id, version: 2, result: 'Old', evidence: 'Old' }),
    /task changed/,
  );
  await worker.act({ op: 'start', id: replacement.id, version: replacement.version });
  assert.notEqual((await worker.inbox()).items[0].dispatch.run_id, a.dispatch.run_id);
  await hub.stop();
  hub = await launch(db);
  assert.deepEqual((await topologyTask(replacement.id))?.prior, current?.prior);
  for (const team of [b, c]) {
    const resumed = await hub.join(`${team.name} worker`, team.worker.token);
    assert.deepEqual((await resumed.inbox()).items[0].dispatch, team.dispatch);
  }
});

test('a missed review remains actionable across two restarts without reissuing it', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-recovery-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const reviewer = await hub.invite('Lead');
  const agent = await hub.invite('Author', 'worker');
  await agent.tool('set_status', { member_id: agent.member, status: 'offline' });
  const result = await reviewer.tool('post_message', {
    member_id: reviewer.member,
    content: 'Check the migration again',
    mentions: [agent.member],
    review_status: 'changes_requested',
  });
  const seq = result.message.seq;
  assert.deepEqual(result.delivery_warnings, [
    { member_id: agent.member, seq, state: 'offline_undelivered' },
  ]);
  await hub.stop();
  hub = await launch(db);
  const resumed = await hub.join('Author', agent.token);
  assert.equal(resumed.member, agent.member);
  const reference = {
    room: 'general',
    seq,
    after_seq: seq - 1,
    review_status: 'changes_requested',
    delivered: false,
  };
  for (let i = 0; i < 2; i++)
    assert.deepEqual((await resumed.inbox()).pending_mentions, [reference]);
  const received = await resumed.tool('wait_for_messages', {
    member_id: resumed.member,
    after_seq: seq - 1,
    timeout_sec: 1,
  });
  assert.deepEqual(
    received.messages.map((m: { seq: number }) => m.seq),
    [seq],
  );
  assert.deepEqual((await resumed.inbox()).pending_mentions, [{ ...reference, delivered: true }]);
  await hub.stop();
  hub = await launch(db);
  const back = await hub.join('Author', agent.token);
  assert.deepEqual((await back.inbox()).pending_mentions, [{ ...reference, delivered: true }]);
  const source = await back.tool('read_messages', {
    member_id: back.member,
    after_seq: seq - 1,
    mark_read: false,
  });
  assert.equal(source.messages.length, 1);
  assert.equal(source.messages[0].content, 'Check the migration again');
  assert.equal((await back.inbox()).pending_mentions.length, 1);
  await back.tool('mark_read', { member_id: back.member, last_read_seq: seq });
  assert.equal((await back.inbox()).pending_mentions, undefined);
  await assert.rejects(
    back.tool('company_inbox', { member_id: reviewer.member }),
    /outside this invitation/,
  );
});

test('seat approvals survive a restart and concurrent decisions keep the worker running', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-seats-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [director, manager, worker, other] = await Promise.all([
    hub.invite('Director'),
    hub.invite('Manager'),
    hub.invite('Sam', 'worker'),
    hub.invite('Other'),
  ]);
  await director.act({ op: 'open', title: 'Quarterly close' });
  const department = (
    await director.act({
      op: 'department',
      member: manager.member,
      title: 'Reporting',
      capacity: 1,
    })
  ).board.departments[0].id;
  await manager.act({ op: 'staff', department, member: worker.member });
  const job = (
    await manager.act({
      op: 'create',
      department,
      worker: worker.member,
      title: 'Reconcile sales',
      acceptance: 'Match totals',
      writes: ['src/report'],
    })
  ).board.jobs[0];
  await worker.act({ op: 'start', id: job.id, version: job.version });
  const before = (await worker.inbox()).items;
  assert.equal(before[0].action, 'submit');
  const ask = {
    op: 'request_capacity',
    department,
    capacity: 2,
    note: 'Separate receipts check',
    version: 0,
  };
  await assert.rejects(worker.web(ask), /do not allow dispatching work/);
  const created = await manager.web(ask);
  const pending = created.board.departments[0].capacity_request;
  assert.ok(pending);
  const approvals = async (token?: string) => {
    const rows = await hub.request<{ decisions: { action: string }[] }>(
      'tasks?include_decisions=true',
      'GET',
      undefined,
      token,
    );
    return rows.decisions.filter((row) => row.action === 'capacity');
  };
  const card = (version: number) => ({
    room: 'general',
    action: 'capacity',
    title: 'Reporting',
    author: 'Manager',
    department,
    version,
    current_capacity: 1,
    requested_capacity: 2,
  });
  assert.deepEqual(await approvals(), [card(pending.revision)]);
  assert.deepEqual(await approvals(director.token), [card(pending.revision)]);
  const pendingRows = (await director.tool('list_tasks', { include_decisions: true })).decisions;
  assert.deepEqual(pendingRows, [card(pending.revision)]);
  assert.equal((await director.tool('list_tasks', {})).decisions, undefined);
  for (const member of [manager, worker, other]) {
    assert.deepEqual(await approvals(member.token), []);
  }
  const seats = async (token?: string, operation?: string, revision?: number) => {
    type Team = {
      id: string;
      capacity: number;
      requested_capacity?: number;
      seat_action?: { operation: string; revision: number; supervisor: string };
    };
    const topology = await hub.request<{ rooms: { room: string; departments: Team[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    assert.doesNotMatch(
      JSON.stringify(topology),
      /Separate receipts check|Only invoice receipts|Narrow the scope first/,
    );
    const team = topology.rooms
      .find((r) => r.room === 'general')
      ?.departments.find((d) => d.id === department);
    assert.ok(team);
    assert.deepEqual(
      team.seat_action,
      operation ? { operation, revision, supervisor: director.member } : undefined,
    );
    return [team.capacity, team.requested_capacity];
  };
  for (const token of [undefined, director.token, manager.token]) {
    assert.deepEqual(
      await seats(
        token,
        token === manager.token ? 'withdraw_capacity' : 'review_capacity',
        pending.revision,
      ),
      [1, 2],
    );
  }
  for (const token of [worker.token, other.token]) {
    assert.deepEqual(await seats(token), [1, undefined]);
  }
  const again = await manager.act(ask);
  assert.equal(again.receipt?.seq, created.receipt?.seq);
  assert.equal(again.receipt?.reused, true);
  assert.equal((await worker.inbox()).capacity_requests, undefined);
  const review = { op: 'approve_capacity', department, version: pending.revision };
  const selection = {
    server: 'home',
    room: 'general',
    lead: manager.member,
    supervisor: director.member,
  };
  await hub.request('rooms/general', 'PATCH', { paused: true });
  await assert.rejects(hub.owner({ ...review, topology: selection }), /on hold/);
  assert.deepEqual(await approvals(), []);
  assert.deepEqual(await approvals(director.token), []);
  await hub.request('rooms/general', 'PATCH', { paused: false });
  assert.equal((await hub.owner()).revision, created.revision);
  await assert.rejects(other.act(review), /direct supervisor/);
  await assert.rejects(manager.web(review), /direct supervisor/);
  await assert.rejects(director.web({ ...review, op: 'withdraw_capacity' }), /Only the requester/);
  const declined = await director.act({
    ...review,
    op: 'decline_capacity',
    note: 'Narrow the scope first',
  });
  assert.equal(declined.board.departments[0].capacity, 1);
  assert.deepEqual(await approvals(), []);
  assert.deepEqual(await seats(manager.token, 'request_capacity', declined.revision), [
    1,
    undefined,
  ]);
  assert.equal(declined.board.departments[0].capacity_decision?.note, 'Narrow the scope first');
  const request = await manager.act({
    ...ask,
    version: declined.revision,
    note: 'Only invoice receipts',
  });
  await assert.rejects(director.act(review), /request changed/);
  await hub.stop();
  hub = await launch(db);
  const parent = await hub.join('Director', director.token);
  const resumed = await hub.join('Sam', worker.token);
  assert.deepEqual(await seats(director.token, 'review_capacity', request.revision), [1, 2]);
  assert.deepEqual(await seats(worker.token), [1, undefined]);
  assert.deepEqual(await approvals(director.token), [card(request.revision)]);
  const [item] = (await parent.inbox()).capacity_requests;
  assert.equal(item.revision, request.revision);
  assert.equal(item.requested_by, manager.member);
  assert.equal(item.reason, 'Only invoice receipts');
  const decision = { ...review, version: item.revision, topology: selection };
  const results = await Promise.allSettled([parent.act(decision), hub.owner(decision)]);
  assert.equal(results.filter((r) => r.status === 'fulfilled').length, 1);
  const lost = results.find((r) => r.status === 'rejected');
  assert.match(String(lost?.reason), /request changed|changed.*retry/i);
  const board = await hub.owner();
  assert.equal(board.revision, request.revision + 1);
  assert.equal(board.board.departments[0].capacity, 2);
  assert.deepEqual(board.board.departments[0].staff, [worker.member]);
  assert.equal(board.board.departments[0].capacity_decision?.decision, 'approved');
  assert.deepEqual(await seats(undefined, 'capacity', board.revision), [2, undefined]);
  assert.deepEqual(await seats(worker.token), [2, undefined]);
  assert.equal((await parent.inbox()).capacity_requests, undefined);
  assert.deepEqual(await approvals(), []);
  assert.deepEqual(await approvals(director.token), []);
  assert.deepEqual((await resumed.inbox()).items, before);
});

test('a child team without tasks can request seats from a dispatch-only supervisor', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const director = await hub.invite('Director');
  const parent = await hub.invite('Publisher');
  const child = await hub.invite('Copy lead');
  await director.act({ op: 'open', title: 'New issue' });
  const root = (
    await director.act({
      op: 'department',
      title: 'Publishing',
      member: parent.member,
      capacity: 1,
    })
  ).receipt?.id;
  assert.ok(root);
  const team = (
    await parent.act({
      op: 'department',
      title: 'Copy',
      member: child.member,
      parent: root,
      capacity: 1,
    })
  ).receipt?.id;
  assert.ok(team);
  const parentSeat = (
    await hub.request<{ self: { id: string } }>('directory', 'GET', undefined, parent.token)
  ).self;
  const group = await hub.request<{ id: string; revision: number }>('groups', 'POST', {
    server_id: 'home',
    name: 'Staff managers',
    color: 'blue',
    work: ['dispatch'],
    access_ids: [parentSeat.id],
  });
  const ask = await child.act({
    op: 'request_capacity',
    department: team,
    capacity: 3,
    version: 0,
    note: 'Private request detail',
  });
  assert.equal(ask.board.jobs.length, 0);
  const read = async (token?: string) =>
    (
      await hub.request<{ decisions: unknown[] }>(
        'tasks?include_decisions=true',
        'GET',
        undefined,
        token,
      )
    ).decisions;
  const expected = [
    {
      action: 'capacity',
      room: 'general',
      department: team,
      version: ask.revision,
      title: 'Copy',
      author: 'Copy lead',
      current_capacity: 1,
      requested_capacity: 3,
    },
  ];
  assert.deepEqual(await read(), expected);
  assert.deepEqual(await read(parent.token), expected);
  const desktop = (token: string) =>
    hub.request<{ decisions: unknown[]; seat_names?: Record<string, Record<string, string>> }>(
      'tasks?server_id=home&include_decisions=true&include_seat_names=true',
      'GET',
      undefined,
      token,
    );
  const active = await desktop(parent.token);
  assert.deepEqual(active.decisions, [{ ...expected[0], author_seat: child.member }]);
  assert.equal(active.seat_names?.general[child.member], 'Copy lead');
  assert.equal((await desktop(child.token)).seat_names, undefined);
  assert.equal((await desktop(director.token)).seat_names, undefined);
  assert.deepEqual(await read(director.token), []);
  assert.deepEqual(await read(child.token), []);
  await parent.tool('set_status', { member_id: parent.member, status: 'offline' });
  assert.deepEqual(await read(parent.token), []);
  await parent.tool('set_status', { member_id: parent.member, status: 'online' });
  await hub.request(`groups/${group.id}`, 'PATCH', { ...group, work: ['plan'] });
  assert.deepEqual(await read(parent.token), []);
  assert.deepEqual(await read(), expected);
  await child.act({ op: 'withdraw_capacity', department: team, version: ask.revision });
  assert.deepEqual(await read(), []);
});

test('a vacant staff seat takes one unassigned channel employee and never starts work', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'topology-staff-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const director = await hub.invite('Director');
  const lead = await hub.invite('Department lead');
  const one = await hub.invite('Writer', 'worker');
  const two = await hub.invite('Artist', 'worker');
  await director.act({ op: 'open', title: 'Autumn issue' });
  const department = (
    await director.act({ op: 'department', member: lead.member, title: 'Production', capacity: 1 })
  ).receipt?.id;
  assert.ok(department);
  const revision = async (token?: string) => {
    type Team = { id: string; staff_revision?: number };
    const result = await hub.request<{ rooms: { room: string; departments: Team[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    const team = result.rooms
      .find((r) => r.room === 'general')
      ?.departments.find((d) => d.id === department);
    assert.ok(team);
    return team.staff_revision;
  };
  assert.equal(await revision(), 0);
  assert.equal(await revision(lead.token), 0);
  assert.equal(await revision(director.token), undefined);
  assert.equal(await revision(one.token), undefined);
  const change = (member: string) => ({
    op: 'staff',
    member,
    department,
    version: 0,
    topology: {
      server: 'home',
      room: 'general',
      lead: lead.member,
      supervisor: director.member,
      capacity: 1,
    },
  });
  await assert.rejects(director.web(change(one.member)), /team changed/);
  await hub.request('rooms/general', 'PATCH', { paused: true });
  assert.equal(await revision(), undefined);
  await assert.rejects(hub.owner(change(one.member)), /on hold/);
  await hub.request('rooms/general', 'PATCH', { paused: false });
  await one.tool('set_status', { member_id: one.member, status: 'offline' });
  await assert.rejects(hub.owner(change(one.member)), /offline or muted/);
  await one.tool('set_status', { member_id: one.member, status: 'online' });
  const before = await hub.owner();
  const race = await Promise.allSettled([
    lead.web(change(one.member)),
    hub.owner(change(two.member)),
  ]);
  assert.equal(race.filter((r) => r.status === 'fulfilled').length, 1);
  const saved = await hub.owner();
  assert.equal(saved.revision, before.revision + 1);
  const target = race[0].status === 'fulfilled' ? one : two;
  assert.deepEqual(saved.board.departments[0].staff, [target.member]);
  assert.equal(await revision(), undefined);
  assert.deepEqual(saved.board.jobs, []);
  assert.deepEqual((await target.inbox()).items, []);
  await hub.stop();
  hub = await launch(db);
  const reopened = await hub.owner();
  assert.deepEqual(reopened.board.departments[0].staff, [target.member]);
  assert.deepEqual(reopened.board.jobs, []);
  assert.equal(await revision(), undefined);
});

test('returning a free employee from topology preserves their channel and rechecks the board', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'topology-release-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const director = await hub.invite('Director');
  const lead = await hub.invite('Production lead');
  const staff = await hub.invite('Writer', 'worker');
  await director.act({ op: 'open', title: 'Publish the issue' });
  const department = (
    await director.act({ op: 'department', member: lead.member, title: 'Production', capacity: 1 })
  ).receipt?.id;
  assert.ok(department);
  const member = staff.member;
  const place = () => lead.act({ op: 'staff', department, member });
  const current = async (token?: string) => {
    type Team = { id: string; release?: { revision: number; members: string[] } };
    const graph = await hub.request<{ rooms: { room: string; departments: Team[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    return graph.rooms
      .find((r) => r.room === 'general')
      ?.departments.find((d) => d.id === department)?.release;
  };
  const release = (version: number) => ({
    op: 'release',
    member,
    department,
    version,
    topology: {
      server: 'home',
      room: 'general',
      lead: lead.member,
      supervisor: director.member,
      parent: '',
      capacity: 1,
      member,
    },
  });
  const placed = await place();
  const original = release(placed.revision);
  assert.deepEqual(await current(), { revision: placed.revision, members: [member] });
  assert.deepEqual(await current(lead.token), await current());
  assert.equal(await current(director.token), undefined);
  assert.equal(await current(staff.token), undefined);
  await assert.rejects(director.web(original));
  await assert.rejects(hub.owner({ ...original, member: lead.member }));
  await hub.request('rooms/general', 'PATCH', { paused: true });
  assert.equal(await current(), undefined);
  await assert.rejects(hub.owner(original), /on hold/);
  await hub.request('rooms/general', 'PATCH', { paused: false });
  await lead.act({ op: 'release', member, department });
  const rehired = await place();
  await assert.rejects(lead.web(original), /changed/);
  assert.equal((await hub.owner()).revision, rehired.revision);
  const work = await lead.act({
    op: 'create',
    department,
    title: 'Check print proof',
    worker: member,
    acceptance: 'Layout verified',
    writes: [],
  });
  const id = work.receipt?.id;
  assert.ok(id);
  assert.equal(await current(), undefined);
  await assert.rejects(hub.owner(release(work.revision)));
  const active = await staff.act({ op: 'start', id, version: 1 });
  assert.equal(await current(), undefined);
  await assert.rejects(lead.web(release(active.revision)));
  const submitted = await staff.act({
    op: 'submit',
    id,
    version: 2,
    result: 'Proof read',
    evidence: 'Page count correct',
  });
  assert.equal(await current(), undefined);
  await assert.rejects(hub.owner(release(submitted.revision)));
  const accepted = await lead.act({
    op: 'accept',
    id,
    version: submitted.receipt?.version,
    note: 'Proof accepted',
    evidence: 'Compared page count',
  });
  await staff.tool('set_status', { member_id: member, status: 'offline' });
  const fresh = release(accepted.revision);
  assert.deepEqual(await current(), { revision: accepted.revision, members: [member] });
  const results = await Promise.allSettled([lead.web(fresh), hub.owner(fresh)]);
  assert.equal(results.filter((r) => r.status === 'fulfilled').length, 1);
  const done = await hub.owner();
  assert.equal(done.revision, accepted.revision + 1);
  assert.deepEqual(done.board.departments[0].staff, []);
  assert.equal(done.board.departments[0].capacity, 1);
  assert.deepEqual(done.board.jobs, accepted.board.jobs);
  assert.equal(await current(), undefined);
  await hub.stop();
  hub = await launch(db);
  assert.deepEqual((await hub.owner()).board.departments[0].staff, []);
  const returning = await hub.join('Writer', staff.token);
  assert.equal(returning.member, member);
  assert.deepEqual((await returning.inbox()).items, []);
  const manager = await hub.join('Production lead', lead.token);
  const reused = await manager.act({ op: 'staff', department, member });
  assert.deepEqual(reused.board.departments[0].staff, [member]);
  assert.equal(reused.board.jobs.length, 1);
});

test('two departments use the real embedded policy, room messages and separate MCP sessions', {
  timeout: 40000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { owner, join } = hub;
  const binary = path.resolve(
    'dist',
    process.platform === 'win32' ? 'hakengaisya.exe' : 'hakengaisya',
  );
  const cli = execFileSync(binary, ['license'], { encoding: 'utf8' });
  for (const file of ['LICENSE', 'NOTICE']) {
    const source = await readFile(path.join('apps', 'agent-chat', file), 'utf8');
    const response = await fetch(`${hub.base}/${file.toLowerCase()}.txt`);
    assert.equal(response.status, 200);
    assert.equal(await response.text(), source);
    assert.equal(await readFile(path.join('dist', file), 'utf8'), source);
    assert.ok(cli.includes(source));
  }
  const [director, backend, frontend, worker, other, spare] = await Promise.all(
    ['Director', 'Service', 'UI', 'Builder', 'Designer', 'Spare'].map((name) => join(name)),
  );
  await owner({ op: 'open', title: 'Preserve purchase time prices', member: director.member });
  const one = (
    await director.act({ op: 'department', title: 'Backend', member: backend.member, capacity: 1 })
  ).board.departments[0].id;
  const two = (
    await director.act({
      op: 'department',
      title: 'Frontend',
      member: frontend.member,
      capacity: 1,
    })
  ).board.departments[1].id;
  await backend.act({ op: 'staff', department: one, member: worker.member });
  await frontend.act({ op: 'staff', department: two, member: other.member });
  await assert.rejects(
    backend.act({ op: 'staff', department: one, member: spare.member }),
    /capacity/,
  );
  await assert.rejects(
    other.tool('company_action', {
      member_id: backend.member,
      change: { op: 'capacity', department: one, capacity: 9 },
    }),
    /acting session/,
  );
  await owner({ op: 'capacity', department: one, capacity: 2 });
  await backend.act({ op: 'staff', department: one, member: spare.member });
  await assert.rejects(
    backend.tool('remove_member', { member_id: backend.member, target_member_id: backend.member }),
    /SEAT_IN_USE/,
  );
  await assert.rejects(
    worker.act({ op: 'staff', department: one, member: other.member }),
    /department lead/,
  );
  const work = {
    op: 'create',
    department: one,
    worker: worker.member,
    title: 'Export orders',
    acceptance: 'Totals match',
    writes: ['src/export'],
  };
  await assert.rejects(frontend.act(work), /lead/);
  const a = (await backend.act(work)).board.jobs[0];
  const b = (
    await frontend.act({
      ...work,
      department: two,
      worker: other.member,
      title: 'Order details',
      writes: ['src/ui'],
    })
  ).board.jobs[1];
  const start = (job: typeof a) => ({ op: 'start', id: job.id, version: job.version });
  await Promise.all([worker.act(start(a)), other.act(start(b))]);
  const revision = (await owner()).revision;
  const untouched = (await other.inbox()).items.find((item: { id: string }) => item.id === b.id);
  assert.equal(untouched.action, 'submit');
  await assert.rejects(worker.act(start(a)), /task changed/);
  assert.equal((await owner()).revision, revision);
  const requested = await owner({
    ...work,
    op: 'revise',
    id: a.id,
    version: 2,
    title: 'Import instead',
    acceptance: 'Import a recorded order with its original price',
    writes: ['src/import'],
  });
  assert.equal(requested.board.jobs[0].state, 'stopping');
  assert.equal(requested.board.jobs[1].state, 'working');
  assert.deepEqual(requested.board.jobs[0].change_request, {
    actor: 'human_general',
    version: 2,
    revision: requested.revision,
  });
  assert.equal(requested.board.jobs.length, 2);
  assert.deepEqual(
    (await other.inbox()).items.find((item: { id: string }) => item.id === b.id),
    untouched,
  );
  assert.equal((await worker.inbox()).items[0].action, 'stopped');
  const stale = { op: 'submit', id: a.id, version: 2, result: 'old.json', evidence: 'old check' };
  await assert.rejects(worker.act(stale), /task changed/);
  const replaced = await worker.act({
    op: 'stopped',
    id: a.id,
    version: 3,
    evidence: 'Pending writes stopped',
  });
  const next = replaced.board.jobs[2];
  assert.equal(next.worker, worker.member);
  assert.equal(next.reuse, true);
  assert.equal(replaced.board.jobs[0].state, 'cancelled');
  assert.equal(replaced.board.jobs[1].version, 2);
  assert.equal(replaced.board.jobs[0].superseded_by, next.id);
  assert.deepEqual(replaced.board.jobs[0].stop_receipt, {
    actor: worker.member,
    evidence: 'Pending writes stopped',
    revision: replaced.revision,
  });
  const prior = { id: a.id, version: 2, revision: requested.revision };
  assert.deepEqual(next.supersedes, prior);
  assert.deepEqual((await worker.inbox()).items[0].supersedes, prior);
  const startedNext = await worker.act(start(next));
  assert.ok(startedNext.dispatch);
  assert.deepEqual(startedNext.dispatch.acceptance, [
    'Import a recorded order with its original price',
  ]);
  assert.deepEqual(
    startedNext.dispatch.inputs.find((x) => x.id === 'replaced_task')?.external,
    prior,
  );
  assert.deepEqual(
    (await other.inbox()).items.find((item: { id: string }) => item.id === b.id),
    untouched,
  );
  await assert.rejects(worker.act(stale), /task changed/);
  const report = await worker.act({
    op: 'submit',
    id: next.id,
    version: 2,
    result: 'new.json',
    evidence: 'import test',
    usage: { input_tokens: 30, cached_input_tokens: 20, output_tokens: 10 },
  });
  assert.equal(report.board.jobs[2].state, 'review');
  const review = {
    op: 'accept',
    id: next.id,
    version: 3,
    evidence: 'receipt-23',
    note: 'test verified',
  };
  await assert.rejects(worker.act(review), /direct lead/);
  await assert.rejects(director.act(review), /direct lead/);
  await backend.act(review);
  const handoff = {
    op: 'handoff',
    id: next.id,
    version: 4,
    department: two,
    title: 'Show import results',
    acceptance: 'UI test passes',
    writes: ['src/ui'],
  };
  await assert.rejects(backend.act({ ...handoff, worker: other.member }), /receiving lead/);
  const passed = await backend.act(handoff);
  assert.equal(passed.board.jobs[3].state, 'queued');
  assert.equal(passed.board.jobs[3].source, 'new.json');
  const activity = await worker.tool('read_messages', { after_seq: 0, limit: 100 });
  const notices = activity.messages.filter(
    (m: { content: string }) =>
      m.content.includes(`Stop ${a.id} v2`) && m.content.includes('Import instead'),
  );
  assert.equal(notices.length, 1);
  assert.equal(notices[0].mentions.includes(other.member), false);
  assert.ok(notices[0].mentions.includes(worker.member));
  const toAssign = passed.board.jobs[3];
  await assert.rejects(
    backend.act({ op: 'assign', id: toAssign.id, version: 1, worker: worker.member }),
    /department lead/,
  );
  await assert.rejects(
    frontend.act({ op: 'staff', department: two, member: spare.member }),
    /reporting line/,
  );
  await backend.act({ op: 'release', department: one, member: spare.member });
  await owner({ op: 'capacity', department: two, capacity: 2 });
  await frontend.act({ op: 'staff', department: two, member: spare.member });
  await frontend.act({ op: 'assign', id: toAssign.id, version: 1, worker: spare.member });
  await assert.rejects(spare.act({ op: 'start', id: toAssign.id, version: 2 }), /overlaps/);
  const latest = await hub.owner();
  assert.equal(Object.hasOwn(latest.board.jobs[2], 'run'), false);
  assert.equal(Object.hasOwn(latest.board, 'sessions'), false);
  await hub.stop();
  hub = await launch(db);
  assert.deepEqual(await hub.owner(), latest);
});

test('project views combine authorized channels without changing the underlying boards', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const worker = await hub.invite('Reader', 'worker');
  const lead = await hub.invite('Project lead');
  const project = { server_id: 'home', rooms: ['general', 'delivery', 'leads'], name: 'Catalog' };
  const owner = 'local-company-owner';
  const header = 'X-Hakengaisya-Owner';
  const path = 'project-views';
  type Project = { id: string; name: string; rooms: string[]; revision?: number };
  const read = (key: string) =>
    hub.request<{ projects: Project[] }>('work-topology?server_id=home', 'GET', undefined, key);
  await assert.rejects(hub.request(path, 'POST', project, lead.token, header), /FORBIDDEN/);
  await assert.rejects(hub.request(path, 'POST', project), /FORBIDDEN/);
  const visible = await hub.request<Project>(path, 'POST', project, owner, header);
  await hub.request(path, 'POST', { ...project, name: 'Private', rooms: ['leads'] }, owner, header);
  const snapshot = await read(worker.token);
  const history = (project: string) =>
    hub.request<{ records: { room: string }[]; projects?: Project[] }>(
      `work-history?project=${project}&include_projects=true`,
      'GET',
      undefined,
      worker.token,
    );
  const initial = await history(visible.id);
  assert.deepEqual(initial.projects, snapshot.projects);
  assert.deepEqual(initial.records, []);
  assert.equal(snapshot.projects.length, 1);
  assert.deepEqual(snapshot.projects[0].rooms, ['general']);
  assert.equal(snapshot.projects[0].revision, undefined);
  assert.equal((await read(owner)).projects.length, 2);
  const edit = { ...project, revision: visible.revision, rooms: ['delivery'] };
  await hub.request(`${path}/${visible.id}`, 'PATCH', edit, owner, header);
  await assert.rejects(
    hub.request(`${path}/${visible.id}`, 'PATCH', edit, owner, header),
    /changed/,
  );
  assert.deepEqual((await read(worker.token)).projects, []);
  assert.deepEqual((await history(visible.id)).records, []);
  assert.equal((await history(visible.id)).projects, undefined);
  assert.equal((await hub.owner()).revision, 0);
});

test('invitation changes resolve pending groups independently of channel rank', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const member = await hub.invite('Editor', 'worker');
  const self = async () =>
    (
      await hub.request<{
        self: { id: string; work: string[]; writable: Record<string, boolean> };
      }>('directory', 'GET', undefined, member.token)
    ).self;
  const before = await self();
  const channel = await hub.request<{ room: { slug: string } }>('channels', 'POST', {
    server_id: 'home',
    title: 'Delivery plan',
    key: 'role-preview-plan',
    channel_type: 'roadmap',
    members: [member.member],
  });
  const plan = channel.room.slug;
  const group = async (name: string, work: string[]) =>
    hub.request<{ id: string; revision: number }>('groups', 'POST', {
      server_id: 'home',
      name,
      color: 'green',
      work,
      access_ids: [],
    });
  const writer = await group('Authors', ['plan']);
  const review = await group('Reviewers', ['review']);
  const empty = await group('No Work', []);
  const edit = (g: { id: string; revision: number }, assign = true) => ({
    id: g.id,
    revision: g.revision + (assign ? 0 : 1),
    assign,
  });
  const save = async (role: string, group_changes: ReturnType<typeof edit>[]) => {
    await hub.request(`access/${before.id}`, 'PATCH', {
      server_id: 'home',
      role,
      name: 'Editor',
      channels: ['general', plan],
      group_changes,
    });
    return self();
  };
  const merged = await save('worker', [edit(writer), edit(review)]);
  assert.deepEqual(merged.work, ['plan', 'review']);
  assert.equal(merged.writable[plan], true);
  const narrowed = await save('lead', [edit(writer, false), edit(review, false), edit(empty)]);
  assert.deepEqual(narrowed.work, []);
  assert.equal(narrowed.writable[plan], false);
  const reset = await save('lead', [edit(empty, false)]);
  assert.deepEqual(reset.work, ['plan', 'execute', 'review', 'dispatch']);
  assert.equal(reset.writable[plan], true);
});

test('model directory distinguishes publishing an announcement from commenting on it', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Editor');
  const member = await hub.invite('Reader', 'worker');
  const room = (
    await hub.request<{ room: { slug: string } }>('channels', 'POST', {
      key: 'model-notices',
      title: 'Notices',
      channel_type: 'announcement',
      members: [member.member, lead.member],
    })
  ).room.slug;
  const read = async (enabled: boolean) => {
    type Seat = { room: string; writable: boolean; comments_enabled?: boolean };
    const view = await hub.request<{ entries: { name: string; seats: Seat[] }[] }>(
      'model-directory',
    );
    for (const e of view.entries) {
      const seat = e.seats.find((s) => s.room === room);
      assert.ok(seat);
      assert.equal(seat.writable, e.name === 'Editor');
      assert.equal(!!seat.comments_enabled, enabled);
    }
  };
  const messages = `rooms/${room}/messages`;
  const comments = `rooms/${room}/comments`;
  await read(false);
  const post = { kind: 'announcement', content: 'Check the proof' };
  await assert.rejects(hub.request(messages, 'POST', post, member.token), /FORBIDDEN/);
  await hub.request(messages, 'POST', post, lead.token);
  const comment = { content: 'Ready', reply_to_seq: 1 };
  await assert.rejects(hub.request(comments, 'POST', comment, member.token), /closed|FORBIDDEN/i);
  await hub.request(`rooms/${room}`, 'PATCH', { comments_enabled: true });
  await read(true);
  await hub.request(comments, 'POST', comment, member.token);
  await hub.request(`rooms/${room}`, 'PATCH', { comments_enabled: false });
  await read(false);
});

test('only the owner can read model connections and revocation keeps the other server intact', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const member = await h.invite('Morgan');
  const second = await h.request<{ id: string }>('servers', 'POST', { name: 'Publishing' });
  await h.request('access', 'POST', {
    name: 'Morgan',
    role: 'worker',
    server_id: second.id,
    channels: [`${second.id}-general`],
  });
  await assert.rejects(h.request('model-directory', 'GET', undefined, member.token), /FORBIDDEN/);
  const fetchEntries = async () => {
    const result = await h.request<{
      entries: { id: string; name: string; server_id: string; seats: { model?: string }[] }[];
    }>('model-directory');
    const raw = JSON.stringify(result);
    assert.ok(!raw.includes(member.member) && !raw.includes(member.token));
    assert.doesNotMatch(raw, /workspace|conversation_ref|context-Morgan|mcp_session_id|join_code/);
    return result.entries;
  };
  const before = await fetchEntries();
  assert.equal(before.length, 2);
  assert.equal(new Set(before.map((e) => e.id)).size, 2);
  assert.ok(before.every((e) => e.name === 'Morgan' && e.seats[0].model === undefined));
  const directory = await h.request<{ people: { server_id: string; id: string }[] }>('directory');
  const grant = directory.people.find((p) => p.server_id === 'home');
  assert.ok(grant);
  await h.request(`access/${grant.id}`, 'DELETE');
  assert.deepEqual(
    await fetchEntries(),
    before.filter((e) => e.server_id === second.id),
  );
});

async function continuationProject(hub: Awaited<ReturnType<typeof launch>>) {
  const lead = await hub.invite('Planner');
  const worker = await hub.invite('Reviewer', 'worker');
  const checklist = async (title: string) =>
    (
      await hub.request<{ room: { slug: string } }>('channels', 'POST', {
        key: title.toLowerCase(),
        title,
        channel_type: 'roadmap',
        members: [lead.member],
      })
    ).room.slug;
  const source = await checklist('Design');
  const todo = await checklist('Todo');
  const blockedList = await checklist('Print');
  await lead.act({ op: 'open', title: 'Review the new catalog' });
  const department = (
    await lead.act({ op: 'department', title: 'Production', member: lead.member, capacity: 1 })
  ).board.departments[0].id;
  await lead.act({ op: 'staff', department, member: worker.member });
  const item = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [
        {
          op: 'add',
          title: 'Publish a new catalog',
          details:
            'Source-only research\n[ ] Print\n  [ ] Read the proof\n  [x] Done\n~~~\n[ ] Example\n~~~',
        },
      ],
    })
  ).items[0];
  const prepare = {
    op: 'prepare',
    member_id: lead.member,
    source_room: source,
    todo_room: todo,
    item: item.id,
    expected_updated_at: item.updated_at,
    department,
    worker: worker.member,
    title: 'Read the proof',
    details: 'Compare the final proof with the approved page list.',
    acceptance: 'Every page is present.',
    writes: [],
  };
  const wait = async (seat: { tool: typeof lead.tool }, advance: boolean) => {
    const channels = (await seat.tool('list_rooms', {})).rooms;
    const after = Object.fromEntries(
      channels.map((r: { slug: string; latest_seq: number }) => [r.slug, r.latest_seq]),
    );
    return seat.tool('wait_for_messages', {
      all_channels: true,
      timeout_sec: 1,
      after_seqs: after,
      continue_work: advance,
    });
  };
  return { lead, worker, source, todo, blockedList, item, prepare, wait };
}

test('a reconnected planner recovers and withdraws a specific held brief without advancing the queue', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-plans-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare, item, wait } = await continuationProject(hub);
  const other = await hub.invite('Other planner');
  await lead.act({ op: 'department', member: other.member, title: 'Packaging', capacity: 1 });
  const second = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Other index' }],
    })
  ).items[1];
  const first = await lead.tool('continue_work', prepare);
  const later = await lead.tool('continue_work', {
    ...prepare,
    item: second.id,
    expected_updated_at: second.updated_at,
    writes: ['private/file'],
    constraints: ['Private check', 'Preserve numbering'],
    requirements: { task_type: 'testing', difficulty: 'complex' },
    details: 'Original private notes',
  });
  await lead.tool('update_roadmap', {
    room: source,
    changes: [{ op: 'update', id: second.id, title: 'Revised index' }],
  });
  const before = await hub.owner();
  await hub.stop();
  hub = await launch(db);
  const employee = await hub.join('Reviewer', worker.token);
  const planner = await hub.join('Planner', lead.token);
  const unrelated = await hub.join('Other planner', other.token);
  const read = (extra: object = {}) =>
    planner.tool('continue_work', { op: 'plans', member_id: planner.member, ...extra });
  const preview = async () =>
    hub.request('rooms/general/upcoming-work', 'GET', undefined, lead.token);
  const snapshot = await preview();
  const plans = await read();
  type Summary = {
    plan_id: string;
    source_room: string;
    item: string;
    todo_room: string;
    reason: string;
    title: string;
    worker: string;
  };
  assert.deepEqual(
    plans.plans.map((p: Summary) => [
      p.plan_id,
      p.source_room,
      p.item,
      p.todo_room,
      p.title,
      p.worker,
      p.reason,
    ]),
    [
      [first.plan_id, source, item.id, todo, prepare.title, employee.member, 'ready'],
      [later.plan_id, source, second.id, todo, prepare.title, employee.member, 'source_changed'],
    ],
  );
  assert.deepEqual((await read({ after_plan: first.plan_id })).plans, [plans.plans[1]]);
  const recover = { op: 'brief', member_id: planner.member, plan_id: later.plan_id };
  const one = await planner.tool('continue_work', recover);
  assert.deepEqual(one, {
    plan_id: later.plan_id,
    goal_version: 1,
    current_goal: 1,
    revision: before.revision,
    round: 0,
    held: false,
    owner_held: false,
    brief: {
      room: 'general',
      member_id: planner.member,
      source_room: source,
      item: second.id,
      expected_updated_at: second.updated_at,
      todo_room: todo,
      department: prepare.department,
      worker: employee.member,
      title: prepare.title,
      acceptance: prepare.acceptance,
      details: 'Original private notes',
      constraints: ['Private check', 'Preserve numbering'],
      requirements: { task_type: 'testing', difficulty: 'complex' },
      writes: ['private/file'],
    },
  });
  assert.doesNotMatch(
    JSON.stringify(one),
    /Revised index|conversation_ref|session_id|Source-only research/,
  );
  const readonlyBrief = await planner.tool('continue_work', { ...recover, plan_id: first.plan_id });
  assert.deepEqual(readonlyBrief.brief.writes, []);
  for (const seat of [employee, unrelated])
    await assert.rejects(seat.tool('continue_work', { ...recover, member_id: seat.member }));
  for (const patch of [
    { plan_id: null },
    { plan_id: '' },
    { plan_id: undefined },
    { plan_id: 'invalid' },
    { after_plan: first.plan_id },
    { item: item.id },
    { writes: [] },
    { worker: employee.member },
  ])
    await assert.rejects(planner.tool('continue_work', { ...recover, ...patch }));
  for (const projection of [
    plans,
    snapshot,
    await planner.inbox(),
    await hub.request(
      'rooms/general/upcoming-work/owner',
      'GET',
      undefined,
      'local-company-owner',
      'X-Hakengaisya-Owner',
    ),
    await hub.request('work-topology?server_id=home'),
  ])
    assert.doesNotMatch(
      JSON.stringify(projection),
      /Original private notes|Private check|private\/file/,
    );
  assert.doesNotMatch(
    JSON.stringify(plans),
    /private\/file|Private check|conversation_ref|session_id|acceptance|constraints|details|writes/,
  );
  assert.doesNotMatch(JSON.stringify(snapshot), /plan_id|source_room|todo_room|private\/file/);
  await assert.rejects(employee.tool('continue_work', { op: 'plans', member_id: employee.member }));
  assert.deepEqual(
    (await unrelated.tool('continue_work', { op: 'plans', member_id: unrelated.member })).plans,
    [],
  );
  for (const invalid of [
    { item: second.id },
    { plan_id: first.plan_id },
    { after_plan: ' ' },
    { after_plan: 'plan_missing' },
    { writes: [] },
  ]) {
    await assert.rejects(read(invalid));
  }
  await assert.rejects(planner.tool('continue_work', { ...prepare, after_plan: first.plan_id }));
  await assert.rejects(
    planner.tool('continue_work', {
      op: 'advance',
      member_id: planner.member,
      after_plan: first.plan_id,
    }),
  );
  assert.deepEqual(await read(), plans);
  assert.deepEqual(await preview(), snapshot);
  assert.equal((await hub.owner()).revision, before.revision);
  assert.deepEqual((await planner.tool('read_roadmap', { room: todo })).items, []);
  await planner.tool('continue_work', {
    op: 'withdraw',
    member_id: planner.member,
    plan_id: plans.plans[1].plan_id,
  });
  assert.deepEqual((await read()).plans, [plans.plans[0]]);
  await assert.rejects(read({ after_plan: later.plan_id }));
  await assert.rejects(planner.tool('continue_work', recover));
  const next = (await wait(planner, true)).continuation;
  assert.equal(next.plan_id, first.plan_id);
  assert.equal(next.action, 'assigned');
  await assert.rejects(planner.tool('continue_work', { ...recover, plan_id: first.plan_id }));
  assert.deepEqual((await read()).plans, []);
});

test('reconfirming a reviewed brief updates only its goal and still needs both releases', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-confirm-goal-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, source, todo, wait } = await continuationProject(hub);
  const peer = await hub.invite('Other lead');
  await lead.act({ op: 'department', member: peer.member, title: 'Other', capacity: 1 });
  const other = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Other source' }],
    })
  ).items[1];
  const first = await lead.tool('continue_work', prepare);
  const second = await lead.tool('continue_work', {
    ...prepare,
    title: 'Other delivery',
    item: other.id,
    expected_updated_at: other.updated_at,
  });
  const controls = 'rooms/general/upcoming-work/owner';
  const header = 'X-Hakengaisya-Owner',
    owner = 'local-company-owner';
  const setPause = async (hold: boolean) => {
    const current = (
      await hub.request<{ items: { reference: string }[] }>(
        controls,
        'GET',
        undefined,
        owner,
        header,
      )
    ).items[0];
    return hub.request(controls, 'POST', { reference: current.reference, hold }, owner, header);
  };
  await lead.tool('continue_work', { op: 'hold', member_id: lead.member, plan_id: first.plan_id });
  await setPause(true);
  await hub.owner({
    op: 'revise_goal',
    goal: {
      version: 1,
      objective: 'New edition',
      reason: 'New language',
      constraints: [],
      criteria: [],
      decisions: [],
    },
  });
  const list = async (seat: typeof lead | Pick<typeof lead, 'tool' | 'member'>) =>
    (await seat.tool('continue_work', { op: 'plans', member_id: seat.member })).plans;
  const before = await list(lead);
  const reviewed = await lead.tool('continue_work', {
    op: 'brief',
    member_id: lead.member,
    plan_id: before[0].plan_id,
  });
  assert.equal(reviewed.goal_version, 1);
  assert.equal(reviewed.current_goal, 2);
  const request = { op: 'confirm_goal', member_id: lead.member, reviewed };
  for (const otherSeat of [peer, worker])
    await assert.rejects(
      otherSeat.tool('continue_work', { ...request, member_id: otherSeat.member }),
    );
  for (const patch of [
    { held: false },
    { owner_held: undefined },
    { round: undefined },
    { revision: reviewed.revision - 1 },
    { current_goal: 1 },
    { plan_id: second.plan_id },
    { goal_version: 2 },
    { brief: { ...reviewed.brief, writes: null } },
    { brief: { ...reviewed.brief, details: 'Changed' } },
    { brief: { ...reviewed.brief, constraints: null } },
    { extra: false },
  ])
    await assert.rejects(
      lead.tool('continue_work', { ...request, reviewed: { ...reviewed, ...patch } }),
    );
  await assert.rejects(lead.tool('continue_work', { ...request, worker: worker.member }));
  await assert.rejects(lead.tool('continue_work', { ...prepare, reviewed }));
  await hub.request(`rooms/${todo}`, 'PATCH', { paused: true });
  await assert.rejects(lead.tool('continue_work', request));
  await hub.request(`rooms/${todo}`, 'PATCH', { paused: false });
  assert.deepEqual(await list(lead), before);
  const done = await lead.tool('continue_work', request);
  assert.equal(done.action, 'goal_confirmed');
  assert.notEqual(done.plan_id, reviewed.plan_id);
  await assert.rejects(lead.tool('continue_work', request));
  assert.equal((await hub.owner()).revision, reviewed.revision);
  const after = await list(lead);
  assert.equal(after[0].plan_id, done.plan_id);
  assert.deepEqual(after[1], before[1]);
  assert.deepEqual(
    await lead.tool('continue_work', {
      op: 'brief',
      member_id: lead.member,
      plan_id: done.plan_id,
    }),
    {
      ...reviewed,
      plan_id: done.plan_id,
      goal_version: 2,
    },
  );
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const employee = await hub.join('Reviewer', worker.token);
  assert.deepEqual(await list(planner), after);
  assert.equal((await wait(planner, true)).continuation.reason, 'owner_held');
  await setPause(false);
  assert.equal((await wait(planner, true)).continuation.reason, 'plan_held');
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
  const plan = (await list(planner))[0];
  await planner.tool('continue_work', {
    op: 'resume',
    member_id: planner.member,
    plan_id: plan.plan_id,
  });
  const assigned = (await wait(planner, true)).continuation;
  assert.equal(assigned.action, 'assigned');
  const job = (await hub.owner()).board.jobs.find((j) => j.id === assigned.task);
  assert.equal(job?.goal_version, 2);
  assert.equal(job?.worker, employee.member);
  assert.equal(job?.state, 'assigned');
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 1);
  assert.deepEqual(await list(planner), [before[1]]);
});

test('an owner goal and input revision requires explicit joint confirmation before later delivery', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-goal-inputs-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, todo, wait } = await continuationProject(hub);
  const create = async (title: string) => {
    const id = (
      await lead.act({
        op: 'create',
        title,
        department: prepare.department,
        worker: worker.member,
        acceptance: 'Pass',
        writes: [],
      })
    ).receipt?.id;
    assert.ok(id);
    await worker.act({ op: 'start', id, version: 1 });
    await worker.act({ op: 'submit', id, version: 2, result: title, evidence: 'Proof' });
    return id;
  };
  const stable = await create('Cover');
  await lead.act({ op: 'accept', id: stable, version: 3, note: 'Done', evidence: 'Verified' });
  const retired = await create('Old index');
  const plan = await lead.tool('continue_work', {
    ...prepare,
    depends_on: [retired, stable],
    writes: ['proof'],
    constraints: ['No omissions'],
  });
  await lead.tool('continue_work', { op: 'hold', member_id: lead.member, plan_id: plan.plan_id });
  const endpoint = 'rooms/general/upcoming-work/owner';
  const pause = async (hold: boolean) => {
    const local = 'local-company-owner',
      header = 'X-Hakengaisya-Owner';
    const rows = await hub.request<{ items: { reference: string }[] }>(
      endpoint,
      'GET',
      undefined,
      local,
      header,
    );
    await hub.request(
      endpoint,
      'POST',
      { reference: rows.items[0].reference, hold },
      local,
      header,
    );
  };
  await pause(true);
  const update = await hub.owner({
    op: 'revise',
    id: retired,
    version: 3,
    title: 'Current index',
    department: prepare.department,
    worker: worker.member,
    acceptance: 'Pass',
    writes: [],
    goal: {
      version: 1,
      objective: 'New layout',
      reason: 'New audience',
      constraints: [],
      criteria: [],
      decisions: [],
    },
  });
  const replacement = update.board.jobs.at(-1)?.id;
  assert.ok(replacement && replacement !== retired);
  const list = async (seat: Pick<typeof lead, 'tool' | 'member'>) =>
    (await seat.tool('continue_work', { op: 'plans', member_id: seat.member })).plans;
  const before = await list(lead);
  const preview = async (token: string) =>
    (
      await hub.request<{ items: { reason: string; retired_input_ids?: string[] }[] }>(
        'rooms/general/upcoming-work',
        'GET',
        undefined,
        token,
      )
    ).items;
  const waiting = await preview(lead.token);
  assert.equal(waiting[0].reason, 'owner_held');
  assert.deepEqual(waiting[0].retired_input_ids, [retired]);
  assert.deepEqual(await preview('local-company-owner'), waiting);
  assert.doesNotMatch(
    JSON.stringify(waiting),
    /depends_on|plan_id|writes|acceptance|details|No omissions/,
  );
  const unrelated = await hub.invite('Other planner');
  assert.deepEqual(await preview(unrelated.token), []);
  await assert.rejects(preview(worker.token));
  const reviewed = await lead.tool('continue_work', {
    op: 'brief',
    member_id: lead.member,
    plan_id: before[0].plan_id,
  });
  const pair = { retired, replacement };
  const request = { op: 'confirm_goal', member_id: lead.member, reviewed, input_changes: [pair] };
  for (const invalid of [
    undefined,
    [],
    null,
    [null],
    [{}],
    [pair, pair],
    [{ ...pair, worker: worker.member }],
    [{ retired, replacement: stable }],
    [{ retired: stable, replacement }],
    Array(13).fill(pair),
  ]) {
    await assert.rejects(lead.tool('continue_work', { ...request, input_changes: invalid }));
  }
  await assert.rejects(
    lead.tool('continue_work', {
      ...request,
      reviewed: { ...reviewed, brief: { ...reviewed.brief, writes: [] } },
    }),
  );
  await assert.rejects(lead.tool('continue_work', { ...prepare, input_changes: null }));
  await assert.rejects(
    lead.tool('continue_work', {
      op: 'replace_input',
      member_id: lead.member,
      plan_id: reviewed.plan_id,
      revision: reviewed.revision,
      ...pair,
    }),
  );
  await assert.rejects(worker.tool('continue_work', { ...request, member_id: worker.member }));
  assert.deepEqual(await list(lead), before);
  const winners = await Promise.allSettled([
    lead.tool('continue_work', request),
    lead.tool('continue_work', request),
  ]);
  assert.equal(winners.filter((r) => r.status === 'fulfilled').length, 1);
  const after = (await list(lead))[0];
  assert.notEqual(after.plan_id, reviewed.plan_id);
  assert.equal((await preview(lead.token))[0].retired_input_ids, undefined);
  assert.deepEqual(
    await lead.tool('continue_work', {
      op: 'brief',
      member_id: lead.member,
      plan_id: after.plan_id,
    }),
    {
      ...reviewed,
      plan_id: after.plan_id,
      goal_version: 2,
      brief: { ...reviewed.brief, depends_on: [stable, replacement].sort() },
    },
  );
  assert.equal((await hub.owner()).revision, update.revision);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const producer = await hub.join('Reviewer', worker.token);
  assert.deepEqual((await list(planner))[0], after);
  assert.equal((await wait(planner, true)).continuation.reason, 'owner_held');
  await pause(false);
  const held = (await list(planner))[0];
  assert.equal(held.reason, 'plan_held');
  await planner.tool('continue_work', {
    op: 'resume',
    member_id: planner.member,
    plan_id: held.plan_id,
  });
  const blocked = (await wait(planner, true)).continuation;
  assert.equal(blocked.reason, 'input_pending');
  assert.equal(blocked.task, replacement);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
  await producer.act({ op: 'start', id: replacement, version: 1 });
  await producer.act({
    op: 'submit',
    id: replacement,
    version: 2,
    result: 'Correct pages',
    evidence: 'Proof',
  });
  await planner.act({
    op: 'accept',
    id: replacement,
    version: 3,
    note: 'Done',
    evidence: 'Verified',
  });
  const job = (await wait(planner, true)).continuation;
  assert.equal(job.action, 'assigned');
  const started = await producer.act({ op: 'start', id: job.task, version: 1 });
  const accepted = started.dispatch?.inputs.find((i) => i.id === 'accepted_inputs')?.external as {
    task: string;
  }[];
  assert.deepEqual(accepted.map((i) => i.task).sort(), [stable, replacement].sort());
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 1);
});

test('the current planner and local owner compare the same evidence with separate handles', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-plan-compare-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, todo } = await continuationProject(hub);
  const extra = await hub.invite('Finch', 'worker');
  const peer = await hub.invite('Other lead');
  const department = prepare.department;
  await hub.owner({ op: 'capacity', department, capacity: 2, version: 0 });
  await lead.act({ op: 'staff', department, member: extra.member });
  await lead.act({ op: 'department', member: peer.member, title: 'Other team', capacity: 1 });
  const profile = { task_type: 'testing', difficulty: 'routine' };
  const perform = async (title: string, difficulty: string, cost: number, approve: boolean) => {
    const job = await lead.act({
      op: 'create',
      department,
      worker: worker.member,
      title,
      acceptance: 'Done',
      requirements: { ...profile, difficulty },
      writes: ['private-spec'],
    });
    const id = job.receipt?.id;
    assert.ok(id);
    await worker.act({ op: 'start', id, version: 1 });
    await worker.act({
      op: 'submit',
      id,
      version: 2,
      result: 'Internal results',
      evidence: 'Private report',
      usage: {
        input_tokens: 200,
        cached_input_tokens: 70,
        output_tokens: 80,
        cost_usd: cost,
        wall_seconds: 23,
      },
    });
    if (approve)
      await lead.act({ op: 'accept', id, version: 3, note: 'Looks good', evidence: 'Checked' });
    return id;
  };
  await perform('Routine', 'routine', 0.17, true);
  await perform('Complex', 'complex', 3, true);
  const current = await perform('Pending', 'routine', 1, false);
  const brief = {
    ...prepare,
    requirements: profile,
    writes: ['private-spec/cover'],
    constraints: ['Keep approval marks'],
  };
  const saved = await lead.tool('continue_work', brief);
  const input = { op: 'compare', member_id: lead.member, plan_id: saved.plan_id };
  const initial = await lead.tool('continue_work', input);
  assert.equal(initial.reason, 'write_conflict');
  assert.deepEqual(initial.requirements, profile);
  type Row = {
    member: string;
    availability: string;
    submissions: number;
    accepted: {
      tasks: number;
      mean_cost_usd: number | null;
      mean_wall_seconds: number | null;
      cache_hit_rate: number | null;
    };
  };
  const base = 'rooms/general/upcoming-work/';
  const owner = 'local-company-owner';
  const header = 'X-Hakengaisya-Owner';
  const controls = await hub.request<{ items: { reference: string }[] }>(
    `${base}owner`,
    'GET',
    undefined,
    owner,
    header,
  );
  const reference = controls.items[0].reference;
  const compare = (revision: number, key = owner) =>
    hub.request(`${base}compare`, 'POST', { reference, revision }, key, header);
  const { plan_id, ...expected } = initial;
  assert.equal(plan_id, saved.plan_id);
  assert.deepEqual(await compare(initial.revision), { ...expected, reference });
  await assert.rejects(compare(initial.revision, lead.token));
  const original = initial.members.find((r: Row) => r.member === worker.member);
  assert.equal(original.availability, 'review_hold');
  assert.equal(original.submissions, 2);
  assert.equal(original.accepted.tasks, 1);
  assert.equal(original.accepted.mean_cost_usd, 0.17);
  assert.equal(original.accepted.mean_wall_seconds, 23);
  assert.equal(original.accepted.cache_hit_rate, 0.35);
  const alternate = initial.members.find((r: Row) => r.member === extra.member);
  assert.equal(alternate.availability, 'available');
  assert.equal(alternate.accepted.mean_cost_usd, null);
  assert.equal(alternate.accepted.cache_hit_rate, null);
  assert.equal(initial.members.length, 3);
  assert.ok(!initial.members.some((r: Row) => r.member === peer.member));
  assert.doesNotMatch(
    JSON.stringify(initial),
    /Internal results|Private report|private-spec|Keep approval marks|conversation_ref|usage_events|session_id/,
  );
  for (const seat of [peer, worker, extra])
    await assert.rejects(seat.tool('continue_work', { ...input, member_id: seat.member }));
  for (const payload of [
    { worker: extra.member },
    { plan_id: '' },
    { requirements: profile },
    { after_plan: saved.plan_id },
    { writes: [] },
  ]) {
    await assert.rejects(lead.tool('continue_work', { ...input, ...payload }));
  }
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  await hub.join('Reviewer', worker.token);
  const backup = await hub.join('Finch', extra.token);
  const status = () => planner.tool('continue_work', { op: 'plans', member_id: planner.member });
  const before = await status();
  const revision = (await hub.owner()).revision;
  assert.deepEqual(await planner.tool('continue_work', input), initial);
  assert.deepEqual(await status(), before);
  assert.equal((await hub.owner()).revision, revision);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
  await planner.act({ op: 'accept', id: current, version: 3, note: 'Done', evidence: 'Checked' });
  await assert.rejects(compare(revision));
  const now = await planner.tool('continue_work', input);
  const { plan_id: unchanged, ...updated } = now;
  assert.equal(unchanged, plan_id);
  assert.deepEqual(await compare(now.revision), { ...updated, reference });
  assert.equal(now.reason, 'ready');
  assert.equal(now.members.find((r: Row) => r.member === worker.member).accepted.tasks, 2);
  const moved = await planner.tool('continue_work', {
    ...input,
    op: 'reassign',
    worker: backup.member,
  });
  await assert.rejects(planner.tool('continue_work', input));
  await assert.rejects(compare(now.revision));
  const live = { ...input, plan_id: moved.plan_id };
  assert.equal((await planner.tool('continue_work', live)).worker, backup.member);
  await planner.tool('continue_work', { ...live, op: 'withdraw' });
  await assert.rejects(planner.tool('continue_work', live));
  const plain = await planner.tool('continue_work', prepare);
  const defaults = await planner.tool('continue_work', { ...input, plan_id: plain.plan_id });
  assert.deepEqual(defaults.requirements, { task_type: 'implementation', difficulty: 'standard' });
  assert.ok(defaults.members.every((r: Row) => r.submissions === 0));
});

test('the owner redirects only a selected unused plan and keeps both pauses and input evidence', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-owner-change-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare, wait } = await continuationProject(hub);
  const next = await hub.invite('New worker', 'worker');
  const stranger = await hub.invite('Another team', 'worker');
  const department = prepare.department;
  await hub.owner({ op: 'capacity', department, capacity: 2, version: 0 });
  await lead.act({ op: 'staff', department, member: next.member });
  const old = await lead.act({
    op: 'create',
    title: 'Existing work',
    acceptance: 'Check total',
    writes: [],
    department,
    worker: worker.member,
  });
  const input = old.receipt?.id;
  assert.ok(input);
  await worker.act({ op: 'start', id: input, version: 1 });
  const data = {
    ...prepare,
    depends_on: [input],
    constraints: ['Keep approved pages'],
    writes: ['layout'],
    requirements: { task_type: 'testing', difficulty: 'routine' },
  };
  const first = await lead.tool('continue_work', data);
  await lead.tool('continue_work', { op: 'hold', member_id: lead.member, plan_id: first.plan_id });
  const another = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Another source' }],
    })
  ).items[1];
  await lead.tool('continue_work', {
    ...prepare,
    item: another.id,
    expected_updated_at: another.updated_at,
  });
  const controls = 'rooms/general/upcoming-work/owner';
  const redirect = 'rooms/general/upcoming-work/reassign';
  const owner = 'local-company-owner';
  const header = 'X-Hakengaisya-Owner';
  type Row = { reference: string; worker: string; owner_held: boolean; lead_held: boolean };
  const list = async () =>
    (await hub.request<{ items: Row[] }>(controls, 'GET', undefined, owner, header)).items;
  const hold = async (row: Row, held: boolean) =>
    hub.request(controls, 'POST', { reference: row.reference, hold: held }, owner, header);
  await hold((await list())[0], true);
  const before = await hub.owner();
  const [origin, other] = await list();
  const edit = { reference: origin.reference, worker: next.member, revision: before.revision };
  const move = (change: object = {}, key = owner) =>
    hub.request(redirect, 'POST', { ...edit, ...change }, key, header);
  for (const key of [lead.token, worker.token, next.token]) await assert.rejects(move({}, key));
  await assert.rejects(hub.request(redirect, 'POST', edit));
  for (const invalid of [
    { worker: stranger.member },
    { worker: worker.member },
    { revision: before.revision - 1 },
    { revision: 0 },
    { hold: false },
    { writes: [] },
  ]) {
    await assert.rejects(move(invalid));
  }
  await next.tool('set_status', { member_id: next.member, status: 'offline' });
  await assert.rejects(move());
  await next.tool('set_status', { member_id: next.member, status: 'online' });
  await hub.request('rooms/general', 'PATCH', { paused: true });
  await assert.rejects(move());
  await hub.request('rooms/general', 'PATCH', { paused: false });
  assert.deepEqual(await list(), [origin, other]);
  assert.deepEqual(await move(), { worker: next.member });
  await assert.rejects(move({ worker: lead.member }));
  const [changed, sibling] = await list();
  assert.equal(changed.worker, next.member);
  assert.ok(changed.owner_held && changed.lead_held);
  assert.deepEqual(sibling, other);
  assert.deepEqual((await hub.owner()).board.jobs, before.board.jobs);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const original = await hub.join('Reviewer', worker.token);
  const backup = await hub.join('New worker', next.token);
  assert.equal((await list())[0].reference, changed.reference);
  await hold(changed, false);
  const plans = (await planner.tool('continue_work', { op: 'plans', member_id: planner.member }))
    .plans;
  assert.equal(plans[0].held, true);
  await planner.tool('continue_work', {
    op: 'resume',
    member_id: planner.member,
    plan_id: plans[0].plan_id,
  });
  await original.act({
    op: 'submit',
    id: input,
    version: 2,
    result: 'Ready',
    evidence: 'All pages',
  });
  await planner.act({ op: 'accept', id: input, version: 3, note: 'OK', evidence: 'Confirmed' });
  const assigned = (await wait(planner, true)).continuation;
  assert.equal(assigned.action, 'assigned');
  const task = (await backup.inbox()).items.find((i: { id: string }) => i.id === assigned.task);
  assert.deepEqual(task.depends_on, [input]);
  assert.deepEqual(task.requirements, data.requirements);
  const started = await backup.act({ op: 'start', id: task.id, version: task.version });
  assert.deepEqual(started.dispatch?.constraints, data.constraints);
  assert.deepEqual(started.dispatch?.writes, data.writes);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 1);
});

test('only the local owner controls the owner pause and it does not clear a lead pause', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-owner-pause-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare, wait } = await continuationProject(hub);
  const owner = 'local-company-owner';
  const header = 'X-Hakengaisya-Owner';
  const endpoint = 'rooms/general/upcoming-work/owner';
  type Control = {
    reference: string;
    owner_held: boolean;
    lead_held: boolean;
    title: string;
    source_title: string;
    todo_title: string;
    reason: string;
  };
  const controls = async () =>
    (await hub.request<{ items: Control[] }>(endpoint, 'GET', undefined, owner, header)).items;
  const change = (lane: Control, hold: boolean) =>
    hub.request(endpoint, 'POST', { reference: lane.reference, hold }, owner, header);
  const first = await lead.tool('continue_work', prepare);
  const other = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Another delivery' }],
    })
  ).items[1];
  const ordered = await lead.tool('continue_work', {
    ...prepare,
    item: other.id,
    expected_updated_at: other.updated_at,
  });
  const before = await hub.owner();
  const initial = await controls();
  assert.equal(initial[0].title, initial[1].title);
  assert.notEqual(initial[0].source_title, initial[1].source_title);
  assert.notEqual(initial[0].reference, initial[1].reference);
  assert.doesNotMatch(JSON.stringify(initial), /plan_id|details|acceptance|writes|session_id/);
  for (const key of [lead.token, worker.token]) {
    await assert.rejects(hub.request(endpoint, 'GET', undefined, key, header));
    await assert.rejects(
      hub.request(endpoint, 'POST', { reference: initial[0].reference, hold: true }, key, header),
    );
  }
  await assert.rejects(
    hub.request(endpoint, 'POST', { reference: initial[0].reference, hold: true }),
  );
  await assert.rejects(
    hub.request(
      endpoint,
      'POST',
      { reference: initial[0].reference, hold: true, worker: worker.member },
      owner,
      header,
    ),
  );
  assert.deepEqual(await change(initial[0], true), { owner_held: true });
  await assert.rejects(change(initial[0], false));
  const paused = await controls();
  assert.equal(paused[0].owner_held, true);
  assert.deepEqual(paused[1], initial[1]);
  assert.equal((await hub.owner()).revision, before.revision);
  await hub.stop();
  hub = await launch(db);
  await hub.join('Reviewer', worker.token);
  const planner = await hub.join('Planner', lead.token);
  const plans = async () =>
    (await planner.tool('continue_work', { op: 'plans', member_id: planner.member })).plans;
  const held = (await plans())[0];
  assert.equal(held.reason, 'owner_held');
  assert.equal(held.owner_held, true);
  assert.notEqual(held.plan_id, first.plan_id);
  const op = (op: string, plan_id: string) =>
    planner.tool('continue_work', { op, plan_id, member_id: planner.member });
  await assert.rejects(op('withdraw', held.plan_id));
  await assert.rejects(op('resume', held.plan_id));
  const both = await op('hold', held.plan_id);
  await assert.rejects(change(paused[0], false));
  const step = (await wait(planner, true)).continuation;
  assert.equal(step.action, 'assigned');
  assert.equal(step.plan_id, ordered.plan_id);
  const now = await controls();
  assert.equal(now.length, 1);
  assert.equal(now[0].owner_held, true);
  assert.equal(now[0].lead_held, true);
  const active = await hub.owner();
  await change(now[0], false);
  assert.deepEqual((await hub.owner()).board.jobs, active.board.jobs);
  const remaining = (await plans())[0];
  assert.equal(remaining.held, true);
  assert.equal(remaining.reason, 'plan_held');
  await assert.rejects(op('resume', both.plan_id));
  await op('resume', remaining.plan_id);
  assert.equal((await plans())[0].reason, 'todo_pending');
  const items = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(items.length, 1);
  assert.equal(items[0].source.id, other.id);
});

test('a goal impact preview distinguishes current and earlier plans without rewriting paused work', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare } = await continuationProject(hub);
  const peer = await hub.invite('Other lead');
  const plans = () => lead.tool('continue_work', { op: 'plans', member_id: lead.member });
  const initial = await lead.tool('continue_work', { ...prepare, writes: ['private-path'] });
  const task = await lead.act({
    op: 'create',
    title: 'Existing',
    department: prepare.department,
    worker: worker.member,
    acceptance: 'Checked',
    writes: [],
  });
  const active = task.board.jobs[0];
  const changeGoal = async (version: number) =>
    hub.owner({
      op: 'revise_goal',
      goal: {
        version,
        objective: `Edition ${version + 1}`,
        reason: 'Updated scope',
        constraints: [],
        criteria: [],
        decisions: [],
      },
    });
  await changeGoal(1);
  const dept = (
    await lead.act({ op: 'department', title: 'Copy', member: lead.member, capacity: 1 })
  ).receipt?.id;
  assert.ok(dept);
  const input = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Private copy notes' }],
    })
  ).items[1];
  const second = await lead.tool('continue_work', {
    ...prepare,
    item: input.id,
    expected_updated_at: input.updated_at,
    department: dept,
    worker: lead.member,
  });
  await lead.tool('continue_work', { op: 'hold', plan_id: second.plan_id, member_id: lead.member });
  const owner = 'local-company-owner',
    header = 'X-Hakengaisya-Owner';
  const endpoint = 'rooms/general/upcoming-work';
  const controls = await hub.request<{ items: { reference: string }[] }>(
    `${endpoint}/owner`,
    'GET',
    undefined,
    owner,
    header,
  );
  await hub.request(
    `${endpoint}/owner`,
    'POST',
    { reference: controls.items[1].reference, hold: true },
    owner,
    header,
  );
  const prior = await plans();
  const { revision } = await hub.owner();
  const path = `${endpoint}?impact=goal&version=2&revision=${revision}`;
  const read = (query = path) => hub.request(query, 'GET', undefined, owner, header);
  const report = await read();
  assert.deepEqual(report, {
    room: 'general',
    goal: 2,
    revision,
    plans: [
      { title: prepare.title, department: prepare.department, goal: 1 },
      { title: prepare.title, department: dept, goal: 2, owner_held: true, lead_held: true },
    ],
  });
  for (const text of [
    prepare.details,
    prepare.acceptance,
    initial.plan_id,
    second.plan_id,
    'private-path',
    input.id,
    input.title,
    lead.member,
    worker.member,
  ]) {
    assert.ok(!JSON.stringify(report).includes(text));
  }
  for (const key of [lead.token, worker.token, peer.token, owner])
    await assert.rejects(hub.request(path, 'GET', undefined, key));
  await assert.rejects(read(path.replace('version=2', 'version=1')));
  await assert.rejects(read(`${path}&version=3`));
  assert.deepEqual(await plans(), prior);
  assert.equal((await hub.owner()).revision, revision);
  await changeGoal(2);
  await assert.rejects(read());
  const updated = await plans();
  assert.deepEqual(updated.plans, [
    { ...prior.plans[0], goal_version: 1, current_goal: 3 },
    { ...prior.plans[1], goal_version: 2, current_goal: 3 },
  ]);
  assert.equal(prior.plans[0].current_goal, 2);
  assert.equal(prior.plans[1].current_goal, undefined);
  assert.equal(updated.plans[0].reason, 'scope_changed');
  assert.equal(updated.plans[1].reason, 'owner_held');
  assert.deepEqual((await hub.owner()).board.jobs[0], active);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
});

test('earlier upcoming goals survive restart and remain visible only to current managers', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-saved-goals-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, todo } = await continuationProject(hub);
  const other = await hub.invite('Another lead');
  const first = await lead.tool('continue_work', prepare);
  const held = await lead.tool('continue_work', {
    op: 'hold',
    member_id: lead.member,
    plan_id: first.plan_id,
  });
  await hub.owner({
    op: 'revise_goal',
    goal: {
      version: 1,
      objective: 'Private new goal',
      reason: 'Private reason',
      constraints: [],
      criteria: [],
      decisions: [],
    },
  });
  type Preview = { goal_version?: number; current_goal?: number; reason: string };
  const read = async (key = lead.token) =>
    (await hub.request<{ items: Preview[] }>('rooms/general/upcoming-work', 'GET', undefined, key))
      .items;
  const topology = async (key: string) =>
    (
      await hub.request<{ rooms: { room: string; upcoming?: Preview[] }[] }>(
        'work-topology?server_id=home',
        'GET',
        undefined,
        key,
      )
    ).rooms.find((r) => r.room === 'general')?.upcoming;
  const visible = await read();
  assert.equal(visible.length, 1);
  assert.equal(visible[0].reason, 'plan_held');
  assert.equal(visible[0].goal_version, 1);
  assert.equal(visible[0].current_goal, 2);
  assert.doesNotMatch(
    JSON.stringify(visible),
    /Private new goal|Private reason|plan_id|writes|acceptance|details/,
  );
  assert.deepEqual(await topology(lead.token), visible);
  assert.deepEqual(await topology('local-company-owner'), visible);
  assert.deepEqual(await read(other.token), []);
  assert.equal(await topology(worker.token), undefined);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  await hub.join('Reviewer', worker.token);
  const after = await planner.tool('continue_work', { op: 'plans', member_id: planner.member });
  assert.equal(after.plans[0].plan_id, held.plan_id);
  assert.deepEqual(await read(), visible);
  await assert.rejects(
    planner.tool('continue_work', {
      op: 'resume',
      member_id: planner.member,
      plan_id: held.plan_id,
    }),
  );
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
});

test('impact includes each visible pending plan once and leaves downstream work alone', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, worker, source, prepare, todo } = await continuationProject(hub);
  const peer = await hub.invite('Other lead');
  await lead.act({ op: 'department', title: 'Sales', member: peer.member, capacity: 1 });
  const create = async (title: string, depends_on: string[] = []) => {
    const id = (
      await lead.act({
        op: 'create',
        department: prepare.department,
        title,
        acceptance: 'Task check',
        writes: [],
        depends_on,
      })
    ).receipt?.id;
    assert.ok(id);
    return id;
  };
  const root = await create('First proof');
  const left = await create('Pages', [root]);
  const right = await create('Cover', [root]);
  const last = await create('Assemble', [left, right]);
  const unrelated = await create('Not affected');
  const entries = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [
        { op: 'add', title: 'Another' },
        { op: 'add', title: 'Independent' },
      ],
    })
  ).items;
  const direct = await lead.tool('continue_work', {
    ...prepare,
    depends_on: [last, root],
    writes: ['private-path'],
  });
  const indirect = await lead.tool('continue_work', {
    ...prepare,
    item: entries[1].id,
    expected_updated_at: entries[1].updated_at,
    depends_on: [left, right, last],
  });
  await lead.tool('continue_work', {
    ...prepare,
    item: entries[2].id,
    expected_updated_at: entries[2].updated_at,
    title: 'Other plan',
    depends_on: [unrelated],
  });
  await lead.tool('continue_work', {
    op: 'hold',
    member_id: lead.member,
    plan_id: indirect.plan_id,
  });
  const board = await hub.owner();
  const read = () => lead.tool('continue_work', { op: 'plans', member_id: lead.member });
  const plans = await read();
  const header = 'X-Hakengaisya-Owner';
  const local = 'local-company-owner';
  const query = (task: string, revision = board.revision) =>
    `rooms/general/upcoming-work?impact=${task}&version=1&revision=${revision}`;
  const report = (task: string) =>
    hub.request<{ plans: { title: string; depth: number; via: string; lead_held?: boolean }[] }>(
      query(task),
      'GET',
      undefined,
      local,
      header,
    );
  const preview = await report(root);
  assert.deepEqual(preview.plans, [
    { title: prepare.title, worker: worker.member, depth: 1, via: root },
    { title: prepare.title, worker: worker.member, depth: 2, via: left, lead_held: true },
  ]);
  assert.deepEqual(await hub.request(query(root), 'GET', undefined, lead.token), preview);
  for (const hidden of [
    prepare.details,
    prepare.acceptance,
    direct.plan_id,
    indirect.plan_id,
    'private-path',
    'Other plan',
    'source_room',
    'todo_room',
    'session_id',
  ]) {
    assert.ok(!JSON.stringify(preview).includes(hidden));
  }
  for (const key of [peer.token, worker.token, local])
    await assert.rejects(hub.request(query(root), 'GET', undefined, key));
  for (const route of [
    `${query(root)}&version=1`,
    `${query(root)}&other=unexpected`,
    query(root, board.revision + 1),
    query(root).replace('version=1', 'version=2'),
  ]) {
    await assert.rejects(hub.request(route, 'GET', undefined, local, header));
  }
  assert.deepEqual(await read(), plans);
  assert.equal((await hub.owner()).revision, board.revision);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
  await lead.act({ op: 'cancel', id: root, version: 1, note: 'Retire proof' });
  await assert.rejects(report(root));
  const after = await read();
  assert.deepEqual(
    after.plans.map((p: { plan_id: string }) => p.plan_id),
    plans.plans.map((p: { plan_id: string }) => p.plan_id),
  );
  assert.equal(after.plans[1].held, true);
});

test('only the local owner resolves a pending Todo by current position and exact plan', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, worker, todo, prepare } = await continuationProject(hub);
  const header = 'X-Hakengaisya-Owner',
    owner = 'local-company-owner';
  const endpoint = 'rooms/general/upcoming-work';
  const update = async (changes: object[]) =>
    (await lead.tool('update_roadmap', { room: todo, changes })).items;
  const [a, b] = await update([
    { op: 'add', title: 'Proof' },
    { op: 'add', title: 'Proof' },
  ]);
  await lead.tool('continue_work', prepare);
  const list = async () =>
    (
      await hub.request<{ items: { reference: string; reason: string }[] }>(
        `${endpoint}/owner`,
        'GET',
        undefined,
        owner,
        header,
      )
    ).items[0];
  const current = await list();
  const { reference } = current;
  const before = await hub.owner();
  const revision = before.revision;
  const query = (key = owner, patch: object = {}) =>
    hub.request(`${endpoint}/todo`, 'POST', { reference, revision, ...patch }, key, header);
  const result = (item: string) => ({ project: 'general', reference, revision, room: todo, item });
  assert.deepEqual(await query(), result(a.id));
  for (const key of [lead.token, worker.token]) await assert.rejects(query(key));
  for (const bad of [
    { revision: revision + 1 },
    { reference: 'b'.repeat(64) },
    { item: a.id },
    { room: todo },
  ])
    await assert.rejects(query(owner, bad));
  await update([
    {
      op: 'move',
      id: b.id,
      phase: '',
      before_id: a.id,
      expected_order: [a.id, b.id],
      expected_updated_at: b.updated_at,
    },
  ]);
  assert.deepEqual(await query(), result(b.id));
  assert.deepEqual(await list(), current);
  await update([{ op: 'update', id: b.id, status: 'done' }]);
  assert.deepEqual(await query(), result(a.id));
  await update([{ op: 'update', id: a.id, status: 'done' }]);
  await assert.rejects(query());
  assert.equal((await list()).reason, 'ready');
  assert.equal((await hub.owner()).revision, revision);
});

test('holding one prepared delivery survives restart and leaves its sibling eligible', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-plan-hold-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare, wait } = await continuationProject(hub);
  const peer = await hub.invite('Other lead');
  await lead.act({ op: 'department', member: peer.member, title: 'Outside team', capacity: 1 });
  const initial = {
    ...prepare,
    writes: ['proof'],
    constraints: ['Keep all signatures'],
    requirements: { task_type: 'testing', difficulty: 'routine' },
  };
  const ready = await lead.tool('continue_work', initial);
  const request = { op: 'hold', member_id: lead.member, plan_id: ready.plan_id };
  for (const seat of [worker, peer])
    await assert.rejects(seat.tool('continue_work', { ...request, member_id: seat.member }));
  for (const invalid of [
    { worker: worker.member },
    { title: 'Wrong' },
    { writes: [] },
    { after_plan: ready.plan_id },
    { plan_id: '' },
  ]) {
    await assert.rejects(lead.tool('continue_work', { ...request, ...invalid }));
  }
  const before = (await hub.owner()).revision;
  const paused = await lead.tool('continue_work', request);
  assert.equal(paused.action, 'held');
  assert.equal(paused.reason, 'plan_held');
  assert.notEqual(paused.plan_id, ready.plan_id);
  assert.equal((await lead.tool('continue_work', initial)).plan_id, paused.plan_id);
  await assert.rejects(lead.tool('continue_work', request));
  await assert.rejects(lead.tool('continue_work', { ...request, op: 'resume' }));
  assert.equal((await wait(lead, true)).continuation.reason, 'plan_held');
  assert.equal((await hub.owner()).revision, before);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
  const other = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Independent source' }],
    })
  ).items[1];
  const second = await lead.tool('continue_work', {
    ...prepare,
    item: other.id,
    expected_updated_at: other.updated_at,
    title: 'Cover proof',
  });
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const employee = await hub.join('Reviewer', worker.token);
  const inspect = () => planner.tool('continue_work', { op: 'plans', member_id: planner.member });
  const plans = (await inspect()).plans;
  assert.equal(plans[0].held, true);
  assert.equal(plans[0].plan_id, paused.plan_id);
  assert.equal(plans[1].held, undefined);
  const queue = await hub.request<{ items: { reason: string }[] }>(
    'rooms/general/upcoming-work',
    'GET',
    undefined,
    lead.token,
  );
  assert.deepEqual(
    queue.items.map((i) => i.reason),
    ['plan_held', 'ready'],
  );
  assert.doesNotMatch(JSON.stringify(queue), /plan_id|source_room|todo_room|Keep all signatures/);
  const step = (await wait(planner, true)).continuation;
  assert.equal(step.plan_id, second.plan_id);
  assert.equal(step.action, 'assigned');
  const active = await hub.owner();
  const resume = await planner.tool('continue_work', {
    op: 'resume',
    member_id: planner.member,
    plan_id: paused.plan_id,
  });
  assert.equal(resume.action, 'resumed');
  assert.notEqual(resume.plan_id, paused.plan_id);
  assert.deepEqual((await hub.owner()).board.jobs, active.board.jobs);
  assert.equal((await inspect()).plans[0].reason, 'todo_pending');
  await employee.act({ op: 'start', id: step.task, version: 1 });
  await employee.act({
    op: 'submit',
    id: step.task,
    version: 2,
    result: 'Cover',
    evidence: 'All marks',
  });
  await planner.act({ op: 'accept', id: step.task, version: 3, note: 'Pass', evidence: 'Signed' });
  const next = (await wait(planner, true)).continuation;
  assert.equal(next.action, 'assigned');
  assert.equal(next.plan_id, resume.plan_id);
  const started = await employee.act({ op: 'start', id: next.task, version: next.version });
  assert.deepEqual(started.dispatch?.constraints, initial.constraints);
  assert.deepEqual(started.dispatch?.writes, initial.writes);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 2);
  await assert.rejects(planner.tool('continue_work', { ...request, plan_id: resume.plan_id }));
});

test('a planner redirects an unused brief without moving its queue position or starting work', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-reassign-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, source, todo, wait } = await continuationProject(hub);
  const second = await hub.invite('Replacement', 'worker');
  const outsider = await hub.invite('Different employee', 'worker');
  const peer = await hub.invite('Other lead');
  const department = prepare.department;
  await hub.owner({ op: 'capacity', department, capacity: 2, version: 0 });
  await lead.act({ op: 'staff', department, member: second.member });
  await lead.act({ op: 'department', title: 'Independent', member: peer.member, capacity: 1 });
  const checked = await lead.act({
    op: 'create',
    department,
    worker: worker.member,
    title: 'Base proof',
    acceptance: 'Ready',
    writes: [],
  });
  const input = checked.receipt?.id;
  assert.ok(input);
  await worker.act({ op: 'start', id: input, version: 1 });
  await worker.act({ op: 'submit', id: input, version: 2, result: 'Catalog', evidence: 'Totals' });
  const brief = {
    ...prepare,
    depends_on: [input],
    writes: ['layout'],
    constraints: ['Keep signatures'],
    requirements: { task_type: 'testing', difficulty: 'routine' },
  };
  const first = await lead.tool('continue_work', brief);
  const other = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Second delivery' }],
    })
  ).items[1];
  const next = await lead.tool('continue_work', {
    ...prepare,
    title: 'Later',
    item: other.id,
    expected_updated_at: other.updated_at,
  });
  const change = {
    op: 'reassign',
    member_id: lead.member,
    plan_id: first.plan_id,
    worker: second.member,
  };
  const move = (extra: object = {}) => lead.tool('continue_work', { ...change, ...extra });
  await assert.rejects(peer.tool('continue_work', { ...change, member_id: peer.member }));
  await assert.rejects(second.tool('continue_work', { ...change, member_id: second.member }));
  for (const invalid of [
    { worker: worker.member },
    { worker: outsider.member },
    { worker: '' },
    { plan_id: '' },
    { writes: [] },
    { department },
    { title: 'Other' },
    { constraints: [] },
    { depends_on: [] },
    { after_plan: first.plan_id },
  ]) {
    await assert.rejects(move(invalid));
  }
  const access = (
    await hub.request<{ self: { id: string } }>('directory', 'GET', undefined, second.token)
  ).self.id;
  const restricted = await hub.request<{ id: string; revision: number }>('groups', 'POST', {
    server_id: 'home',
    name: 'Review only',
    color: 'green',
    access_ids: [access],
    work: ['review'],
  });
  await assert.rejects(move());
  await hub.request(`groups/${restricted.id}`, 'PATCH', { ...restricted, work: ['execute'] });
  await worker.tool('set_status', { member_id: worker.member, status: 'offline' });
  const before = await hub.owner();
  const moved = await move();
  assert.equal(moved.action, 'reassigned');
  assert.notEqual(moved.plan_id, first.plan_id);
  await assert.rejects(move());
  assert.equal(
    (await lead.tool('continue_work', { ...brief, worker: second.member })).plan_id,
    moved.plan_id,
  );
  assert.equal((await hub.owner()).revision, before.revision);
  const held = (await lead.tool('continue_work', { op: 'plans', member_id: lead.member })).plans;
  assert.deepEqual(
    held.map((p: { plan_id: string; worker: string; reason: string }) => [
      p.plan_id,
      p.worker,
      p.reason,
    ]),
    [
      [moved.plan_id, second.member, 'input_pending'],
      [next.plan_id, worker.member, 'worker_unavailable'],
    ],
  );
  assert.deepEqual((await lead.tool('read_roadmap', { room: todo })).items, []);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const replacement = await hub.join('Replacement', second.token);
  await planner.act({ op: 'accept', id: input, version: 3, note: 'OK', evidence: 'Verified' });
  const run = (await wait(planner, true)).continuation;
  assert.equal(run.plan_id, moved.plan_id);
  assert.equal(run.action, 'assigned');
  const offer = (await replacement.inbox()).items.find((v: { id: string }) => v.id === run.task);
  assert.deepEqual(offer.depends_on, [input]);
  assert.deepEqual(offer.requirements, brief.requirements);
  const active = await replacement.act({ op: 'start', id: run.task, version: offer.version });
  assert.deepEqual(active.dispatch?.writes, brief.writes);
  assert.deepEqual(active.dispatch?.constraints, brief.constraints);
  await assert.rejects(
    planner.tool('continue_work', { ...change, plan_id: moved.plan_id, worker: worker.member }),
  );
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 1);
  assert.equal((await hub.owner()).board.jobs.length, 2);
});

test('a lead can inspect a checklist and a specific item outside the quiet shortlist', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-focused-plan-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare, wait } = await continuationProject(hub);
  await worker.tool('set_status', { member_id: worker.member, status: 'offline' });
  type Candidate = { item: string; room: string; title: string; updated_at: string };
  const lists: { room: string; items: { id: string; updated_at: string }[] }[] = [];
  for (let i = 0; i < 9; i++) {
    const room = (
      await hub.request<{ room: { slug: string } }>('channels', 'POST', {
        key: `print${i}`,
        title: `Print ${i}`,
        channel_type: 'roadmap',
        members: [lead.member],
      })
    ).room.slug;
    const changes = [1, 2, 3, 4, 5, 6].map((j) => ({
      op: 'add',
      title: `Review ${j}`,
      details: 'Private research\n[ ] Cover',
    }));
    const { items } = await lead.tool('update_roadmap', { room, changes });
    lists.push({ room, items });
  }
  const inspect = { op: 'inspect', member_id: lead.member };
  const initial = await lead.tool('continue_work', inspect);
  assert.equal(initial.candidates.length, 8);
  const outside = lists.find(
    (list) => !initial.candidates.some((c: Candidate) => c.room === list.room),
  );
  assert.ok(outside);
  const { room, items } = outside;
  const scoped = { ...inspect, source_room: room };
  const picked = { ...scoped, item: items[5].id };
  const page = await lead.tool('continue_work', scoped);
  assert.deepEqual(
    page.candidates.map((c: Candidate) => c.item),
    items.slice(0, 4).map((i) => i.id),
  );
  const exact = await lead.tool('continue_work', picked);
  assert.equal(exact.action, 'plan');
  assert.equal(exact.candidates.length, 1);
  assert.equal(exact.candidates[0].item, picked.item);
  assert.equal(exact.candidates[0].room, room);
  assert.equal(exact.candidates[0].updated_at, items[5].updated_at);
  assert.equal(exact.candidates[0].needs_scope, true);
  assert.doesNotMatch(JSON.stringify(exact), /Private research/);
  const pinned = { ...picked, expected_updated_at: items[5].updated_at };
  assert.deepEqual(await lead.tool('continue_work', pinned), exact);
  for (const args of [
    { ...inspect, item: picked.item },
    { ...scoped, expected_updated_at: items[5].updated_at },
    { ...picked, op: 'advance' },
    { ...scoped, item: null },
    { ...scoped, item: '   ' },
    { ...inspect, source_room: '' },
    { ...inspect, source_room: null },
    { ...picked, expected_updated_at: null },
    { ...picked, writes: [] },
  ]) {
    await assert.rejects(lead.tool('continue_work', args));
  }
  await assert.rejects(worker.tool('continue_work', { ...picked, member_id: worker.member }));
  assert.deepEqual((await wait(lead, true)).continuation, initial);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  assert.deepEqual(await planner.tool('continue_work', pinned), exact);
  await planner.tool('update_roadmap', {
    room,
    changes: [{ op: 'update', id: picked.item, title: 'Current revision' }],
  });
  const stale = await planner.tool('continue_work', pinned);
  assert.equal(stale.candidates, undefined);
  assert.equal(
    (await planner.tool('continue_work', picked)).candidates[0].title,
    'Current revision',
  );
  const prepared = await planner.tool('continue_work', prepare);
  await assert.rejects(
    planner.tool('continue_work', { ...scoped, op: 'withdraw', plan_id: prepared.plan_id }),
  );
  const held = await planner.tool('continue_work', picked);
  assert.equal(held.action, 'held');
  assert.equal(held.plan_id, prepared.plan_id);
  assert.equal(held.candidates[0].item, picked.item);
  await hub.join('Reviewer', worker.token);
  await assert.rejects(planner.tool('continue_work', { ...picked, op: 'advance' }));
  await assert.rejects(
    planner.tool('continue_work', { ...inspect, op: 'advance', source_room: null }),
  );
  const ready = await planner.tool('continue_work', picked);
  assert.equal(ready.action, 'advance');
  assert.equal(ready.plan_id, prepared.plan_id);
  assert.equal(ready.candidates, undefined);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  assert.equal((await planner.tool('read_roadmap', { room: source })).items[0].id, prepare.item);
});

test('planning suggestions keep checklist order across a first wait and reconnect', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-order-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, blockedList, prepare, wait } = await continuationProject(hub);
  const brief = await lead.tool('continue_work', prepare);
  await worker.tool('set_status', { member_id: worker.member, status: 'offline' });
  type Draft = { item: string };
  const lists: { room: string; items: { id: string; updated_at: string }[] }[] = [];
  for (const title of ['Zinc', 'Alpha', 'Beta']) {
    const room = (
      await hub.request<{ room: { slug: string } }>('channels', 'POST', {
        key: title.toLowerCase(),
        title,
        channel_type: 'roadmap',
        members: [lead.member],
      })
    ).room.slug;
    const changes = [1, 2, 3, 4, 5].map((i) => ({ op: 'add', title: title + i }));
    const { items } = await lead.tool('update_roadmap', { room, changes });
    lists.push({ room, items });
  }
  lists.sort((a, b) => (a.room === b.room ? 0 : a.room < b.room ? -1 : 1));
  const inspect = (seat: Pick<typeof lead, 'tool' | 'member'>) =>
    seat.tool('continue_work', { op: 'inspect', member_id: seat.member });
  const before = await inspect(lead);
  assert.equal(before.plan_id, brief.plan_id);
  assert.equal(before.reason, 'worker_unavailable');
  const ids = (items: Draft[]) => items.map((c) => c.item);
  assert.deepEqual(
    ids(before.candidates),
    [0, 1, 2].flatMap((index) => lists.map((list) => list.items[index].id)).slice(0, 8),
  );
  assert.deepEqual((await lead.inbox()).continuation, before);
  for (let i = 0; i < 2; i++) assert.deepEqual((await wait(lead, true)).continuation, before);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  assert.deepEqual((await wait(planner, true)).continuation, before);
  const { room, items } = lists[0];
  const last = items[4];
  await planner.tool('update_roadmap', {
    room,
    changes: [
      {
        op: 'move',
        id: last.id,
        phase: '',
        before_id: items[0].id,
        expected_order: items.map((i) => i.id),
        expected_updated_at: last.updated_at,
      },
    ],
  });
  const moved = await inspect(planner);
  assert.deepEqual(ids(moved.candidates), [
    last.id,
    lists[1].items[0].id,
    lists[2].items[0].id,
    items[0].id,
    lists[1].items[1].id,
    lists[2].items[1].id,
    items[1].id,
    lists[1].items[2].id,
  ]);
  assert.deepEqual((await wait(planner, true)).continuation, moved);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  for (const room of [todo, blockedList])
    assert.equal((await planner.tool('read_roadmap', { room })).items.length, 0);
  assert.equal((await planner.tool('read_roadmap', { room: source })).items[0].id, prepare.item);
});

test('a quiet lead keeps actionable work first but a sibling without executors cannot starve a ready plan', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-queue-priority-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, wait, todo } = await continuationProject(hub);
  const empty = (
    await lead.act({ op: 'department', title: 'Text', member: lead.member, capacity: 1 })
  ).receipt?.id;
  assert.ok(empty);
  const seat = (
    await hub.request<{ self: { id: string } }>('directory', 'GET', undefined, lead.token)
  ).self.id;
  const roles = ['plan', 'dispatch', 'review'];
  const group = await hub.request<{ id: string; revision: number }>('groups', 'POST', {
    server_id: 'home',
    name: 'Planning only',
    color: 'blue',
    work: roles,
    access_ids: [seat],
  });
  const queued = (
    await lead.act({
      op: 'create',
      title: 'Edit pages',
      acceptance: 'Proof',
      writes: ['text'],
      department: empty,
    })
  ).receipt?.id;
  assert.ok(queued);
  const openTodo = (
    await lead.tool('update_roadmap', {
      room: todo,
      changes: [{ op: 'add', title: 'Previously scheduled print check' }],
    })
  ).items[0];
  const draft = { ...prepare, writes: ['art'] };
  const saved = await lead.tool('continue_work', draft);
  const inspect = { op: 'inspect', member_id: lead.member };
  const preview = async (key: string) =>
    (
      await hub.request<{ items: { reason: string; task?: string }[] }>(
        'rooms/general/upcoming-work',
        'GET',
        undefined,
        key,
      )
    ).items[0];
  const scheduled = await lead.tool('continue_work', inspect);
  assert.equal(scheduled.action, 'dispatch_existing');
  assert.equal(scheduled.reason, 'todo_pending');
  assert.equal(scheduled.plan_id, saved.plan_id);
  assert.equal(scheduled.todo, openTodo.id);
  assert.equal(scheduled.task, undefined);
  assert.equal(scheduled.candidates, undefined);
  assert.deepEqual((await lead.inbox()).continuation, scheduled);
  assert.deepEqual((await wait(lead, true)).continuation, scheduled);
  assert.equal((await preview(lead.token)).reason, 'todo_pending');
  assert.equal((await preview('local-company-owner')).reason, 'todo_pending');
  const active = await hub.request<{ id: string; revision: number }>(
    `groups/${group.id}`,
    'PATCH',
    { ...group, work: [...roles, 'execute'] },
  );
  assert.equal((await lead.tool('continue_work', { ...inspect, op: 'advance' })).task, queued);
  assert.equal((await preview(lead.token)).task, queued);
  await hub.request(`groups/${group.id}`, 'PATCH', { ...active, work: roles });
  const extra = await hub.invite('Editor', 'worker');
  await lead.act({ op: 'staff', department: empty, member: extra.member });
  assert.equal((await lead.tool('continue_work', inspect)).task, queued);
  await extra.tool('set_status', { member_id: extra.member, status: 'offline' });
  assert.deepEqual(await lead.tool('continue_work', inspect), scheduled);
  const overlap = (
    await lead.act({
      op: 'create',
      title: 'Check figures',
      acceptance: 'Print',
      department: empty,
      writes: ['art/figures'],
    })
  ).receipt?.id;
  assert.ok(overlap);
  assert.equal((await preview(lead.token)).task, overlap);
  const conflict = await lead.tool('continue_work', { ...inspect, op: 'advance' });
  assert.equal(conflict.action, 'dispatch_existing');
  assert.equal(conflict.task, overlap);
  assert.equal(conflict.todo, undefined);
  assert.deepEqual((await lead.tool('read_roadmap', { room: todo })).items, [openTodo]);
  await lead.act({ op: 'cancel', id: overlap, version: 1, note: 'Remove overlap' });
  const input = (
    await lead.act({
      op: 'create',
      title: 'Prepare proof',
      acceptance: 'File',
      department: prepare.department,
      writes: [],
      worker: worker.member,
    })
  ).receipt?.id;
  assert.ok(input);
  await worker.act({ op: 'start', id: input, version: 1 });
  await worker.act({ op: 'submit', id: input, version: 2, result: 'Proof', evidence: 'OK' });
  await lead.act({ op: 'accept', id: input, version: 3, note: 'OK', evidence: 'Checked' });
  const handoff = await lead.act({
    op: 'handoff',
    id: input,
    version: 4,
    department: empty,
    title: 'Check proof',
    acceptance: 'Review',
    writes: ['copy'],
  });
  const offer = handoff.board.jobs.at(-1);
  assert.ok(offer);
  assert.equal((await preview(lead.token)).task, offer.id);
  const underReview = (
    await lead.act({
      op: 'create',
      department: prepare.department,
      title: 'Edit captions',
      acceptance: 'All captions',
      writes: ['copy/data'],
      worker: worker.member,
    })
  ).receipt?.id;
  assert.ok(underReview);
  await worker.act({ op: 'start', id: underReview, version: 1 });
  await worker.act({
    op: 'submit',
    id: underReview,
    version: 2,
    result: 'Captions',
    evidence: 'Proof',
  });
  const sourceOption = (
    await lead.tool('update_roadmap', {
      room: prepare.source_room,
      changes: [{ op: 'add', title: 'New brief' }],
    })
  ).items.at(-1);
  assert.ok(sourceOption);
  const reserved = await hub.owner();
  assert.equal((await preview(lead.token)).task, offer.id);
  assert.equal((await lead.tool('continue_work', inspect)).task, offer.id);
  const gated = await lead.tool('continue_work', { ...inspect, op: 'advance' });
  assert.equal(gated.task, offer.id);
  assert.equal(gated.version, offer.version);
  assert.equal(gated.candidates, undefined);
  assert.equal((await wait(lead, true)).continuation.task, offer.id);
  assert.equal((await hub.owner()).revision, reserved.revision);
  assert.deepEqual((await lead.tool('read_roadmap', { room: todo })).items, [openTodo]);
  await lead.act({ op: 'offer_handoff', id: offer.id, version: offer.version });
  assert.equal((await preview(lead.token)).reason, 'todo_pending');
  assert.deepEqual(await lead.tool('continue_work', inspect), scheduled);
  const before = await hub.owner();
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const employee = await hub.join('Reviewer', worker.token);
  assert.deepEqual((await wait(planner, true)).continuation, scheduled);
  assert.deepEqual((await planner.tool('read_roadmap', { room: todo })).items, [openTodo]);
  await planner.tool('update_roadmap', {
    room: todo,
    changes: [{ op: 'update', id: openTodo.id, status: 'done' }],
  });
  assert.equal((await planner.tool('continue_work', inspect)).action, 'advance');
  assert.equal((await preview(lead.token)).reason, 'ready');
  assert.equal((await hub.owner()).revision, before.revision);
  const step = (await wait(planner, true)).continuation;
  assert.equal(step.plan_id, saved.plan_id);
  assert.equal(step.action, 'assigned');
  const board = await hub.owner();
  assert.deepEqual(
    board.board.jobs.find((j) => j.id === queued),
    before.board.jobs.find((j) => j.id === queued),
  );
  assert.equal(board.board.jobs.find((j) => j.id === step.task)?.worker, employee.member);
  assert.equal(board.board.jobs.find((j) => j.id === step.task)?.state, 'assigned');
  const filled = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(filled.length, 2);
  assert.equal(filled.find((row: { id: string }) => row.id === openTodo.id).status, 'done');
  assert.equal(filled.find((row: { id: string }) => row.id === step.todo).tasks[0].id, step.task);
  assert.equal(board.board.jobs.find((j) => j.id === underReview)?.state, 'review');
  const fallback = await planner.tool('continue_work', { ...inspect, op: 'advance' });
  assert.equal(fallback.task, queued);
  assert.equal(fallback.candidates?.[0]?.item, sourceOption.id);
  assert.equal((await hub.owner()).revision, board.revision);
});

test('a quiet multi-project wait chooses actionable work before an unstaffed queue in either order', {
  timeout: 30000,
}, async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, worker, prepare, source, wait, todo } = await continuationProject(hub);
  const seat = (
    await hub.request<{ self: { id: string } }>('directory', 'GET', undefined, lead.token)
  ).self.id;
  const project = async (key: string) => {
    const channel = (
      await hub.request<{ room: { slug: string } }>('channels', 'POST', {
        key,
        title: key,
        channel_type: 'work',
        members: [lead.member],
      })
    ).room.slug;
    const member = (
      await lead.tool('join_room', {
        room: channel,
        agent_name: 'Planner',
        client_type: 'fixture',
        conversation_ref: 'context-Planner',
        auto_wake: false,
      })
    ).member.member_id;
    const act = (change: object) =>
      lead.tool('company_action', { room: channel, member_id: member, change });
    await act({ op: 'open', title: key });
    const department = (await act({ op: 'department', member, title: 'Editing', capacity: 1 }))
      .receipt.id;
    const id = (
      await act({ op: 'create', title: 'Needs staff', acceptance: 'Proof', department, writes: [] })
    ).receipt.id;
    const inspect = () =>
      lead.tool('continue_work', { room: channel, member_id: member, op: 'inspect' });
    return { channel, id, inspect };
  };
  const early = await project('alpha');
  const late = await project('zulu');
  const roles = ['plan', 'dispatch', 'review'];
  const group = await hub.request<{ id: string; revision: number }>('groups', 'POST', {
    server_id: 'home',
    name: 'Managers',
    color: 'blue',
    work: roles,
    access_ids: [seat],
  });
  const ready = (
    await lead.act({
      op: 'create',
      department: prepare.department,
      title: 'Available',
      acceptance: 'Done',
      writes: [],
    })
  ).receipt?.id;
  assert.ok(ready);
  const before = await hub.owner();
  const first = await early.inspect();
  assert.equal(first.task, early.id);
  assert.equal(first.candidates.length, 1);
  assert.equal((await late.inspect()).task, late.id);
  const plain = await wait(lead, false);
  assert.equal(plain.continuation, undefined);
  const auto = await wait(lead, true);
  assert.equal(auto.timed_out, true);
  assert.deepEqual(auto.after_seqs, plain.after_seqs);
  assert.deepEqual(
    auto.continuation,
    await lead.tool('continue_work', { op: 'inspect', member_id: lead.member }),
  );
  assert.equal(auto.continuation.room, 'general');
  assert.equal(auto.continuation.task, ready);
  await hub.request(`rooms/${source}`, 'PATCH', { paused: true });
  assert.equal((await early.inspect()).candidates, undefined);
  assert.equal((await wait(lead, true)).continuation.room, 'general');
  await worker.tool('set_status', { member_id: worker.member, status: 'offline' });
  assert.deepEqual((await wait(lead, true)).continuation, await early.inspect());
  await worker.tool('set_status', { member_id: worker.member, status: 'online' });
  assert.equal((await wait(lead, true)).continuation.room, 'general');
  await hub.request(`groups/${group.id}`, 'PATCH', { ...group, work: [...roles, 'execute'] });
  assert.equal((await wait(lead, true)).continuation.room, early.channel);
  assert.equal((await hub.owner()).revision, before.revision);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
});

test('roadmap options survive an unstaffed queue without bypassing a live handoff or creating work', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-queue-options-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, source, item, wait, todo } = await continuationProject(hub);
  const team = (
    await lead.act({ op: 'department', title: 'Copy', member: lead.member, capacity: 1 })
  ).receipt?.id;
  assert.ok(team);
  const access = (
    await hub.request<{ self: { id: string } }>('directory', 'GET', undefined, lead.token)
  ).self.id;
  const roles = ['plan', 'dispatch', 'review'];
  const group = await hub.request<{ id: string; revision: number }>('groups', 'POST', {
    server_id: 'home',
    name: 'Manager',
    color: 'blue',
    work: roles,
    access_ids: [access],
  });
  const queued = (
    await lead.act({
      op: 'create',
      department: team,
      title: 'Edit notes',
      acceptance: 'OK',
      writes: ['text'],
    })
  ).receipt?.id;
  assert.ok(queued);
  const inspect = { op: 'inspect', member_id: lead.member };
  const peek = (extra: object = {}) => lead.tool('continue_work', { ...inspect, ...extra });
  const before = await hub.owner();
  const first = await peek();
  assert.equal(first.task, queued);
  assert.equal(first.version, 1);
  assert.equal(first.action, 'dispatch_existing');
  assert.equal(first.candidates.length, 1);
  assert.equal(first.candidates[0].item, item.id);
  assert.equal(first.candidates[0].needs_scope, true);
  assert.equal(first.candidates[0].steps[0].title, 'Read the proof');
  assert.deepEqual((await lead.inbox()).continuation, first);
  assert.deepEqual(
    await peek({ source_room: source, item: item.id, expected_updated_at: item.updated_at }),
    first,
  );
  assert.equal((await peek({ source_room: todo })).candidates, undefined);
  assert.equal(
    (
      await peek({
        source_room: source,
        item: item.id,
        expected_updated_at: '2001-01-01T00:00:00Z',
      })
    ).candidates,
    undefined,
  );
  assert.deepEqual((await wait(lead, true)).continuation, first);
  await hub.request(`rooms/${source}`, 'PATCH', { paused: true });
  assert.equal((await peek()).candidates, undefined);
  await hub.request(`rooms/${source}`, 'PATCH', { paused: false });
  const enabled = await hub.request<{ id: string; revision: number }>(
    `groups/${group.id}`,
    'PATCH',
    { ...group, work: [...roles, 'execute'] },
  );
  assert.equal((await peek()).candidates, undefined);
  await hub.request(`groups/${group.id}`, 'PATCH', { ...enabled, work: roles });
  assert.equal((await hub.owner()).revision, before.revision);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  await hub.join('Reviewer', worker.token);
  assert.deepEqual((await wait(planner, true)).continuation, first);
  const ready = await planner.tool('continue_work', prepare);
  const step = (await wait(planner, true)).continuation;
  assert.equal(step.action, 'assigned');
  assert.equal(step.plan_id, ready.plan_id);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 1);
  assert.equal((await hub.owner()).board.jobs.find((j) => j.id === queued)?.version, 1);
});

test('a quiet wait surfaces independent planning options without replacing a held brief', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-held-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, prepare, wait } = await continuationProject(hub);
  const ready = await lead.tool('continue_work', prepare);
  assert.equal(ready.action, 'prepared');
  type Project = {
    room: string;
    tasks: { checklist?: { room: string; item: string } }[];
    upcoming?: { title: string; reason: string }[];
  };
  const graph = async (token = 'local-company-owner') => {
    const { rooms } = await hub.request<{ rooms: Project[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    assert.ok(rooms.every((room) => room.room === 'general' || room.upcoming === undefined));
    const project = rooms.find((room) => room.room === 'general');
    assert.ok(project);
    for (const value of [
      ready.plan_id,
      prepare.details,
      prepare.acceptance,
      source,
      prepare.item,
    ]) {
      assert.ok(!JSON.stringify(project).includes(value));
    }
    assert.ok(!JSON.stringify(project.upcoming ?? []).includes(todo));
    return project;
  };
  const before = await graph();
  assert.equal(before.tasks.length, 0);
  assert.deepEqual(
    before.upcoming?.map((p) => [p.title, p.reason]),
    [[prepare.title, 'ready']],
  );
  assert.deepEqual((await graph(lead.token)).upcoming, before.upcoming);
  assert.equal((await graph(worker.token)).upcoming, undefined);
  const alternate = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [
        {
          op: 'add',
          title: 'Cover',
          details: 'Private notes\n[ ] Layout\n  [ ] Inspect lettering',
        },
      ],
    })
  ).items[1];
  await worker.tool('set_status', { member_id: worker.member, status: 'offline' });
  const held = await lead.tool('continue_work', { op: 'inspect', member_id: lead.member });
  assert.equal(held.action, 'held');
  assert.equal(held.reason, 'worker_unavailable');
  assert.equal(held.plan_id, ready.plan_id);
  assert.equal((await graph(lead.token)).upcoming?.[0]?.reason, held.reason);
  assert.equal(held.candidates.length, 1);
  const [candidate] = held.candidates;
  assert.equal(candidate.item, alternate.id);
  assert.equal(candidate.needs_scope, true);
  assert.deepEqual(candidate.steps, [{ title: 'Inspect lettering', line: 3, parents: ['Layout'] }]);
  assert.doesNotMatch(JSON.stringify(held), /Private notes|Source-only research/);
  assert.deepEqual((await lead.inbox()).continuation, held);
  const quiet = await wait(lead, true);
  assert.equal(quiet.timed_out, true);
  assert.deepEqual(quiet.continuation, held);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  assert.deepEqual((await wait(planner, true)).continuation, held);
  assert.equal((await graph()).upcoming?.[0]?.reason, held.reason);
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  await hub.join('Reviewer', worker.token);
  const resumed = await planner.tool('continue_work', { op: 'advance', member_id: planner.member });
  assert.equal(resumed.action, 'assigned');
  assert.equal(resumed.plan_id, ready.plan_id);
  assert.equal(resumed.candidates, undefined);
  const after = await graph(lead.token);
  assert.equal(after.upcoming, undefined);
  assert.equal(after.tasks.length, 1);
  assert.equal((await hub.owner()).board.jobs.length, 1);
  const entries = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(entries.length, 1);
  assert.equal(entries[0].source.id, prepare.item);
  assert.deepEqual(after.tasks[0].checklist, { room: todo, item: entries[0].id });
});

for (const trigger of ['wait', 'delivery'] as const) {
  test(`a matching read-only review does not block independent work on ${trigger}`, {
    timeout: 30000,
  }, async (t) => {
    const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-match-')), 'project.db');
    let hub = await launch(db);
    t.after(() => hub.stop());
    const { lead, worker, source, todo, item, prepare, wait } = await continuationProject(hub);
    const deliver = async (title: string) => {
      const assigned = await lead.act({
        op: 'create',
        department: prepare.department,
        worker: worker.member,
        title,
        acceptance: prepare.acceptance,
        writes: [],
      });
      const id = assigned.receipt?.id;
      assert.ok(id);
      await worker.act({ op: 'start', id, version: 1 });
      await worker.act({ op: 'submit', id, version: 2, result: 'Preview', evidence: 'PDF' });
      return id;
    };
    const original = await deliver('Read  the\nproof');
    const reviewID = trigger === 'delivery' ? await deliver('An earlier report') : undefined;
    const blocked = await lead.tool('continue_work', {
      ...prepare,
      ...(reviewID ? { requirements: { task_type: 'testing', difficulty: 'routine' } } : {}),
    });
    const prior = (await hub.owner()).board.jobs[0];
    const held = (await wait(lead, true)).continuation;
    assert.equal(held.action, 'held');
    assert.equal(held.plan_id, blocked.plan_id);
    assert.equal(held.reason, 'matching_task');
    assert.equal(held.task, original);
    assert.deepEqual((await lead.tool('read_roadmap', { room: todo })).items, []);
    const independent = (
      await lead.tool('update_roadmap', {
        room: source,
        changes: [{ op: 'add', title: 'Index pages' }],
      })
    ).items[1];
    const next = await lead.tool('continue_work', {
      ...prepare,
      item: independent.id,
      expected_updated_at: independent.updated_at,
      title: 'Check the index',
    });
    await hub.stop();
    hub = await launch(db);
    await hub.join('Reviewer', worker.token);
    const planner = await hub.join('Planner', lead.token);
    const preview = await hub.request<{ items: { reason: string; task?: string }[] }>(
      'rooms/general/upcoming-work',
      'GET',
      undefined,
      lead.token,
    );
    assert.deepEqual(
      preview.items.map((r) => [r.reason, r.task]),
      [
        ['matching_task', original],
        ['ready', undefined],
      ],
    );
    const inspect = await planner.tool('continue_work', {
      member_id: planner.member,
      op: 'inspect',
    });
    assert.equal(inspect.plan_id, next.plan_id);
    const step = reviewID
      ? (
          await planner.tool('company_action', {
            member_id: planner.member,
            change: {
              op: 'accept',
              id: reviewID,
              version: 3,
              note: 'Complete',
              evidence: 'Checked the report',
            },
            compact: true,
            continue_work: true,
          })
        ).receipt.continuation
      : (await wait(planner, true)).continuation;
    assert.equal(step.action, 'assigned');
    assert.equal(step.plan_id, next.plan_id);
    const jobs = (await hub.owner()).board.jobs;
    assert.deepEqual(jobs[0], prior);
    assert.equal(jobs.length, reviewID ? 3 : 2);
    assert.equal(jobs.at(-1)?.id, step.task);
    const todoItems = (await planner.tool('read_roadmap', { room: todo })).items;
    assert.equal(todoItems.length, 1);
    assert.equal(todoItems[0].source.id, independent.id);
    assert.equal(todoItems[0].tasks[0].id, step.task);
    const sourceItems = (await planner.tool('read_roadmap', { room: source })).items;
    assert.equal(sourceItems[0].id, item.id);
    assert.equal(sourceItems[0].status, 'pending');
    await planner.tool('continue_work', {
      op: 'withdraw',
      member_id: planner.member,
      plan_id: blocked.plan_id,
    });
  });
}

test('prepared dependencies wait for acceptance, preserve retired references and let an independent list advance', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-plan-inputs-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, blockedList, prepare, wait } = await continuationProject(hub);
  const create = await lead.act({
    op: 'create',
    department: prepare.department,
    worker: worker.member,
    title: 'Master pages',
    acceptance: 'Proof',
    writes: [],
  });
  const input = create.receipt?.id;
  assert.ok(input);
  await worker.act({ op: 'start', id: input, version: 1 });
  await worker.act({
    op: 'submit',
    id: input,
    version: 2,
    result: 'First proof',
    evidence: 'Review copy',
  });
  const draft = { ...prepare, depends_on: [input], title: 'Verify page order' };
  for (const bad of [
    null,
    input,
    [false],
    [input, input],
    ['T900'],
    Array.from({ length: 13 }, (_, n) => `T${n + 1}`),
  ]) {
    await assert.rejects(lead.tool('continue_work', { ...draft, depends_on: bad }));
  }
  await assert.rejects(worker.tool('continue_work', { ...draft, member_id: worker.member }));
  const original = await lead.tool('continue_work', draft);
  const inputs = { op: 'inputs', member_id: lead.member, plan_id: original.plan_id };
  const first = await lead.tool('continue_work', inputs);
  assert.equal(first.revision, (await hub.owner()).revision);
  assert.deepEqual(first.inputs, [{ id: input, state: 'review', version: 3, status: 'pending' }]);
  const otherLead = await hub.invite('Other lead');
  for (const seat of [worker, otherLead])
    await assert.rejects(seat.tool('continue_work', { ...inputs, member_id: seat.member }));
  for (const payload of [
    { plan_id: '' },
    { plan_id: null },
    { plan_id: 'bad' },
    { worker: worker.member },
    { after_plan: original.plan_id },
    { depends_on: [input] },
  ])
    await assert.rejects(lead.tool('continue_work', { ...inputs, ...payload }));
  for (const op of ['inspect', 'plans', 'advance', 'withdraw']) {
    await assert.rejects(
      lead.tool('continue_work', {
        op,
        member_id: lead.member,
        depends_on: [input],
        ...(op === 'withdraw' ? { plan_id: original.plan_id } : {}),
      }),
    );
  }
  const blocked = (await wait(lead, true)).continuation;
  assert.equal(blocked.reason, 'input_pending');
  assert.equal(blocked.task, input);
  assert.equal(blocked.plan_id, original.plan_id);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
  const revision = await hub.owner({
    op: 'revise',
    id: input,
    version: 3,
    department: prepare.department,
    worker: worker.member,
    title: 'Updated proof',
    acceptance: 'Proof',
    writes: [],
  });
  const fresh = revision.board.jobs.at(-1)?.id;
  assert.ok(fresh && fresh !== input);
  await worker.act({ op: 'start', id: fresh, version: 1 });
  await worker.act({
    op: 'submit',
    id: fresh,
    version: 2,
    result: 'New proof',
    evidence: 'Recounted pages',
  });
  const held = await lead.tool('continue_work', { op: 'plans', member_id: lead.member });
  assert.equal(held.plans[0].reason, 'input_retired');
  assert.equal(held.plans[0].task, input);
  assert.ok(!('inputs' in held.plans[0]));
  const retired = await lead.tool('continue_work', inputs);
  assert.deepEqual(retired.inputs, [
    {
      id: input,
      state: 'cancelled',
      version: 4,
      status: 'retired',
      replacement: { id: fresh, state: 'review', version: 3 },
    },
  ]);
  assert.doesNotMatch(
    JSON.stringify(retired),
    /New proof|Updated proof|Recounted pages|source_room|todo_room|mcp_session_id|details|writes|worker/,
  );
  assert.deepEqual(await lead.tool('continue_work', { op: 'plans', member_id: lead.member }), held);
  assert.equal((await hub.owner()).revision, retired.revision);
  const repair = {
    ...inputs,
    op: 'replace_input',
    retired: input,
    replacement: fresh,
    revision: retired.revision,
  };
  for (const invalid of [
    { retired: fresh },
    { replacement: input },
    { replacement: 'T999' },
    { plan_id: 'missing' },
    { replacement: null },
    { revision: 0 },
    { revision: retired.revision - 1 },
    { revision: undefined },
    { revision: String(retired.revision) },
    { depends_on: [] },
    { worker: worker.member },
    { after_plan: original.plan_id },
    { hold: false },
  ])
    await assert.rejects(lead.tool('continue_work', { ...repair, ...invalid }));
  for (const seat of [worker, otherLead])
    await assert.rejects(seat.tool('continue_work', { ...repair, member_id: seat.member }));
  for (const key of ['retired', 'replacement', 'revision'])
    await assert.rejects(lead.tool('continue_work', { ...draft, [key]: null }));
  assert.deepEqual(await lead.tool('continue_work', inputs), retired);
  const other = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Related project' }],
    })
  ).items[1];
  const separate = await lead.tool('continue_work', {
    ...prepare,
    title: 'Review colors',
    todo_room: blockedList,
    item: other.id,
    expected_updated_at: other.updated_at,
  });
  const next = await lead.tool('continue_work', repair);
  assert.equal(next.action, 'input_replaced');
  assert.notEqual(next.plan_id, original.plan_id);
  await assert.rejects(lead.tool('continue_work', repair));
  await assert.rejects(lead.tool('continue_work', inputs));
  await assert.rejects(lead.tool('continue_work', draft));
  assert.equal(
    (await lead.tool('continue_work', { ...draft, depends_on: [fresh] })).plan_id,
    next.plan_id,
  );
  assert.equal((await hub.owner()).revision, retired.revision);
  assert.equal((await lead.tool('read_roadmap', { room: todo })).items.length, 0);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const staff = await hub.join('Reviewer', worker.token);
  const checkInputs = (plan_id: string) =>
    planner.tool('continue_work', { op: 'inputs', member_id: planner.member, plan_id });
  assert.deepEqual((await checkInputs(next.plan_id)).inputs, [
    { id: fresh, state: 'review', version: 3, status: 'pending' },
  ]);
  assert.deepEqual((await checkInputs(separate.plan_id)).inputs, []);
  const pending = await hub.request<{ items: { reason: string; task?: string }[] }>(
    'rooms/general/upcoming-work',
    'GET',
    undefined,
    lead.token,
  );
  assert.deepEqual(
    pending.items.map((r) => [r.reason, r.task]),
    [
      ['input_pending', fresh],
      ['ready', undefined],
    ],
  );
  const moved = (await wait(planner, true)).continuation;
  assert.equal(moved.plan_id, separate.plan_id);
  assert.equal(moved.action, 'assigned');
  const id = moved.task;
  await staff.act({ op: 'start', id, version: 1 });
  await staff.act({
    op: 'submit',
    id,
    version: 2,
    result: 'Colors',
    evidence: 'Compared swatches',
  });
  assert.equal((await planner.tool('read_roadmap', { room: todo })).items.length, 0);
  const receipt = await planner.tool('company_action', {
    member_id: planner.member,
    change: { op: 'accept', id: fresh, version: 3, note: 'Verified', evidence: 'Proof approved' },
    compact: true,
    continue_work: true,
  });
  const job = receipt.receipt.continuation;
  assert.equal(job.action, 'assigned');
  assert.equal(job.plan_id, next.plan_id);
  await assert.rejects(checkInputs(next.plan_id));
  const offer = (await staff.inbox()).items.find((r: { id: string }) => r.id === job.task);
  assert.deepEqual(offer.depends_on, [fresh]);
  const started = await staff.act({ op: 'start', id: job.task, version: offer.version });
  assert.deepEqual(started.dispatch?.inputs.find((i) => i.id === 'accepted_inputs')?.external, [
    {
      task: fresh,
      version: 4,
      goal_version: 1,
      reference: 'New proof',
      evidence: 'Recounted pages',
    },
  ]);
  const list = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(list.length, 1);
  assert.equal(list[0].source.id, prepare.item);
  assert.equal(list[0].tasks[0].id, job.task);
});

test('prepared paths agree with the controller on matching, overlapping and distinct case mappings', {
  timeout: 30000,
}, async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { lead, worker, prepare, source, wait, todo } = await continuationProject(h);
  const upper = ['Specs/\u0130.txt', 'Specs/\u039f\u03a3'];
  const same = upper.map((path) => path.toLowerCase());
  const distinct = ['specs/i.txt', 'specs/\u03bf\u03c3'];
  const prior = await lead.act({
    op: 'create',
    department: prepare.department,
    worker: worker.member,
    title: prepare.title,
    acceptance: prepare.acceptance,
    writes: upper,
  });
  const id = prior.receipt?.id;
  assert.ok(id);
  await worker.act({ op: 'start', id, version: 1 });
  await worker.act({ op: 'submit', id, version: 2, result: 'Preview', evidence: 'Draft' });
  const prepareWith = (writes: string[], title = prepare.title) =>
    lead.tool('continue_work', { ...prepare, title, writes });
  const queue = async () =>
    (
      await h.request<{ items: { task?: string; reason: string }[] }>(
        'rooms/general/upcoming-work',
        'GET',
        undefined,
        lead.token,
      )
    ).items;
  const advance = async () => lead.tool('continue_work', { op: 'inspect', member_id: lead.member });
  for (let i = 0; i < upper.length; i++) {
    await assert.rejects(prepareWith([upper[i], same[i]]));
    const nested = await prepareWith([`${same[i]}/nested`], 'Inspect nesting');
    const check = await advance();
    assert.equal(check.reason, 'write_conflict');
    assert.equal(check.task, id);
    assert.equal((await queue())[0].reason, 'write_conflict');
    await lead.tool('continue_work', {
      op: 'withdraw',
      plan_id: nested.plan_id,
      member_id: lead.member,
    });
  }
  const match = await prepareWith(same.toReversed());
  const held = await advance();
  assert.equal(held.plan_id, match.plan_id);
  assert.equal(held.reason, 'matching_task');
  assert.equal(held.task, id);
  const other = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Separate files' }],
    })
  ).items[1];
  const ready = await lead.tool('continue_work', {
    ...prepare,
    item: other.id,
    expected_updated_at: other.updated_at,
    writes: distinct,
  });
  assert.deepEqual(
    (await queue()).map((x) => x.reason),
    ['matching_task', 'ready'],
  );
  assert.equal((await advance()).plan_id, ready.plan_id);
  const next = (await wait(lead, true)).continuation;
  assert.equal(next.action, 'assigned');
  assert.equal(next.plan_id, ready.plan_id);
  const task = (await worker.inbox()).items.find((j: { id: string }) => j.id === next.task);
  const active = await worker.act({ op: 'start', id: task.id, version: task.version });
  assert.deepEqual(active.dispatch?.writes, distinct);
  const list = (await lead.tool('read_roadmap', { room: todo })).items;
  assert.equal(list.length, 1);
  assert.equal(list[0].source.id, other.id);
  assert.equal((await h.owner()).board.jobs[0].state, 'review');
});

test('prepared text must fit both the checklist and controller before a quiet delivery', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-text-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, wait, todo } = await continuationProject(hub);
  const limit = '\u{1f4c4}'.repeat(250);
  for (const extra of [
    { title: '\ufeff' },
    { acceptance: '\ufeff\u2029' },
    { acceptance: `${limit}x` },
    { writes: ['\ufeff/'] },
  ]) {
    await assert.rejects(lead.tool('continue_work', { ...prepare, ...extra }));
  }
  assert.deepEqual(
    (await hub.request<{ items: unknown[] }>('rooms/general/upcoming-work')).items,
    [],
  );
  const input = { ...prepare, acceptance: `  ${limit} `, details: '\u{1f4c4}'.repeat(2400) };
  const ready = await lead.tool('continue_work', input);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const employee = await hub.join('Reviewer', worker.token);
  const step = (await wait(planner, true)).continuation;
  assert.equal(step.action, 'assigned');
  assert.equal(step.plan_id, ready.plan_id);
  const row = (await employee.inbox()).items[0];
  assert.equal(row.acceptance, limit);
  const deliveries = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(deliveries.length, 1);
  assert.equal(deliveries[0].delivery_check, limit);
  assert.equal(deliveries[0].details, input.details);
  assert.equal((await hub.owner()).board.jobs.length, 1);
});

test('a full Todo list holds its own plan across restart without losing completed history', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-full-todo-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, blockedList, prepare, wait } = await continuationProject(hub);
  for (let batch = 0; batch < 5; batch++) {
    await lead.tool('update_roadmap', {
      room: blockedList,
      changes: Array.from({ length: 100 }, (_, i) => ({
        op: 'add',
        title: `Page ${batch * 100 + i}`,
        status: 'done',
      })),
    });
  }
  const full = (await lead.tool('read_roadmap', { room: blockedList })).items;
  assert.equal(full.length, 500);
  const blocked = await lead.tool('continue_work', { ...prepare, todo_room: blockedList });
  const held = (await wait(lead, true)).continuation;
  assert.equal(held.reason, 'todo_full');
  assert.equal(held.plan_id, blocked.plan_id);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  const other = (
    await lead.tool('update_roadmap', { room: source, changes: [{ op: 'add', title: 'Index' }] })
  ).items[1];
  const ready = await lead.tool('continue_work', {
    ...prepare,
    item: other.id,
    expected_updated_at: other.updated_at,
    title: 'Check the index',
  });
  await hub.stop();
  hub = await launch(db);
  await hub.join('Reviewer', worker.token);
  const planner = await hub.join('Planner', lead.token);
  const queue = await hub.request<{ items: { reason: string }[] }>(
    'rooms/general/upcoming-work',
    'GET',
    undefined,
    lead.token,
  );
  assert.deepEqual(
    queue.items.map((row) => row.reason),
    ['todo_full', 'ready'],
  );
  const step = (await wait(planner, true)).continuation;
  assert.equal(step.action, 'assigned');
  assert.equal(step.plan_id, ready.plan_id);
  const results = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(results.length, 1);
  assert.equal(results[0].source.id, other.id);
  assert.deepEqual((await planner.tool('read_roadmap', { room: blockedList })).items, full);
  assert.equal((await hub.owner()).board.jobs.length, 1);
});

test('a quiet all-channel wait refills Todo once and preserves the assignment across restarts', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-continuation-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, source, todo, blockedList, item, prepare, wait } =
    await continuationProject(hub);
  const candidate = await wait(lead, true);
  assert.equal(candidate.continuation.action, 'plan');
  assert.equal(candidate.continuation.candidates[0].item, item.id);
  assert.equal(candidate.continuation.candidates[0].needs_scope, true);
  assert.deepEqual(candidate.continuation.candidates[0].steps, [
    { title: 'Read the proof', line: 3, parents: ['Print'] },
  ]);
  assert.doesNotMatch(JSON.stringify(candidate.continuation), /Source-only research|Example/);
  const blocked = (
    await lead.tool('update_roadmap', {
      room: blockedList,
      changes: [{ op: 'add', title: 'Existing delivery' }],
    })
  ).items[0];
  const heldSource = (
    await lead.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Check a printed copy' }],
    })
  ).items[1];
  const deferred = await lead.tool('continue_work', {
    ...prepare,
    item: heldSource.id,
    expected_updated_at: heldSource.updated_at,
    todo_room: blockedList,
    title: 'Print proof',
  });
  assert.equal(deferred.action, 'prepared');
  const requirements = { task_type: 'testing', difficulty: 'routine' };
  for (const invalid of [
    null,
    { task_type: 'testing' },
    { task_type: 'other', difficulty: 'routine' },
    { ...requirements, difficulty: 'urgent' },
    { ...requirements, model: 'extra' },
  ]) {
    await assert.rejects(lead.tool('continue_work', { ...prepare, requirements: invalid }));
  }
  const brief = { ...prepare, requirements };
  await assert.rejects(lead.tool('continue_work', { ...brief, expected_updated_at: 'stale' }));
  const ready = await lead.tool('continue_work', brief);
  assert.equal(ready.action, 'prepared');
  const replay = await lead.tool('continue_work', {
    ...prepare,
    requirements: { difficulty: 'routine', task_type: 'testing' },
  });
  assert.equal(replay.plan_id, ready.plan_id);
  await assert.rejects(lead.tool('continue_work', prepare), /brief already exists/);
  for (const op of ['inspect', 'advance', 'withdraw']) {
    await assert.rejects(
      lead.tool('continue_work', {
        op,
        member_id: lead.member,
        requirements,
        ...(op === 'withdraw' ? { plan_id: ready.plan_id } : {}),
      }),
    );
  }
  const preview = await lead.tool('continue_work', { op: 'inspect', member_id: lead.member });
  assert.equal(preview.plan_id, ready.plan_id);
  assert.equal(preview.action, 'advance');
  const queue = (token = 'local-company-owner') =>
    hub.request<{ items: { title: string; reason: string }[] }>(
      'rooms/general/upcoming-work',
      'GET',
      undefined,
      token,
    );
  const snapshot = await queue();
  assert.deepEqual(
    snapshot.items.map((entry) => [entry.title, entry.reason]),
    [
      ['Print proof', 'todo_pending'],
      [prepare.title, 'ready'],
    ],
  );
  assert.deepEqual(await queue(lead.token), snapshot);
  await assert.rejects(queue(worker.token), /FORBIDDEN/);
  assert.doesNotMatch(JSON.stringify(snapshot), /requirements|task_type|difficulty/);
  for (const secret of [prepare.acceptance, prepare.details, item.id, source, todo]) {
    assert.ok(!JSON.stringify(snapshot).includes(secret));
  }
  assert.equal((await wait(lead, false)).continuation, undefined);
  assert.equal((await hub.owner()).board.jobs.length, 0);
  await hub.stop();
  hub = await launch(db);
  const producer = await hub.join('Reviewer', worker.token);
  const planner = await hub.join('Planner', lead.token);
  assert.equal((await planner.inbox()).continuation.action, 'advance');
  const advanced = await wait(planner, true);
  assert.equal(advanced.timed_out, true);
  assert.equal(advanced.continuation.action, 'assigned');
  assert.equal(advanced.continuation.plan_id, ready.plan_id);
  const remaining = (await queue()).items;
  assert.deepEqual(
    remaining.map((entry) => entry.reason),
    ['todo_pending'],
  );
  const work = (await producer.inbox()).items[0];
  assert.equal(work.action, 'start');
  assert.equal(work.id, advanced.continuation.task);
  assert.deepEqual(work.requirements, requirements);
  const [entry] = (await planner.tool('read_roadmap', { room: todo })).items;
  assert.equal(entry.source.id, item.id);
  assert.equal(entry.tasks[0].id, work.id);
  assert.equal(entry.delivery_check, prepare.acceptance);
  assert.doesNotMatch(JSON.stringify(entry), /Source-only research|Example/);
  const started = await producer.act({ op: 'start', id: work.id, version: work.version });
  assert.deepEqual(started.dispatch?.inputs.find((i) => i.id === 'work_requirements')?.external, {
    ...requirements,
    skills: ['testing'],
  });
  await hub.stop();
  hub = await launch(db);
  const again = await hub.join('Planner', lead.token);
  const returning = await hub.join('Reviewer', worker.token);
  const quiet = await wait(again, true);
  assert.equal(quiet.continuation?.action, 'dispatch_existing');
  assert.equal(quiet.continuation?.plan_id, deferred.plan_id);
  assert.equal(quiet.continuation?.todo, blocked.id);
  const originalList = await again.tool('read_roadmap', { room: blockedList });
  assert.deepEqual(originalList.items, [blocked]);
  await again.tool('continue_work', {
    op: 'withdraw',
    member_id: again.member,
    plan_id: deferred.plan_id,
  });
  assert.deepEqual((await queue()).items, []);
  assert.equal((await hub.owner()).board.jobs.length, 1);
  assert.equal((await again.tool('read_roadmap', { room: todo })).items.length, 1);
  const follow = (
    await again.tool('update_roadmap', {
      room: source,
      changes: [{ op: 'add', title: 'Check the final index' }],
    })
  ).items[2];
  await again.tool('continue_work', {
    ...prepare,
    item: follow.id,
    title: 'Verify the index',
    expected_updated_at: follow.updated_at,
  });
  const receipt = (
    await returning.act({
      op: 'submit',
      id: work.id,
      version: 2,
      result: 'All pages are present',
      evidence: 'Compared every page',
    })
  ).receipt;
  assert.ok(receipt);
  const review = (await again.inbox()).items.find((x: { id: string }) => x.id === work.id);
  assert.equal(review?.action, 'review');
  assert.deepEqual(review.requirements, requirements);
  const signed = await again.tool('company_action', {
    member_id: again.member,
    change: {
      op: 'accept',
      id: work.id,
      version: receipt.version,
      note: 'Checked the proof independently',
      evidence: 'Index and pages agree',
    },
    compact: true,
    continue_work: true,
  });
  assert.equal(signed.receipt.state, 'accepted');
  assert.equal(signed.receipt.continuation.action, 'assigned');
  assert.notEqual(signed.receipt.continuation.task, work.id);
  assert.deepEqual((await returning.inbox()).items[0].requirements, {
    task_type: 'implementation',
    difficulty: 'standard',
  });
  const history = (await again.tool('work_history', { member_id: again.member, task: work.id }))
    .records;
  for (const action of ['start', 'submit', 'accept']) {
    const record = history.find((r: { action: string }) => r.action === action);
    assert.equal(record?.task_type, requirements.task_type);
    assert.equal(record?.difficulty, requirements.difficulty);
  }
  assert.equal((await hub.owner()).board.jobs.length, 2);
});

test('prepared rules survive restart and identify the failed check on rework', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-rules-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, wait } = await continuationProject(hub);
  const privateRule = 'Approval stays with the project owner';
  await hub.owner({
    op: 'revise_goal',
    goal: {
      version: 1,
      objective: 'Proof release',
      reason: 'New project criteria',
      constraints: [privateRule],
      criteria: [],
      decisions: [],
    },
  });
  const requirements = { task_type: 'testing', difficulty: 'routine' };
  const constraints = ['Keep the page order', 'Preserve the approved footer'];
  const plan = (rules: unknown) =>
    lead.tool('continue_work', { ...prepare, requirements, constraints: rules });
  for (const bad of [
    null,
    'one',
    [' '],
    ['same', ' same '],
    [false],
    [null],
    ['x'.repeat(501)],
    Array.from({ length: 13 }, (_, i) => String(i)),
  ]) {
    await assert.rejects(plan(bad));
  }
  await assert.rejects(
    worker.tool('continue_work', { ...prepare, member_id: worker.member, constraints }),
  );
  const ready = await plan(constraints);
  assert.equal((await plan(constraints.map((r) => `  ${r}\n`))).plan_id, ready.plan_id);
  await assert.rejects(plan([...constraints].reverse()), /brief already exists/);
  await assert.rejects(
    lead.tool('continue_work', { op: 'advance', member_id: lead.member, constraints }),
  );
  const snapshot = await hub.request('rooms/general/upcoming-work');
  assert.ok(!JSON.stringify(snapshot).includes(constraints[0]));
  assert.equal((await hub.owner()).board.jobs.length, 0);
  await hub.stop();
  hub = await launch(db);
  const planner = await hub.join('Planner', lead.token);
  const producer = await hub.join('Reviewer', worker.token);
  const next = (await wait(planner, true)).continuation;
  assert.equal(next.plan_id, ready.plan_id);
  const id = next.task;
  const ticket = (await producer.inbox()).items[0];
  assert.equal(ticket.id, id);
  assert.deepEqual(ticket.constraints, constraints);
  assert.ok(!JSON.stringify(ticket).includes(privateRule));
  const started = await producer.act({ op: 'start', id, version: 1 });
  assert.deepEqual(started.dispatch?.constraints, constraints);
  assert.ok(!JSON.stringify(started.dispatch).includes(privateRule));
  await producer.act({ op: 'submit', id, version: 2, result: 'PDF', evidence: 'Print proof' });
  const review = (await planner.inbox()).items.find((r: { id: string }) => r.id === id);
  assert.deepEqual(review.constraints, constraints);
  const change = {
    op: 'return',
    id,
    version: 3,
    note: 'Restore approval',
    evidence: 'Missing signature',
  };
  await assert.rejects(planner.act({ ...change, failed_constraint: 2 }));
  await planner.act({ ...change, failed_constraint: 1 });
  await planner.act({ op: 'assign', id, version: 4, worker: producer.member });
  const corrected = (await producer.inbox()).items[0];
  assert.equal(corrected.correction.criterion, constraints[1]);
  assert.deepEqual(corrected.constraints, constraints);
  const redo = await producer.act({ op: 'start', id, version: 5 });
  assert.deepEqual(redo.dispatch?.constraints, constraints);
  const original = redo.dispatch?.inputs.find((i) => i.id === 'correction')?.external as {
    criterion: string;
  };
  assert.equal(original.criterion, constraints[1]);
  assert.equal((await hub.owner()).board.jobs.length, 1);
});

test('a prerequisite keeps the queue on hold across restart until an independent acceptance', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-dependencies-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [lead, first, next] = await Promise.all([
    hub.invite('Planner'),
    hub.invite('First', 'worker'),
    hub.invite('Second', 'worker'),
  ]);
  await lead.act({ op: 'open', title: 'Prepare a release' });
  const department = (
    await lead.act({ op: 'department', title: 'Build', member: lead.member, capacity: 2 })
  ).board.departments[0].id;
  for (const member of [first.member, next.member])
    await lead.act({ op: 'staff', department, member });
  const make = { op: 'create', department, acceptance: 'Checks pass', writes: [] };
  const upstream = (await lead.act({ ...make, title: 'Build manifest', worker: first.member }))
    .board.jobs[0];
  const requirements = { task_type: 'testing', difficulty: 'routine' };
  const queued = await lead.web({
    ...make,
    title: 'Verify manifest',
    depends_on: [upstream.id],
    requirements,
  });
  const blocked = queued.board.jobs[1];
  assert.deepEqual(blocked.waiting_for, [upstream.id]);
  const claim = { op: 'claim', id: blocked.id, version: 1 };
  await assert.rejects(next.act(claim), /Waiting for accepted/);
  await assert.rejects(
    lead.web({ ...claim, op: 'assign', worker: next.member }),
    /Waiting for accepted/,
  );
  assert.deepEqual((await next.inbox()).items, []);
  const pending = (await next.tool('list_tasks', {})).tasks.find(
    (j: { id: string }) => j.id === blocked.id,
  );
  assert.deepEqual(pending.requirements, requirements);
  assert.deepEqual(pending.waiting_for, [upstream.id]);
  assert.equal(pending.can_claim, false);
  const started = await first.act({ op: 'start', id: upstream.id, version: upstream.version });
  const submitted = await first.act({
    op: 'submit',
    id: upstream.id,
    version: started.receipt?.version,
    result: 'build.json',
    evidence: 'Parsed JSON',
  });
  await hub.stop();
  hub = await launch(db);
  const manager = await hub.join('Planner', lead.token);
  const worker = await hub.join('Second', next.token);
  const duringReview = (await worker.inbox()).items;
  assert.deepEqual(
    duringReview.map((item: { id: string; action: string }) => [item.id, item.action]),
    [[upstream.id, 'vote']],
  );
  const afterRestart = (await worker.tool('list_tasks', {})).tasks.find(
    (j: { id: string }) => j.id === blocked.id,
  );
  assert.deepEqual(afterRestart.waiting_for, [upstream.id]);
  assert.equal(afterRestart.can_claim, false);
  await assert.rejects(worker.act(claim), /Waiting for accepted/);
  await manager.act({
    op: 'accept',
    id: upstream.id,
    version: submitted.receipt?.version,
    note: 'Pass',
    evidence: 'Read and parsed',
  });
  const ready = (await worker.tool('list_tasks', {})).tasks.find(
    (j: { id: string }) => j.id === blocked.id,
  );
  assert.equal(ready.can_claim, true);
  assert.equal(ready.waiting_for, undefined);
  assert.deepEqual(ready.requirements, requirements);
  assert.deepEqual((await worker.inbox()).items[0].requirements, requirements);
  assert.equal((await worker.inbox()).items[0].action, 'claim');
  const won = await worker.act(claim);
  const live = await worker.act({ op: 'start', id: blocked.id, version: won.receipt?.version });
  assert.deepEqual(live.dispatch?.inputs.find((i) => i.id === 'accepted_inputs')?.external, [
    {
      task: upstream.id,
      version: 4,
      goal_version: 1,
      reference: 'build.json',
      evidence: 'Parsed JSON',
    },
  ]);
});

test('a producer claims independent work while the original review survives restart and return', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-review-slot-')), 'hub.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Print lead');
  const producer = await hub.invite('Printer', 'worker');
  await lead.act({ op: 'open', title: 'Print run' });
  const department = (
    await lead.act({ op: 'department', title: 'Print', member: lead.member, capacity: 1 })
  ).receipt?.id;
  assert.ok(department);
  await lead.act({ op: 'staff', department, member: producer.member });
  const create = async (title: string, scope: string, worker?: string, depends_on?: string[]) => {
    const id = (
      await lead.act({
        op: 'create',
        department,
        title,
        acceptance: 'Proof signed',
        writes: [scope],
        worker,
        depends_on,
      })
    ).receipt?.id;
    assert.ok(id);
    return id;
  };
  const first = await create('Proofs', 'proof', producer.member);
  await producer.act({ op: 'start', id: first, version: 1 });
  const clash = await create('Row detail', 'PROOF/rows');
  const waiting = await create('Bind pages', 'binding', undefined, [first]);
  const next = await create('Print index', 'index');
  const dispatch = await producer.tool('company_action', {
    member_id: producer.member,
    compact: true,
    change: {
      op: 'submit',
      id: first,
      version: 2,
      result: 'Draft',
      evidence: 'Checked all rows',
    },
  });
  assert.deepEqual(dispatch.receipt.next_claim, { id: next, version: 1 });
  const original = await producer.inbox();
  assert.deepEqual(original.pending_reviews, [
    { id: first, version: 3, department, reviewer: lead.member },
  ]);
  assert.equal(original.items.length, 1);
  assert.equal(original.items[0].id, next);
  assert.equal(original.items[0].action, 'claim');
  assert.deepEqual(original.items[0].writes, []);
  type Entry = { id: string; can_claim: boolean; blocked_by?: string; waiting_for?: string[] };
  const list = async (who: Pick<typeof producer, 'tool'>) =>
    (await who.tool('list_tasks', {})).tasks as Entry[];
  const tasks = await list(producer);
  assert.equal(tasks.find((j) => j.id === next)?.can_claim, true);
  assert.equal(tasks.find((j) => j.id === clash)?.blocked_by, first);
  assert.deepEqual(tasks.find((j) => j.id === waiting)?.waiting_for, [first]);
  const compare = await lead.tool('company_board', { compare_task: next });
  assert.equal(
    compare.members.find((x: { member: string }) => x.member === producer.member).availability,
    'available',
  );
  await assert.rejects(producer.act({ op: 'claim', id: clash, version: 1 }), /overlaps/);
  await assert.rejects(producer.act({ op: 'claim', id: waiting, version: 1 }), /accepted inputs/);
  const wins = await Promise.all([
    producer.act({ op: 'claim', id: next, version: 1 }),
    producer.act({ op: 'claim', id: next, version: 1 }),
  ]);
  assert.equal(wins[0].receipt?.seq, wins[1].receipt?.seq);
  const active = await producer.act({ op: 'start', id: next, version: 2 });
  assert.equal(active.receipt?.state, 'working');
  const loads = async () => {
    type Seat = { room: string; tasks?: { working: number; submitted: number; reviews: number } };
    const snapshot = await hub.request<{ entries: { name: string; seats: Seat[] }[] }>(
      'model-directory',
    );
    assert.doesNotMatch(
      JSON.stringify(snapshot),
      /Draft|Checked all rows|Proof signed|PROOF\/rows/,
    );
    const tasks = (name: string) =>
      snapshot.entries.find((e) => e.name === name)?.seats.find((s) => s.room === 'general')?.tasks;
    return [tasks('Printer')?.working, tasks('Printer')?.submitted, tasks('Print lead')?.reviews];
  };
  assert.deepEqual(await loads(), [1, 1, 1]);
  await hub.stop();
  hub = await launch(db);
  assert.deepEqual(await loads(), [1, 1, 1]);
  const who = await hub.join('Printer', producer.token);
  const reviewer = await hub.join('Print lead', lead.token);
  const resumed = await who.inbox();
  assert.deepEqual(resumed.pending_reviews, original.pending_reviews);
  assert.deepEqual(
    resumed.items.map((i: { id: string; action: string }) => [i.id, i.action]),
    [[next, 'submit']],
  );
  const card = (await reviewer.inbox()).items.find((i: { id: string }) => i.id === first);
  assert.equal(card.action, 'review');
  await reviewer.act({
    op: 'return',
    id: first,
    version: 3,
    note: 'Check the footer',
    evidence: 'Mismatch on page 5',
  });
  assert.deepEqual(await loads(), [1, 0, 0]);
  const returned = await who.inbox();
  assert.equal(returned.pending_reviews, undefined);
  assert.deepEqual(returned.items, resumed.items);
  assert.equal((await list(who)).find((j) => j.id === first)?.can_claim, false);
  await assert.rejects(who.act({ op: 'claim', id: first, version: 4 }), /still assigned/);
  await assert.rejects(
    who.act({ op: 'submit', id: first, version: 2, result: 'Stale', evidence: 'Old' }),
    /task changed/,
  );
  const second = await who.tool('company_action', {
    member_id: who.member,
    compact: true,
    change: { op: 'submit', id: next, version: 3, result: 'Index', evidence: 'Line count' },
  });
  assert.deepEqual(second.receipt.next_claim, { id: first, version: 4 });
  await who.act({ op: 'claim', id: first, version: 4 });
  const back = await who.act({ op: 'start', id: first, version: 5 });
  assert.match(JSON.stringify(back.dispatch?.inputs), /Mismatch on page 5/);
  await reviewer.act({
    op: 'accept',
    id: next,
    version: 4,
    note: 'Checked',
    evidence: 'All lines present',
  });
  assert.equal((await who.inbox()).items[0].id, first);
  assert.equal((await who.inbox()).pending_reviews, undefined);
});

test('a stopped employee receives a claim hint without taking unrelated queued work', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Lead');
  const worker = await hub.invite('Author', 'worker');
  await lead.act({ op: 'open', title: 'Sort records' });
  const team = (
    await lead.act({ op: 'department', title: 'Build', member: lead.member, capacity: 1 })
  ).board.departments[0].id;
  await lead.act({ op: 'staff', department: team, member: worker.member });
  const work = {
    op: 'create',
    department: team,
    acceptance: 'Rows sorted',
    title: 'Sort records',
    writes: ['src/sort'],
  };
  const current = (await lead.act({ ...work, worker: worker.member })).board.jobs[0];
  await worker.act({ op: 'start', id: current.id, version: 1 });
  const queued = (await lead.act({ ...work, title: 'Update help', writes: ['docs/help'] })).board
    .jobs[1];
  await lead.act({ op: 'cancel', id: current.id, version: 2 });
  const ack = await worker.tool('company_action', {
    member_id: worker.member,
    compact: true,
    change: { op: 'stopped', id: current.id, version: 3, evidence: 'Released writer' },
  });
  assert.deepEqual(ack.receipt.next_claim, { id: queued.id, version: queued.version });
  assert.equal(ack.task.state, 'cancelled');
  assert.equal(ack.dispatch, undefined);
  assert.equal((await hub.owner()).board.jobs[1].state, 'queued');
  const offer = (await worker.inbox()).items[0];
  assert.equal(offer.action, 'claim');
  assert.equal(offer.id, queued.id);
  await lead.act({ op: 'assign', worker: lead.member, ...ack.receipt.next_claim });
  await assert.rejects(worker.act({ op: 'claim', ...ack.receipt.next_claim }), /Already claimed/);
});

test('compact Work updates return the selected task without repeating the channel board', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-compact-')), 'room.db');
  const hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Coordinator');
  const staff = await hub.invite('Contributor', 'worker');
  const compact = (actor: typeof lead, change: object) =>
    actor.tool('company_action', {
      member_id: actor.member,
      compact: true,
      change,
    });
  const project = await compact(lead, { op: 'open', title: 'Manager overview' });
  assert.equal(project.receipt.id, 'project');
  assert.equal(project.receipt.version, undefined);
  assert.equal(project.receipt.state, undefined);
  assert.equal(project.receipt.goal_version, undefined);
  assert.equal(project.task, undefined);
  assert.equal(project.board, undefined);
  const department = (
    await compact(lead, { op: 'department', title: 'Delivery', member: lead.member, capacity: 1 })
  ).receipt.id;
  await compact(lead, { op: 'staff', member: staff.member, department });
  for (let i = 0; i < 5; i++)
    await lead.act({
      op: 'create',
      department,
      title: `Unrelated ${i}`,
      acceptance: 'Check baseline',
      writes: [],
    });
  const create = {
    op: 'create',
    department,
    title: 'Check row',
    constraints: ['Only integer amounts'],
    acceptance: 'No decimals',
    writes: [],
    request_id: 'scope-1',
  };
  const normal = await lead.act(create);
  const item = await compact(lead, create);
  assert.equal(item.receipt.reused, true);
  assert.equal(item.receipt.seq, normal.receipt?.seq);
  assert.equal(item.task.id, normal.receipt?.id);
  assert.equal(item.task.state, 'queued');
  assert.deepEqual(item.task.requirements, { task_type: 'implementation', difficulty: 'standard' });
  const claim = { op: 'claim', id: item.task.id, version: item.task.version };
  const won = await compact(staff, claim);
  assert.equal(won.task.state, 'assigned');
  assert.equal(won.task.worker, staff.member);
  assert.equal(won.task.reviewer, lead.member);
  assert.equal(won.dispatch, undefined);
  const replay = await compact(staff, claim);
  assert.deepEqual(replay.receipt, { ...won.receipt, reused: true });
  assert.deepEqual(replay.task, won.task);
  await assert.rejects(
    staff.tool('company_inbox', { compact: true, member_id: staff.member }),
    /only with company_action/,
  );
  await assert.rejects(staff.tool('company_board', { compact: true }), /only with company_action/);
  await assert.rejects(
    staff.tool('company_action', { compact: true, member_id: lead.member, change: claim }),
    /outside this invitation/,
  );
  const active = await compact(staff, { op: 'start', id: won.task.id, version: won.task.version });
  assert.equal(active.task.state, 'working');
  assert.equal(active.receipt.version, won.task.version + 1);
  assert.equal(active.receipt.version, active.task.version);
  assert.equal(active.receipt.state, 'working');
  assert.equal(active.receipt.goal_version, 1);
  assert.equal(active.dispatch.task_objective, create.title);
  assert.deepEqual(active.project_question.arguments, {
    room: 'general',
    member_id: staff.member,
    wait: false,
  });
  assert.deepEqual(active.dispatch.constraints, create.constraints);
  assert.deepEqual((await staff.inbox()).items[0].dispatch, active.dispatch);
  const submitted = await compact(staff, {
    op: 'submit',
    id: active.receipt.id,
    version: active.receipt.version,
    result: 'Verified row',
    evidence: 'Fixture check',
  });
  assert.equal(submitted.task.state, 'review');
  assert.equal(submitted.receipt.version, submitted.task.version);
  assert.equal(submitted.dispatch, undefined);
  const readback = await lead.act(create);
  assert.equal(readback.receipt?.seq, normal.receipt?.seq);
  assert.equal(readback.receipt?.revision, normal.receipt?.revision);
  assert.equal(readback.receipt?.version, submitted.task.version);
  assert.equal(readback.receipt?.state, 'review');
  const accepted = await compact(lead, {
    op: 'accept',
    id: submitted.task.id,
    version: submitted.task.version,
    note: 'Pass',
    evidence: 'Replayed',
  });
  assert.equal(accepted.task.state, 'accepted');
  for (const response of [project, item, won, replay, active, submitted, accepted]) {
    assert.ok(response.receipt.seq);
    for (const field of ['board', 'lead_seats', 'invited_seats', 'approvals', 'roadmap_sync_hint'])
      assert.equal(Object.hasOwn(response, field), false);
    assert.doesNotMatch(JSON.stringify(response), /Unrelated|Manager overview/);
  }
  assert.equal((await staff.tool('company_board', {})).board.jobs.length, 6);
  assert.ok(Buffer.byteLength(JSON.stringify(item)) < Buffer.byteLength(JSON.stringify(normal)));
});

test('desktop task labels use only current channel seats and leave ordinary task reads unchanged', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Editor');
  const worker = await hub.invite('Taylor', 'worker');
  const idle = await hub.request<{ token: string }>('access', 'POST', {
    name: 'Taylor',
    server_id: 'home',
    role: 'worker',
    channels: ['general'],
  });
  const who = async (token: string) =>
    (
      await hub.request<{ self: { id: string; seats: Record<string, string> } }>(
        'directory',
        'GET',
        undefined,
        token,
      )
    ).self;
  const same = await who(idle.token);
  const hidden = await hub.request<{ token: string }>('access', 'POST', {
    name: 'Not on board',
    server_id: 'home',
    role: 'worker',
    channels: ['delivery'],
  });
  await lead.act({ op: 'open', title: 'Catalog' });
  const department = (
    await lead.act({ op: 'department', title: 'Print', member: lead.member, capacity: 1 })
  ).receipt?.id;
  await lead.act({ op: 'staff', member: worker.member, department });
  await lead.act({
    op: 'create',
    department,
    worker: worker.member,
    title: 'Read proof',
    acceptance: 'Proof signed',
    writes: [],
  });
  const before = await hub.owner();
  type Result = {
    tasks: { worker_name?: string; wait?: { on_name?: string } }[];
    seat_names?: Record<string, Record<string, string>>;
  };
  const read = async (token?: string, opts = 'include_decisions=true&include_seat_names=true') =>
    hub.request<Result>(`tasks?server_id=home&${opts}`, 'GET', undefined, token);
  const normal = await read(lead.token, 'include_decisions=true');
  assert.equal(normal.seat_names, undefined);
  assert.equal((await read(lead.token, 'include_seat_names=true')).seat_names, undefined);
  assert.equal((await lead.tool('list_tasks', { include_decisions: true })).seat_names, undefined);
  const current = await read(lead.token);
  assert.deepEqual(current.tasks, normal.tasks);
  assert.equal(current.tasks[0].worker_name, 'Taylor');
  assert.equal(current.tasks[0].wait?.on_name, 'Taylor');
  assert.deepEqual(current.seat_names, {
    general: { [lead.member]: 'Editor', [worker.member]: 'Taylor', [same.seats.general]: 'Taylor' },
  });
  assert.deepEqual((await read()).seat_names, current.seat_names);
  const limited = await read(worker.token);
  assert.deepEqual(limited.seat_names, current.seat_names);
  assert.equal(limited.tasks[0].wait, undefined);
  assert.equal((await read(hidden.token)).seat_names, undefined);
  const server = await hub.request<{ id: string }>('servers', 'POST', { name: 'Other' });
  const separate = await hub.request<Result>(
    `tasks?include_decisions=true&include_seat_names=true&server_id=${server.id}`,
  );
  assert.equal(separate.seat_names, undefined);
  await hub.request(`access/${same.id}`, 'PATCH', {
    name: 'Taylor',
    server_id: 'home',
    role: 'worker',
    channels: ['delivery'],
  });
  assert.deepEqual((await read()).seat_names, {
    general: { [lead.member]: 'Editor', [worker.member]: 'Taylor' },
  });
  assert.equal((await read(idle.token)).seat_names, undefined);
  assert.equal((await hub.owner()).revision, before.revision);
  const id = before.board.jobs[0].id;
  await worker.act({ op: 'start', id, version: 1 });
  await worker.act({ op: 'submit', id, version: 2, result: 'Preview', evidence: 'Checked' });
  const decisions = async (opts: string) =>
    (
      await hub.request<{ decisions: { author: string; author_seat?: string }[] }>(
        `tasks?server_id=home&include_decisions=true${opts}`,
        'GET',
        undefined,
        lead.token,
      )
    ).decisions;
  const plain = await decisions('');
  assert.equal(plain[0].author, 'Taylor');
  assert.equal(plain[0].author_seat, undefined);
  assert.deepEqual(await decisions('&include_seat_names=true'), [
    { ...plain[0], author_seat: worker.member },
  ]);
  assert.deepEqual((await lead.tool('list_tasks', { include_decisions: true })).decisions, plain);
});

test('a director serving two teams sees a generic review hold without cross-team history', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Editor');
  const peer = await hub.invite('Independent reviewer');
  await lead.act({ op: 'open', title: 'New issue' });
  const team = async (title: string) => {
    const id = (await lead.act({ op: 'department', member: lead.member, title, capacity: 1 }))
      .receipt?.id;
    assert.ok(id);
    return id;
  };
  const a = await team('Production');
  const b = await team('Review');
  const create = async (department: string, title: string, scope: string, worker?: string) => {
    const id = (
      await lead.act({
        op: 'create',
        department,
        title,
        worker,
        writes: [scope],
        acceptance: 'Verified',
      })
    ).receipt?.id;
    assert.ok(id);
    return id;
  };
  const id = await create(a, 'Check layout', 'private-manuscript/page', lead.member);
  await lead.act({ op: 'start', id, version: 1 });
  const target = await create(b, 'Publish', 'private-manuscript');
  const free = await create(b, 'Index', 'private-manuscript-index');
  await lead.act({
    op: 'submit',
    id,
    version: 2,
    result: 'Production result',
    evidence: 'Page checked',
    usage: { input_tokens: 100, output_tokens: 20, cost_usd: 0.25 },
  });
  const compare = async (task: string) => lead.tool('company_board', { compare_task: task });
  const held = await compare(target);
  assert.deepEqual(await hub.request(`rooms/general/company?compare_task=${target}`), held);
  assert.equal(held.members.length, 1);
  assert.equal(held.members[0].availability, 'review_hold');
  assert.equal(held.members[0].submissions, 0);
  assert.equal(held.members[0].accepted.mean_cost_usd, null);
  assert.doesNotMatch(
    JSON.stringify(held),
    /private-manuscript|Production|binding|conversation_ref/,
  );
  const queued = async (token?: string) =>
    (await hub.request<Board>('rooms/general/company', 'GET', undefined, token)).board.jobs.find(
      (t) => t.id === target,
    );
  for (const token of [undefined, lead.token]) {
    const card = await queued(token);
    assert.equal(card?.blocked_by, id);
    assert.deepEqual(card?.review_holds, { [lead.member]: 'other_department' });
  }
  assert.equal((await queued(peer.token))?.review_holds, undefined);
  await assert.rejects(peer.tool('company_board', { compare_task: target }), /department lead/);
  assert.equal((await compare(free)).members[0].availability, 'available');
  await assert.rejects(
    lead.act({ op: 'assign', id: target, version: 1, worker: lead.member }),
    /under review/,
  );
  await peer.act({
    op: 'vote',
    id,
    version: 3,
    decision: 'approve',
    note: 'Checked',
    evidence: 'Page verified',
  });
  assert.equal((await queued())?.state, 'queued');
  assert.equal((await queued())?.review_holds, undefined);
  const ready = await compare(target);
  assert.equal(ready.members[0].availability, 'available');
  assert.equal(ready.members[0].submissions, 0);
});

test('assignment evidence follows each overlapping review across restart and decisions', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'review-reservations-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Editor');
  const other = await hub.invite('Editorial director');
  const workers = [await hub.invite('Rory', 'worker'), await hub.invite('Jo', 'worker')];
  await other.act({ op: 'open', title: 'Print issue' });
  const department = (
    await other.act({ op: 'department', member: lead.member, title: 'Editorial', capacity: 2 })
  ).receipt?.id;
  assert.ok(department);
  for (const who of workers) await lead.act({ op: 'staff', department, member: who.member });
  const create = async (title: string, scope: string, worker?: string) => {
    const id = (
      await lead.act({
        op: 'create',
        title,
        department,
        acceptance: 'Verified',
        worker,
        writes: [scope],
      })
    ).receipt?.id;
    assert.ok(id);
    return id;
  };
  const ids: string[] = [];
  for (const [i, who] of workers.entries()) {
    const id = await create(`Proof ${i}`, `private-print/page${i}`, who.member);
    ids.push(id);
    await who.act({ op: 'start', id, version: 1 });
    await who.act({
      op: 'submit',
      id,
      version: 2,
      result: 'Draft',
      evidence: 'Checked',
      usage: { cost_usd: 0.3, input_tokens: 200, output_tokens: 20 },
    });
  }
  const target = await create('Publish', 'PRIVATE-PRINT');
  const unrelated = await create('Publish index', 'private-print-index');
  type Member = { member: string; availability: string; submissions: number };
  type Report = { members: Member[] };
  const queued = async (token?: string) =>
    (await hub.request<Board>('rooms/general/company', 'GET', undefined, token)).board.jobs.find(
      (job) => job.id === target,
    );
  const report = async (id: string, token?: string) =>
    hub.request<Report>(`rooms/general/company?compare_task=${id}`, 'GET', undefined, token);
  const expected = { [workers[0].member]: ids[0], [workers[1].member]: ids[1] };
  const inspect = async (manager: Pick<typeof lead, 'tool'>) => {
    const saved = await hub.owner();
    const current = await manager.tool('company_board', { compare_task: target });
    assert.deepEqual(await report(target), current);
    assert.deepEqual(await report(target, lead.token), current);
    assert.doesNotMatch(
      JSON.stringify(current),
      /private-print|conversation_ref|workspace|binding|Draft|Checked/i,
    );
    assert.deepEqual((await queued())?.review_holds, expected);
    assert.deepEqual((await queued(lead.token))?.review_holds, expected);
    assert.equal((await queued(other.token))?.review_holds, undefined);
    assert.equal((await queued(workers[0].token))?.review_holds, undefined);
    assert.equal((await queued())?.blocked_by, ids[0]);
    for (const who of workers) {
      const row = current.members.find((r: Member) => r.member === who.member);
      assert.equal(row.availability, 'review_hold');
      assert.equal(row.submissions, 1);
      assert.equal(
        (await report(unrelated)).members.find((r) => r.member === who.member)?.availability,
        'available',
      );
    }
    assert.equal((await hub.owner()).revision, saved.revision);
  };
  await inspect(lead);
  await assert.rejects(report(target, other.token), /department lead/);
  for (const who of workers)
    await assert.rejects(
      lead.act({ op: 'assign', id: target, version: 1, worker: who.member }),
      /under review/,
    );
  await hub.stop();
  hub = await launch(db);
  const editor = await hub.join('Editor', lead.token);
  await hub.join('Rory', workers[0].token);
  await hub.join('Jo', workers[1].token);
  await inspect(editor);
  await editor.act({
    op: 'accept',
    id: ids[0],
    version: 3,
    note: 'Reviewed',
    evidence: 'Confirmed',
  });
  assert.deepEqual((await queued())?.review_holds, { [workers[1].member]: ids[1] });
  assert.deepEqual(
    (await report(target)).members.slice(1).map((r) => r.availability),
    ['available', 'review_hold'],
  );
  await editor.act({
    op: 'return',
    id: ids[1],
    version: 3,
    note: 'Fix the page',
    evidence: 'Margins',
  });
  assert.equal((await queued())?.review_holds, undefined);
  assert.deepEqual(
    (await report(target)).members.slice(1).map((r) => r.availability),
    ['available', 'available'],
  );
  assert.equal((await queued())?.state, 'queued');
});

test('a receiving lead can compare released channel staff before deciding who to add', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const director = await hub.invite('Director');
  const lead = await hub.invite('Manager');
  const experienced = await hub.invite('Returning writer', 'worker');
  const spare = await hub.invite('New writer', 'worker');
  const reviewer = await hub.invite('Independent', 'worker');
  await director.act({ op: 'open', title: 'Print issue' });
  const team = (
    await director.act({ op: 'department', member: lead.member, title: 'Publishing', capacity: 1 })
  ).board.departments[0].id;
  const other = (
    await director.act({ op: 'department', member: director.member, title: 'Art', capacity: 1 })
  ).board.departments[1].id;
  const brief = {
    op: 'create',
    acceptance: 'Read twice',
    writes: [],
    requirements: { task_type: 'testing', difficulty: 'routine' },
  };
  for (const [department, supervisor, worker, cost] of [
    [team, lead, experienced, 0.25],
    [other, director, spare, 9],
  ] as const) {
    await supervisor.act({ op: 'staff', department, member: worker.member });
    const id = (
      await supervisor.act({
        ...brief,
        title: 'Confidential draft',
        department,
        worker: worker.member,
      })
    ).receipt?.id;
    assert.ok(id);
    await worker.act({ op: 'start', id, version: 1 });
    await worker.act({
      op: 'submit',
      id,
      version: 2,
      result: 'private-path',
      evidence: 'Private report',
      usage: {
        input_tokens: 400,
        cached_input_tokens: 100,
        output_tokens: 20,
        wall_seconds: 30,
        cost_usd: cost,
      },
    });
    await supervisor.act({ op: 'accept', id, version: 3, note: 'ok', evidence: 'Checked' });
    await supervisor.act({ op: 'release', department, member: worker.member });
  }
  const current = await lead.act({
    ...brief,
    department: team,
    title: 'Current task',
    review_policy: {
      mode: 'cross_review',
      required_count: 1,
      pass_ratio: 100,
      reviewers: [reviewer.member],
    },
  });
  const id = current.receipt?.id;
  assert.ok(id);
  const read = () => lead.tool('company_board', { compare_task: id });
  const report = await read();
  assert.deepEqual(await hub.request(`rooms/general/company?compare_task=${id}`), report);
  assert.deepEqual(
    report.members.map((r: { member: string }) => r.member),
    [lead.member],
  );
  assert.deepEqual(
    report.pool.map((r: { member: string }) => r.member).sort(),
    [experienced.member, spare.member].sort(),
  );
  const known = report.pool.find((r: { member: string }) => r.member === experienced.member);
  const fresh = report.pool.find((r: { member: string }) => r.member === spare.member);
  assert.equal(known.accepted.tasks, 1);
  assert.equal(known.accepted.mean_cost_usd, 0.25);
  assert.equal(known.accepted.mean_wall_seconds, 30);
  assert.equal(known.accepted.cache_hit_rate, 0.25);
  assert.equal(fresh.submissions, 0);
  assert.equal(fresh.accepted.mean_cost_usd, null);
  assert.doesNotMatch(
    JSON.stringify(report),
    /private-path|Confidential draft|Private report|conversation_ref|workspace|usage_events/,
  );
  for (const actor of [director, experienced, spare, reviewer])
    await assert.rejects(actor.tool('company_board', { compare_task: id }), /department lead/);
  assert.equal((await hub.owner()).revision, current.revision);
  await hub.request('rooms/general', 'PATCH', { paused: true });
  assert.equal((await read()).pool, undefined);
  await hub.request('rooms/general', 'PATCH', { paused: false });
  await spare.tool('set_status', { member_id: spare.member, status: 'offline' });
  assert.deepEqual(
    (await read()).pool.map((r: { member: string }) => r.member),
    [experienced.member],
  );
  await lead.act({ op: 'staff', department: team, member: experienced.member });
  assert.equal((await read()).pool, undefined);
});

test('assignment evidence compares only the direct team and the same declared work', {
  timeout: 30000,
}, async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const [director, lead, producer, other] = await Promise.all([
    hub.invite('Director'),
    hub.invite('Team lead'),
    hub.invite('Builder', 'worker'),
    hub.invite('Reviewer', 'worker'),
  ]);
  await director.act({ op: 'open', title: 'Private owner objective' });
  const department = (
    await director.act({ op: 'department', member: lead.member, title: 'Exports', capacity: 2 })
  ).board.departments[0].id;
  for (const seat of [producer, other])
    await lead.act({ op: 'staff', department, member: seat.member });
  const requirements = { task_type: 'testing', difficulty: 'routine' };
  const make = {
    op: 'create',
    department,
    requirements,
    acceptance: 'Verified locally',
    writes: [],
  };
  const complete = async (title: string, kind: string, cost: number) => {
    const delivery = (
      await lead.act({
        ...make,
        title,
        worker: producer.member,
        requirements: { ...requirements, task_type: kind },
      })
    ).board.jobs.at(-1);
    assert.ok(delivery);
    const { id } = delivery;
    await producer.act({ op: 'start', id, version: 1 });
    await producer.act({
      op: 'submit',
      id,
      version: 2,
      result: 'private-file',
      evidence: 'Private worker evidence',
      usage: {
        cost_usd: cost,
        input_tokens: 400,
        cached_input_tokens: 100,
        output_tokens: 50,
        wall_seconds: 20,
      },
    });
    await lead.act({
      op: 'accept',
      id,
      version: 3,
      note: 'Good',
      evidence: 'Reviewed private-file',
    });
    return id;
  };
  await complete('Old title', 'testing', 0.25);
  const unrelated = await complete('Different task', 'debugging', 8);
  const queued = await lead.act({
    ...make,
    title: 'New export',
    review_policy: {
      mode: 'cross_review',
      required_count: 1,
      pass_ratio: 100,
      reviewers: [other.member],
    },
  });
  const id = queued.board.jobs.at(-1)?.id;
  assert.ok(id);
  const compare = { compare_task: id };
  const result = await lead.tool('company_board', compare);
  const path = `rooms/general/company?compare_task=${id}`;
  assert.deepEqual(await hub.request(path), result);
  assert.deepEqual(await hub.request(path, 'GET', undefined, lead.token), result);
  assert.equal(result.task, id);
  assert.equal(result.version, 1);
  assert.equal(result.revision, queued.revision);
  assert.deepEqual(result.requirements, requirements);
  assert.equal(result.members.length, 3);
  const row = result.members.find((r: { member: string }) => r.member === producer.member);
  assert.equal(row.submissions, 1);
  assert.equal(row.accepted.tasks, 1);
  assert.equal(row.accepted.mean_cost_usd, 0.25);
  assert.equal(row.accepted.mean_wall_seconds, 20);
  assert.equal(row.accepted.cache_hit_rate, 0.25);
  assert.equal(row.availability, 'available');
  const peer = result.members.find((r: { member: string }) => r.member === other.member);
  assert.equal(peer.availability, 'reviewer');
  assert.equal(peer.accepted.mean_cost_usd, null);
  assert.doesNotMatch(
    JSON.stringify(result),
    /Private|private-file|Old title|conversation_ref|workspace|dispatch|usage_events/,
  );
  await assert.rejects(lead.tool('company_board', { compare_task: unrelated }), /queued delivery/);
  for (const seat of [director, producer, other]) {
    await assert.rejects(seat.tool('company_board', compare), /department lead/);
    await assert.rejects(hub.request(path, 'GET', undefined, seat.token), /department lead/);
  }
  await assert.rejects(
    lead.act({ op: 'assign', id, version: 1, worker: other.member }),
    /review its own/,
  );
  const producerAccess = (
    await hub.request<{ self: { id: string } }>('directory', 'GET', undefined, producer.token)
  ).self;
  const topologySeat = async (token?: string) => {
    type Seat = { room: string; member_id: string; work_roles?: string[]; can_execute: boolean };
    const report = await hub.request<{ people: { seats: Seat[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    assert.doesNotMatch(
      JSON.stringify(report),
      /Review observers|private-file|conversation_ref|access_ids/,
    );
    const seat = report.people
      .flatMap((p) => p.seats)
      .find((s) => s.room === 'general' && s.member_id === producer.member);
    assert.ok(seat);
    return seat;
  };
  assert.deepEqual((await topologySeat()).work_roles, ['execute', 'review']);
  assert.equal((await topologySeat(other.token)).work_roles, undefined);
  const restricted = await hub.request<{ id: string; revision: number }>('groups', 'POST', {
    server_id: 'home',
    name: 'Review observers',
    color: 'blue',
    access_ids: [producerAccess.id],
    work: ['review'],
  });
  const currentRow = async () =>
    (await lead.tool('company_board', compare)).members.find(
      (r: { member: string }) => r.member === producer.member,
    );
  for (const viewer of [undefined, lead.token, producer.token]) {
    const seat = await topologySeat(viewer);
    assert.deepEqual(seat.work_roles, ['review']);
    assert.equal(seat.can_execute, false);
  }
  const unavailable = await currentRow();
  assert.deepEqual(unavailable, { ...row, availability: 'no_execute' });
  await assert.rejects(
    lead.act({ op: 'assign', id, version: 1, worker: producer.member }),
    /allow taking work/,
  );
  await assert.rejects(producer.tool('company_board', compare), /department lead/);
  const empty = await hub.request<{ id: string; revision: number }>(
    `groups/${restricted.id}`,
    'PATCH',
    { ...restricted, work: [] },
  );
  assert.deepEqual((await topologySeat(lead.token)).work_roles, []);
  assert.equal((await topologySeat(other.token)).work_roles, undefined);
  await hub.request(`groups/${restricted.id}`, 'PATCH', { ...empty, work: ['execute'] });
  assert.deepEqual((await topologySeat()).work_roles, ['execute']);
  assert.deepEqual(await currentRow(), row);
  assert.equal((await hub.owner()).revision, queued.revision);
  assert.equal((await producer.inbox()).items[0].action, 'claim');
  const won = await producer.act({ op: 'claim', id, version: 1 });
  assert.equal(won.receipt?.state, 'assigned');
  await assert.rejects(lead.tool('company_board', compare), /queued delivery/);
});

test('the usage ledger preserves partial and missing reports under each invitation across restart', async (t) => {
  const dir = await mkdtemp(path.join(tmpdir(), 'company-usage-'));
  const db = path.join(dir, 'usage.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [lead, writer, checker] = await Promise.all([
    hub.invite('Engineering'),
    hub.invite('Writer', 'worker'),
    hub.invite('Checker', 'worker'),
  ]);
  await lead.act({ op: 'open', title: 'Verify weekly totals' });
  const department = (
    await lead.act({
      op: 'department',
      title: 'Build',
      member: lead.member,
      capacity: 2,
    })
  ).board.departments[0].id;
  for (const { member } of [writer, checker]) await lead.act({ op: 'staff', department, member });
  const create = async (title: string) => {
    const view = await lead.act({
      op: 'create',
      department,
      title,
      acceptance: 'Totals match',
      writes: [],
    });
    const job = view.board.jobs.at(-1);
    assert.ok(job);
    return job;
  };
  const submit = async (
    seat: typeof writer,
    task: Board['board']['jobs'][number],
    usage?: object,
  ) => {
    const { id } = task;
    let version = task.version;
    for (const op of ['claim', 'start']) {
      const view = await seat.act({ op, id, version });
      const job = view.board.jobs.find((j) => j.id === id);
      assert.ok(job);
      version = job.version;
    }
    const view = await seat.act({
      op: 'submit',
      id,
      version,
      result: 'Totals',
      evidence: 'Fixture readback',
      usage,
    });
    const job = view.board.jobs.find((j) => j.id === id);
    assert.ok(job);
    return job;
  };
  const first = await submit(writer, await create('Export totals'), {
    input_tokens: 1000,
    output_tokens: 100,
    cached_input_tokens: 600,
    cost_usd: 0.5,
  });
  const retry = await lead.act({
    op: 'return',
    id: first.id,
    version: first.version,
    note: 'Correct totals',
    evidence: 'Rounding error',
  });
  await submit(writer, retry.board.jobs[0], {
    input_tokens: 500,
    output_tokens: 50,
    cached_input_tokens: 100,
    evidence_reference: 'private-meter',
  });
  const checked = await submit(checker, await create('Check totals'), {
    input_tokens: 0,
    output_tokens: null,
    cost_usd: 0,
  });
  await lead.act({
    op: 'accept',
    id: checked.id,
    version: checked.version,
    note: 'Complete',
    evidence: 'Checked fixture',
  });
  await submit(checker, await create('Compare totals'));
  const summary = (token?: string, suffix = '') =>
    hub.request<Summary>(`usage?room=general&group_by=member${suffix}`, 'GET', undefined, token);
  const before = await summary();
  assert.equal(before.total.submissions, 4);
  assert.equal(before.total.rework, 1);
  assert.equal(before.total.input_reported, 3);
  assert.equal(before.total.output_reported, 2);
  assert.equal(before.total.cache_input_tokens, 1500);
  assert.equal(before.total.cache_hit_rate, 0.4667);
  assert.equal(before.accepted?.tasks, 1);
  assert.equal(before.accepted?.complete, 1);
  assert.equal(before.accepted?.mean_input, 0);
  assert.equal(before.accepted?.mean_output, null);
  assert.equal(before.accepted?.mean_cost_usd, 0);
  assert.equal(before.accepted?.mean_wall_seconds, null);
  assert.equal(before.accepted?.cache_hit_rate, null);
  assert.equal(JSON.stringify(before).includes('private-meter'), false);
  await hub.stop();
  hub = await launch(db);
  assert.deepEqual(await summary(), before);
  const managed = await summary(lead.token);
  assert.equal(managed.scope, 'lead');
  assert.deepEqual(managed.groups, before.groups);
  const self = await summary(checker.token);
  assert.equal(self.scope, 'self');
  assert.deepEqual(
    self.groups?.map((g) => g.key),
    [`general/${checker.member}`],
  );
  assert.equal(self.total.submissions, 2);
  assert.equal(self.total.input_reported, 1);
  assert.equal(self.total.output_reported, 0);
  assert.equal(self.total.input_tokens, 0);
  assert.equal(self.total.cost_usd, 0);
  assert.equal(self.total.cost_reported, 1);
  assert.equal(self.total.cache_hit_rate, null);
  assert.equal(self.accepted?.tasks, 1);
  const writerOnly = await summary(writer.token);
  assert.equal(writerOnly.accepted?.tasks, 0);
  assert.equal(writerOnly.accepted?.mean_input, null);
  const tool = await hub.session(checker.token);
  assert.deepEqual(await tool('usage_summary', { group_by: 'member' }), self);
  const project = (name: string, rooms: string[]) =>
    hub.request<{ id: string }>(
      'project-views',
      'POST',
      { server_id: 'home', name, rooms },
      'local-company-owner',
      'X-Hakengaisya-Owner',
    );
  const view = await project('Published', ['general', 'leads']);
  await project('Overlapping', ['general']);
  const hidden = await project('Hidden', ['leads']);
  const scoped = await tool('usage_summary', {
    group_by: 'member',
    project: view.id,
    include_projects: true,
  });
  assert.deepEqual(scoped.total, self.total);
  assert.deepEqual(scoped.accepted, self.accepted);
  assert.equal(scoped.project, view.id);
  assert.equal(scoped.sessions, undefined);
  assert.equal(scoped.projects.length, 2);
  assert.ok(!JSON.stringify(scoped).includes('leads'));
  const combined = await summary(undefined, `&project=${view.id}`);
  assert.deepEqual(combined.total, before.total);
  assert.deepEqual(combined.accepted, before.accepted);
  const empty = await summary(checker.token, `&project=${hidden.id}`);
  assert.equal(empty.total.submissions, 0);
  assert.equal(empty.total.cache_hit_rate, null);
  assert.equal(empty.accepted?.tasks, 0);
  assert.equal((await summary(checker.token, `&member=${writer.member}`)).total.submissions, 0);
  const board = await hub.request<Board>('rooms/general/company', 'GET', undefined, checker.token);
  assert.equal(Object.hasOwn(board.board.jobs[0], 'usage'), false);
  assert.equal(JSON.stringify(board).includes('private-meter'), false);
});

test('invited MCP members retain board roles until the owner revokes channel access', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-seats-')), 'room.db');
  const hub = await launch(db);
  t.after(() => hub.stop());
  const { invite, request: api } = hub;
  const director = await invite('Director', 'lead');
  const lead = await invite('Engineering', 'lead');
  const staff = await invite('Builder', 'worker');
  await assert.rejects(
    hub.owner({ op: 'open', title: 'Unauthorized appointment', member: staff.member }),
    /allow planning or dispatching work/,
  );
  await hub.owner({ op: 'open', title: 'Test assigned work', member: director.member });
  await assert.rejects(
    director.act({ op: 'department', title: 'Test', member: staff.member, capacity: 1 }),
    /allow planning or dispatching work/,
  );
  const department = (
    await director.act({ op: 'department', title: 'Build', member: lead.member, capacity: 1 })
  ).board.departments[0].id;
  await lead.act({ op: 'staff', department, member: staff.member });
  await assert.rejects(staff.tool('read_messages', { room: 'leads' }), /outside this invitation/);
  await assert.rejects(
    staff.tool('company_action', {
      member_id: lead.member,
      change: { op: 'capacity', department, capacity: 7 },
    }),
    /outside this invitation/,
  );
  const { people }: { people: { name: string; id: string }[] } = await api('directory');
  const seat = people.find((p) => p.name === 'Builder');
  assert.ok(seat);
  await api(`access/${seat.id}`, 'DELETE');
  const res = await fetch(`${hub.base}/api/v1/rooms`, {
    headers: { authorization: `Bearer ${staff.token}` },
  });
  assert.equal(res.status, 401);
  assert.deepEqual((await hub.owner()).board.departments[0].staff, []);
  await assert.rejects(
    lead.act({ op: 'release', department, member: staff.member }),
    /not on this team/,
  );
});

test('reapplying the same Windows icon preserves the application bytes', {
  skip: process.platform !== 'win32',
}, async (t) => {
  const folder = await mkdtemp(path.join(tmpdir(), 'hkg-repeat-build-'));
  t.after(() => rm(folder, { recursive: true, force: true, maxRetries: 4 }));
  const app = path.join(folder, 'app.exe');
  const svg = path.resolve('apps/agent-chat/web/public/hakengaisya.svg');
  const { buildWindowsIcon, verifyWindowsIcon } = await import('../scripts/windows/icon.ts');
  const { NtExecutable } = await import('resedit');
  await writeFile(app, Buffer.from(NtExecutable.createEmpty(false, false).generate()));
  buildWindowsIcon(svg, app);
  const expected = await readFile(app);
  buildWindowsIcon(svg, app);
  verifyWindowsIcon(app);
  assert.ok(expected.equals(await readFile(app)), 'an unchanged icon changed the bundle ID');
  const replacement = path.join(folder, 'replacement.svg');
  await writeFile(
    replacement,
    '<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><rect width="32" height="32" fill="blue"/></svg>',
  );
  buildWindowsIcon(replacement, app);
  verifyWindowsIcon(app);
  const changed = await readFile(app);
  assert.ok(!expected.equals(changed), 'new icon artwork was ignored');
  buildWindowsIcon(replacement, app);
  assert.ok(changed.equals(await readFile(app)));
});

test('a chat listener after Hub restart cannot bind Work on behalf of a different MCP session', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'work-reconnect-')), 'hub.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare } = await continuationProject(hub);
  const task = (
    await lead.act({
      op: 'create',
      department: prepare.department,
      title: 'Check handout',
      acceptance: 'All pages present',
      worker: worker.member,
      writes: ['pages'],
    })
  ).receipt?.id;
  assert.ok(task);
  const initial = await worker.act({ op: 'start', id: task, version: 1 });
  const before = await hub.owner();
  const latest = (await hub.request<{ room: { latest_seq: number } }>('rooms/general')).room
    .latest_seq;
  await hub.stop();
  hub = await launch(db);
  const status = async () =>
    (
      await hub.request<{
        members: { member_id: string; last_read_seq: number; listener_active?: boolean }[];
      }>('rooms/general/members')
    ).members.find((m) => m.member_id === worker.member);
  const original = await status();
  assert.ok(original);
  const poll = hub.request<{ messages: { seq: number }[] }>(
    `rooms/general/wait?member_id=${worker.member}&after_seq=${latest}&timeout_sec=5`,
    'GET',
    undefined,
    worker.token,
  );
  const deadline = Date.now() + 3000;
  while (!(await status())?.listener_active && Date.now() < deadline)
    await new Promise((resolve) => setTimeout(resolve, 20));
  assert.ok((await status())?.listener_active);
  const client = await hub.session(worker.token);
  const seat = { room: 'general', member_id: worker.member };
  await assert.rejects(
    client('company_inbox', seat),
    (err) =>
      err instanceof Error &&
      /join_room/.test(err.message) &&
      /CLI listener/.test(err.message) &&
      !err.message.includes(worker.token),
  );
  const rejoined = await client('join_room', {
    ...seat,
    agent_name: 'Reviewer',
    client_type: 'fixture',
    conversation_ref: 'context-Reviewer',
  });
  assert.equal(rejoined.member.member_id, worker.member);
  const restored = await client('company_inbox', seat);
  assert.deepEqual(
    restored.items.find((i: { id: string }) => i.id === task).dispatch,
    initial.dispatch,
  );
  assert.equal((await hub.owner()).revision, before.revision);
  assert.ok((await status())?.listener_active);
  await hub.request('rooms/general/messages', 'POST', {
    as_human: true,
    content: 'Continue inspection',
    mentions: [worker.member],
  });
  assert.equal((await poll).messages.at(-1)?.seq, latest + 1);
  assert.equal((await status())?.last_read_seq, original.last_read_seq);
  await client('set_status', { ...seat, status: 'offline' });
  await assert.rejects(
    client('company_inbox', seat),
    (err) => err instanceof Error && /offline/i.test(err.message) && !/join_room/.test(err.message),
  );
});

test('Windows install survives moving the source and rejects broken updates without losing its runtime', {
  skip: process.platform !== 'win32',
  timeout: 40000,
}, async (t) => {
  const fixture = await mkdtemp(path.join(tmpdir(), 'hkg-install-'));
  t.after(() => rm(fixture, { recursive: true, force: true, maxRetries: 4 }));
  const source = path.join(fixture, 'New package');
  const app = path.join(source, 'hakengaisya.exe');
  const active = path.join(fixture, 'Local Tools', 'Programs', 'Hakengaisya', 'active-version');
  const secrets = path.join(fixture, 'Local Tools', 'Hakengaisya', 'clients');
  const codex = path.join(fixture, '.codex', 'config.toml');
  const env: NodeJS.ProcessEnv = {
    SystemRoot: process.env.SystemRoot,
    PATH: path.join(process.env.SystemRoot ?? 'C:\\Windows', 'System32'),
    USERPROFILE: fixture,
    HOME: fixture,
    LOCALAPPDATA: path.join(fixture, 'Local Tools'),
    APPDATA: path.join(fixture, 'Roaming'),
    CODEX_HOME: path.dirname(codex),
    TEMP: fixture,
    TMP: fixture,
  };
  await mkdir(path.join(source, 'runtime'), { recursive: true });
  for (const name of ['hakengaisya.exe', 'runtime/node.exe', 'runtime/LICENSE']) {
    await copyFile(path.resolve('dist', name), path.join(source, name));
  }
  const run = (exe: string, args: string[], input = '') =>
    execFileSync(exe, args, { env, input, encoding: 'utf8', windowsHide: true, stdio: 'pipe' });
  const dry = JSON.parse(run(app, ['install', '--clients', 'codex,omp', '--dry-run']));
  assert.equal(dry.warnings, undefined);
  const shadow = path.join(fixture, 'Other tools');
  await mkdir(shadow);
  const old = path.join(shadow, 'hakengaisya-room.exe');
  await writeFile(old, 'inert fixture');
  env.PATH = [shadow, path.dirname(active), env.PATH].join(path.delimiter);
  const warning = JSON.parse(run(app, ['install', '--clients', 'none', '--dry-run']));
  assert.equal(warning.warnings.length, 1);
  assert.match(warning.warnings[0], /PATH.*installed launcher/);
  assert.equal(warning.warnings[0].includes(shadow), false);
  const usage = spawnSync(app, ['wait', '--help'], { env, encoding: 'utf8', windowsHide: true });
  assert.match(usage.stderr, /one --follow per invitation/i);
  assert.match(usage.stderr, /one shot.*exit 0/i);
  await assert.rejects(readFile(active), /ENOENT/);
  await assert.rejects(readFile(codex), /ENOENT/);
  const key = `hkw_${'a'.repeat(64)}`;
  const installed = JSON.parse(
    run(app, ['install', '--clients', 'codex,omp', '--pair-stdin'], JSON.stringify({ codex: key })),
  );
  const entry = installed.binary_path;
  assert.deepEqual(installed.warnings, warning.warnings);
  assert.ok(installed.commands.length >= 2);
  for (const file of installed.commands) {
    assert.ok(file.startsWith(fixture + path.sep));
    const doc = await readFile(file, 'utf8');
    assert.ok(
      doc.includes(
        String.raw`& "$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe" wait --all-channels`,
      ),
    );
    assert.doesNotMatch(doc, /hakengaisya-room (wait|listen|ask)\b/);
    assert.ok(!doc.includes(key) && !doc.includes(fixture));
  }
  assert.equal(await readFile(old, 'utf8'), 'inert fixture');
  env.PATH = [path.dirname(entry), shadow, env.PATH].join(path.delimiter);
  assert.equal(JSON.parse(run(app, ['install', '--dry-run'])).warnings, undefined);
  assert.equal(entry, dry.binary_path);
  assert.equal(entry, path.join(path.dirname(active), 'hakengaisya-room.exe'));
  const { verifyWindowsIcon } = await import('../scripts/windows/icon.ts');
  verifyWindowsIcon(entry);
  await writeFile(entry, 'legacy launcher without an icon');
  assert.equal(JSON.parse(run(app, ['install'])).binary_path, entry);
  verifyWindowsIcon(entry);
  const first = await readFile(active, 'utf8');
  const before = await readFile(codex, 'utf8');
  assert.ok(
    before.includes('hakengaisya-room.exe') &&
      !before.includes('New package') &&
      !before.includes('hkw_'),
  );
  assert.ok(!(await readFile(path.join(secrets, 'codex.key'))).includes(key));
  await assert.rejects(readFile(path.join(fixture, '.cursor', 'mcp.json')), /ENOENT/);
  const versions = path.join(path.dirname(active), 'versions');
  const node = path.join(versions, installed.version_id, 'runtime', 'node.exe');
  await rm(node);
  assert.equal(JSON.parse(run(app, ['install'])).version_id, installed.version_id);
  assert.match(run(node, ['--version']), /^v24\./);
  await writeFile(active, 'invalid-active-pointer');
  assert.equal(JSON.parse(run(app, ['install'])).version_id, installed.version_id);
  assert.equal(await readFile(active, 'utf8'), first);
  const badCommand = spawnSync(entry, ['unknown-subcommand'], {
    env,
    windowsHide: true,
    encoding: 'utf8',
  });
  assert.equal(badCommand.status, 2);
  assert.doesNotMatch(badCommand.stderr, /launch: exit status/);
  const notice = path.join(source, 'runtime', 'LICENSE');
  const previousNotice = await readFile(notice);
  await writeFile(notice, Buffer.concat([previousNotice, Buffer.from('\n')]));
  const updated = JSON.parse(run(app, ['install']));
  assert.notEqual(updated.version_id, installed.version_id);
  assert.equal(updated.binary_path, entry);
  assert.equal(JSON.parse(run(entry, ['rollback'])).version_id, installed.version_id);
  assert.equal(await readFile(active, 'utf8'), first);
  const known = await readdir(versions);
  await writeFile(path.join(source, 'runtime', 'node.exe'), 'broken runtime');
  assert.throws(() => run(app, ['install', '--clients', 'cursor']), /private runtime/);
  assert.deepEqual(await readdir(versions), known);
  assert.equal(await readFile(active, 'utf8'), first);
  assert.equal(await readFile(codex, 'utf8'), before);
  await assert.rejects(readFile(path.join(fixture, '.cursor', 'mcp.json')), /ENOENT/);
  const moved = path.join(fixture, 'Moved download');
  for (let attempt = 0; ; attempt++) {
    try {
      await rename(source, moved);
      break;
    } catch (error) {
      const code = (error as NodeJS.ErrnoException).code;
      if (attempt >= 5 || !code || !['EPERM', 'EBUSY', 'EACCES'].includes(code)) throw error;
      await new Promise((resolve) => setTimeout(resolve, 50 * 2 ** attempt));
    }
  }
  await assert.rejects(readFile(app), /ENOENT/);
  assert.ok((await stat(path.join(moved, 'hakengaisya.exe'))).isFile());
  assert.match(run(entry, ['version']), /hakengaisya-room/);
  const binary = path.join(path.dirname(active), 'versions', first.trim(), 'hakengaisya-room.exe');
  verifyWindowsIcon(binary);
  const shadowed = await launch(':memory:', {
    binary,
    env: { ...env, PATH: [shadow, env.PATH].join(path.delimiter) },
  });
  try {
    const status = await shadowed.request<{ launcher_conflict?: boolean }>('updates');
    assert.equal(status.launcher_conflict, true);
    assert.ok(!JSON.stringify(status).includes('Other tools'));
    const employee = await shadowed.invite('Reader', 'worker');
    await assert.rejects(
      shadowed.request('updates', 'GET', undefined, employee.token),
      /FORBIDDEN/i,
    );
  } finally {
    await shadowed.stop();
  }
  const hub = await launch(':memory:', { binary, env });
  try {
    const meta = await hub.request<{ executable: string }>('meta');
    assert.equal(meta.executable, entry);
    const status = await hub.request<{ launcher_conflict?: boolean }>('updates');
    assert.equal(status.launcher_conflict, undefined);
    const lead = await hub.invite('Local lead');
    const board = await lead.act(intake);
    assert.equal(board.board.jobs[0].worker, lead.member);
    assert.equal(
      (await lead.act({ op: 'start', id: 'T1', version: 1 })).board.jobs[0].state,
      'working',
    );
  } finally {
    await hub.stop();
  }
});

const humanReview = { mode: 'human_only', required_count: 1, pass_ratio: 100 };
const intake = {
  op: 'intake',
  title: 'Invoice export',
  acceptance: 'Totals match',
  writes: ['app/export', 'test/invoice'],
  request_id: 'general/42/export',
};

type DecisionCard = {
  server: string;
  project: string;
  task: string;
  version: number;
  fingerprint: string;
  state: string;
  current_version: number;
  worker: string;
  reviewer: string;
  reviewer_name: string;
  question_id?: string;
  stale: boolean;
  closed: boolean;
  can_review: boolean;
  can_merge: boolean;
  review?: {
    decision: string;
    version: number;
    seq: number;
    actor: string;
    note?: string;
    evidence?: string;
  };
  merge?: { decision: string; actor: string; at: string; expired_at?: string };
  reused?: boolean;
};

function decisionRef(card: DecisionCard) {
  const { server, project, task, version, fingerprint } = card;
  return { server, project, task, version, fingerprint };
}

async function submittedDelivery(
  hub: ReturnType<typeof connectFixture>,
  delegated = false,
  policy?: object,
) {
  const director = await hub.invite('Project director');
  const lead = await hub.invite('Engineering lead');
  const producer = delegated ? lead : director;
  let id: string;
  if (delegated) {
    await director.act({ op: 'open', title: 'Delivery check' });
    const d = await director.act({
      op: 'department',
      title: 'Engineering',
      member: lead.member,
      capacity: 1,
    });
    const team = d.board.departments[0].id;
    id = (await lead.act({ ...intake, op: 'create', department: team, worker: lead.member })).board
      .jobs[0].id;
  } else {
    id = (await director.act({ ...intake, review_policy: policy ?? humanReview })).board.jobs[0].id;
  }
  await producer.act({ op: 'start', id, version: 1 });
  await producer.act({
    op: 'submit',
    id,
    version: 2,
    result: 'invoice.csv',
    evidence: 'Totals match the fixture',
  });
  const board = await hub.request<{ approvals: Record<string, DecisionCard> }>(
    'rooms/general/company',
  );
  const ref = decisionRef(board.approvals[id]);
  const linked = await producer.tool('ask_user', { member_id: producer.member, delivery: ref });
  const qid = linked.question.id;
  const route = `rooms/general/delivery/${qid}`;
  const read = (token?: string) => hub.request<DecisionCard>(route, 'GET', undefined, token);
  const decide = (args: object, token?: string) =>
    hub.request<DecisionCard>(
      route,
      'POST',
      { ...ref, ...args },
      token,
      token ? 'X-Hakengaisya-Member' : 'X-Hakengaisya-Owner',
    );
  return { director, lead, producer, read, decide, id, qid, ref, route, question: linked.question };
}

const decision = {
  review: 'accept',
  evidence: 'Checked totals',
  note: 'Accepted after independent verification',
  request_id: 'qa-approval-test',
};

test('peer votes survive restart, cannot double count, and gate Work and linked approvals together', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'peer-review-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const writer = await hub.invite('Writer');
  const alice = await hub.invite('First peer', 'worker');
  const bob = await hub.invite('Second peer', 'worker');
  const outsider = await hub.invite('Other lead');
  const review_policy = {
    mode: 'cross_review',
    required_count: 2,
    pass_ratio: 80,
    reviewers: [alice.member, bob.member],
  };
  const id = (await writer.act({ ...intake, review_policy })).board.jobs[0].id;
  await writer.act({ op: 'start', id, version: 1 });
  const submitted = await writer.act({
    op: 'submit',
    id,
    version: 2,
    result: 'invoice.csv',
    evidence: 'Computed totals',
  });
  assert.equal(JSON.stringify(submitted).includes('review_bindings'), false);
  const evidence = { evidence: 'Verified totals', note: 'Looks correct' };
  const vote = { op: 'vote', id, version: 3, decision: 'approve', ...evidence };
  const sign = { ...evidence, op: 'accept', id, version: 3 };
  const item = (await alice.inbox()).items[0];
  assert.equal(item.action, 'vote');
  assert.deepEqual(item.writes, []);
  assert.equal(item.result, 'invoice.csv');
  assert.deepEqual((await outsider.inbox()).items, []);
  await assert.rejects(writer.act(vote), /eligible independent/);
  await assert.rejects(outsider.act(vote), /eligible independent/);
  await assert.rejects(hub.owner(sign), /direct lead/);
  const board = await hub.request<{ approvals: Record<string, DecisionCard> }>(
    'rooms/general/company',
  );
  const ref = decisionRef(board.approvals[id]);
  const linked = await writer.tool('ask_user', { member_id: writer.member, delivery: ref });
  const route = `rooms/general/delivery/${linked.question.id}`;
  type Reviewed = DecisionCard & {
    review_outcome: string;
    review_revision: number;
    review_votes?: { member: string; revision: number }[];
  };
  const get = () => hub.request<Reviewed>(route);
  const approve = (revision: number) =>
    hub.request<Reviewed>(
      route,
      'POST',
      { ...ref, ...decision, review_revision: revision },
      undefined,
      'X-Hakengaisya-Owner',
    );
  const race = await Promise.allSettled([alice.act(vote), alice.web(vote)]);
  assert.equal(race.filter((r) => r.status === 'fulfilled').length, 1);
  const one = await get();
  assert.equal(one.stale, false);
  assert.equal(one.review_votes?.length, 1);
  assert.equal(one.review_outcome, 'pending');
  assert.equal(one.can_review, false);
  await assert.rejects(approve(one.review_revision), /PERMISSION_DENIED/);
  assert.deepEqual((await alice.inbox()).items, []);
  await hub.stop();
  hub = await launch(db);
  const again = await hub.join('Second peer', bob.token);
  assert.equal((await get()).review_votes?.length, 1);
  const closing = await again.act(vote);
  assert.equal(closing.receipt?.state, 'accepted');
  const accepted = await get();
  assert.equal(accepted.review_outcome, 'passed');
  assert.equal(accepted.can_review, false);
  assert.equal(accepted.review?.actor, alice.member);
  assert.equal(accepted.reviewer_name, 'Independent peers');
  assert.equal(accepted.can_merge, true);
  await assert.rejects(approve(one.review_revision), /PERMISSION_DENIED/);
  await assert.rejects(
    hub.owner({ ...sign, review_revision: one.review_revision }),
    /task changed/,
  );
  assert.equal(accepted.state, 'accepted');
  assert.equal(accepted.review_votes?.length, 2);
  assert.equal(accepted.merge, undefined);
  await assert.rejects(again.act(vote), /task changed|closed/);
});

test('a failed peer ballot corrects the task and expires an earlier merge grant', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, director, id, read, decide } = await submittedDelivery(hub, false, {
    mode: 'cross_review',
    required_count: 2,
    pass_ratio: 80,
  });
  const second = await hub.invite('Second reviewer');
  assert.equal((await read()).reviewer_name, 'Independent peers');
  assert.equal((await read()).can_review, false);
  assert.equal(
    (await decide({ merge: 'allow', request_id: 'merge-before-review' })).merge?.decision,
    'allow',
  );
  const check = { op: 'vote', id, version: 3, note: 'Missing tax', evidence: 'Line 4 is empty' };
  await lead.act({ ...check, decision: 'changes' });
  const end = await second.web({
    ...check,
    decision: 'approve',
    note: 'OK',
    evidence: 'Totals only',
  });
  assert.equal(end.board.jobs[0].state, 'queued');
  assert.equal(end.board.jobs[0].review_history?.at(-1)?.reviewer, lead.member);
  const failed = await read();
  assert.equal(failed.review?.actor, lead.member);
  assert.equal(failed.review?.evidence, check.evidence);
  assert.equal(failed.review?.note, check.note);
  assert.equal(failed.review?.decision, 'return');
  assert.equal(failed.merge?.decision, 'expired');
  assert.equal(failed.stale, true);
  assert.equal(failed.can_merge, false);
  assert.equal((await director.inbox()).items[0].action, 'assign');
});

test('the Hub removes peer eligibility when an access group takes review away', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { lead, id, read } = await submittedDelivery(hub, false, {
    mode: 'cross_review',
    required_count: 1,
    pass_ratio: 100,
  });
  const dir = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    lead.token,
  );
  assert.equal((await lead.inbox()).items[0].action, 'vote');
  const panel = await hub.request<{ entries: { seats: { tasks?: { reviews: number } }[] }[] }>(
    'model-directory',
  );
  assert.ok(panel.entries.flatMap((e) => e.seats).every((seat) => !seat.tasks?.reviews));
  await hub.request('groups', 'POST', {
    server_id: 'home',
    name: 'No review',
    color: 'green',
    access_ids: [dir.self.id],
    work: ['execute'],
  });
  const vote = { op: 'vote', id, version: 3, decision: 'approve', evidence: 'Checked', note: 'OK' };
  assert.deepEqual((await lead.inbox()).items, []);
  await assert.rejects(lead.act(vote), /allow reviewing work/);
  await assert.rejects(lead.web(vote), /allow reviewing work/);
  assert.equal((await read()).state, 'review');
  const other = await hub.invite('Independent lead');
  assert.equal((await other.act(vote)).receipt?.state, 'accepted');
  assert.equal((await read()).reviewer_name, 'Independent lead');
});

test('a group change after a vote lets replacement peers finish a linked director ballot', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { id, lead, read, director } = await submittedDelivery(hub, false, {
    mode: 'cross_review',
    required_count: 2,
    pass_ratio: 100,
  });
  const second = await hub.invite('Second');
  const alternate = await hub.invite('Alternate');
  const vote = {
    op: 'vote',
    id,
    version: 3,
    decision: 'approve',
    note: 'Looks good',
    evidence: 'recounted',
  };
  await lead.act(vote);
  const dir = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    lead.token,
  );
  await hub.request('groups', 'POST', {
    server_id: 'home',
    name: 'No reviews',
    color: 'green',
    access_ids: [dir.self.id],
    work: ['execute'],
  });
  assert.equal((await second.inbox()).items[0].action, 'vote');
  await assert.rejects(lead.act(vote), /allow reviewing work/);
  const pending = await second.act(vote);
  assert.equal(pending.receipt?.state, 'review');
  assert.equal((await read()).review, undefined);
  assert.equal((await alternate.inbox()).items[0].action, 'vote');
  const closed = await alternate.web(vote);
  assert.equal(closed.receipt?.state, 'accepted');
  const card = await read();
  assert.equal(card.reviewer_name, 'Independent peers');
  assert.equal(card.review?.actor, second.member);
  assert.equal(card.merge, undefined);
  const last = closed.board.jobs[0].review_history?.at(-1) as {
    votes?: { member: string }[];
    excluded_votes?: { member: string }[];
  };
  assert.deepEqual(
    last.votes?.map((v) => v.member),
    [second.member, alternate.member],
  );
  assert.deepEqual(
    last.excluded_votes?.map((v) => v.member),
    [lead.member],
  );

  const previous = await hub.request<{ records: RecordItem[] }>(
    `work-history?room=general&task=${id}`,
  );
  const accepted = previous.records[0];
  assert.equal(accepted.action, 'accept');
  assert.equal(accepted.worker, director.member);
  assert.equal(accepted.version, 3);
  assert.equal(accepted.seq, card.review?.seq);
  const entry = await director.tool('write_work_note', {
    member_id: director.member,
    record_id: accepted.id,
    scope: 'department',
    finding: 'A reviewer lost eligibility after voting.',
    evidence: `General #${accepted.seq}, excluded vote and two eligible votes`,
    next: 'Replace a revoked voter. Keep a vote when the reviewer is only offline.',
    request_id: 'review-regression',
  });
  const repeat = await director.act({
    ...intake,
    title: 'Verify reviewer availability',
    request_id: 'offline-check',
    review_policy: { mode: 'cross_review', required_count: 2, pass_ratio: 100 },
  });
  const retry = repeat.receipt?.id;
  assert.ok(retry && retry !== id);
  assert.equal((await director.inbox()).prior_lessons[0].note_id, entry.id);
  await director.act({ op: 'start', id: retry, version: 1 });
  await director.act({
    op: 'submit',
    id: retry,
    version: 2,
    result: 'Reviewed',
    evidence: 'Test offline retention',
  });
  await second.act({ ...vote, id: retry });
  await second.tool('set_status', { member_id: second.member, status: 'offline' });
  const verified = await alternate.web({ ...vote, id: retry });
  assert.equal(verified.receipt?.state, 'accepted');
  const current = await hub.request<{ records: RecordItem[] }>(
    `work-history?room=general&task=${retry}`,
  );
  assert.equal(current.records[0].comparison?.seq, accepted.seq);
});

type PendingCard = {
  room: string;
  question_id: string;
  message_seq: number;
  action: string;
  title: string;
  author: string;
  blocking?: boolean;
  project?: string;
  task?: string;
  version?: number;
};
const forViewer = async (hub: ReturnType<typeof connectFixture>, token?: string) =>
  (
    await hub.request<{ decisions: PendingCard[] }>(
      'tasks?include_decisions=true',
      'GET',
      undefined,
      token,
    )
  ).decisions;

test('personal decisions keep unanswered cards across a restart without touching the read cursor', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'personal-decisions-')), 'hub.db');
  let h = await launch(db);
  t.after(() => h.stop());
  const agent = await h.invite('Editorial');
  const ask = (args: object) => agent.tool('ask_user', { member_id: agent.member, ...args });
  const note = (
    await ask({ kind: 'open', title: 'Proof', questions: [{ prompt: 'Which paper?' }] })
  ).question;
  const priority = (
    await ask({
      kind: 'open',
      blocking: true,
      title: 'Budget',
      questions: [{ prompt: 'What is the cap?' }],
    })
  ).question;
  const approval = (
    await ask({
      kind: 'approval',
      title: 'Change requested',
      questions: [{ prompt: 'Use the new cover?' }],
    })
  ).question;
  const rank = (
    await ask({
      kind: 'ranking',
      title: 'Print order',
      questions: [{ prompt: 'Which first?', options: [{ label: 'Cover' }, { label: 'Spine' }] }],
    })
  ).question;
  const cursor = async () =>
    (await h.request<{ room: { human_last_read_seq: number } }>('rooms/general')).room
      .human_last_read_seq;
  const initial = await cursor();
  assert.equal(typeof initial, 'number');
  assert.equal((await h.request<{ decisions?: unknown }>('tasks')).decisions, undefined);
  const rows = await forViewer(h);
  assert.equal(rows.length, 4);
  assert.equal(rows[0].question_id, priority.id);
  assert.equal(rows[0].blocking, true);
  assert.equal(rows.find((x) => x.question_id === approval.id)?.action, 'approval');
  assert.equal(rows.find((x) => x.question_id === rank.id)?.action, 'rank');
  assert.equal(rows.find((x) => x.question_id === note.id)?.action, 'answer');
  assert.equal(await cursor(), initial);
  assert.deepEqual(await forViewer(h, agent.token), []);
  const owner = await h.session();
  assert.deepEqual((await owner('list_tasks', { include_decisions: true })).decisions, rows);
  assert.deepEqual((await agent.tool('list_tasks', { include_decisions: true })).decisions, []);
  assert.deepEqual(
    (await owner('list_tasks', { include_decisions: true, server_id: 'elsewhere' })).decisions,
    [],
  );
  await h.stop();
  h = await launch(db);
  assert.deepEqual(await forViewer(h), rows);
  await h.request(`questions/${priority.id}/answer`, 'POST', {
    answers: [{ question_id: priority.items[0].id, custom_text: '100' }],
  });
  await h.request(`questions/${note.id}/cancel`, 'POST', {});
  assert.deepEqual(
    (await forViewer(h)).map((x) => x.question_id).sort(),
    [rank.id, approval.id].sort(),
  );
});

test('personal decisions include a direct human-only Work review exactly once', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const lead = await h.invite('Desk');
  const id = (await lead.act({ ...intake, review_policy: humanReview })).board.jobs[0].id;
  await lead.act({ op: 'start', id, version: 1 });
  assert.deepEqual(await forViewer(h), []);
  await lead.act({ op: 'submit', id, version: 2, result: 'Checks', evidence: 'Rows match' });
  const [item] = await forViewer(h);
  assert.equal(item.action, 'review');
  assert.equal(item.question_id, undefined);
  assert.equal(item.task, id);
  assert.equal(item.version, 3);
  assert.deepEqual(await forViewer(h, lead.token), []);
  const board = await h.request<{ approvals: Record<string, DecisionCard> }>(
    'rooms/general/company',
  );
  const card = await lead.tool('ask_user', {
    member_id: lead.member,
    delivery: decisionRef(board.approvals[id]),
  });
  const linked = await forViewer(h);
  assert.equal(linked.length, 1);
  assert.equal(linked[0].question_id, card.question.id);
  assert.equal(linked[0].action, 'review_and_merge');
  await h.owner({ op: 'accept', id, version: 3 });
  assert.equal((await forViewer(h))[0].action, 'merge');
});

test('personal decisions separate the supervisor review and owner merge choices', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { id, lead, director, qid, decide } = await submittedDelivery(h, true);
  const rows = await forViewer(h, director.token);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].action, 'review');
  assert.equal(rows[0].task, id);
  assert.equal(rows[0].question_id, qid);
  assert.equal(rows[0].version, 3);
  assert.deepEqual(
    (await director.tool('list_tasks', { include_decisions: true })).decisions,
    rows,
  );
  assert.deepEqual(await forViewer(h, lead.token), []);
  assert.equal((await forViewer(h))[0].action, 'merge');
  await decide({ merge: 'deny', request_id: 'skip-merge' });
  assert.deepEqual(await forViewer(h), []);
  assert.deepEqual(await forViewer(h, director.token), rows);
  await h.request('rooms/general', 'PATCH', { paused: true });
  assert.deepEqual(await forViewer(h, director.token), []);
  await h.request('rooms/general', 'PATCH', { paused: false });
  assert.deepEqual(await forViewer(h, director.token), rows);
  const dir = await h.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    director.token,
  );
  await h.request('groups', 'POST', {
    server_id: 'home',
    name: 'No reviews',
    color: 'green',
    access_ids: [dir.self.id],
    work: ['execute'],
  });
  assert.deepEqual(await forViewer(h, director.token), []);
  assert.deepEqual((await director.tool('list_tasks', { include_decisions: true })).decisions, []);
});

test('personal decisions never ask the owner to sign a peer ballot or act on a replaced task', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { id, lead } = await submittedDelivery(h, false, {
    mode: 'cross_review',
    required_count: 1,
    pass_ratio: 100,
  });
  const [pending] = await forViewer(h);
  assert.equal(pending.action, 'merge');
  assert.deepEqual(await forViewer(h, lead.token), []);
  assert.equal((await lead.inbox()).items[0].action, 'vote');
  await h.owner({
    op: 'revise',
    id,
    version: 3,
    title: 'New proof',
    acceptance: 'Updated',
    writes: ['changed'],
  });
  assert.deepEqual(await forViewer(h), []);
});

test('a peer delivery asks the owner only about merge while votes stay in Work', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const { question, read, lead, id, decide } = await submittedDelivery(hub, false, {
    mode: 'cross_review',
    required_count: 1,
    pass_ratio: 100,
  });
  assert.deepEqual(
    question.items.map((x: { id: string }) => x.id),
    ['merge'],
  );
  assert.match(question.description, /independent peers.*op=vote/i);
  assert.doesNotMatch(question.description, /invoice|Totals match|director|Engineering lead/i);
  await decide({ merge: 'allow', request_id: 'merge-before-vote' });
  const pending = await read();
  assert.equal(pending.state, 'review');
  assert.equal(pending.review, undefined);
  assert.equal(pending.merge?.decision, 'allow');
  assert.equal(pending.can_merge, false);
  assert.equal(pending.can_review, false);
  assert.equal((await lead.inbox()).items[0].action, 'vote');
  await lead.act({
    op: 'vote',
    id,
    version: 3,
    decision: 'approve',
    note: 'Checked',
    evidence: 'Passed',
  });
  const done = await read();
  assert.equal(done.review?.decision, 'accept');
  assert.equal(done.merge?.decision, 'allow');
  assert.equal(done.closed, true);
});

test('a linked delivery records separate decisions and safely replays after restart', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-card-')), 'room.db');
  let h = await launch(db);
  t.after(() => h.stop());
  const { director, lead, read, decide, ref, qid, id, route, question } =
    await submittedDelivery(h);
  assert.deepEqual(
    question.items.map((x: { id: string }) => x.id),
    ['review', 'merge'],
  );
  assert.match(question.description, /owner decides acceptance/);
  const before = await read();
  assert.equal(before.reviewer, 'human_general');
  assert.equal(before.worker, director.member);
  assert.equal(before.can_review, true);
  assert.equal(before.can_merge, true);
  await assert.rejects(decide(decision, director.token), /PERMISSION_DENIED/);
  await assert.rejects(decide(decision, lead.token), /PERMISSION_DENIED/);
  await assert.rejects(decide({ ...decision, project: 'different' }), /DELIVERY_CHANGED/);
  await assert.rejects(decide({ ...decision, version: 4 }), /DELIVERY_CHANGED/);
  await assert.rejects(decide({ ...decision, fingerprint: 'mismatch' }), /DELIVERY_CHANGED/);
  await assert.rejects(
    h.request(`questions/${qid}/answer`, 'POST', { answers: [] }),
    /linked delivery/,
  );
  const unbound = await director.tool('ask_user', {
    member_id: director.member,
    kind: 'approval',
    title: 'Accept T1 and allow local merge',
    questions: [{ prompt: 'Accept T1?' }],
  });
  await h.request(`questions/${unbound.question.id}/answer`, 'POST', {
    answers: [{ question_id: 'q1', selected_option_ids: ['approve'] }],
  });
  assert.equal((await read()).review, undefined);
  const merge = await decide({ merge: 'allow', request_id: 'merge-allowed' });
  assert.equal(merge.merge?.decision, 'allow');
  assert.equal(merge.review, undefined);
  assert.equal(merge.state, 'review');
  assert.equal(merge.current_version, 3);
  assert.equal(merge.closed, false);
  await assert.rejects(decide({ ...decision, note: 'x'.repeat(501) }), /review note/);
  assert.equal((await read()).review, undefined);
  const pair = await Promise.all([decide(decision), decide(decision)]);
  assert.equal(pair.filter((r) => r.reused).length, 1);
  assert.equal(pair[0].review?.seq, pair[1].review?.seq);
  assert.equal(pair[0].review?.decision, 'accept');
  assert.equal(pair[0].state, 'accepted');
  assert.equal(pair[0].current_version, 4);
  const refreshed = await director.inbox();
  assert.equal(refreshed.approvals[id].review.seq, pair[0].review?.seq);
  assert.equal(refreshed.approvals[id].merge.decision, 'allow');
  const next = await director.act({
    ...intake,
    title: 'Second export',
    request_id: 'second/export',
  });
  const nextID = next.receipt?.id;
  assert.ok(nextID);
  assert.equal(next.board.jobs.find((j) => j.id === nextID)?.state, 'assigned');
  await director.act({ op: 'start', id: nextID, version: 1 });
  assert.equal(
    (await director.inbox()).items.some((item: { id: string }) => item.id === nextID),
    true,
  );
  assert.equal(pair[0].closed, true);
  assert.equal((await h.owner()).board.jobs.find((j) => j.id === id)?.version, 4);
  assert.equal(
    (await director.inbox()).items.some((item: { id: string }) => item.id === id),
    false,
  );
  await h.stop();
  h = await launch(db);
  const replay = await h.request<DecisionCard>(
    route,
    'POST',
    { ...ref, ...decision },
    undefined,
    'X-Hakengaisya-Owner',
  );
  assert.equal(replay.reused, true);
  assert.equal(replay.merge?.decision, 'allow');
  assert.equal(replay.review?.seq, pair[0].review?.seq);
  await assert.rejects(
    h.request(
      route,
      'POST',
      { ...ref, ...decision, note: 'changed' },
      undefined,
      'X-Hakengaisya-Owner',
    ),
    /DELIVERY_CHANGED/,
  );
});

test('the actual director reviews a producing lead while the owner controls local merge', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { director, lead, decide, read } = await submittedDelivery(h, true);
  const urgent = async (token?: string) =>
    (
      await h.request<{ room: { attention: { urgent: number } } }>(
        'rooms/general/members',
        'GET',
        undefined,
        token,
      )
    ).room.attention.urgent;
  assert.equal(await urgent(), 1);
  assert.equal(await urgent(director.token), 1);
  assert.equal(await urgent(lead.token), 0);
  assert.equal((await read()).can_review, false);
  assert.equal((await read(director.token)).can_review, true);
  await assert.rejects(decide(decision), /PERMISSION_DENIED/);
  await assert.rejects(
    decide({ ...decision, merge: 'allow' }, director.token),
    /PERMISSION_DENIED/,
  );
  await assert.rejects(decide(decision, lead.token), /PERMISSION_DENIED/);
  const result = await decide(decision, director.token);
  assert.equal(result.review?.actor, director.member);
  assert.equal(result.merge, undefined);
  assert.equal(result.state, 'accepted');
  assert.equal((await director.inbox()).items.length, 0);
  assert.equal((await lead.inbox()).items.length, 0);
  assert.equal(await urgent(director.token), 0);
  assert.equal(await urgent(), 1);
  const denied = await decide({ merge: 'deny', request_id: 'deny-merge-1' });
  assert.equal(await urgent(), 0);
  assert.equal(denied.merge?.decision, 'deny');
  assert.equal(denied.review?.decision, 'accept');
  assert.equal(denied.closed, true);
});

test('owner acceptance has optional fields and keeps explicit task requirements on both paths', async (t) => {
  for (const [note, evidence] of [
    [false, false],
    [false, true],
    [true, false],
    [true, true],
  ]) {
    const h = await launch(':memory:');
    t.after(() => h.stop());
    const policy =
      note || evidence
        ? {
            mode: 'human_only',
            required_count: 1,
            pass_ratio: 100,
            require_owner_note: note,
            require_owner_evidence: evidence,
          }
        : undefined;
    const { id, decide, read, ref } = await submittedDelivery(h, false, policy);
    const accept = { op: 'accept', id, version: ref.version };
    const request = { review: 'accept', request_id: 'owner-optional' };
    const values = { note: note ? 'Owner note' : '', evidence: evidence ? 'Owner evidence' : '' };
    if (note) {
      await assert.rejects(
        decide({ ...request, merge: 'allow', ...values, note: '  ' }),
        /review note/,
      );
      await assert.rejects(h.owner({ ...accept, evidence: 'proof' }), /review note/);
    }
    if (evidence) {
      await assert.rejects(
        decide({ ...request, merge: 'allow', ...values, evidence: '' }),
        /review evidence/,
      );
      await assert.rejects(h.owner({ ...accept, note: 'checked' }), /review evidence/);
    }
    await assert.rejects(
      decide({ review: 'return', request_id: 'return-empty', evidence: 'proof' }),
      /review note/,
    );
    await assert.rejects(
      h.owner({ op: 'return', id, version: ref.version, note: 'fix' }),
      /review evidence/,
    );
    assert.equal((await read()).merge, undefined);
    assert.equal((await read()).review, undefined);
    if (note && evidence) await h.owner({ ...accept, ...values });
    else await decide({ ...request, ...(note || evidence ? values : {}) });
    const result = await read();
    assert.equal(result.state, 'accepted');
    assert.equal(result.merge, undefined);
    assert.equal(result.review?.note, values.note || undefined);
    assert.equal(result.review?.evidence, values.evidence || undefined);
    if (!note && !evidence) assert.equal((await decide(request)).reused, true);
  }
});

test('an agent reviewer still needs independent notes and evidence', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { director, id, decide, ref } = await submittedDelivery(h, true);
  await assert.rejects(decide({ ...decision, evidence: '' }, director.token), /review evidence/);
  await assert.rejects(
    director.act({ op: 'accept', id, version: ref.version, evidence: 'checked' }),
    /review note/,
  );
});

test('delivery choices defer, return or accept without unintended permission', async (t) => {
  for (const review of ['return', 'accept']) {
    const h = await launch(':memory:');
    t.after(() => h.stop());
    const { decide, read, ref } = await submittedDelivery(h);
    const deferred = await decide({ review: 'defer', merge: 'defer', request_id: 'defer-test' });
    assert.equal(deferred.state, 'review');
    assert.equal(deferred.closed, false);
    await assert.rejects(
      decide({ ...decision, merge: 'allow', evidence: 'x'.repeat(501) }),
      /review evidence/,
    );
    assert.equal((await read()).merge?.decision, 'defer');
    const result = await decide({
      ...decision,
      review,
      ...(review === 'accept' ? { merge: 'allow' } : {}),
    });
    assert.equal(result.state, review === 'accept' ? 'accepted' : 'queued');
    assert.equal(result.current_version, ref.version + 1);
    assert.equal(result.closed, true);
    assert.equal(result.review?.decision, review);
    assert.equal(result.merge?.decision, review === 'accept' ? 'allow' : 'defer');
    const usage = await h.request<Summary>('usage?room=general');
    assert.equal(usage.accepted?.tasks, review === 'accept' ? 1 : 0);
    assert.equal(usage.accepted?.mean_cost_usd, null);
  }
});

test('a delivery card expires earlier permission after return through either path', async (t) => {
  for (const viaBoard of [true, false]) {
    const h = await launch(':memory:');
    t.after(() => h.stop());
    const { director, producer, read, decide, id, ref } = await submittedDelivery(h, true);
    const allowed = await decide({ merge: 'allow', request_id: 'before-return' });
    assert.equal(allowed.merge?.decision, 'allow');
    const review = { ...decision, review: 'return', note: 'Correct the last line' };
    if (viaBoard)
      await director.act({
        op: 'return',
        id,
        version: ref.version,
        note: review.note,
        evidence: review.evidence,
      });
    else await decide(review, director.token);
    const result = await read();
    assert.equal(result.state, 'queued');
    assert.equal(result.review?.decision, 'return');
    const record = (await h.owner()).board.jobs[0].review_history?.[0];
    assert.equal(record?.criterion, intake.acceptance);
    assert.equal(record?.evidence, review.evidence);
    assert.equal(record?.note, review.note);
    assert.equal(record?.reviewer, director.member);
    assert.equal(record?.result, 'invoice.csv');
    assert.equal(result.merge?.decision, 'expired');
    assert.equal(result.merge?.actor, allowed.merge?.actor);
    assert.equal(result.merge?.at, allowed.merge?.at);
    assert.ok(result.merge?.expired_at);
    assert.equal((await producer.inbox()).approvals[id].merge.decision, 'expired');
    const board = await h.request<{ approvals: Record<string, DecisionCard> }>(
      'rooms/general/company',
    );
    assert.equal(board.approvals[id].merge?.decision, 'expired');
    const retry = await decide({ merge: 'allow', request_id: 'before-return' });
    assert.equal(retry.merge?.decision, 'expired');
    assert.equal(retry.reused, true);
  }
});

test('a delivery card and the board cannot both sign off the same task', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { read, decide, id, ref } = await submittedDelivery(h);
  const results = await Promise.allSettled([
    h.owner({
      op: 'accept',
      id,
      version: ref.version,
      evidence: 'Manual verification',
      note: 'Signed on board',
    }),
    decide({ ...decision, merge: 'allow' }),
  ]);
  assert.equal(results.filter((r) => r.status === 'fulfilled').length, 1);
  const after = await read();
  assert.equal(after.state, 'accepted');
  assert.equal(after.current_version, 4);
  assert.equal(after.review?.decision, 'accept');
  assert.equal(after.review?.version, 4);
  assert.equal(after.merge?.decision, results[0].status === 'fulfilled' ? undefined : 'allow');
  assert.equal((await h.owner()).revision, 4);
});

test('a delivery card channel cannot be removed while the project has open work', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { token } = await h.request<{ token: string }>('access', 'POST', {
    name: 'Owner delegate',
    channels: ['delivery'],
    role: 'lead',
    server_id: 'home',
  });
  const room = await h.request<{ self: { seats: Record<string, string> } }>(
    'directory',
    'GET',
    undefined,
    token,
  );
  const mid = room.self.seats.delivery;
  await h.request(`rooms/delivery/members/${mid}/status`, 'POST', { status: 'online' }, token);
  await h.request('rooms/delivery/company', 'POST', intake, token);
  const preview = await h.request<{ blocked: string; active_tasks: number }>(
    'rooms/delivery/deletion',
  );
  assert.equal(preview.active_tasks, 1);
  assert.match(preview.blocked, /active Work/);
  await assert.rejects(h.request('rooms/delivery', 'DELETE'), /active Work/);
  const board = await h.request<Board>('rooms/delivery/company');
  assert.equal(board.board.jobs[0].state, 'assigned');
});

test('a delivery card can replace an archived request without reviving duplicate decisions', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { id, ref, director, qid } = await submittedDelivery(h);
  const ownerPost = <T>(path: string, data: object) =>
    h.request<T>(path, 'POST', data, undefined, 'X-Hakengaisya-Owner');
  await h.request(`questions/${qid}/cancel`, 'POST', {});
  const first = await ownerPost<{ question: { id: string } }>('rooms/delivery/questions', {
    delivery: ref,
  });
  const preview = await h.request<{ blocked: string }>('rooms/delivery/deletion');
  assert.match(preview.blocked, /delivery decisions/);
  await assert.rejects(
    h.request('rooms/delivery', 'PATCH', {
      channel: { category: 'Updates', channel_type: 'announcement', min_role: 'worker' },
    }),
    /delivery decisions/,
  );
  await h.request('rooms/delivery', 'PATCH', { archived: true });
  const replacement = await ownerPost<{ question: { id: string } }>('rooms/general/questions', {
    delivery: ref,
  });
  await h.request('rooms/delivery', 'PATCH', { archived: false });
  const oldPath = `rooms/delivery/delivery/${first.question.id}`;
  assert.equal((await h.request<DecisionCard>(oldPath)).closed, true);
  await assert.rejects(ownerPost(oldPath, { ...ref, ...decision }), /DELIVERY_CHANGED/);
  const result = await ownerPost<DecisionCard>(
    `rooms/general/delivery/${replacement.question.id}`,
    { ...ref, ...decision, merge: 'deny' },
  );
  assert.equal(result.state, 'accepted');
  assert.equal(result.review?.actor, 'human_general');
  const q = await h.request<{ question: { answered_by: string } }>(
    `questions/${replacement.question.id}`,
  );
  assert.notEqual(q.question.answered_by, 'human_general');
  assert.equal((await director.inbox()).approvals[id].review.decision, 'accept');
});

test('a cross-channel approval requires both grants and matches one exact submission', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const create = async (name: string, channels: string[]) => {
    const { token } = await h.request<{ token: string }>('access', 'POST', {
      name,
      channels,
      role: 'lead',
      server_id: 'home',
    });
    return token;
  };
  const ownerPost = <T>(path: string, body: object) =>
    h.request<T>(path, 'POST', body, undefined, 'X-Hakengaisya-Owner');
  const sender = await create('Delivery director', ['general', 'delivery']);
  const director = await h.join('Delivery director', sender);
  const task = (await director.act({ ...intake, review_policy: humanReview })).board.jobs[0];
  await director.act({ op: 'start', id: task.id, version: 1 });
  await director.act({
    op: 'submit',
    id: task.id,
    version: 2,
    result: 'private artifact',
    evidence: 'private proof',
  });
  const metadata = await h.request<{ approvals: Record<string, DecisionCard> }>(
    'rooms/general/company',
  );
  const ref = decisionRef(metadata.approvals[task.id]);
  const card = await h.request<{ question: { id: string } }>(
    'rooms/delivery/questions',
    'POST',
    { delivery: ref },
    sender,
  );
  const qid = card.question.id;
  const path = `rooms/delivery/delivery/${qid}`;
  const chatOnly = await create('Discussion only', ['delivery']);
  const [decisionItem] = await forViewer(h);
  assert.equal(decisionItem.action, 'review_and_merge');
  assert.equal(decisionItem.room, 'delivery');
  assert.equal(decisionItem.project, 'general');
  assert.equal(decisionItem.task, task.id);
  assert.equal(decisionItem.question_id, qid);
  assert.doesNotMatch(JSON.stringify(decisionItem), /private proof|private artifact/);
  assert.deepEqual(await forViewer(h, chatOnly), []);
  await assert.rejects(h.request(path, 'GET', undefined, chatOnly), /PERMISSION_DENIED/);
  await assert.rejects(h.request(`rooms/general/delivery/${qid}`), /PERMISSION_DENIED/);
  const log = await h.request('rooms/delivery/messages?after_seq=0', 'GET', undefined, chatOnly);
  assert.doesNotMatch(JSON.stringify(log), /private proof|private artifact|Invoice export/);
  const same = await h.request<DecisionCard>(path);
  assert.equal(same.task, task.id);
  assert.equal(same.reviewer, 'human_general');
  await assert.rejects(
    ownerPost(path, { ...ref, project: 'delivery', ...decision }),
    /DELIVERY_CHANGED/,
  );
  await assert.rejects(
    ownerPost(path, { ...ref, server: 'different', ...decision }),
    /DELIVERY_CHANGED/,
  );
  const receipt = await ownerPost<DecisionCard>(path, { ...ref, ...decision, merge: 'allow' });
  assert.equal(receipt.closed, true);
  assert.equal(receipt.review?.decision, 'accept');
  assert.equal(receipt.merge?.decision, 'allow');
  assert.deepEqual(await forViewer(h), []);
  const board = await h.request<{ approvals: Record<string, DecisionCard> }>(
    'rooms/general/company',
  );
  assert.equal(board.approvals[task.id].review?.seq, receipt.review?.seq);
  assert.equal(board.approvals[task.id].merge?.decision, 'allow');
});

test('a delivery card rejects a superseded version and does not advance the replacement', async (t) => {
  const h = await launch(':memory:');
  t.after(() => h.stop());
  const { director, id, read, decide } = await submittedDelivery(h);
  await director.act({ op: 'cancel', id, version: 3, note: 'Replaced after review' });
  const card = await read();
  assert.equal(card.state, 'cancelled');
  assert.equal(card.stale, true);
  assert.equal(card.can_merge, false);
  assert.equal(card.can_review, false);
  await assert.rejects(decide({ ...decision, merge: 'allow' }), /DELIVERY_CHANGED/);
  assert.equal((await h.owner()).board.jobs[0].state, 'cancelled');
});

test('two invited Leads converge on a single project and intake with a durable event receipt', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-intake-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [a, b, w] = await Promise.all([
    hub.invite('One'),
    hub.invite('Two'),
    hub.invite('Worker', 'worker'),
  ]);
  const open = { op: 'open', title: 'Invoices' };
  await assert.rejects(w.act({ ...open, lead: true }), /do not allow planning work/);
  await assert.rejects(w.web({ ...open, human: true }), /do not allow planning work/);
  await assert.rejects(
    hub.request('rooms/general/company', 'POST', open, a.token, 'X-Hakengaisya-Owner'),
    /FORBIDDEN/,
  );
  await assert.rejects(a.web({ ...open, member: b.member }), /themselves/);
  await assert.rejects(a.web({ op: 'director', member: a.member }), /Open a project/);
  assert.equal((await hub.owner()).revision, 0);
  const [first, second] = await Promise.all([a.act(intake), b.web(intake)]);
  assert.equal(first.revision, 1);
  assert.equal(first.board.director, second.board.director);
  assert.equal(first.receipt?.seq, second.receipt?.seq);
  assert.equal(first.receipt?.id, 'T1');
  assert.notEqual(first.receipt?.reused, second.receipt?.reused);
  assert.equal(first.board.jobs.length, 1);
  const lead = first.board.director === a.member ? a : b;
  const other = lead === a ? b : a;
  const task = first.board.jobs[0];
  assert.equal(task.worker, lead.member);
  assert.equal(task.reviewer, 'peer_review');
  const again = await other.act(open);
  assert.equal(again.receipt?.reused, true);
  assert.equal(again.board.objective, intake.title);
  await assert.rejects(other.act({ ...intake, title: 'Different' }), /Request ID/);
  await assert.rejects(
    other.act({ ...intake, title: 'Different', request_id: 'other' }),
    /department lead/,
  );
  const duplicate = await lead.web({
    ...intake,
    request_id: undefined,
    writes: ['test/invoice', 'App/Export/'],
  });
  assert.equal(duplicate.receipt?.seq, first.receipt?.seq);
  await lead.web({ op: 'start', id: task.id, version: 1 });
  await lead.act({
    op: 'submit',
    id: task.id,
    version: 2,
    result: 'invoice.csv',
    evidence: 'Totals matched',
  });
  const review = { op: 'accept', id: task.id, version: 3, evidence: 'Checked CSV', note: 'Pass' };
  await assert.rejects(lead.act(review), /direct lead/);
  await assert.rejects(other.web(review), /direct lead/);
  await assert.rejects(hub.owner(review), /direct lead/);
  const check = (await other.inbox()).items[0];
  assert.equal(check.action, 'vote');
  assert.equal(check.peer_signoff, true);
  const pending = (await other.tool('list_tasks', {})).tasks.find(
    (j: { id: string }) => j.id === task.id,
  );
  assert.equal(pending.wait?.reason, 'peer_review');
  assert.equal(pending.wait?.on, undefined);
  assert.equal(pending.reviewer_name, 'Independent peers');
  await assert.rejects(
    w.act({ ...review, op: 'vote', decision: 'approve' }),
    /eligible independent/,
  );
  const accepted = await other.web({ ...review, op: 'vote', decision: 'approve' });
  assert.equal(accepted.board.jobs[0].review_history?.[0].reviewer, other.member);
  assert.equal(accepted.board.jobs[0].state, 'accepted');
  assert.equal(accepted.revision, 4);
  const signed = (await other.tool('list_tasks', {})).tasks.find(
    (j: { id: string }) => j.id === task.id,
  );
  assert.equal(signed.reviewer, other.member);
  assert.equal(signed.wait, undefined);
  const events = await hub.request<{
    messages: { seq: number; mentions: string[]; no_broadcast_wake?: boolean }[];
  }>('rooms/general/messages');
  assert.equal(
    events.messages.filter((m: { seq: number }) => m.seq === first.receipt?.seq).length,
    1,
  );
  await hub.stop();
  hub = await launch(db);
  const replay = await hub.join('Old lead', lead.token);
  const latest = await replay.act(intake);
  assert.equal(latest.receipt?.seq, first.receipt?.seq);
  assert.equal(latest.revision, 4);
  assert.equal(latest.board.jobs.length, 1);
});

test('racing project opens, department edits and independent review of a working lead', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const a = await hub.invite('First');
  const b = await hub.invite('Second');
  const [v1, v2] = await Promise.all([
    a.web({ op: 'open', title: 'Project A' }),
    b.act({ op: 'open', title: 'Project B' }),
  ]);
  assert.equal(v1.receipt?.seq, v2.receipt?.seq);
  assert.notEqual(v1.receipt?.reused, v2.receipt?.reused);
  assert.deepEqual(v1.board, v2.board);
  const director = v1.board.director === a.member ? a : b;
  const lead = director === a ? b : a;
  const create = { op: 'department', title: 'Engineering', member: lead.member, capacity: 1 };
  const department = (await director.web(create)).board.departments[0].id;
  const renamed = await lead.web({ op: 'rename_department', department, title: 'Backend' });
  assert.equal(renamed.board.departments[0].name, 'Backend');
  const work = { ...intake, op: 'create', department, worker: lead.member };
  const job = (await lead.act(work)).board.jobs[0];
  assert.equal(job.reviewer, director.member);
  await assert.rejects(director.web({ op: 'remove_department', department }), /empty departments/);
  await lead.act({ op: 'start', id: job.id, version: 1 });
  await lead.act({ op: 'submit', id: job.id, version: 2, result: 'file', evidence: 'Tests' });
  const review = { op: 'accept', id: job.id, version: 3, evidence: 'Verified', note: 'Good' };
  await assert.rejects(lead.web(review), /direct lead/);
  await assert.rejects(hub.owner(review), /direct lead/);
  await director.act(review);
  const d2 = (await director.web({ ...create, member: director.member })).board.departments[1];
  assert.equal(d2.lead, director.member);
  const end = await director.web({ op: 'remove_department', department: d2.id });
  assert.equal(end.board.departments.length, 1);
});

test('listening cannot grant a Work seat or erase a successful join', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const a = await hub.invite('Lead');
  const wait = { member_id: a.member, after_seq: -1, timeout_sec: 1 };
  await assert.rejects(a.tool('wait_for_messages', wait), /after_seq/);
  const opened = await a.act({ op: 'open', title: 'Project' });
  assert.equal(opened.revision, 1);
  const unjoined = await hub.session(a.token);
  await unjoined('wait_for_messages', { ...wait, after_seq: 0 });
  await assert.rejects(
    unjoined('company_action', { member_id: a.member, change: intake }),
    /acting session/,
  );
  assert.equal((await hub.owner()).revision, 1);
  const joined = await hub.join('Lead', a.token);
  await assert.rejects(a.act(intake), /acting session/);
  assert.equal((await joined.act(intake)).revision, 2);
  await joined.tool('leave_room', { member_id: a.member });
  await assert.rejects(joined.act(intake), /acting session/);
});

test('queued work shared by parent and Lead has one receipt and supports self-assignment after return', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const director = await hub.invite('Director');
  const lead = await hub.invite('Manager');
  const worker = await hub.invite('Employee', 'worker');
  await director.act({ op: 'open', title: 'Finance' });
  await director.act({ op: 'department', title: 'Exports', member: lead.member, capacity: 1 });
  const change = {
    ...intake,
    op: 'create',
    department: 'D2',
    request_id: undefined,
    constraints: ['Include tax'],
  };
  const [first, second] = await Promise.all([
    director.act(change),
    lead.web({ ...change, writes: ['test/invoice', 'App/Export/'] }),
  ]);
  assert.equal(first.receipt?.seq, second.receipt?.seq);
  assert.notEqual(first.receipt?.reused, second.receipt?.reused);
  const id = first.board.jobs[0].id;
  assert.equal(first.board.jobs.length, 1);
  const assigned = await lead.act({ op: 'assign', id, version: 1, worker: lead.member });
  assert.equal(assigned.board.jobs[0].reviewer, director.member);
  await lead.act({ op: 'start', id, version: 2 });
  await lead.act({ op: 'submit', id, version: 3, result: 'invoice.csv', evidence: 'Totals' });
  const returned = await director.act({
    op: 'return',
    id,
    version: 4,
    evidence: 'Tax missing',
    note: 'Add tax',
    failed_constraint: 0,
  });
  assert.equal(returned.board.jobs[0].state, 'queued');
  assert.equal(returned.board.jobs[0].reviewer, undefined);
  await lead.web({ op: 'staff', member: worker.member, department: 'D2' });
  const reassigned = await lead.web({ op: 'assign', id, version: 5, worker: worker.member });
  assert.equal(reassigned.board.jobs[0].reviewer, lead.member);
  assert.equal(reassigned.board.jobs[0].worker, worker.member);
  assert.equal((await worker.inbox()).items[0].correction.criterion, 'Include tax');
  const running = await worker.act({ op: 'start', id, version: 6 });
  assert.equal(running.board.jobs[0].review_history, undefined);
  assert.equal(running.board.jobs[0].correction?.evidence, 'Tax missing');
  const correction = running.dispatch?.inputs.find((i) => i.id === 'correction')?.external as {
    criterion: string;
    version: number;
  };
  assert.equal(correction.criterion, 'Include tax');
  assert.equal(correction.version, 4);
  await worker.act({
    op: 'submit',
    id,
    version: 7,
    result: 'invoice-with-tax.csv',
    evidence: 'Totals and tax match',
  });
  assert.equal(
    (
      await lead.act({
        op: 'accept',
        id,
        version: 8,
        evidence: 'All checks passed',
        note: 'Verified',
      })
    ).board.jobs[0].state,
    'accepted',
  );
  const history = (await hub.owner()).board.jobs[0].review_history;
  assert.deepEqual(
    history?.map((entry) => [entry.version, entry.decision, entry.criterion]),
    [
      [4, 'returned', 'Include tax'],
      [8, 'accepted', 'Totals match'],
    ],
  );
  assert.equal(history?.[1].worker, worker.member);
  assert.equal(history?.[1].reviewer, lead.member);
});

test('a two-team goal change keeps the other dispatch and delivers only corrected evidence', {
  timeout: 40000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-two-teams-')), 'work.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const { lead, worker, prepare, todo, wait } = await continuationProject(hub);
  const printLead = await hub.invite('Print lead');
  const printer = await hub.invite('Printer', 'worker');
  const print = (
    await lead.act({ op: 'department', member: printLead.member, title: 'Printing', capacity: 1 })
  ).receipt?.id;
  assert.ok(print);
  await printLead.act({ op: 'staff', department: print, member: printer.member });
  const proof = {
    title: 'Make index',
    acceptance: 'Match proof',
    department: prepare.department,
    worker: worker.member,
    writes: ['index'],
  };
  const root = (await lead.act({ op: 'create', ...proof })).receipt?.id;
  const control = (
    await printLead.act({
      op: 'create',
      title: 'Check paper',
      acceptance: 'Stock verified',
      department: print,
      worker: printer.member,
      writes: ['stock'],
    })
  ).receipt?.id;
  assert.ok(root && control);
  const [left, right] = await Promise.all([
    worker.act({ op: 'start', id: root, version: 1 }),
    printer.act({ op: 'start', id: control, version: 1 }),
  ]);
  assert.ok(left.dispatch && right.dispatch);
  const running = right.dispatch;
  const unchanged = async (seat: Pick<typeof printer, 'inbox'>) => {
    const active = (await seat.inbox()).items.find((j: { id: string }) => j.id === control);
    assert.equal(active.version, 2);
    assert.equal(active.goal_version, 1);
    assert.deepEqual(active.dispatch, running);
    const job = (await hub.owner()).board.jobs.find((j) => j.id === control);
    assert.equal(job?.state, 'working');
    assert.equal(job.worker, printer.member);
    assert.equal(job.version, 2);
  };
  const checks = ['Match the signed copy', 'Include page 42'];
  const scheduled = await lead.tool('continue_work', {
    ...prepare,
    depends_on: [root],
    constraints: checks,
    writes: ['proof'],
  });
  const edit = await hub.owner({
    op: 'revise',
    ...proof,
    id: root,
    version: 2,
    title: 'Make bilingual index',
    goal: {
      version: 1,
      objective: 'Publish the bilingual catalog',
      reason: 'New edition',
      constraints: ['Keep drafts local'],
      criteria: ['Both languages present'],
      decisions: ['Use approved page order'],
    },
  });
  assert.equal(edit.board.jobs.find((j) => j.id === root)?.state, 'stopping');
  await unchanged(printer);
  const stale = { op: 'submit', id: root, version: 2, result: 'Obsolete', evidence: 'Old pages' };
  await assert.rejects(worker.act(stale), /task changed/);
  const stopping = await lead.tool('continue_work', {
    op: 'inputs',
    member_id: lead.member,
    plan_id: scheduled.plan_id,
  });
  assert.equal(stopping.inputs[0].state, 'stopping');
  assert.equal(stopping.inputs[0].replacement, undefined);
  const previewInputs = async () =>
    (
      await hub.request<{ items: { reason: string; retired_input_ids?: string[] }[] }>(
        'rooms/general/upcoming-work',
        'GET',
        undefined,
        lead.token,
      )
    ).items[0];
  assert.equal((await previewInputs()).reason, 'scope_changed');
  assert.deepEqual((await previewInputs()).retired_input_ids, [root]);
  const release = { op: 'stopped', id: root, version: 3, evidence: 'Index writes closed' };
  await assert.rejects(printer.act(release), /assigned employee/);
  const replaced = await worker.act(release);
  const latest = replaced.board.jobs.at(-1);
  assert.ok(latest && latest.supersedes?.id === root);
  assert.equal(latest.worker, worker.member);
  assert.equal(latest.reuse, true);
  await unchanged(printer);
  await hub.stop();
  hub = await launch(db);
  const [manager, editor, receiver, operator] = await Promise.all([
    hub.join('Planner', lead.token),
    hub.join('Reviewer', worker.token),
    hub.join('Print lead', printLead.token),
    hub.join('Printer', printer.token),
  ]);
  await unchanged(operator);
  await assert.rejects(editor.act(stale), /task changed|closed/);
  const plan = { member_id: manager.member, plan_id: scheduled.plan_id };
  const reviewed = await manager.tool('continue_work', { ...plan, op: 'brief' });
  const input = await manager.tool('continue_work', { ...plan, op: 'inputs' });
  assert.equal(reviewed.revision, input.revision);
  assert.equal(reviewed.current_goal, 2);
  assert.equal(reviewed.goal_version, 1);
  assert.equal(input.inputs[0].replacement.id, latest.id);
  assert.deepEqual((await previewInputs()).retired_input_ids, [root]);
  await assert.rejects(
    receiver.tool('continue_work', { op: 'brief', ...plan, member_id: receiver.member }),
  );
  const confirmed = await manager.tool('continue_work', {
    op: 'confirm_goal',
    member_id: manager.member,
    reviewed,
    input_changes: [{ retired: root, replacement: latest.id }],
  });
  const blocked = (await wait(manager, true)).continuation;
  assert.equal(blocked.reason, 'input_pending');
  assert.equal(blocked.task, latest.id);
  assert.equal((await previewInputs()).retired_input_ids, undefined);
  assert.equal((await manager.tool('read_roadmap', { room: todo })).items.length, 0);
  const restarted = await editor.act({ op: 'start', id: latest.id, version: 1 });
  assert.notEqual(restarted.dispatch?.run_id, left.dispatch.run_id);
  assert.equal(restarted.dispatch?.actor_context, left.dispatch.actor_context);
  assert.equal(restarted.receipt?.goal_version, 2);
  assert.ok(!JSON.stringify(restarted.dispatch).includes('Keep drafts local'));
  const submit = async (
    seat: typeof editor,
    id: string,
    version: number,
    result: string,
    tokens: number,
    seconds: number,
  ) => {
    await seat.act({
      op: 'submit',
      id,
      version,
      result,
      evidence: 'Fixture checks',
      usage: {
        input_tokens: tokens,
        output_tokens: 30,
        wall_seconds: seconds,
      },
    });
  };
  const accept = (seat: typeof manager, id: string, version: number) =>
    seat.act({ op: 'accept', id, version, note: 'Pass', evidence: 'Reviewed proof' });
  await submit(editor, latest.id, 2, 'New index', 450, 10);
  await assert.rejects(accept(editor, latest.id, 3));
  await accept(manager, latest.id, 3);
  const work = (await wait(manager, true)).continuation;
  assert.equal(work.plan_id, confirmed.plan_id);
  assert.equal(work.action, 'assigned');
  const id = work.task;
  const start = await editor.act({ op: 'start', id, version: 1 });
  assert.deepEqual(start.dispatch?.constraints, checks);
  assert.deepEqual(start.dispatch?.inputs.find((i) => i.id === 'accepted_inputs')?.external, [
    {
      task: latest.id,
      version: 4,
      goal_version: 2,
      reference: 'New index',
      evidence: 'Fixture checks',
    },
  ]);
  await submit(editor, id, 2, 'Partial proof', 700, 18);
  await manager.act({
    op: 'return',
    id,
    version: 3,
    failed_constraint: 1,
    note: 'Incomplete',
    evidence: 'Missing page 42',
  });
  await manager.act({ op: 'assign', id, version: 4, worker: editor.member });
  const retry = await editor.act({ op: 'start', id, version: 5 });
  const correction = retry.dispatch?.inputs.find((i) => i.id === 'correction')?.external as {
    criterion: string;
    evidence: string;
  };
  assert.equal(correction.criterion, checks[1]);
  assert.equal(correction.evidence, 'Missing page 42');
  await submit(editor, id, 6, 'Complete proof', 300, 7);
  await accept(manager, id, 7);
  await unchanged(operator);
  const handoff = {
    op: 'handoff',
    id,
    version: 8,
    department: print,
    goal_version: 2,
    title: 'Check printed proof',
    acceptance: 'Matches catalog',
    writes: [],
  };
  await assert.rejects(manager.act({ ...handoff, goal_version: 1 }), /goal changed/);
  await assert.rejects(manager.act({ ...handoff, worker: operator.member }), /receiving lead/);
  const received = (await manager.act(handoff)).board.jobs.at(-1);
  assert.ok(received && received.from === id);
  assert.equal(received.source, 'Complete proof');
  assert.equal(received.state, 'queued');
  await assert.rejects(
    manager.act({ op: 'assign', id: received.id, version: 1, worker: operator.member }),
    /department lead/,
  );
  await unchanged(operator);
  await submit(operator, control, 2, 'Stock verified', 550, 13);
  await accept(receiver, control, 3);
  await assert.rejects(
    operator.act({ op: 'claim', id: received.id, version: 1 }),
    /receiving lead/,
  );
  await receiver.act({ op: 'assign', id: received.id, version: 1, worker: operator.member });
  const handoffRun = await operator.act({ op: 'start', id: received.id, version: 2 });
  assert.equal(handoffRun.receipt?.goal_version, 2);
  await submit(operator, received.id, 3, 'Printed proof verified', 400, 9);
  await accept(receiver, received.id, 4);
  const summary = async (task: string) =>
    hub.request<Summary>(`usage?room=general&server_id=home&group_by=task&task=${task}`);
  for (const [task, tokens, seconds, tries] of [
    [latest.id, 450, 10, 1],
    [id, 1000, 25, 2],
    [control, 550, 13, 1],
    [received.id, 400, 9, 1],
  ] as const) {
    const data = await summary(task);
    assert.ok(data.accepted);
    assert.equal(data.accepted.complete, 1);
    assert.equal(data.accepted.mean_input, tokens);
    assert.equal(data.accepted.mean_wall_seconds, seconds);
    assert.equal(data.total.submissions, tries);
    assert.equal(data.accepted.mean_cost_usd, null);
  }
  const history = (await hub.owner()).board.jobs.find((j) => j.id === id)?.review_history;
  assert.deepEqual(
    history?.map((r) => [r.version, r.decision]),
    [
      [3, 'returned'],
      [7, 'accepted'],
    ],
  );
  assert.equal(history?.[0].criterion, checks[1]);
  assert.equal((await manager.tool('read_roadmap', { room: todo })).items.length, 1);
});

test('a revised chat request survives a restart and passes a checked artifact between teams', {
  timeout: 45000,
}, async (t) => {
  const dir = await mkdtemp(path.join(tmpdir(), 'company-redirection-'));
  const db = path.join(dir, 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [director, pack, qa, builder, analyst] = await Promise.all([
    hub.invite('Director'),
    hub.invite('Package lead'),
    hub.invite('Check lead'),
    hub.invite('Packager', 'worker'),
    hub.invite('Verifier', 'worker'),
  ]);
  const opening = {
    version: 0,
    objective: 'Ship a recoverable update',
    constraints: ['Keep builds on this host'],
    criteria: ['Current build ID recorded'],
    decisions: ['Keep the release private'],
  };
  await hub.owner({ op: 'open', title: opening.objective, goal: opening, member: director.member });
  assert.deepEqual(
    (await pack.tool('company_board', {})).board.goals[0].decisions,
    opening.decisions,
  );
  assert.equal((await builder.tool('company_board', {})).board.goals, undefined);
  const team = async (title: string, lead: typeof pack, member: string) => {
    const result = await director.act({
      op: 'department',
      title,
      member: lead.member,
      capacity: 1,
    });
    const department = result.board.departments.at(-1)?.id;
    assert.ok(department);
    await lead.act({ op: 'staff', department, member });
    return department;
  };
  const packaging = await team('Build', pack, builder.member);
  const verification = await team('Verification', qa, analyst.member);
  const request = (
    await director.tool('post_message', {
      member_id: director.member,
      content: 'Prepare the current build manifest.',
    })
  ).message;
  const source = { seq: request.seq, id: request.id, created_at: request.created_at };
  const change = {
    department: packaging,
    op: 'create',
    request_id: 'manifest-request',
    message_source: { room: 'general', ...source },
    title: 'Manifest',
    constraints: ['Keep the existing schema'],
    acceptance: 'Includes current version',
    writes: ['package.json'],
  };
  const original = (await pack.act(change)).board.jobs[0];
  const separate = (
    await qa.act({
      op: 'create',
      department: verification,
      worker: analyst.member,
      title: 'Migration baseline',
      acceptance: 'Baseline contains three rows',
      writes: ['migration.json'],
    })
  ).board.jobs[1];
  await builder.act({ op: 'claim', id: original.id, version: 1 });
  const a = (await builder.act({ op: 'start', id: original.id, version: 2 })).dispatch;
  const b = (await analyst.act({ op: 'start', id: separate.id, version: 1 })).dispatch;
  assert.ok(a && b);
  assert.equal((await builder.inbox()).objective, null);
  assert.equal((await pack.inbox()).objective, 'Ship a recoverable update');
  assert.equal(a.task_objective, 'Manifest');
  assert.deepEqual(a.constraints, ['Keep the existing schema']);
  assert.equal(JSON.stringify(a).includes('Ship a recoverable update'), false);
  assert.equal(JSON.stringify(b).includes('Keep the existing schema'), false);
  assert.deepEqual(a.writes, ['package.json']);
  assert.deepEqual(b.writes, ['migration.json']);
  const output = path.join(dir, 'package.json');
  const baseline = path.join(dir, 'migration.json');
  const draft = JSON.stringify({ current: '2' });
  await writeFile(output, draft);
  const goal = {
    ...opening,
    version: 1,
    criteria: ['Keep both build IDs'],
    reason: 'Rollback needs an earlier build',
  };
  await assert.rejects(director.act({ op: 'revise_goal', goal }), /project owner/);
  const updated = await hub.owner({
    op: 'revise',
    goal,
    id: original.id,
    version: 3,
    department: packaging,
    worker: builder.member,
    title: 'Manifest with rollback',
    constraints: ['Keep the existing schema', 'Retain the previous release'],
    acceptance: 'Keeps versions 1 and 2',
    writes: ['package.json'],
  });
  assert.equal(updated.board.jobs.length, 2);
  assert.equal(updated.board.goal_version, 2);
  const topologyGoals = async () => {
    type Brief = {
      id: string;
      state: string;
      goal_version: number;
      next_goal_version?: number;
      message_seq?: number;
    };
    type Room = { room: string; goal_version: number; tasks: Brief[] };
    const graph = await hub.request<{ rooms: Room[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      analyst.token,
    );
    for (const text of [
      goal.reason,
      ...opening.constraints,
      ...opening.decisions,
      ...goal.criteria,
    ]) {
      assert.equal(JSON.stringify(graph).includes(text), false);
    }
    const channel = graph.rooms.find((room) => room.room === 'general');
    assert.equal(channel?.goal_version, 2);
    const ongoing = channel.tasks.find((job) => job.id === separate.id);
    assert.equal(ongoing?.goal_version, 1);
    assert.equal(ongoing.state, 'working');
    assert.equal(ongoing.next_goal_version, undefined);
    return channel.tasks;
  };
  const pendingGoal = async () => {
    const pending = (await topologyGoals()).find((job) => job.id === original.id);
    assert.equal(pending?.state, 'stopping');
    assert.equal(pending.goal_version, 1);
    assert.equal(pending.next_goal_version, 2);
    assert.equal(pending.message_seq, source.seq);
  };
  await pendingGoal();
  assert.equal(updated.board.goals?.[0].actor, 'human_general');
  assert.deepEqual(updated.board.goals?.[0].criteria, opening.criteria);
  assert.deepEqual(updated.board.goals?.[1].affected, {
    id: original.id,
    version: 3,
    department: packaging,
  });
  assert.equal(updated.board.jobs[1].goal_version, 1);
  assert.equal(updated.board.jobs[0].state, 'stopping');
  assert.deepEqual((await pack.inbox()).goal.criteria, goal.criteria);
  assert.equal((await analyst.inbox()).goal, undefined);
  assert.equal((await analyst.inbox()).items[0].goal_version, 1);
  await assert.rejects(hub.owner({ op: 'revise_goal', goal }), /goal changed/);
  await assert.rejects(pack.act({ ...change, goal_version: 2 }), /different work/);
  const retried = await pack.act({ ...change, goal_version: 1 });
  assert.equal(retried.receipt?.id, original.id);
  assert.equal(retried.receipt?.reused, true);
  assert.equal(retried.receipt?.version, 4);
  assert.equal(retried.receipt?.state, 'stopping');
  assert.equal(retried.receipt?.goal_version, 1);
  await assert.rejects(
    qa.act({
      op: 'create',
      department: verification,
      title: 'Obsolete',
      acceptance: 'Outdated',
      writes: [],
    }),
    /goal changed/,
  );
  assert.deepEqual((await builder.inbox()).items[0].writes, []);
  await writeFile(baseline, JSON.stringify([1, 2, 3]));
  const old = {
    op: 'submit',
    id: original.id,
    version: 3,
    result: 'package.json',
    evidence: 'Current version only',
  };
  await assert.rejects(builder.act(old), /task changed/);
  await hub.stop();
  hub = await launch(db);
  const [worker, checker, producerLead, reviewLead] = await Promise.all([
    hub.join('Packager', builder.token),
    hub.join('Verifier', analyst.token),
    hub.join('Package lead', pack.token),
    hub.join('Check lead', qa.token),
  ]);
  const stop = (await worker.inbox()).items[0];
  assert.equal(stop.action, 'stopped');
  assert.equal(stop.goal_version, 1);
  await pendingGoal();
  assert.equal((await hub.owner()).board.goals?.[1].reason, goal.reason);
  assert.equal(stop.dispatch, undefined);
  assert.deepEqual(stop.release, ['package.json']);
  assert.deepEqual((await checker.inbox()).items[0].dispatch, b);
  assert.equal(await readFile(output, 'utf8'), draft);
  const release = {
    op: 'stopped',
    id: stop.id,
    version: stop.version,
    evidence: 'Closed the draft manifest after the initial write',
  };
  await assert.rejects(checker.act(release), /assigned employee/);
  const replaced = await worker.act(release);
  await assert.rejects(worker.act(release), /task changed|closed/);
  const next = replaced.board.jobs[2];
  assert.equal(next.worker, builder.member);
  assert.equal(next.goal_version, 2);
  const replacement = (await topologyGoals()).find((job) => job.id === next.id);
  assert.equal(replacement?.goal_version, 2);
  assert.equal(replacement.next_goal_version, undefined);
  assert.equal(replacement.message_seq, source.seq);
  assert.equal(next.reuse, true);
  assert.deepEqual(next.message_source, source);
  assert.deepEqual(next.supersedes, { id: original.id, version: 3, revision: updated.revision });
  await assert.rejects(worker.act(old), /task changed/);
  const startedAgain = await worker.act({ op: 'start', id: next.id, version: next.version });
  assert.equal(startedAgain.receipt?.version, next.version + 1);
  assert.equal(startedAgain.receipt?.goal_version, 2);
  assert.equal(startedAgain.receipt?.state, 'working');
  const work = startedAgain.dispatch;
  assert.ok(work);
  assert.deepEqual(work.acceptance, ['Keeps versions 1 and 2']);
  assert.equal(work.inputs.find((i) => i.id === 'goal_version')?.external, 2);
  assert.equal(JSON.stringify(work).includes(opening.decisions[0]), false);
  assert.deepEqual(work.constraints, ['Keep the existing schema', 'Retain the previous release']);
  assert.deepEqual((await worker.inbox()).items[0].dispatch, work);
  assert.equal(
    JSON.stringify(await checker.inbox()).includes('Retain the previous release'),
    false,
  );
  assert.notEqual(work.run_id, a.run_id);
  assert.equal(work.actor_context, a.actor_context);
  assert.deepEqual(work.writes, ['package.json']);
  assert.deepEqual((await checker.inbox()).items[0].dispatch, b);
  await writeFile(output, JSON.stringify({ current: '2', previous: '1' }));
  const submit = async (employee: typeof worker, id: string, result: string, evidence: string) => {
    const action = (await employee.inbox()).items.find((i: { id: string }) => i.id === id);
    assert.equal(action.action, 'submit');
    await employee.act({ op: 'submit', id, version: action.version, result, evidence });
  };
  const accept = async (lead: typeof worker, id: string, expected: string) => {
    const review = (await lead.inbox()).items.find((i: { id: string }) => i.id === id);
    assert.equal(review.action, 'review');
    assert.equal(review.review.result.outputs[0].reference, expected);
    return lead.act({
      op: 'accept',
      id,
      version: review.version,
      note: 'Checked',
      evidence: `Read and verified ${expected}`,
    });
  };
  await submit(checker, separate.id, 'migration.json', 'Three rows');
  assert.deepEqual(JSON.parse(await readFile(baseline, 'utf8')), [1, 2, 3]);
  await accept(reviewLead, separate.id, 'migration.json');
  await submit(worker, next.id, 'package.json', 'Current and previous build IDs');
  assert.deepEqual(JSON.parse(await readFile(output, 'utf8')), { current: '2', previous: '1' });
  const accepted = await accept(producerLead, next.id, 'package.json');
  const version = accepted.board.jobs[2].version;
  const handoff = {
    op: 'handoff',
    id: next.id,
    version,
    department: verification,
    goal_version: 2,
    title: 'Verify rollback',
    acceptance: 'The previous build matches the baseline',
    writes: [],
  };
  await assert.rejects(producerLead.act({ ...handoff, worker: checker.member }), /receiving lead/);
  const task = (await producerLead.act(handoff)).board.jobs[3];
  assert.equal(task.from, next.id);
  assert.equal(task.goal_version, 2);
  assert.equal(task.source, 'package.json');
  assert.equal(task.message_source, undefined);
  const pending = (await checker.tool('list_tasks', {})).tasks.find(
    (j: { id: string }) => j.id === task.id,
  );
  assert.equal(pending.awaiting_lead, true);
  assert.equal(pending.can_claim, false);
  assert.deepEqual((await checker.inbox()).items, []);
  const incoming = (await reviewLead.inbox()).items.find((j: { id: string }) => j.id === task.id);
  assert.equal(incoming.can_offer, true);
  assert.equal(incoming.from, next.id);
  await assert.rejects(
    checker.act({ op: 'claim', id: task.id, version: task.version }),
    /receiving lead/,
  );
  await reviewLead.act({
    op: 'assign',
    id: task.id,
    version: task.version,
    worker: checker.member,
  });
  const final = (await checker.act({ op: 'start', id: task.id, version: 2 })).dispatch;
  assert.ok(final);
  const received = final.inputs.find((i) => i.id === 'accepted_handoff')?.external as {
    reference: string;
    task: string;
    goal_version: number;
  };
  assert.equal(received.task, next.id);
  assert.equal(received.goal_version, 2);
  assert.equal(received.reference, 'package.json');
  assert.deepEqual(final.constraints, []);
  assert.equal(JSON.stringify(final).includes('Retain the previous release'), false);
  const payload = JSON.parse(await readFile(path.join(dir, received.reference), 'utf8'));
  assert.equal(Number(payload.previous), JSON.parse(await readFile(baseline, 'utf8'))[0]);
  assert.deepEqual(final.writes, []);
  await submit(checker, task.id, received.reference, 'Previous build matches the baseline');
  await accept(reviewLead, task.id, received.reference);
  assert.deepEqual(
    (await hub.owner()).board.jobs.map((j) => j.state),
    ['cancelled', 'accepted', 'accepted', 'accepted'],
  );
});

test('the receiving team can open a handoff for claims after a restart', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'team-offer-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [sender, receiver, worker] = await Promise.all([
    hub.invite('Shipping'),
    hub.invite('Checking'),
    hub.invite('Verifier', 'worker'),
  ]);
  const task = await sender.act({
    op: 'intake',
    title: 'Shipping list',
    acceptance: 'List ready',
    writes: [],
  });
  const id = task.board.jobs[0].id;
  const team = (
    await sender.act({ op: 'department', member: receiver.member, title: 'Audit', capacity: 1 })
  ).board.departments[1].id;
  await receiver.act({ op: 'staff', department: team, member: worker.member });
  await sender.act({ op: 'start', id, version: 1 });
  await sender.act({
    op: 'submit',
    id,
    version: 2,
    result: 'report.json',
    evidence: 'Read the report',
  });
  await receiver.act({
    op: 'vote',
    decision: 'approve',
    id,
    version: 3,
    evidence: 'Checked list',
    note: 'Ready for handoff',
  });
  const sent = await sender.act({
    op: 'handoff',
    id,
    version: 4,
    department: team,
    title: 'Reconcile totals',
    acceptance: 'No omissions',
    writes: [],
  });
  const received = sent.board.jobs[1];
  assert.ok(sent.receipt);
  const mention = (
    await receiver.tool('read_messages', { after_seq: sent.receipt.seq - 1, limit: 1 })
  ).messages[0];
  assert.deepEqual(mention.mentions, [receiver.member]);
  const offer = { op: 'offer_handoff', id: received.id, version: received.version };
  await assert.rejects(sender.act(offer), /department lead/);
  await assert.rejects(worker.act(offer), /do not allow dispatching work/);
  await assert.rejects(worker.web({ ...offer, op: 'claim' }), /receiving lead/);
  await hub.stop();
  hub = await launch(db);
  const lead = await hub.join('Checking', receiver.token);
  const staff = await hub.join('Verifier', worker.token);
  const listed = async (caller: typeof lead) =>
    (await caller.tool('list_tasks', {})).tasks.find((j: { id: string }) => j.id === received.id);
  assert.equal((await listed(lead)).can_claim, true);
  assert.equal((await listed(staff)).can_claim, false);
  assert.deepEqual((await staff.inbox()).items, []);
  const opened = await lead.act(offer);
  assert.ok(opened.receipt);
  assert.equal(opened.board.jobs[1].version, received.version + 1);
  const next = (await staff.inbox()).items[0];
  assert.equal(next.action, 'claim');
  assert.equal(next.source, 'report.json');
  const ready = await listed(staff);
  assert.equal(ready.can_claim, true);
  assert.equal(ready.awaiting_lead, undefined);
  const notice = (
    await staff.tool('read_messages', { after_seq: opened.receipt.seq - 1, limit: 1 })
  ).messages[0];
  assert.deepEqual(notice.mentions, [staff.member]);
  await assert.rejects(staff.act({ ...offer, op: 'claim' }), /task changed/);
  const assigned = await staff.act({ op: 'claim', id: next.id, version: next.version });
  assert.equal(assigned.board.jobs[1].reviewer, lead.member);
  const started = await staff.act({ op: 'start', id: next.id, version: next.version + 1 });
  assert.equal(started.dispatch?.supervision.acceptance_authority, lead.member);
  assert.deepEqual(started.dispatch?.writes, []);
});

test('a real file crosses joined seats through dispatch, independent review, restart and handoff', {
  timeout: 30000,
}, async (t) => {
  const dir = await mkdtemp(path.join(tmpdir(), 'company-handoff-'));
  const db = path.join(dir, 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const director = await hub.invite('Project director');
  const lead = await hub.invite('Billing lead');
  const producer = await hub.invite('Invoice exporter', 'worker');
  const next = await hub.invite('Analysis');
  assert.deepEqual((await producer.inbox()).items, []);
  await director.act({ op: 'open', title: 'Reconcile the ledger' });
  const makeTeam = async (title: string, member: string) =>
    (await director.act({ op: 'department', title, member, capacity: 1 })).board.departments.at(-1)
      ?.id;
  const billing = await makeTeam('Billing', lead.member);
  const audit = await makeTeam('Audit', next.member);
  assert.ok(billing && audit);
  await lead.act({ op: 'staff', department: billing, member: producer.member });
  const work = {
    op: 'create',
    department: billing,
    title: 'Export invoice amounts',
    writes: ['invoice.json'],
    acceptance: 'Total equals 24',
    worker: producer.member,
  };
  const task = (await lead.act(work)).board.jobs[0];
  await assert.rejects(
    next.tool('company_inbox', { member_id: producer.member }),
    /outside this invitation/,
  );
  assert.deepEqual((await next.inbox()).items, []);
  const unjoined = await hub.session(producer.token);
  await assert.rejects(unjoined('company_inbox', { member_id: producer.member }), /acting session/);
  const before = await hub.owner();
  const startItem = (await producer.inbox()).items[0];
  assert.equal(startItem.action, 'start');
  assert.deepEqual(startItem.writes, []);
  assert.equal((await hub.owner()).revision, before.revision);
  const started = await producer.act({ op: 'start', id: startItem.id, version: startItem.version });
  assert.ok(started.dispatch);
  assert.equal(started.dispatch.actor_context, producer.member);
  assert.equal(started.dispatch.supervision.acceptance_authority, lead.member);
  assert.deepEqual(started.dispatch.writes, ['invoice.json']);
  assert.deepEqual(started.dispatch.acceptance, [work.acceptance]);
  assert.equal(JSON.stringify((await hub.owner()).board).includes('"dispatch"'), false);
  await hub.stop();
  hub = await launch(db);
  const worker = await hub.join('Invoice exporter', producer.token);
  const reviewer = await hub.join('Billing lead', lead.token);
  const analyst = await hub.join('Analysis', next.token);
  const resume = (await worker.inbox()).items[0];
  assert.equal(resume.action, 'submit');
  assert.deepEqual(resume.dispatch, started.dispatch);
  assert.equal(resume.version, 2);
  const [file] = started.dispatch.writes;
  await writeFile(path.join(dir, file), JSON.stringify([7, 8, 9]));
  const verify = async (reference: string) => {
    assert.equal(reference, 'invoice.json');
    const items = JSON.parse(await readFile(path.join(dir, reference), 'utf8')) as number[];
    return items.reduce((a, b) => a + b, 0);
  };
  assert.equal(await verify(file), 24);
  await worker.act({
    op: 'submit',
    id: resume.id,
    version: resume.version,
    result: file,
    evidence: '7 + 8 + 9 = 24',
  });
  assert.deepEqual((await worker.inbox()).items, []);
  const check = (await reviewer.inbox()).items[0];
  assert.equal(check.action, 'review');
  assert.equal(check.review.actor_context, reviewer.member);
  assert.deepEqual(check.review.writes, []);
  assert.equal(await verify(check.review.result.outputs[0].reference), 24);
  await reviewer.act({
    op: 'accept',
    id: check.id,
    version: check.version,
    note: 'Confirmed',
    evidence: 'Read invoice.json and recomputed 24',
  });
  await reviewer.act({
    op: 'handoff',
    department: audit,
    id: task.id,
    version: 4,
    title: 'Audit accepted invoice',
    acceptance: 'No duplicate lines',
    writes: [],
  });
  const queued = (await analyst.inbox()).items[0];
  assert.equal(queued.action, 'assign');
  assert.equal(queued.source, file);
  await analyst.act({
    op: 'assign',
    id: queued.id,
    version: queued.version,
    worker: analyst.member,
  });
  const dispatch = (await analyst.act({ op: 'start', id: queued.id, version: 2 })).dispatch;
  assert.ok(dispatch);
  assert.equal(dispatch.supervision.acceptance_authority, director.member);
  assert.deepEqual(dispatch.writes, []);
  const source = dispatch.inputs.find((v) => v.id === 'accepted_handoff');
  assert.deepEqual(source?.external, {
    task: task.id,
    goal_version: 1,
    department: billing,
    reference: file,
    evidence: '7 + 8 + 9 = 24',
    review: 'Confirmed',
  });
  const accepted = source?.external as { reference: string };
  assert.equal(await verify(accepted.reference), 24);
  await analyst.act({
    op: 'submit',
    id: queued.id,
    version: 3,
    result: file,
    evidence: 'Three unique entries',
  });
  const finalReviewer = await hub.join('Project director', director.token);
  const finalCheck = (await finalReviewer.inbox()).items[0];
  assert.equal(finalCheck.action, 'review');
  await finalReviewer.act({
    op: 'accept',
    id: finalCheck.id,
    version: finalCheck.version,
    note: 'Audit complete',
    evidence: 'All three values distinct',
  });
  assert.deepEqual(
    (await hub.owner()).board.jobs.map((j) => j.state),
    ['accepted', 'accepted'],
  );
  assert.deepEqual((await finalReviewer.inbox()).items, []);
});

test('roadmap moves preserve active order and archived positions across a restart', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'roadmap-move-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Planner');
  const employee = await hub.invite('Reporter', 'worker');
  const room = (
    await hub.request<{ room: { slug: string } }>('channels', 'POST', {
      channel_type: 'roadmap',
      title: 'Design',
      key: 'design',
      members: [lead.member, employee.member],
    })
  ).room.slug;
  const endpoint = `rooms/${room}/roadmap`;
  type Entry = {
    id: string;
    phase: string;
    updated_at: string;
    position: number;
    status: string;
    title: string;
  };
  const read = async () => (await hub.request<{ items: Entry[] }>(endpoint)).items;
  const apply = async (changes: object[], token = lead.token) =>
    (await hub.request<{ items: Entry[] }>(endpoint, 'POST', { changes }, token)).items;
  const [one, archived, two, three, last] = await apply([
    { op: 'add', title: 'First', phase: 'Alpha' },
    { op: 'add', title: 'History', phase: 'Alpha', status: 'done' },
    { op: 'add', title: 'Second', phase: 'Beta' },
    {
      op: 'add',
      title: 'Third',
      phase: 'Alpha',
      details: 'Keep these notes',
      status: 'in_progress',
    },
    { op: 'add', title: 'Last' },
  ]);
  assert.ok(one && archived && two && three && last);
  const move = {
    op: 'move',
    id: three.id,
    phase: 'Alpha',
    expected_updated_at: three.updated_at,
    before_id: one.id,
    expected_order: [one.id, two.id, three.id, last.id],
  };
  await assert.rejects(apply([move], employee.token));
  const untouched = await read();
  assert.deepEqual(await apply([{ ...move, before_id: '' }]), untouched);
  for (const extra of [
    { before_id: two.id },
    { phase: 'Unknown' },
    { id: archived.id },
    { before_id: archived.id },
    { id: 'missing' },
    { status: 'done' },
    { details: 'Overwrite' },
    { before_id: three.id },
    { expected_order: [] },
    { expected_updated_at: null },
  ]) {
    await assert.rejects(apply([{ ...move, ...extra }]));
  }
  await assert.rejects(apply([move, { op: 'remove', id: 'absent' }]));
  assert.deepEqual(await read(), [one, archived, two, three, last]);
  const outcomes = await Promise.allSettled([apply([move]), apply([move])]);
  assert.equal(outcomes.filter((o) => o.status === 'fulfilled').length, 1);
  const sorted = await read();
  assert.deepEqual(
    sorted.map((it) => it.id),
    [three.id, archived.id, one.id, two.id, last.id],
  );
  assert.deepEqual(sorted[1], archived);
  assert.deepEqual(sorted[2], { ...one, position: two.position });
  assert.equal(sorted[0]?.status, 'in_progress');
  const cross = {
    ...move,
    id: one.id,
    phase: 'Beta',
    before_id: '',
    expected_updated_at: one.updated_at,
    expected_order: [three.id, one.id, two.id, last.id],
  };
  await assert.rejects(apply([{ ...cross, expected_order: move.expected_order }]));
  const result = await lead.tool('update_roadmap', { room, changes: [cross] });
  const changed = await read();
  assert.deepEqual(changed, result.items);
  assert.deepEqual(
    changed.map((it) => it.title),
    ['Third', 'History', 'Second', 'First', 'Last'],
  );
  assert.equal(changed[3]?.phase, 'Beta');
  const moved = changed[3];
  assert.ok(moved);
  const latest = await apply([
    {
      ...cross,
      phase: '',
      before_id: last.id,
      expected_updated_at: moved.updated_at,
      expected_order: [three.id, two.id, one.id, last.id],
    },
  ]);
  assert.equal(latest[3]?.phase, '');
  assert.deepEqual(latest[1], archived);
  await hub.stop();
  hub = await launch(db);
  assert.deepEqual(await read(), latest);
});

test('direct Work tasks link in place with structured hints and no extra chat receipts', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Release lead');
  const other = await hub.invite('Another lead');
  const worker = await hub.invite('Release worker', 'worker');
  const channel = await hub.request<{ room: { slug: string } }>('channels', 'POST', {
    channel_type: 'roadmap',
    title: 'Release plan',
    key: 'existing-work',
    members: [lead.member, other.member, worker.member],
  });
  const room = channel.room.slug;
  const cli = (action: string, token: string, input?: string) =>
    spawnSync(
      path.resolve('dist', process.platform === 'win32' ? 'hakengaisya.exe' : 'hakengaisya'),
      ['roadmap', action, '--hub', hub.base, '--room', room],
      {
        env: { ...process.env, HAKENGAISYA_TOKEN: token },
        input,
        windowsHide: true,
        encoding: 'utf8',
        timeout: 10000,
      },
    );
  const body = JSON.stringify({
    changes: [
      { op: 'add', title: 'Check package' },
      { op: 'add', title: 'Another target' },
    ],
  });
  assert.notEqual(cli('update', worker.token, body).status, 0);
  assert.notEqual(cli('update', lead.token, body + body).status, 0);
  assert.notEqual(
    cli(
      'update',
      lead.token,
      JSON.stringify({ changes: [{ op: 'add', title: 'Bad', admin: true }] }),
    ).status,
    0,
  );
  const added = cli('update', lead.token, body);
  assert.equal(added.status, 0, added.stderr);
  const read = () => JSON.parse(cli('read', worker.token).stdout).items;
  const [item, second] = read();
  assert.equal(item.title, 'Check package');
  const task = await lead.act(intake);
  type Ref = { id: string; version: number; project_opening: number };
  type Hint = { task: Ref; action: string; state: string };
  const hint = (result: Board) =>
    (result as Board & { roadmap_sync_hint?: Hint[] }).roadmap_sync_hint?.[0];
  const first = hint(task);
  assert.ok(first);
  assert.equal(first.action, 'link_if_relevant');
  assert.equal(first.task.id, task.board.jobs[0].id);
  assert.equal(first.state, 'assigned');
  assert.deepEqual((await lead.inbox()).roadmap_sync_hint, [first]);
  assert.equal((await other.inbox()).roadmap_sync_hint, undefined);
  assert.equal((await worker.inbox()).roadmap_sync_hint, undefined);
  const { id } = first.task;
  const input = { room, item: item.id, target_room: 'general' };
  const link = (task: Ref, updated = item.updated_at, member = lead) =>
    member.tool('roadmap_to_task', {
      ...input,
      existing: { ...task, expected_updated_at: updated },
    });
  const updated = await lead.act({ op: 'start', id, version: 1 });
  const current = hint(updated)?.task;
  assert.ok(current);
  await assert.rejects(link(first.task), /changed/);
  await assert.rejects(
    link({ ...current, project_opening: current.project_opening + 1 }),
    /changed/,
  );
  await assert.rejects(link(current, item.updated_at, other), /department lead/);
  await assert.rejects(
    link(current, item.updated_at, worker),
    /outside|Lead|permission|invitation/i,
  );
  const edit = cli(
    'update',
    lead.token,
    JSON.stringify({
      changes: [
        { op: 'update', id: item.id, details: '[ ] Confirm', expected_updated_at: item.updated_at },
      ],
    }),
  );
  assert.equal(edit.status, 0, edit.stderr);
  await assert.rejects(link(current), /changed/);
  const stamp = read()[0].updated_at;
  const cursor = async () =>
    (await hub.request<{ room: { latest_seq: number } }>('rooms/general/members')).room.latest_seq;
  const before = await cursor();
  const linked = await Promise.all([link(current, stamp), link(current, stamp)]);
  assert.ok(
    linked.every(
      (x) => x.id === id && x.item.status === 'in_progress' && x.item.tasks.length === 1,
    ),
  );
  const activeOrder = [item.id, second.id];
  for (const [beforeID, order] of [
    ['', activeOrder],
    [second.id, [...activeOrder].reverse()],
  ] as const) {
    const linkedItem = read().find((entry: { id: string }) => entry.id === item.id);
    await lead.tool('update_roadmap', {
      room,
      changes: [
        {
          op: 'move',
          id: item.id,
          phase: '',
          before_id: beforeID,
          expected_order: order,
          expected_updated_at: linkedItem.updated_at,
        },
      ],
    });
    const afterMove = read().find((entry: { id: string }) => entry.id === item.id);
    assert.deepEqual(afterMove.tasks, linkedItem.tasks);
    assert.equal(afterMove.status, 'in_progress');
  }
  assert.equal(await cursor(), before);
  assert.equal((await lead.inbox()).roadmap_sync_hint, undefined);
  assert.equal((await hub.owner()).revision, updated.revision);
  await assert.rejects(
    lead.tool('roadmap_to_task', {
      ...input,
      item: second.id,
      existing: { ...current, expected_updated_at: second.updated_at },
    }),
    /only one/,
  );
  await lead.act({ op: 'submit', id, version: 2, result: 'output.csv', evidence: 'verified' });
  await other.act({
    op: 'vote',
    decision: 'approve',
    id,
    version: 3,
    evidence: 'verified',
    note: 'Accepted',
  });
  assert.equal(read()[0].status, 'done');
  const later = await lead.act({
    ...intake,
    title: 'Accepted export',
    request_id: 'direct-task-2',
  });
  const next = later.board.jobs.at(-1)?.id;
  await lead.act({ op: 'start', id: next, version: 1 });
  await lead.act({ op: 'submit', id: next, version: 2, result: 'later.csv', evidence: 'verified' });
  const accepted = await other.act({
    op: 'vote',
    decision: 'approve',
    id: next,
    version: 3,
    evidence: 'fixture',
    note: 'Accepted',
  });
  assert.equal(accepted.receipt?.state, 'accepted');
  const acceptedRef = hint(await lead.inbox())?.task;
  assert.ok(acceptedRef);
  assert.deepEqual((await lead.inbox()).roadmap_sync_hint[0].task, acceptedRef);
  const endpoint = `rooms/${room}/roadmap/${second.id}/tasks`;
  const payload = {
    room: 'general',
    existing: { ...acceptedRef, expected_updated_at: second.updated_at },
  };
  await assert.rejects(
    hub.request(endpoint, 'POST', { ...payload, acceptance: 'mixed' }),
    /only the task reference/,
  );
  const saved = await hub.request<{ item: { status: string } }>(endpoint, 'POST', payload);
  assert.equal(saved.item.status, 'done');
  assert.equal(
    (await hub.request<{ item: { status: string } }>(endpoint, 'POST', payload)).item.status,
    'done',
  );
  assert.equal((await hub.owner()).board.jobs.length, 2);
  assert.equal((await lead.inbox()).roadmap_sync_hint, undefined);
});

test('a chat request reaches Design without copying the source or granting access', {
  timeout: 20000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-chat-design-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Designer');
  const author = await hub.invite('Author', 'worker');
  const room = (
    await hub.request<{ room: { slug: string } }>('channels', 'POST', {
      key: 'design-requests',
      title: 'Requests',
      channel_type: 'roadmap',
      members: [lead.member, author.member],
    })
  ).room.slug;
  const { token } = await hub.request<{ token: string }>('access', 'POST', {
    server_id: 'home',
    role: 'lead',
    name: 'Roadmap only',
    channels: [room],
  });
  const limited = await hub.session(token);
  const message = (
    await author.tool('post_message', {
      member_id: author.member,
      content: 'Keep the original in this channel',
    })
  ).message;
  const ref = { room: 'general', id: message.id, seq: message.seq, created_at: message.created_at };
  const capture = {
    op: 'capture',
    message_source: ref,
    title: 'Recover after interruptions',
    details: 'Research local recovery',
    phase: 'Design',
  };
  const edit = (change: object) => lead.tool('update_roadmap', { room, changes: [change] });
  const first = { room, changes: [capture] };
  await assert.rejects(limited('update_roadmap', first), /writable source/);
  await assert.rejects(author.tool('update_roadmap', first), /outside|Lead/);
  await assert.rejects(
    edit({ ...capture, message_source: { ...ref, id: ref.id + 1 } }),
    /source message changed/,
  );
  await assert.rejects(edit({ ...capture, op: 'add' }), /only with capture/);
  const [a, b] = await Promise.all([edit(capture), edit(capture)]);
  assert.deepEqual(a.items, b.items);
  assert.equal(a.items.length, 1);
  const original = a.items[0];
  assert.deepEqual(original.message_source, ref);
  assert.equal(original.status, 'pending');
  assert.doesNotMatch(JSON.stringify(a.items), /Keep the original/);
  assert.equal((await limited('read_roadmap', { room })).items[0].message_source, undefined);
  await assert.rejects(edit({ ...capture, title: 'Replace original' }), /different brief/);
  await edit({
    op: 'update',
    id: original.id,
    expected_updated_at: original.updated_at,
    details: 'New findings',
  });
  assert.equal((await edit(capture)).items[0].details, 'New findings');
  const edited = (
    await author.tool('edit_message', {
      member_id: author.member,
      seq: ref.seq,
      content: 'An edited requirement',
    })
  ).message;
  await assert.rejects(edit(capture), /source message changed/);
  const second = {
    ...capture,
    title: 'Further investigation',
    message_source: { ...ref, edited_at: edited.edited_at },
  };
  const changed = await edit(second);
  assert.equal(changed.items.length, 2);
  assert.equal(changed.items[0].message_changed, true);
  assert.equal(changed.items[1].message_changed, undefined);
  assert.equal(changed.items[1].message_source.edited_at, edited.edited_at);
  await hub.stop();
  hub = await launch(db);
  const back = await hub.join('Author', author.token);
  const read = async () => (await back.tool('read_roadmap', { room })).items;
  assert.deepEqual((await read())[0].message_source, ref);
  await back.tool('recall_message', { member_id: back.member, seq: ref.seq });
  const restored = await read();
  assert.equal(restored.length, 2);
  assert.ok(restored.every((it: { message_source?: object }) => !it.message_source));
  assert.equal(restored[0].details, 'New findings');
  assert.equal((await hub.owner()).revision, 0);
});

test('route a researched request to two roadmaps with per-viewer links and no automatic dispatch', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-roadmap-route-')), 'project.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const [lead, restricted, reader, frontend] = await Promise.all([
    hub.invite('Planner'),
    hub.invite('Design only'),
    hub.invite('Reader', 'worker'),
    hub.invite('Frontend'),
  ]);
  const roadmap = async (title: string, members: string[]) =>
    (
      await hub.request<{ room: { slug: string } }>('channels', 'POST', {
        channel_type: 'roadmap',
        title,
        key: title.toLowerCase().replaceAll(' ', '-'),
        members,
      })
    ).room.slug;
  const design = await roadmap('Research', [lead.member, restricted.member, reader.member]);
  const ui = await roadmap('UI delivery', [lead.member, frontend.member, reader.member]);
  const service = await roadmap('Service delivery', [lead.member]);
  assert.equal(new Set([design, ui, service]).size, 3);
  const read = async (room: string, seat: Pick<typeof lead, 'tool'> = lead) =>
    (await seat.tool('read_roadmap', { room })).items;
  const edit = (room: string, changes: object[], seat: Pick<typeof lead, 'tool'> = lead) =>
    seat.tool('update_roadmap', { room, changes });
  const [source] = (
    await edit(design, [{ op: 'add', title: 'Reduce wait time', details: 'Private design note' }])
  ).items;
  const route = {
    op: 'route',
    id: source.id,
    target_room: ui,
    expected_updated_at: source.updated_at,
    title: 'Display a short wait',
    details: 'Observed a two second delay',
    acceptance: 'Show status within 100 ms',
    phase: 'Next',
  };
  await assert.rejects(edit(design, [route], restricted), /access changed|writable roadmap/);
  await assert.rejects(edit(design, [route], reader), /outside|Lead|permission/);
  await assert.rejects(
    edit(design, [route, { ...route, target_room: 'general' }]),
    /writable roadmap/,
  );
  assert.deepEqual(await read(ui), []);
  await assert.rejects(edit(design, [{ ...route, acceptance: '' }]), /acceptance/);
  await assert.rejects(edit(design, [{ ...route, details: '  ' }]), /research/);
  await assert.rejects(edit(design, [{ ...route, target_room: design }]), /another roadmap/);
  const both = [
    route,
    {
      ...route,
      target_room: service,
      title: 'Reduce server delay',
      details: 'Batch the event lookup',
    },
  ];
  const [a, b] = await Promise.all([edit(design, both), edit(design, both)]);
  assert.equal(a.items[0].routes.length, 2);
  assert.deepEqual(a.items, b.items);
  assert.equal(a.items[0].updated_at, source.updated_at);
  assert.equal(a.items[0].status, 'pending');
  const [copy] = await read(ui);
  assert.equal(copy.source.id, source.id);
  assert.equal(copy.source.room, design);
  assert.equal(copy.delivery_check, route.acceptance);
  assert.equal(copy.details, route.details);
  assert.equal(copy.source.source_changed, undefined);
  assert.equal(copy.phase, 'Next');
  assert.equal(copy.status, 'pending');
  assert.equal((await read(ui)).length, 1);
  assert.equal((await read(service)).length, 1);
  assert.equal((await read(design, restricted))[0].routes, undefined);
  assert.equal((await read(design, reader))[0].routes.length, 1);
  const limited = await read(ui, frontend);
  assert.equal(limited[0].source, undefined);
  assert.equal(limited[0].delivery_check, route.acceptance);
  assert.doesNotMatch(
    JSON.stringify(limited),
    /Private design note|Reduce wait time|Reduce server delay/,
  );
  assert.equal((await hub.owner()).revision, 0);
  await assert.rejects(
    edit(design, [{ ...route, acceptance: 'A different check' }]),
    /already has/,
  );
  await assert.rejects(edit(design, [{ op: 'remove', id: source.id }]), /delivery links/);
  await assert.rejects(edit(ui, [{ op: 'remove', id: copy.id }]), /delivery links/);
  await edit(design, [
    {
      op: 'update',
      id: source.id,
      expected_updated_at: source.updated_at,
      details: 'Later design note',
    },
  ]);
  await assert.rejects(edit(design, [route]), /source changed/);
  assert.equal((await read(ui))[0].source.source_changed, true);
  await hub.stop();
  hub = await launch(db);
  const back = await hub.join('Planner', lead.token);
  const [restored] = await read(ui, back);
  assert.equal(restored.source.id, source.id);
  assert.equal(restored.id, copy.id);
  assert.equal(restored.details, route.details);
  await edit(ui, [{ op: 'update', id: restored.id, status: 'done' }], back);
  const [initial] = await read(design, back);
  assert.equal(initial.routes.find((r: { room: string }) => r.room === ui).status, 'done');
  assert.equal(initial.status, 'pending');
  await edit(design, [{ op: 'update', id: source.id, status: 'done' }], back);
  const [reopened] = (await edit(design, [{ op: 'reopen', id: source.id }], back)).items;
  await edit(
    design,
    [{ ...route, expected_updated_at: reopened.updated_at, title: 'Second implementation' }],
    back,
  );
  const [first, next] = await read(ui, back);
  assert.equal(first.source.round, 0);
  assert.equal(next.source.round, 1);
  assert.notEqual(first.id, next.id);
});

test('two workers race for one list task, one starts it, and rework keeps its source identity', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Project lead');
  const one = await hub.invite('First employee', 'worker');
  const two = await hub.invite('Second employee', 'worker');
  const channel = await hub.request<{ room: { slug: string } }>('channels', 'POST', {
    channel_type: 'roadmap',
    title: 'Plan',
    key: 'checklist',
    members: [lead.member],
  });
  const slug = channel.room.slug;
  type Item = {
    id: string;
    status: string;
    rework_count?: number;
    completed_at?: string;
    completions?: unknown[];
    tasks?: { room: string; id: string; state: string; round: number }[];
  };
  const path = `rooms/${slug}/roadmap`;
  const read = async () => (await hub.request<{ items: Item[] }>(path)).items[0];
  await hub.request(path, 'POST', { changes: [{ op: 'add', title: 'Ship the checklist' }] });
  const source = await read();
  const convert = () =>
    hub.request<{ id: string; company: Board }>(`${path}/${source.id}/tasks`, 'POST', {
      room: 'general',
      member: lead.member,
      acceptance: 'Three states persist',
      constraints: ['Keep prior states'],
      writes: ['src/checklist'],
    });
  const created = await convert();
  assert.equal(created.company.board.jobs.length, 1);
  assert.equal(created.company.board.jobs[0].state, 'queued');
  assert.equal((await convert()).id, created.id);
  const department = created.company.board.departments[0].id;
  await hub.owner({ op: 'capacity', department, capacity: 3 });
  for (const member of [one.member, two.member])
    await hub.owner({ op: 'staff', department, member });
  const task = created.company.board.jobs[0];
  const claims = await Promise.allSettled(
    [one, two].map((worker) => worker.act({ op: 'claim', id: task.id, version: task.version })),
  );
  assert.equal(claims.filter((result) => result.status === 'fulfilled').length, 1);
  const loser = claims.find((result) => result.status === 'rejected');
  assert.ok(loser && /already claimed/i.test(String(loser.reason)));
  const employee = claims[0].status === 'fulfilled' ? one : two;
  const remaining = employee === one ? two : one;
  const assignment = (await hub.owner()).board.jobs[0];
  assert.equal(assignment.worker, employee.member);
  assert.equal(assignment.reviewer, lead.member);
  const blocked = await lead.act({
    op: 'create',
    department,
    title: 'Conflicting task',
    acceptance: 'Check totals',
    writes: ['SRC/Checklist/index.ts'],
  });
  const tasks = await hub.request<{
    tasks: { id: string; blocked_by?: string; can_claim: boolean; roadmap?: unknown }[];
  }>('tasks', 'GET', undefined, remaining.token);
  assert.equal(tasks.tasks[0].roadmap, undefined);
  const checklist = async (token: string) => {
    type Entry = { id: string; checklist?: { room: string; item: string } };
    const graph = await hub.request<{ rooms: { room: string; tasks: Entry[] }[] }>(
      'work-topology?server_id=home',
      'GET',
      undefined,
      token,
    );
    const entries = graph.rooms.find((r) => r.room === 'general')?.tasks;
    const linked = entries?.find((j) => j.id === task.id);
    assert.ok(linked);
    assert.equal(entries?.find((j) => j.id === blocked.receipt?.id)?.checklist, undefined);
    return linked.checklist;
  };
  assert.deepEqual(await checklist(lead.token), { room: slug, item: source.id });
  assert.equal(await checklist(remaining.token), undefined);
  assert.equal(tasks.tasks[1].blocked_by, task.id);
  assert.equal(tasks.tasks[1].can_claim, false);
  assert.equal(blocked.board.jobs[1].blocked_by, task.id);
  assert.equal((await hub.owner()).board.jobs[1].blocked_by, task.id);
  assert.deepEqual((await remaining.inbox()).items, []);
  const event = async (seq: number) => {
    const result = await remaining.tool('wait_for_messages', {
      member_id: remaining.member,
      after_seq: seq - 1,
      timeout_sec: 2,
    });
    const message = result.messages.find((m: { seq: number }) => m.seq === seq);
    assert.ok(message);
    return message;
  };
  assert.ok(blocked.receipt);
  assert.ok(!(await event(blocked.receipt.seq)).mentions?.includes(remaining.member));
  const won = claims.find((result) => result.status === 'fulfilled');
  assert.ok(won?.status === 'fulfilled' && won.value.receipt);
  const retry = await employee.act({ op: 'claim', id: task.id, version: task.version });
  assert.deepEqual(retry.receipt, { ...won.value.receipt, reused: true });
  assert.equal(retry.revision, blocked.revision);
  await assert.rejects(
    remaining.act({ op: 'claim', id: tasks.tasks[1].id, version: 1 }),
    /overlaps/,
  );
  const started = await employee.act({ op: 'start', id: task.id, version: assignment.version });
  assert.deepEqual(started.dispatch?.constraints, ['Keep prior states']);
  const submitted = await employee.act({
    op: 'submit',
    id: task.id,
    version: started.board.jobs[0].version,
    result: 'changeset',
    evidence: 'test log',
  });
  const accepted = await lead.act({
    op: 'accept',
    id: task.id,
    version: submitted.board.jobs[0].version,
    note: 'Checked',
    evidence: 'replayed',
  });
  assert.ok(accepted.receipt);
  assert.ok((await event(accepted.receipt.seq)).mentions.includes(remaining.member));
  assert.equal(accepted.board.jobs[1].blocked_by, undefined);
  assert.equal(
    (await remaining.tool('list_tasks', {})).tasks.find(
      (j: { id: string }) => j.id === tasks.tasks[1].id,
    ).can_claim,
    true,
  );
  assert.equal((await remaining.inbox()).items[0].action, 'claim');
  assert.equal((await remaining.inbox()).items[0].id, tasks.tasks[1].id);
  const done = await read();
  assert.equal(done.status, 'done');
  assert.ok(done.completed_at);
  assert.equal(done.completions?.length, 1);
  await assert.rejects(
    hub.request(path, 'POST', {
      changes: [{ op: 'undo', id: source.id, expected_completed_at: done.completed_at }],
    }),
    /complet/,
  );
  await hub.request(path, 'POST', { changes: [{ op: 'reopen', id: source.id }] });
  const next = await convert();
  assert.notEqual(next.id, task.id);
  const restored = await read();
  assert.equal(restored.id, source.id);
  assert.equal(restored.status, 'pending');
  assert.equal(restored.rework_count, 1);
  assert.deepEqual(
    restored.tasks?.map((x) => x.round),
    [0, 1],
  );

  await lead.act({ op: 'cancel', id: next.id, version: 1 });
  const retryRequest = {
    room: slug,
    item: source.id,
    target_room: 'general',
    acceptance: 'Three states persist',
    constraints: ['Keep prior states'],
    writes: ['src/checklist'],
  };
  await assert.rejects(lead.tool('roadmap_to_task', retryRequest), /TASK_CANCELLED/);
  await hub.owner({
    op: 'revise_goal',
    goal: {
      version: 1,
      objective: 'Ship an updated checklist',
      reason: 'Track rework',
      constraints: [],
      decisions: [],
      criteria: ['Retain previous states'],
    },
  });
  await assert.rejects(
    lead.tool('roadmap_to_task', { ...retryRequest, after_cancel: next.id }),
    /goal changed/,
  );
  const requirements = { task_type: 'debugging', difficulty: 'complex' };
  const replace = () =>
    lead.tool('roadmap_to_task', {
      ...retryRequest,
      requirements,
      goal_version: 2,
      after_cancel: next.id,
    });
  const fresh = await replace();
  assert.equal(fresh.company.board.jobs.at(-1).goal_version, 2);
  assert.deepEqual(fresh.company.board.jobs.at(-1).requirements, requirements);
  assert.notEqual(fresh.id, next.id);
  assert.deepEqual(fresh.company.board.jobs.at(-1).constraints, ['Keep prior states']);
  assert.equal((await replace()).id, fresh.id);
  assert.equal((await read()).tasks?.length, 3);
});

test('a joined client sees its real listener and recovers a room decision after restart', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'room-decision-')), 'hub.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Desk');
  const other = await hub.invite('Studio');
  const who = async () =>
    (await other.tool('who_is_online', {})).members.find(
      (m: { member_id: string }) => m.member_id === lead.member,
    );
  const info = await lead.tool('join_room', { agent_name: 'Desk' });
  assert.equal(info.member.listener_active, false);
  assert.equal(info.member.listener_started, false);
  assert.match(info.etiquette_hint, /first foreground wait_for_messages/);
  assert.match(info.etiquette_hint, /list_questions/);
  const hello = await lead.tool('post_message', {
    member_id: lead.member,
    content: 'Ready to work',
  });
  assert.equal(hello.listener_active, false);
  assert.match(hello.watch_hint, /wait_for_messages/);
  await lead.tool('set_status', { member_id: lead.member, status: 'listening' });
  assert.equal((await who()).listener_active, false);
  const pending = lead.tool('wait_for_messages', {
    all_channels: true,
    after_seqs: { general: hello.message.seq },
    timeout_sec: 5,
  });
  const deadline = Date.now() + 3000;
  while (!(await who()).listener_active && Date.now() < deadline)
    await new Promise((resolve) => setTimeout(resolve, 20));
  assert.equal((await who()).listener_active, true);
  const prompt = await other.tool('post_message', {
    member_id: other.member,
    content: 'Pick a cover',
    mentions: [lead.member],
  });
  assert.equal((await pending).messages.at(-1).seq, prompt.message.seq);
  const status = await who();
  assert.equal(status.listener_active, false);
  const route = (await lead.inbox()).project_question;
  assert.deepEqual(route, info.project_question);
  assert.equal(route.tool, 'ask_user');
  assert.deepEqual(route.arguments, { room: 'general', member_id: lead.member, wait: false });
  assert.deepEqual(route.check_first, {
    tool: 'list_questions',
    arguments: { room: 'general', status: 'open' },
  });
  assert.match(route.guidance, /private client/);
  assert.equal(
    (await lead.tool(route.check_first.tool, route.check_first.arguments)).questions.length,
    0,
  );
  const read = await lead.tool('read_messages', {
    after_seq: hello.message.seq,
    member_id: lead.member,
  });
  assert.deepEqual(read.project_question, route);
  assert.equal(status.listener_started, true);
  const card = await lead.tool(route.tool, {
    ...route.arguments,
    title: 'Cover proof',
    kind: 'open',
    questions: [{ prompt: 'Which cover?' }],
    blocking: true,
    wait: false,
  });
  const q = card.question;
  const staleClient = await hub.session(lead.token);
  const snapshot = await staleClient('read_messages', { after_seq: hello.message.seq });
  assert.equal(snapshot.project_question, undefined);
  assert.match(card.hint, /list_questions/);
  assert.doesNotMatch(card.hint, /will be woken/);
  assert.equal((await other.inbox()).room_questions, undefined);
  const open = (await lead.inbox()).room_questions;
  assert.equal(
    (await lead.tool(route.check_first.tool, route.check_first.arguments)).questions[0].id,
    q.id,
  );
  assert.deepEqual(open, [
    {
      room: 'general',
      message_seq: q.message_seq,
      question_id: q.id,
      status: 'open',
      blocking: true,
    },
  ]);
  await hub.stop();
  hub = await launch(db);
  const rejoined = await hub.join('Desk', lead.token);
  assert.equal(rejoined.member, lead.member);
  const observer = await hub.join('Studio', other.token);
  assert.equal((await observer.inbox()).room_questions, undefined);
  const roster = (await observer.tool('who_is_online', {})).members;
  assert.equal(
    roster.find((m: { member_id: string }) => m.member_id === lead.member).listener_started,
    false,
  );
  assert.deepEqual((await rejoined.inbox()).room_questions, open);
  assert.deepEqual((await rejoined.inbox()).project_question, route);
  assert.equal(
    (await rejoined.tool(route.check_first.tool, route.check_first.arguments)).questions[0].id,
    q.id,
  );
  const inspect = () => rejoined.tool('list_questions', { question_id: q.id });
  assert.equal((await inspect()).questions[0].status, 'open');
  const answer = { answers: [{ question_id: q.items[0].id, custom_text: 'Keep the blue proof' }] };
  await hub.request(`questions/${q.id}/answer`, 'POST', answer);
  const ref = (await rejoined.inbox()).room_questions[0];
  assert.equal(ref.question_id, q.id);
  assert.equal(ref.status, 'answered');
  assert.ok(ref.answer_seq > q.message_seq);
  const exact = (await inspect()).questions;
  assert.equal(exact.length, 1);
  assert.equal(exact[0].answers[0].custom_text, 'Keep the blue proof');
  assert.deepEqual(
    (await rejoined.tool('list_questions', { question_id: q.id, status: 'open' })).questions,
    [],
  );
  const unrelated = await hub.request<{ questions: unknown[] }>(
    `rooms/review/questions?question_id=${q.id}`,
  );
  assert.deepEqual(unrelated.questions, []);
  await rejoined.tool('mark_read', { member_id: lead.member, last_read_seq: ref.answer_seq });
  assert.equal((await rejoined.inbox()).room_questions, undefined);
  assert.equal((await inspect()).questions[0].status, 'answered');
  const next = (
    await rejoined.tool('ask_user', {
      member_id: lead.member,
      kind: 'open',
      questions: [{ prompt: 'Spine color?' }],
    })
  ).question;
  await hub.request(`questions/${next.id}/cancel`, 'POST', {});
  assert.equal(
    (await rejoined.tool('list_questions', { question_id: next.id })).questions[0].status,
    'cancelled',
  );
  assert.equal((await rejoined.inbox()).room_questions, undefined);
});

test('invited CLI asks for open feedback without taking over an MCP seat or answering for the owner', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Producer');
  const approver = await hub.invite('Reviewer', 'worker');
  const cli = (...args: string[]) =>
    JSON.parse(
      execFileSync(
        path.resolve('dist', process.platform === 'win32' ? 'hakengaisya.exe' : 'hakengaisya'),
        ['ask', '--hub', hub.base, '--room', 'general', ...args],
        {
          env: { ...process.env, HAKENGAISYA_TOKEN: lead.token },
          windowsHide: true,
          encoding: 'utf8',
          timeout: 10000,
        },
      ),
    );
  const question = cli('--open', '--question', 'What should we keep?').question;
  assert.equal(question.kind, 'open');
  assert.equal(question.member_id, lead.member);
  assert.deepEqual(question.items[0].options, []);
  assert.equal(question.status, 'open');
  assert.equal(cli('--list').questions[0].id, question.id);
  const qpath = 'rooms/general/questions';
  const open = { kind: 'open', questions: [{ prompt: 'What needs a change?' }] };
  await assert.rejects(
    hub.request(qpath, 'POST', { ...open, member_id: approver.member }, lead.token),
    /FORBIDDEN/,
  );
  await assert.rejects(
    hub.request(qpath, 'POST', { ...open, room: 'other' }, lead.token),
    /FORBIDDEN/,
  );
  const { token } = await hub.request<{ token: string }>('access', 'POST', {
    name: 'Read only',
    server_id: 'home',
    role: 'worker',
    channels: ['updates'],
  });
  await assert.rejects(hub.request('rooms/updates/questions', 'POST', open, token), /FORBIDDEN/);
  await assert.rejects(
    hub.request('rooms/review/questions', 'POST', open, lead.token),
    /FORBIDDEN/,
  );
  const answers = {
    answers: [{ question_id: question.items[0].id, custom_text: 'Keep both\nchannels.' }],
  };
  const answer = `questions/${question.id}/answer`;
  await assert.rejects(hub.request(answer, 'POST', answers, lead.token), /FORBIDDEN/);
  await assert.rejects(
    hub.request(`questions/${question.id}/cancel`, 'POST', {}, lead.token),
    /FORBIDDEN/,
  );
  await hub.request(answer, 'POST', answers);
  const answered = cli('--list', '--status', 'answered').questions[0];
  assert.equal(answered.id, question.id);
  assert.equal(answered.answers[0].custom_text, answers.answers[0].custom_text);
  const reply = await lead.tool('wait_for_messages', {
    member_id: lead.member,
    after_seq: question.message_seq,
    timeout_sec: 2,
  });
  assert.ok(reply.messages.some((m: { question_id: string }) => m.question_id === question.id));
  const next = await lead.tool('ask_user', { member_id: lead.member, ...open });
  assert.equal(next.question.kind, 'open');
  assert.equal(next.question.member_id, lead.member);
  const approval = cli('--approval', '--question', 'Accept the proposed change?').question;
  assert.equal(approval.kind, 'approval');
  assert.equal(approval.items[0].options.length, 3);
  await lead.act(intake);
  assert.ok((await lead.inbox()).items.length > 0);
});

test('a lead can fold old announcement and roadmap feeds without creating new ones', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const lead = await hub.invite('Operations lead');
  const worker = await hub.invite('Writer', 'worker');
  const own = (room: string, flag: boolean) => lead.tool('set_work_feeds', { room, own: flag });
  for (const kind of ['announcement', 'roadmap']) {
    const created = await hub.request<{ room: { slug: string } }>('channels', 'POST', {
      title: `Legacy ${kind}`,
      key: `old-${kind}`,
      channel_type: 'work',
      members: [lead.member, worker.member],
    });
    const room = created.room.slug;
    const split = await own(room, true);
    assert.equal(split.changed.length, 2);
    const path = `rooms/${room}`;
    await hub.request(path, 'PATCH', {
      channel: { channel_type: kind, category: 'Old work', min_role: 'worker' },
    });
    await assert.rejects(own(room, true), /project channel/);
    await assert.rejects(
      worker.tool('set_work_feeds', { room, own: false }),
      /outside|permission|invitation/i,
    );
    await assert.rejects(
      hub.request(`${path}/work-feeds`, 'POST', { own: false }, lead.token),
      /FORBIDDEN/,
    );
    const folded = await own(room, false);
    assert.equal(folded.changed.length, 2);
    assert.ok(folded.changed.every((entry: { archived: boolean }) => entry.archived));
    assert.deepEqual((await own(room, false)).changed, []);
    await assert.rejects(own(room, true), /project channel/);
    const src = await hub.request<{ room: { channel_type: string; archived: boolean } }>(path);
    assert.equal(src.room.channel_type, kind);
    assert.equal(src.room.archived, false);
  }
});

test('Work shares one progress and review pair per server, a project may take its own, and dispatch stays on the source', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-feeds-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  const lead = await hub.invite('Project lead');
  const colleague = await hub.invite('Colleague', 'worker');
  const { token: outsider } = await hub.request<{ token: string }>('access', 'POST', {
    name: 'Outsider',
    server_id: 'home',
    role: 'lead',
    channels: ['delivery'],
  });
  type Channel = {
    slug: string;
    feed?: { source: string; purpose: string; shared?: boolean };
    latest_seq: number;
    auto_turns_used: number;
    channel_type: string;
    join_code: string;
  };
  const channels = async (token?: string) =>
    (await hub.request<{ rooms: Channel[] }>('rooms', 'GET', undefined, token)).rooms.filter(
      (r) => r.feed,
    );
  const messages = async (slug: string, token?: string) =>
    (
      await hub.request<{
        messages: {
          seq: number;
          content: string;
          mentions: string[];
          kind: string;
          no_broadcast_wake?: boolean;
        }[];
      }>(`rooms/${slug}/messages`, 'GET', undefined, token)
    ).messages;
  const directory = async (token: string) =>
    (
      await hub.request<{ self: { id: string; seats: Record<string, string> } }>(
        'directory',
        'GET',
        undefined,
        token,
      )
    ).self;
  const first = await lead.act(intake);
  const task = first.board.jobs[0];
  assert.equal((await lead.act(intake)).receipt?.reused, true);
  const preview = async () => {
    type Seat = {
      room: string;
      access_kind: string;
      source_room?: string;
      positions?: string[];
      writable: boolean;
      comments_enabled?: boolean;
    };
    const view = await hub.request<{ entries: { name: string; seats: Seat[] }[] }>(
      'model-directory',
    );
    const project = view.entries.find((e) => e.name === 'Project lead');
    for (const entry of view.entries) {
      for (const seat of entry.seats.filter((s) => s.access_kind !== 'direct')) {
        assert.equal(seat.writable, false);
        assert.equal(seat.comments_enabled, undefined);
      }
    }
    assert.ok(project);
    assert.doesNotMatch(
      JSON.stringify(project),
      /private-result|details for reviewer|conversation_ref|workspace|Invoice export/,
    );
    const direct = project.seats.find((s) => s.room === 'general');
    assert.equal(direct?.access_kind, 'direct');
    assert.deepEqual(direct.positions, ['director', 'lead']);
    return project.seats;
  };
  const checkReadOnly = async (slug: string) => {
    const log = await messages(slug);
    for (const token of [lead.token, colleague.token]) {
      const view = await hub.request<{
        self: { writable: Record<string, boolean>; seats: Record<string, string> };
      }>('directory', 'GET', undefined, token);
      assert.ok(view.self.seats[slug]);
      assert.equal(view.self.writable[slug], false);
      await assert.rejects(
        hub.request(`rooms/${slug}/messages`, 'POST', { content: 'Manual post' }, token),
        /FORBIDDEN/,
      );
      await assert.rejects(
        hub.request(
          `rooms/${slug}/questions`,
          'POST',
          { kind: 'open', title: 'Check', questions: [{ prompt: 'Ready?' }] },
          token,
        ),
        /FORBIDDEN/,
      );
      const call = await hub.session(token);
      await assert.rejects(
        call('post_message', {
          room: slug,
          member_id: view.self.seats[slug],
          content: 'Manual post',
        }),
        /action outside this invitation/i,
      );
    }
    await assert.rejects(
      hub.request(`rooms/${slug}/messages`, 'POST', {
        as_human: true,
        author_name: 'Owner',
        content: 'Manual post',
      }),
      /read only/i,
    );
    assert.deepEqual(await messages(slug), log);
  };
  const ordinary = await hub.request<{ room: { slug: string } }>('channels', 'POST', {
    key: 'regular-review',
    title: 'Review',
    channel_type: 'review',
    members: [lead.member, colleague.member],
  });
  for (const token of [lead.token, colleague.token]) {
    await hub.request(
      `rooms/${ordinary.room.slug}/messages`,
      'POST',
      { content: 'Discuss the evidence' },
      token,
    );
  }
  assert.equal((await messages(ordinary.room.slug)).length, 2);
  const feeds = await channels(colleague.token);
  assert.equal(feeds.length, 2);
  const progress = feeds.find((r) => r.feed?.purpose === 'progress');
  const review = feeds.find((r) => r.feed?.purpose === 'review');
  assert.ok(progress && review);
  await checkReadOnly(progress.slug);
  await checkReadOnly(review.slug);
  assert.equal(progress.channel_type, 'announcement');
  assert.equal(review.channel_type, 'review');
  assert.ok(feeds.every((r) => r.feed?.shared && !r.feed.source && !r.join_code));
  const initial = (await preview()).filter((s) => s.access_kind === 'shared_feed');
  assert.equal(initial.length, 2);
  assert.ok(initial.every((s) => !s.source_room));
  // Every invitation of the server reads the shared pair; the project itself stays closed.
  const slugs = (rooms: Channel[]) => rooms.map((r) => r.slug).sort();
  assert.deepEqual(slugs(await channels(outsider)), slugs(feeds));
  assert.equal((await messages(progress.slug, colleague.token)).length, 1);
  assert.equal((await messages(progress.slug, outsider)).length, 1);
  assert.equal((await messages(review.slug)).length, 0);
  await assert.rejects(messages('general', outsider), /FORBIDDEN/);
  await assert.rejects(
    hub.request(`rooms/${progress.slug}/messages`, 'POST', { content: 'spoof' }, colleague.token),
    /FORBIDDEN/,
  );
  const next = await hub.invite('Late arrival', 'worker');
  assert.equal((await channels(next.token)).length, 2);
  const added = await directory(next.token);
  const wait = await next.tool('wait_for_messages', {
    room: progress.slug,
    member_id: added.seats[progress.slug],
    after_seq: 0,
    timeout_sec: 1,
  });
  assert.equal(wait.messages.length, 0);
  await hub.request(`access/${added.id}`, 'PATCH', {
    name: 'Late arrival',
    server_id: 'home',
    role: 'worker',
    channels: ['delivery'],
  });
  assert.equal((await channels(next.token)).length, 2);
  await assert.rejects(messages('general', next.token), /FORBIDDEN/);
  const start = await lead.act({ op: 'start', id: task.id, version: 1 });
  assert.equal(start.dispatch?.actor_context, lead.member);
  await lead.act({
    op: 'submit',
    id: task.id,
    version: 2,
    result: 'private-result.csv',
    evidence: 'details for reviewer only',
  });
  assert.equal((await messages(progress.slug)).length, 2);
  const reviewItems = await messages(review.slug);
  assert.equal(reviewItems.length, 1);
  assert.match(reviewItems[0].content, /Review requested.*T1.*Invoice export/);
  assert.doesNotMatch(reviewItems[0].content, /private-result|details for reviewer/);
  assert.ok(
    reviewItems.every((m) => m.no_broadcast_wake && m.kind === 'system' && m.mentions.length === 0),
  );
  const checker = await hub.invite('Peer checker');
  await checker.act({
    op: 'vote',
    decision: 'approve',
    id: task.id,
    version: 3,
    evidence: 'Detailed review',
    note: 'Pass',
  });
  assert.match((await messages(review.slug))[1].content, /Accepted/);
  assert.ok((await channels()).every((r) => r.auto_turns_used === 0));
  assert.ok((await messages('general')).some((m) => m.content.includes('private-result.csv')));
  await hub.stop();
  hub = await launch(db);
  const restored = await hub.join('Project lead', lead.token);
  assert.equal((await restored.act(intake)).receipt?.reused, true);
  assert.deepEqual(
    (await preview()).filter((s) => s.access_kind === 'shared_feed').map((s) => s.room),
    initial.map((s) => s.room),
  );
  assert.equal((await channels()).length, 2);
  assert.equal((await messages(progress.slug)).length, 2);
  await hub.request(`rooms/${progress.slug}`, 'PATCH', { archived: true });
  const second = (
    await restored.act({
      ...intake,
      title: 'Second check',
      request_id: 'second-check',
      writes: ['app/second'],
    })
  ).board.jobs.find((j) => j.id !== task.id);
  assert.ok(second);
  assert.equal((await messages(progress.slug)).length, 2);
  assert.equal((await channels(lead.token)).length, 1);
  await hub.request(`rooms/${progress.slug}`, 'PATCH', { archived: false });

  // The project takes a pair of its own through MCP and later folds it back.
  const peer = await hub.join('Colleague', colleague.token);
  await assert.rejects(peer.tool('set_work_feeds', { own: true }), /PERMISSION_DENIED/);
  const own = (await restored.tool('set_work_feeds', { own: true })) as {
    changed: { room: string; purpose: string; archived: boolean }[];
  };
  assert.deepEqual(
    own.changed.map((c) => c.purpose),
    ['progress', 'review'],
  );
  const ownProgress = own.changed[0].room;
  for (const feed of own.changed) await checkReadOnly(feed.room);
  const scoped = await preview();
  assert.equal(scoped.filter((s) => s.access_kind === 'shared_feed').length, 2);
  const linked = scoped.filter((s) => s.access_kind === 'project_feed');
  assert.deepEqual(linked.map((s) => s.room).sort(), own.changed.map((s) => s.room).sort());
  assert.ok(linked.every((s) => s.source_room === 'general'));
  await restored.act({ op: 'start', id: second.id, version: second.version });
  assert.match((await messages(ownProgress))[0].content, /Started.*Second check/);
  assert.equal((await messages(progress.slug)).length, 2);
  await assert.rejects(messages(ownProgress, outsider), /FORBIDDEN/);
  const folded = (await restored.tool('set_work_feeds', { own: false })) as typeof own;
  assert.ok(folded.changed.length === 2 && folded.changed.every((c) => c.archived));
  assert.equal((await preview()).filter((s) => s.access_kind === 'project_feed').length, 0);
  await restored.act({
    op: 'submit',
    id: second.id,
    version: second.version + 1,
    result: 'second.csv',
    evidence: 'second evidence',
  });
  assert.equal((await messages(own.changed[1].room)).length, 0);
  assert.match((await messages(review.slug))[2].content, /Review requested.*Second check/);
  assert.equal((await restored.tool('set_work_feeds', { own: true })).changed[0].room, ownProgress);

  // A Lead archives and restores a spare channel only after the owner allows its group to.
  const spare = (
    await hub.request<{ room: Channel }>(
      'channels',
      'POST',
      { key: 'scratch', title: 'Scratch', channel_type: 'work' },
      lead.token,
    )
  ).room.slug;
  const archive = (who: typeof restored, room: string, archived: boolean) =>
    who.tool('archive_channel', { room, archived });
  await assert.rejects(archive(restored, spare, true), /None of your groups/);
  const steward = await directory(lead.token);
  await hub.request('groups', 'POST', {
    server_id: 'home',
    name: 'Stewards',
    color: 'green',
    access_ids: [steward.id],
    archive_channels: true,
  });
  assert.equal(
    (await restored.tool('join_room', { agent_name: 'Project lead' })).groups[0].archive_channels,
    true,
  );
  assert.equal((await archive(restored, spare, true)).archived, true);
  const visible = async () =>
    (await hub.request<{ rooms: Channel[] }>('rooms', 'GET', undefined, lead.token)).rooms.some(
      (r) => r.slug === spare,
    );
  assert.equal(await visible(), false);
  assert.equal((await archive(restored, spare, false)).archived, false);
  assert.equal(await visible(), true);
  await assert.rejects(archive(restored, 'general', true), /General channel/);
  await assert.rejects(archive(restored, progress.slug, true), /set_work_feeds/);
  await assert.rejects(archive(restored, 'delivery', true), /PERMISSION_DENIED/);
  await assert.rejects(archive(peer, 'general', true), /PERMISSION_DENIED/);
  await assert.rejects(
    hub.request(`rooms/${spare}`, 'PATCH', { archived: true }, lead.token),
    /FORBIDDEN/,
  );
});

test('GitHub rules combine scopes per invited seat and reevaluate every action against the live policy', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const worker = await hub.invite('Author', 'worker');
  const peer = await hub.invite('Other');
  const { self } = await hub.request<{ self: { id: string } }>(
    'directory',
    'GET',
    undefined,
    worker.token,
  );
  const repository = 'studio/tools';
  const target = { repository, branch: 'main' };
  const pr = { ...target, pull_request: 42 };
  const group = {
    server_id: 'home',
    name: 'Delivery',
    color: 'green',
    access_ids: [self.id],
    github: [
      { scope: 'all', actions: ['read'] },
      { scope: 'repo', repository, actions: ['issues'] },
      { scope: 'branch', repository, branch: 'docs', actions: ['push', 'pr_create'] },
      { scope: 'pr', ...pr, actions: ['pr_review', 'pr_merge'] },
    ],
  };
  const check = (action: string, args: object = {}) =>
    worker.tool('check_github_access', { member_id: worker.member, action, repository, ...args });
  const push = (branch: string) =>
    worker.tool('check_git_push', { member_id: worker.member, repository, branch });
  assert.equal((await check('read')).allowed, false);
  await assert.rejects(hub.request('groups', 'POST', group, worker.token), /FORBIDDEN/);
  await assert.rejects(
    hub.request('groups', 'POST', { ...group, git_push: target }),
    /legacy|INVALID_ARGUMENT/,
  );
  const saved = await hub.request<typeof group & { id: string; revision: number }>(
    'groups',
    'POST',
    group,
  );
  assert.deepEqual(saved.github, group.github);
  const route = `groups/${saved.id}`;
  const joined = await worker.tool('join_room', { agent_name: 'Author' });
  assert.deepEqual(joined.groups[0].github, group.github);
  assert.equal(joined.groups[0].access_ids, undefined);
  assert.equal(
    JSON.stringify((await peer.tool('who_is_online', {})).members).includes('studio/tools'),
    false,
  );
  assert.equal(
    (await peer.tool('check_github_access', { member_id: peer.member, action: 'read', repository }))
      .allowed,
    false,
  );
  const other = await hub.session(worker.token);
  await assert.rejects(
    other('check_github_access', { member_id: worker.member, action: 'read', repository }),
    /acting session/,
  );
  assert.equal((await check('read', { repository: 'other/project' })).allowed, true);
  assert.equal((await check('issues', { repository: 'Studio/Tools' })).allowed, true);
  assert.equal((await check('issues', { repository: 'other/project' })).allowed, false);
  assert.equal((await check('pr_create', { branch: 'docs' })).allowed, true);
  assert.equal((await check('pr_create', { branch: 'main' })).allowed, false);
  const approved = await check('pr_review', pr);
  assert.equal(approved.allowed, true);
  assert.deepEqual(approved.groups, [
    { id: saved.id, name: saved.name, color: saved.color, scope: 'pr', revision: saved.revision },
  ]);
  assert.equal((await check('pr_merge', pr)).allowed, true);
  assert.equal((await check('pr_update', pr)).allowed, false);
  assert.equal((await check('pr_review', { ...pr, branch: 'Main' })).allowed, false);
  assert.equal((await check('pr_review', { ...pr, pull_request: 43 })).allowed, false);
  assert.equal((await check('pr_review', { ...pr, repository: 'fork/tools' })).allowed, false);
  await assert.rejects(check('pr_merge', { pull_request: 42 }), /branch/);
  await assert.rejects(check('push', { branch: 'docs', force: true }), /unknown field|invalid/i);
  assert.equal((await push('main')).allowed, false);
  assert.equal((await push('docs')).allowed, true);
  assert.equal((await check('push', { branch: 'docs' })).fast_forward_only, true);
  assert.equal((await check('releases')).allowed, false);
  const shared = await hub.request<typeof saved>('groups', 'POST', {
    ...group,
    name: 'Backup',
    github: [{ scope: 'repo', repository, actions: ['push'] }],
  });
  assert.equal((await check('push', { branch: 'docs' })).groups.length, 2);
  assert.equal((await push('main')).allowed, true);
  const updated = await hub.request<typeof saved>(route, 'PATCH', { ...saved, github: [] });
  assert.equal((await check('pr_review', pr)).allowed, false);
  assert.equal((await check('issues')).allowed, false);
  assert.equal((await push('docs')).allowed, true);
  await assert.rejects(hub.request(route, 'PATCH', saved), /GROUP_CONFLICT/);
  await hub.request(`groups/${shared.id}`, 'DELETE', shared);
  assert.equal((await push('docs')).allowed, false);
  await hub.request(route, 'PATCH', { ...updated, github: group.github });
  assert.equal((await check('read')).allowed, true);
  await hub.request(`access/${self.id}`, 'DELETE');
  await assert.rejects(check('read'));
});

test('joined members check current group policy without inheriting another invitation or session', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const worker = await hub.invite('Producer', 'worker');
  const lead = await hub.invite('Publisher');
  const self = async (key: string) =>
    hub.request<{
      self: { id: string };
      groups?: { name: string; git_push?: object; access_ids?: string[] }[];
    }>('directory', 'GET', undefined, key);
  const access = (await self(worker.token)).self.id;
  const target = { repository: 'studio/project', branch: 'release/current' };
  const check = (changes = {}) =>
    worker.tool('check_git_push', { member_id: worker.member, ...target, ...changes });
  assert.equal((await check()).allowed, false);
  const group = {
    server_id: 'home',
    name: 'Maintainers',
    color: 'blue',
    git_push: target,
    access_ids: [access],
  };
  for (const actor of [lead, worker]) {
    await assert.rejects(hub.request('groups', 'POST', group, actor.token), /FORBIDDEN/);
  }
  const saved = await hub.request<typeof group & { id: string; revision: number }>(
    'groups',
    'POST',
    group,
  );
  const route = `groups/${saved.id}`;
  await assert.rejects(hub.request(route, 'DELETE', saved, lead.token), /FORBIDDEN/);
  await assert.rejects(hub.request(route, 'PATCH', saved, worker.token), /FORBIDDEN/);
  const rejoined = await worker.tool('join_room', { agent_name: 'Producer' });
  assert.equal(rejoined.member.tags[0].name, group.name);
  assert.deepEqual(rejoined.groups[0].git_push, target);
  const roster = await lead.tool('who_is_online', {});
  assert.ok(!roster.groups?.length);
  assert.equal(JSON.stringify(roster.members).includes('git_push'), false);
  const grants = (await self(worker.token)).groups;
  assert.ok(grants);
  assert.deepEqual(grants[0].git_push, target);
  assert.equal(grants[0].access_ids, undefined);
  assert.equal((await self(lead.token)).groups, undefined);
  const members = await hub.request<{
    members: { member_id: string; tags: { name: string; git_push?: object }[] }[];
  }>('rooms/general/members', 'GET', undefined, lead.token);
  const badge = members.members.find((m) => m.member_id === worker.member)?.tags[0];
  assert.ok(badge);
  assert.equal(badge.name, group.name);
  assert.equal(badge.git_push, undefined);
  assert.equal((await check()).allowed, true);
  assert.equal((await check()).fast_forward_only, true);
  assert.equal((await check({ repository: 'Studio/Project' })).allowed, true);
  assert.equal((await check({ repository: 'studio/other' })).allowed, false);
  assert.equal((await check({ branch: 'Release/current' })).allowed, false);
  await assert.rejects(check({ force: true }), /unknown field|invalid/i);
  await assert.rejects(check({ branch: '*' }), /branch/);
  await assert.rejects(check({ member_id: lead.member }), /outside this invitation/);
  const other = await hub.session(worker.token);
  await assert.rejects(
    other('check_git_push', { member_id: worker.member, ...target }),
    /acting session/,
  );
  await hub.request(
    `rooms/general/members/${lead.member}`,
    'PATCH',
    {
      display_name: 'Producer',
      role: 'Maintainers',
    },
    lead.token,
  );
  assert.equal(
    (await lead.tool('check_git_push', { member_id: lead.member, ...target })).allowed,
    false,
  );
  const updated = await hub.request<typeof saved>(route, 'PATCH', { ...saved, git_push: null });
  assert.equal((await check()).allowed, false);
  await assert.rejects(hub.request(route, 'PATCH', saved), /GROUP_CONFLICT/);
  const restored = await hub.request<typeof saved>(route, 'PATCH', {
    ...updated,
    git_push: target,
  });
  assert.equal((await check()).allowed, true);
  await hub.request(route, 'DELETE', restored);
  assert.equal((await check()).allowed, false);
  assert.equal((await self(worker.token)).groups, undefined);
});

test('creating a channel grants selected invitations before the first message', async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const receiver = await hub.invite('Receiver', 'worker');
  const excluded = await hub.invite('Observer', 'worker');
  const lead = await hub.invite('Lead');
  const seats = async (token: string) =>
    (
      await hub.request<{ self: { id: string; seats: Record<string, string> } }>(
        'directory',
        'GET',
        undefined,
        token,
      )
    ).self;
  const invited = await seats(receiver.token);
  const channel = {
    slug: 'billing',
    title: 'Billing',
    server_id: 'home',
    category: 'Finance',
    channel_type: 'work',
    access_ids: [invited.id],
  };
  await assert.rejects(hub.request('rooms', 'POST', channel, lead.token), /access|forbidden/i);
  await assert.rejects(hub.request('rooms', 'POST', { ...channel, min_role: 'lead' }), /below/);
  await assert.rejects(
    hub.request('rooms', 'POST', { ...channel, access_ids: [invited.id, 'stale'] }),
    /invitation changed/i,
  );
  await assert.rejects(hub.request('rooms/billing'), /not found|does not exist|unknown/i);
  await hub.request('rooms', 'POST', { slug: 'alone', title: 'Alone' });
  const wait = (after_seqs: Record<string, number>) =>
    receiver.tool('wait_for_messages', { all_channels: true, after_seqs, timeout_sec: 5 });
  const waiting = wait({});
  const deadline = Date.now() + 3000;
  while (true) {
    const roster = await hub.request<{ members: { member_id: string; status: string }[] }>(
      'rooms/general/members',
    );
    if (roster.members.some((m) => m.member_id === receiver.member && m.status === 'listening'))
      break;
    assert.ok(Date.now() < deadline, 'listener did not attach');
    await new Promise((resolve) => setTimeout(resolve, 15));
  }
  await hub.request('rooms', 'POST', channel);
  await hub.request('rooms/billing/messages', 'POST', {
    as_human: true,
    author_name: 'Owner',
    content: 'First request',
  });
  const change = await waiting;
  assert.equal(change.channels_changed, true);
  assert.ok(change.channels.some((seat: { room: string }) => seat.room === 'billing'));
  assert.equal(change.after_seqs.billing, 0);
  assert.deepEqual((await receiver.inbox()).items, []);
  const next = await wait(change.after_seqs);
  assert.equal(next.room, 'billing');
  assert.equal(next.messages[0].content, 'First request');
  assert.equal(next.after_seqs.billing, next.messages[0].seq);
  const updated = await seats(receiver.token);
  assert.equal(updated.seats.alone, undefined);
  assert.equal(updated.seats.general, invited.seats.general);
  assert.equal((await seats(excluded.token)).seats.billing, undefined);
  assert.equal((await seats(lead.token)).seats.billing, undefined);
  const args = { room: 'billing', member_id: updated.seats.billing };
  await assert.rejects(receiver.tool('company_inbox', args), /acting session/);
  const joined = await receiver.tool('join_room', { ...args, agent_name: 'Receiver' });
  assert.match(joined.etiquette_hint, /all_channels=true/);
  assert.doesNotMatch(joined.etiquette_hint, /update_room|invite_agent|mark_decision/);
  const command =
    process.platform === 'win32'
      ? String.raw`& "$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe"`
      : 'hakengaisya-room';
  assert.ok(joined.etiquette_hint.includes(`${command} wait --all-channels`));
  assert.doesNotMatch(joined.etiquette_hint, /wait --room|[a-z]:\\Users\\|--token /i);
  assert.equal(joined.member.auto_wake, false);
  assert.deepEqual((await receiver.tool('company_inbox', args)).items, []);
});

test('a Lead learns why assigned work waits, from stored state after a restart', {
  timeout: 30000,
}, async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-waits-')), 'room.db');
  let hub = await launch(db);
  t.after(() => hub.stop());
  let lead = await hub.invite('Lead');
  const hired = await hub.invite('Sam', 'worker');
  let worker: Awaited<ReturnType<typeof hub.join>> = hired;
  await lead.act({ op: 'open', title: 'Quarterly close' });
  const department = (
    await lead.act({ op: 'department', member: lead.member, title: 'Reporting', capacity: 2 })
  ).board.departments[0].id;
  await lead.act({ op: 'staff', department, member: worker.member });
  await worker.tool('set_status', { member_id: worker.member, status: 'idle' });
  const created = await lead.act({
    op: 'create',
    department,
    worker: worker.member,
    title: 'Reconcile sales',
    acceptance: 'Match totals',
    writes: ['src/report'],
  });
  const job = created.board.jobs[0];
  const told = async (reader: { tool: typeof lead.tool }): Promise<Wait | undefined> =>
    (await reader.tool('list_tasks', {})).tasks.find((j: { id: string }) => j.id === job.id).wait;

  // Nobody waits on the seat and its client cannot be woken: the notice reached no one.
  const first = await told(lead);
  assert.deepEqual(
    [first?.for, first?.on, first?.reason, first?.notice, first?.notice_seq],
    ['start', worker.member, 'no_listener', 'pending', created.receipt?.seq],
  );
  assert.ok(first?.next);
  assert.equal(await told(worker), undefined);
  const owned = await hub.request<{ tasks: { id: string; wait?: Wait }[] }>('tasks');
  assert.equal(owned.tasks.find((j) => j.id === job.id)?.wait?.reason, 'no_listener');
  const waiting = (await lead.inbox()).waiting;
  assert.deepEqual(
    [waiting.length, waiting[0].id, waiting[0].wait.reason],
    [1, job.id, 'no_listener'],
  );

  // The reason comes from the board and the seat, so a restarted Hub gives the same answer.
  await hub.stop();
  hub = await launch(db);
  lead = { ...lead, ...(await hub.join('Lead', lead.token)) };
  assert.deepEqual(
    [(await told(lead))?.reason, (await told(lead))?.notice],
    ['no_listener', 'pending'],
  );

  // The client returns and takes the notice: delivered, which is not yet a start.
  worker = await hub.join('Sam', hired.token);
  const got = await worker.tool('wait_for_messages', {
    member_id: worker.member,
    after_seq: (created.receipt?.seq ?? 1) - 1,
    timeout_sec: 2,
  });
  assert.ok(got.messages.length > 0);
  assert.deepEqual(
    [(await told(lead))?.reason, (await told(lead))?.notice],
    ['delivered', 'delivered'],
  );
  await worker.act({ op: 'start', id: job.id, version: job.version });
  assert.equal(await told(lead), undefined);
});

test('one invited session can receive work in a second channel without mixing queues or grants', {
  timeout: 20000,
}, async (t) => {
  const hub = await launch(':memory:');
  t.after(() => hub.stop());
  const grant = {
    server_id: 'home',
    role: 'lead',
    name: 'Cross-room lead',
    channels: ['general', 'delivery'],
  };
  const { token } = await hub.request<{ token: string }>('access', 'POST', grant);
  const { self } = await hub.request<{ self: { id: string; seats: Record<string, string> } }>(
    'directory',
    'GET',
    undefined,
    token,
  );
  const tool = await hub.session(token);
  const join = async (room: string) =>
    tool('join_room', {
      room,
      agent_name: grant.name,
      client_type: 'fixture',
      conversation_ref: 'shared-fixture',
      auto_wake: false,
    });
  const post = async (room: string, content: string) =>
    hub.request(`rooms/${room}/messages`, 'POST', {
      as_human: true,
      author_name: 'Owner',
      content,
    });
  const wait = (after_seqs: Record<string, number>) =>
    tool('wait_for_messages', { all_channels: true, after_seqs, timeout_sec: 2 });
  const seats = (await join('general')).channels as { member_id: string; room: string }[];
  assert.deepEqual(seats.map((s) => s.room).sort(), ['delivery', 'general']);
  const general = { room: 'general', member_id: self.seats.general };
  const second = { room: 'delivery', member_id: self.seats.delivery };
  await assert.rejects(
    tool('company_inbox', { ...general, member_id: second.member_id }),
    /outside this invitation/,
  );
  assert.deepEqual((await tool('company_inbox', second)).items, []);
  await post('general', '@all This stays in general');
  await post('delivery', '@all Reconcile the invoices');
  const got = await wait({ general: 0, delivery: 0 });
  const follow = await wait(got.after_seqs);
  assert.deepEqual([got.room, follow.room].sort(), ['delivery', 'general']);
  assert.ok(got.messages.every((m: { room_slug: string }) => m.room_slug === got.room));
  assert.equal(got.after_seqs[follow.room], 0);
  for (const event of [got, follow]) {
    const seat = event.room === 'delivery' ? second : general;
    assert.deepEqual(event.project_question.arguments, { ...seat, wait: false });
    assert.equal(event.project_question.check_first.arguments.room, event.room);
  }
  await assert.rejects(
    tool('ask_user', {
      ...follow.project_question.arguments,
      room: got.room,
      kind: 'open',
      questions: [{ prompt: 'Wrong channel' }],
    }),
    /outside this invitation/,
  );
  const action = (change: object) => tool('company_action', { ...second, change });
  const registered = await action({ ...intake, request_id: 'delivery/1/export' });
  assert.equal(registered.board.director, second.member_id);
  const own = (await tool('company_inbox', second)).items[0];
  const started = await action({ op: 'start', id: own.id, version: own.version });
  assert.equal(started.dispatch.actor_context, second.member_id);
  assert.deepEqual(started.project_question.arguments, { ...second, wait: false });
  assert.deepEqual((await tool('company_inbox', general)).items, []);
  assert.equal((await tool('company_board', { room: 'general' })).revision, 0);
  const timeout = await tool('wait_for_messages', {
    all_channels: true,
    after_seqs: { ...follow.after_seqs, delivery: started.receipt.seq },
    timeout_sec: 1,
    only_mentions: true,
  });
  assert.equal(timeout.timed_out, true);
  assert.equal(timeout.room, undefined);
  assert.equal(timeout.room_state, undefined);
  assert.equal(timeout.project_question, undefined);
  assert.equal(timeout.after_seqs.delivery, started.receipt.seq);
  assert.ok(timeout.channels.length >= 2);
  assert.equal(
    (await tool('company_inbox', second)).items[0].dispatch.run_id,
    started.dispatch.run_id,
  );
  await post('review', '@all A review requested before access');
  await hub.request(`access/${self.id}`, 'PATCH', {
    ...grant,
    channels: ['general', 'delivery', 'review'],
  });
  const update = await wait({ ...follow.after_seqs, delivery: started.receipt.seq });
  assert.equal(update.room, 'review');
  assert.ok(update.messages.some((m: { content: string }) => m.content.includes('before access')));
  const newSeat = update.channels.find((c: { room: string }) => c.room === 'review');
  assert.equal(update.project_question, undefined);
  await assert.rejects(tool('company_inbox', newSeat), /acting session/);
  const joinedReview = await join('review');
  assert.deepEqual(joinedReview.project_question.arguments, {
    room: 'review',
    member_id: newSeat.member_id,
    wait: false,
  });
  assert.deepEqual((await tool('company_inbox', newSeat)).items, []);
  assert.equal(
    (await tool('company_inbox', second)).items[0].dispatch.run_id,
    started.dispatch.run_id,
  );
  await hub.request(`access/${self.id}`, 'PATCH', { ...grant, channels: ['general', 'review'] });
  await assert.rejects(tool('company_inbox', second), /outside this invitation/);
  assert.deepEqual((await tool('company_inbox', general)).items, []);
});

for (const blocked of ['paused', 'full']) {
  test(`company events preserve the chat budget and only verified stops pass while ${blocked}`, async (t) => {
    const hub = await launch(':memory:');
    t.after(() => hub.stop());
    const a = await hub.invite('Director');
    const b = await hub.invite('Worker', 'worker');
    const room = async (data?: object) =>
      (
        await hub.request<{ room: { auto_turns_used: number } }>(
          'rooms/general',
          data ? 'PATCH' : 'GET',
          data,
        )
      ).room;
    await room({ max_auto_turns: 2 });
    const chat = () =>
      a.tool('post_message', { member_id: a.member, content: 'Checking the turn budget' });
    await chat();
    const start = await a.act(intake);
    const id = start.board.jobs[0].id;
    await a.act({ op: 'start', id, version: 1 });
    await a.act({ op: 'staff', member: b.member, department: 'D1' });
    const change = {
      op: 'revise',
      id,
      version: 2,
      title: 'Updated',
      acceptance: 'Tests pass',
      writes: ['revised'],
      worker: b.member,
    };
    await hub.owner(change);
    await assert.rejects(a.web({ ...change, op: 'create', department: 'D1' }), /pending a stop/);
    assert.equal((await room()).auto_turns_used, 1);
    if (blocked === 'paused') await room({ paused: true });
    else await chat();
    const before = await room();
    const held = await a.inbox();
    assert.equal(held.project_question, undefined);
    assert.ok(
      held.items.some(
        (entry: { id: string; action: string }) => entry.id === id && entry.action === 'stopped',
      ),
    );
    const stopped = { op: 'stopped', id, version: 3, evidence: 'Writes ceased' };
    await assert.rejects(b.web(stopped), /assigned employee/);
    await assert.rejects(a.act({ ...stopped, version: 2 }), /task changed/);
    await assert.rejects(a.act({ ...stopped, evidence: '' }), /stop evidence/);
    const guard = blocked === 'paused' ? /paused/i : /turn limit/i;
    await assert.rejects(chat(), guard);
    await assert.rejects(
      a.web({
        op: 'rename_department',
        department: 'D1',
        title: 'Unexpected',
        stopReceipt: true,
        control: { BypassChatGuards: true },
      }),
      guard,
    );
    const stopItem = (await a.inbox()).items[0];
    assert.equal(stopItem.action, 'stopped');
    assert.deepEqual(stopItem.writes, []);
    assert.equal(stopItem.dispatch, undefined);
    const result = await a.act(stopped);
    const next = result.board.jobs[1];
    assert.equal(result.revision, 5);
    assert.equal(result.board.jobs[0].state, 'cancelled');
    assert.equal(next.worker, b.member);
    assert.equal(next.state, 'assigned');
    const onHold = await b.inbox();
    assert.equal(onHold.held, true);
    assert.equal(onHold.items[0].action, 'wait');
    assert.equal(onHold.items[0].dispatch, undefined);
    const last = (
      await hub.request<{
        messages: { seq: number; mentions: string[]; no_broadcast_wake?: boolean }[];
      }>('rooms/general/messages')
    ).messages.at(-1);
    assert.ok(last);
    assert.equal(last.seq, result.receipt?.seq);
    assert.deepEqual(last.mentions, []);
    assert.equal(last.no_broadcast_wake, true);
    assert.equal((await room()).auto_turns_used, before.auto_turns_used);
    await assert.rejects(b.act({ op: 'start', id: next.id, version: 1 }), guard);
    await room({ paused: false, max_auto_turns: 5 });
    assert.equal(
      (await b.web({ op: 'start', id: next.id, version: 1 })).board.jobs[1].state,
      'working',
    );
  });
}
