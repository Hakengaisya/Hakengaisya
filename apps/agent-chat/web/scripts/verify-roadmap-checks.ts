import assert from "node:assert/strict";
import test from "node:test";
import { itemProgress, parseChecks, toggleCheck } from "../src/roadmapChecks.ts";
import type { RoadmapItem } from "../src/types/domain.ts";

test("checkboxes preserve prose, duplicate lines, indentation, links and verbatim samples", () => {
  const source =
    "## Setup\r\n[X] Export\r\n  - [ ] Verify\r\n  - [ ] Verify\r\n1. [x] Check\r\n\n```text\n[ ] Example\n```\n~~~\n[x] Sample\n~~~\n[link](https://example.org)";
  const { parts, done, total } = parseChecks(source);
  assert.equal(done, 2);
  assert.equal(total, 4);
  const entry = parts[3];
  assert.equal(entry.type, "check");
  assert.equal(entry.depth, 1);
  assert.equal(toggleCheck(source, entry), source.replace("[ ] Verify\r\n1.", "[x] Verify\r\n1."));
  assert.equal(parseChecks("[X]  \n\nplain [x] words\n[x]linked").total, 0);
});

test("task progress belongs to visible current tasks and stays separate from detail checks", () => {
  const item = {
    details: "[ ] Open\n[x] Closed",
    rework_count: 1,
    tasks: [
      { state: "accepted", round: 0 },
      { state: "cancelled", round: 1 },
      { state: "working", round: 1 },
      { state: "accepted", round: 1 },
      { state: "review", round: 1 },
    ],
  } as RoadmapItem;
  const progress = itemProgress(item);
  assert.equal(progress.total, 3);
  assert.equal(progress.done, 1);
  assert.equal(progress.partial, true);
  assert.equal(progress.checks.total, 2);
  assert.equal(itemProgress({ ...item, tasks: [] }).total, 2);
});
