import assert from "node:assert/strict";
import test from "node:test";
import { ringFrames, serverActivity } from "../src/serverActivity.ts";
import type { Attention, Room } from "../src/types/domain.ts";

const room = (slug: string, attention: Partial<Attention>) => ({ slug, attention }) as Room;

test("progress, blockers and ordinary unread messages only light the active colors", () => {
  const first = room("feed", { updates: 2 });
  const one = serverActivity([first]);
  assert.deepEqual(one.dots, []);
  assert.deepEqual(one.palette, ["#57dbab"]);
  assert.deepEqual(ringFrames(one.palette), []);
  const more = room("discussion", { conversations: 5, blockers: 1 });
  const three = serverActivity([first, more, room("again", { updates: 1 })]);
  assert.deepEqual(three.dots, []);
  assert.equal(three.count.updates, 3);
  assert.deepEqual(three.destinations.get("updates"), ["feed", "again"]);
  assert.deepEqual(three.palette, ["#ff997b", "#7664e6", "#57dbab"]);
  const frames = ringFrames(three.palette);
  assert.deepEqual(Array.from(new Set(frames.map((f) => f.color))), three.palette);
  assert.equal(frames[0].color, frames.at(-1)?.color);
  assert.equal(frames.at(-1)?.offset, 1);
  assert.ok(frames.slice(1).every((frame, i) => frame.offset > frames[i].offset));
});

test("only resolved mentions and required decisions have dots", () => {
  const listed = room("a", { conversations: 9, mentions: 2 });
  const pending = room("b", { pending: 4 });
  const urgent = room("c", { urgent: 1 });
  assert.deepEqual(serverActivity([pending]).dots, []);
  assert.deepEqual(serverActivity([listed]).palette, ["#7664e6"]);
  assert.deepEqual(serverActivity([listed, pending]).dots, ["mentions"]);
  assert.deepEqual(serverActivity([listed, urgent, pending]).dots, ["urgent", "mentions"]);
  const cleared = serverActivity([{ ...listed, archived: true }, { ...urgent, channel_type: "roadmap" }]);
  assert.deepEqual(cleared.palette, []);
  assert.deepEqual(cleared.dots, []);
});
