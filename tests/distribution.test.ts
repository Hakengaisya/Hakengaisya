import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import test from 'node:test';

function text(file: string) {
  return readFileSync(new URL(`../${file}`, import.meta.url), 'utf8').replaceAll('\r\n', '\n');
}

test('distributed packages carry the same GPLv3 text and retain upstream notices', () => {
  const gpl = text('LICENSE');
  assert.equal(
    createHash('sha256').update(gpl).digest('hex'),
    '3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986',
  );
  const suite = text('NOTICE');
  assert.match(suite, /SPDX-License-Identifier: GPL-3\.0-only/);
  const credit = '2026 brkDOTstl and Haku0002';
  assert.ok(suite.startsWith(`Hakengaisya\nCopyright (c) ${credit}\n`));
  assert.ok(suite.includes('MIT License\n\nCopyright (c) 2026 brkDOTstl\n'));
  for (const page of [
    'README.md',
    'docs/developer-guide.md',
    'apps/agent-chat/web/src/components/Workspace.tsx',
    'packages/evaluator/web/index.html',
  ]) {
    assert.ok(text(page).includes(credit), page);
  }
  for (const dir of [
    'plugins/hakengaisya',
    'packages/evaluator',
    'packages/evaluator/plugins/hakengaisya-evaluator',
    'apps/agent-chat',
  ]) {
    assert.equal(text(`${dir}/LICENSE`), gpl, dir);
    const notice = text(`${dir}/NOTICE`);
    assert.ok(notice.startsWith(suite), dir);
    if (dir === 'apps/agent-chat') {
      assert.ok(notice.includes('Copyright (c) 2026 AgentChat Contributors'));
      assert.ok(notice.includes('Permission is hereby granted, free of charge'));
    }
  }
  for (const manifest of [
    'package.json',
    'packages/evaluator/package.json',
    'apps/agent-chat/web/package.json',
    'plugins/hakengaisya/.codex-plugin/plugin.json',
    'packages/evaluator/plugins/hakengaisya-evaluator/.codex-plugin/plugin.json',
  ]) {
    const meta = JSON.parse(text(manifest));
    assert.equal(meta.license, 'GPL-3.0-only', manifest);
    if (manifest.endsWith('plugin.json')) {
      assert.equal(meta.author.name, 'brkDOTstl and Haku0002', manifest);
      if (meta.interface) assert.equal(meta.interface.developerName, meta.author.name, manifest);
    }
  }
  for (const lock of ['package-lock.json', 'apps/agent-chat/web/package-lock.json']) {
    assert.equal(JSON.parse(text(lock)).packages[''].license, 'GPL-3.0-only', lock);
  }
});
