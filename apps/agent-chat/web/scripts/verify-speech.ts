import assert from "node:assert/strict";
import test from "node:test";
import { floorLabel, floorPosition, speechLevel, speechLevels } from "../src/speech.ts";

test("speech choices list not set first, then the contract levels from most permissive", () => {
  assert.deepEqual(
    speechLevels.map((s) => [s.level, s.label]),
    [
      ["", "Not set"],
      ["free", "Free"],
      ["queue", "Queue"],
      ["addressed", "Only when addressed"],
      ["silent", "Silent in chat"],
    ],
  );
  assert.match(speechLevel("queue")!.hint, /pass or 2 minutes of silence/);
  assert.match(speechLevel("addressed")!.hint, /mention, @all, the owner's reply to its message or a duty routing/);
  assert.match(speechLevel("silent")!.hint, /Work actions, question cards and passes/);
});

test("groups that set no speech level show no summary", () => {
  assert.equal(speechLevel(undefined), undefined);
  assert.equal(speechLevel(""), undefined);
  assert.equal(speechLevel("loud"), undefined);
  assert.equal(speechLevel("free")?.label, "Free");
});

test("floor position marks the holder and 1-based line places", () => {
  const room = { floor_holder: "a", floor_line: ["b", "c"] };
  assert.deepEqual(floorPosition(room, "a"), { holder: true });
  assert.deepEqual(floorPosition(room, "b"), { holder: false, line: 1 });
  assert.deepEqual(floorPosition(room, "c"), { holder: false, line: 2 });
  assert.equal(floorPosition(room, "d"), undefined);
  assert.equal(floorLabel(floorPosition(room, "a")!), "Has the floor");
  assert.equal(floorLabel(floorPosition(room, "c")!), "In line #2");
});

test("rooms without floor fields mark nobody", () => {
  assert.equal(floorPosition({}, "a"), undefined);
  assert.equal(floorPosition({ floor_holder: "" }, ""), undefined);
  assert.equal(floorPosition({ floor_line: [] }, "a"), undefined);
  // A line without a holder still ranks its members.
  assert.deepEqual(floorPosition({ floor_line: ["a"] }, "a"), { holder: false, line: 1 });
});

test("the holder wins if the Hub also lists it in line", () => {
  assert.deepEqual(floorPosition({ floor_holder: "a", floor_line: ["b", "a"] }, "a"), { holder: true });
});
