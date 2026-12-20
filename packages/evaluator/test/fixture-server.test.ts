import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import test from 'node:test';
import { listenFixture } from '../scripts/fixture-server.ts';

test('restricted allocations close before the same server binds a usable loopback port', async (t) => {
  let requests = 0;
  const server = createServer((_req, res) => {
    requests++;
    res.end('ready');
  });
  t.after(async () => {
    if (server.listening) await server[Symbol.asyncDispose]();
  });
  const realAddress = server.address.bind(server);
  const reported = [6000, 6665, 6666, 6667, 6668, 6669, 10080];
  let closes = 0;
  server.on('close', () => closes++);
  t.mock.method(server, 'address', () => {
    const bound = realAddress();
    assert.ok(bound && typeof bound !== 'string');
    assert.equal(bound.address, '127.0.0.1');
    return { ...bound, port: reported.shift() ?? bound.port };
  });
  const base = await listenFixture(server);
  const bound = realAddress();
  assert.ok(bound && typeof bound !== 'string');
  assert.equal(base, `http://127.0.0.1:${bound.port}`);
  assert.ok(closes >= 7);
  assert.equal(requests, 0);
  assert.equal(await (await fetch(base)).text(), 'ready');
  assert.equal(requests, 1);
});

test('a run of rejected ports stops with no listening socket', async (t) => {
  const server = createServer();
  t.after(async () => {
    if (server.listening) await server[Symbol.asyncDispose]();
  });
  const calls = t.mock.method(server, 'address', () => ({
    address: '127.0.0.1',
    family: 'IPv4',
    port: 10080,
  }));
  await assert.rejects(listenFixture(server), /16 attempts/);
  assert.equal(calls.mock.callCount(), 16);
  assert.equal(server.listening, false);
});

test('a listening error is not retried', async (t) => {
  const server = createServer();
  t.after(async () => {
    if (server.listening) await server[Symbol.asyncDispose]();
  });
  const fail = new Error('fixture bind failed');
  const calls = t.mock.method(server, 'listen', () => {
    queueMicrotask(() => server.emit('error', fail));
    return server;
  });
  await assert.rejects(listenFixture(server), (error) => error === fail);
  assert.equal(calls.mock.callCount(), 1);
  assert.equal(server.listening, false);
});
