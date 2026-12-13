import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, readFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { createInterface } from 'node:readline';
import test from 'node:test';

type Board = {
  revision: number;
  board: {
    director: string;
    departments: { id: string; lead: string; staff: string[]; capacity: number }[];
    jobs: {
      id: string;
      version: number;
      worker: string;
      state: string;
      reuse?: boolean;
      title: string;
      source?: string;
      from?: string;
    }[];
  };
};

async function launch(db: string) {
  const cmd = spawn(
    path.resolve('dist', process.platform === 'win32' ? 'hakengaisya.exe' : 'hakengaisya'),
    ['serve', '--addr', '127.0.0.1:0', '--db', db],
    {
      windowsHide: true,
      env: { ...process.env, HAKENGAISYA_TOKEN: 'local-company-owner' },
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
  const join = async (name: string, key = 'local-company-owner') => {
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
      const res = await rpc('tools/call', { name, arguments: { room: 'general', ...args } });
      if (res.isError) throw new Error(res.content[0].text);
      return JSON.parse(res.content[0].text);
    };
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
    return { member, tool, act };
  };
  return {
    owner,
    join,
    base: startup,
    stop: async () => {
      const done = once(cmd, 'exit');
      cmd.kill();
      await done;
      lines.close();
    },
  };
}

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
    /company seat in use/,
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
  await assert.rejects(worker.act(start(a)), /task changed/);
  assert.equal((await owner()).revision, revision);
  const requested = await owner({
    ...work,
    op: 'revise',
    id: a.id,
    version: 2,
    title: 'Import instead',
    writes: ['src/import'],
  });
  assert.equal(requested.board.jobs[0].state, 'stopping');
  assert.equal(requested.board.jobs[1].state, 'working');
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
  await worker.act(start(next));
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

test('invited MCP members retain board roles until the owner revokes channel access', async (t) => {
  const db = path.join(await mkdtemp(path.join(tmpdir(), 'company-seats-')), 'room.db');
  const hub = await launch(db);
  t.after(() => hub.stop());
  const api = async <T>(path: string, method = 'GET', body?: object): Promise<T> => {
    const res = await fetch(`${hub.base}/api/v1/${path}`, {
      method,
      headers: { authorization: 'Bearer local-company-owner', 'content-type': 'application/json' },
      body: body && JSON.stringify(body),
    });
    if (!res.ok) throw new Error(await res.text());
    return (await res.json()) as T;
  };
  const invite = async (name: string, role: string) => {
    const { token } = await api<{ token: string }>('access', 'POST', {
      name,
      role,
      channels: ['general'],
      server_id: 'home',
    });
    return { ...(await hub.join(name, token)), token };
  };
  const director = await invite('Director', 'lead');
  const lead = await invite('Engineering', 'lead');
  const staff = await invite('Builder', 'worker');
  await hub.owner({ op: 'open', title: 'Test assigned work', member: director.member });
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
  const { people } = await api<{ people: { name: string; id: string }[] }>('directory');
  const seat = people.find((p) => p.name === 'Builder');
  assert.ok(seat);
  await api(`access/${seat.id}`, 'DELETE');
  const res = await fetch(`${hub.base}/api/v1/rooms`, {
    headers: { authorization: `Bearer ${staff.token}` },
  });
  assert.equal(res.status, 401);
  assert.deepEqual((await hub.owner()).board.departments[0].staff, [staff.member]);
  await lead.act({ op: 'release', department, member: staff.member });
});
