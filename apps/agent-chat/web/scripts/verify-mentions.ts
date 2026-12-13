import assert from "node:assert/strict";
import test from "node:test";
import { mentionIndex, mentionsIn, queryBeforeCursor } from "../src/mentions.ts";
import type { Member } from "../src/types/domain.ts";

const members = ["Bug", "Bug Reporter", "Claude-Opus (omp)", "Bot.v2"].map(
  (display_name, i) =>
    ({ display_name, member_id: "m" + i, agent_id: "agent-" + i, is_human: false, removed: false }) as Member,
);
const index = mentionIndex(members);
const highlighted = (text: string, ids: string[]) =>
  mentionsIn(text, index, ids).map(({ start, end }) => text.slice(start, end));

test("highlight only resolved recipients and use the longest name with a valid boundary", () => {
  assert.deepEqual(
    highlighted("@Bug Reporter #163 @Claude-Opus (omp)\u7684 @Bug. @unknown @all", ["m0", "m1", "m2", "unknown", "all"]),
    ["@Bug Reporter", "@Claude-Opus (omp)", "@Bug", "@all"],
  );
  assert.deepEqual(highlighted("dev@Bug Reporter @Bot.v2. @Bug.v2", ["m0", "m1", "m3"]), ["@Bot.v2"]);
  assert.deepEqual(highlighted("@bug REPORTER, @agent-0 @m1 @HERE", ["m0", "m1", "all"]), [
    "@bug REPORTER", "@agent-0", "@m1", "@HERE",
  ]);
  assert.deepEqual(highlighted("@Bug Reporter", []), []);
  assert.deepEqual(highlighted("@Bug Reporter", ["old_member"]), []);
});

test("autocomplete keeps a spaced name open only while a real candidate matches", () => {
  assert.equal(queryBeforeCursor("@Bug ", members)?.query, "Bug ");
  assert.equal(queryBeforeCursor("Reply: @Claude-Opus (o", members)?.query, "Claude-Opus (o");
  assert.equal(queryBeforeCursor("@Bug hello", members), null);
  assert.equal(queryBeforeCursor("dev@Bug", members), null);
  assert.equal(queryBeforeCursor("@Bug Reporter ", members), null);
});
