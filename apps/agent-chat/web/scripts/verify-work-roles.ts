import assert from "node:assert/strict";
import test from "node:test";
import {
  chooseWork,
  normalizeWork,
  toggleWork,
  workRoles,
  workRolesText,
  workSummary,
} from "../src/workRoles.ts";

test("work roles list the contract roles in order", () => {
  assert.deepEqual(
    workRoles.map((r) => [r.role, r.label]),
    [
      ["plan", "Plan"],
      ["execute", "Execute"],
      ["review", "Review"],
      ["dispatch", "Dispatch"],
    ],
  );
});

test("missing or null work is not set; an empty set stays set", () => {
  assert.equal(normalizeWork(undefined), undefined);
  assert.equal(normalizeWork(null), undefined);
  assert.deepEqual(normalizeWork([]), []);
});

test("normalization drops duplicates and unknown roles and keeps contract order", () => {
  assert.deepEqual(normalizeWork(["dispatch", "plan", "dispatch", "sign", "review"]), ["plan", "review", "dispatch"]);
});

test("choosing roles pre-selects execute and review only when nothing is set", () => {
  assert.deepEqual(chooseWork(undefined), ["execute", "review"]);
  assert.deepEqual(chooseWork(null), ["execute", "review"]);
  assert.deepEqual(chooseWork([]), []);
  assert.deepEqual(chooseWork(["dispatch", "plan"]), ["plan", "dispatch"]);
  // The pre-selection is a fresh array each time.
  chooseWork(undefined).push("plan");
  assert.deepEqual(chooseWork(undefined), ["execute", "review"]);
});

test("toggling keeps order, ignores repeats and may empty the set", () => {
  assert.deepEqual(toggleWork(["review"], "plan", true), ["plan", "review"]);
  assert.deepEqual(toggleWork(["plan", "review"], "plan", true), ["plan", "review"]);
  assert.deepEqual(toggleWork(["review"], "review", false), []);
  assert.deepEqual(toggleWork(undefined, "dispatch", true), ["execute", "review", "dispatch"]);
});

test("group summaries name set roles, say none for an empty set and hide unset work", () => {
  assert.equal(workSummary(["review", "plan"]), "Work · plan, review");
  assert.equal(workSummary([]), "Work · none");
  assert.equal(workSummary(undefined), undefined);
  assert.equal(workSummary(null), undefined);
});

test("resolved invitation roles use labels in contract order", () => {
  assert.equal(workRolesText(["dispatch", "execute", "plan", "review"]), "Work roles: Plan, Execute, Review, Dispatch");
  assert.equal(workRolesText(["review", "execute"]), "Work roles: Execute, Review");
  assert.equal(workRolesText([]), "Work roles: None");
  assert.equal(workRolesText(undefined), undefined);
});
