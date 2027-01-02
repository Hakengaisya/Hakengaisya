import assert from "node:assert/strict";
import test from "node:test";
import { connectionExamples, launcherExample } from "../src/launcher.ts";
import { buildDetailedJoinPrompt, type Room, type ServerMeta } from "../src/types/domain.ts";

const room = { slug: "dev", title: "Delivery" } as Room;
const windows = {
  executable: String.raw`C:\Fixture Space\Local Tools\Programs\Hakengaisya\hakengaisya-room.exe`,
  cli_name: "hakengaisya-room",
} as ServerMeta;

test("a shared watch prompt resolves Windows paths on the recipient machine", () => {
  const prompt = buildDetailedJoinPrompt(room, windows);
  const launcher = String.raw`& "$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe"`;
  assert.ok(prompt.includes(launcher + " wait --all-channels"));
  assert.ok(prompt.includes(launcher + " wait --room dev"));
  assert.doesNotMatch(prompt, /Fixture Space|Local Tools|hakengaisya-room wait|--token |--only-wake --until-wake/);
  assert.match(prompt, /--client/);
  assert.match(prompt, /--follow --format jsonl/);
  assert.match(prompt, /--until-wake exits/);
  assert.match(prompt, /all_channels=true/);
  assert.match(prompt, /after_seqs/);
  assert.match(prompt, /ask_user/);
});

test("an invitation without local metadata keeps a foreground MCP route", () => {
  const prompt = buildDetailedJoinPrompt(room, null);
  assert.match(prompt, /wait_for_messages\(all_channels=true/);
  assert.match(prompt, /keep the MCP wait/);
  assert.doesNotMatch(prompt, /hakengaisya-room wait|--token /);
});

test("PowerShell watch is the only active command in the copied watch block", () => {
  const path = String.raw`C:\Project Files\O'Brien\$Tools\hakengaisya-room.exe`;
  const cli = launcherExample(path);
  assert.equal(JSON.parse(cli.config), path);
  assert.equal(cli.command, String.raw`& 'C:\Project Files\O''Brien\$Tools\hakengaisya-room.exe'`);
  const sample = connectionExamples(path, "http://127.0.0.1:47292", "dev", "", "company-room");
  assert.equal(sample.primary, cli.command + " install --clients codex,omp --dry-run");
  const commands = sample.secondary.split("\n").filter(line => line && !line.startsWith("#"));
  assert.equal(commands.length, 1);
  assert.ok(commands[0].startsWith(cli.command + " wait "));
  assert.match(commands[0], /--all-channels --client codex --as "Codex" --follow --format jsonl/);
  assert.doesNotMatch(commands[0], /--spawn|--room|--until-wake|--token/);
});

test("POSIX examples preserve quoted paths and avoid a local pairing on another Hub", () => {
  const path = "/opt/O'Brien Test/bin/hakengaisya-room";
  const sample = connectionExamples(path, "http://127.0.0.1:48000", "dev", "", "company-room");
  assert.ok(sample.primary.startsWith(String.raw`'/opt/O'\''Brien Test/bin/hakengaisya-room' install`));
  assert.doesNotMatch(sample.secondary, /--client |LOCALAPPDATA|--token/);
  assert.doesNotMatch(buildDetailedJoinPrompt(room, { ...windows, executable: path }), /O'Brien|LOCALAPPDATA/);
});

test("configuration fields never silently fall back to PATH", () => {
  for (const file of [undefined, "", "hakengaisya-room"]) {
    const example = launcherExample(file);
    assert.equal(JSON.parse(example.config), "<FULL_PATH_TO_INSTALLED_LAUNCHER>");
    assert.match(example.command, /^& "\$env:LOCALAPPDATA/);
  }
});
