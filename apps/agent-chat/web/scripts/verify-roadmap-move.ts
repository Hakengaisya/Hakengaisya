import test from "node:test";
import assert from "node:assert/strict";
import { moveSlots, moveStep, phaseLabel, scrollStep, type Group } from "../src/roadmapMove.ts";
import type { RoadmapItem } from "../src/types/domain";

function row(id: string, phase: string): RoadmapItem {
  return { id, phase, title: "Same title", position: 0, status: "pending", updated_at: "now" };
}

test("moves choose a stable sibling and include both ends of each phase", () => {
  const groups: Group[] = [
    ["", [row("a", ""), row("b", "")]],
    ["Next", [row("c", "Next")]],
  ];
  const { slots, origin } = moveSlots(groups, "b");
  assert.equal(origin, 1);
  assert.deepEqual(
    slots.map((s) => [s.phase, s.before, s.index, s.count]),
    [
      ["", "a", 0, 2],
      ["", "", 1, 2],
      ["Next", "c", 0, 2],
      ["Next", "", 1, 2],
    ],
  );
  assert.equal(moveStep("ArrowDown", origin, slots), 2);
  assert.equal(moveStep("ArrowUp", 2, slots), origin);
  assert.equal(moveStep("ArrowDown", 3, slots), 3);
  assert.equal(moveStep("ArrowUp", 0, slots), 0);
  assert.equal(moveStep("End", 1, slots), 3);
  assert.equal(moveStep("Home", 3, slots), 0);
  assert.equal(moveSlots(groups, "missing").origin, -1);
  assert.equal(moveSlots(groups, "c").slots.at(-1)?.count, 1);
});

test("a group named General keeps its own label and targets", () => {
  const groups: Group[] = [
    ["", [row("a", "")]],
    ["General", [row("b", "General")]],
  ];
  assert.equal(phaseLabel("", groups), "General (default)");
  assert.equal(phaseLabel("General", groups), "General");
  assert.equal(phaseLabel("", groups.slice(0, 1)), "General");
  const { slots } = moveSlots(groups, "a");
  assert.deepEqual(slots.map(s => s.phase), ["", "General", "General"]);
});

test("edge scrolling is bounded and stops outside the list", () => {
  assert.equal(scrollStep(100, 100, 500), -15);
  assert.equal(scrollStep(500, 100, 500), 15);
  for (const y of [99, 200, 300, 400, 501]) assert.equal(scrollStep(y, 100, 500), 0);
  assert.ok(scrollStep(101, 100, 500) < scrollStep(125, 100, 500));
  assert.equal(scrollStep(105, 100, 110), 0);
});
