import assert from "node:assert/strict";
import test from "node:test";
import { deliveryLine, deliveryTargets, dutyFallbackNote } from "../src/mentionDelivery.ts";
import type { Member, Message } from "../src/types/domain.ts";

const seat = (member_id: string, display_name: string, extra: Partial<Member> = {}) =>
  ({
    member_id,
    display_name,
    room_slug: "dev",
    is_human: false,
    removed: false,
    status: "online",
    last_read_seq: 0,
    last_delivered_seq: 0,
    ...extra,
  }) as Member;

const seats = new Map(
  [
    seat("a", "Ada", { last_read_seq: 10 }),
    seat("b", "Bob", { last_delivered_seq: 10 }),
    seat("c", "Cy"),
    seat("d", "Dee", { status: "offline" }),
    seat("h", "Owner", { is_human: true }),
    seat("x", "Gone", { removed: true }),
    seat("o", "Other room", { room_slug: "ops" }),
  ].map((s) => [s.member_id, s]),
);

const message = (extra: Partial<Message> = {}) =>
  ({ room_slug: "dev", seq: 10, member_id: "h", kind: "chat", mentions: [], ...extra }) as Message;

test("targets join mentions and duty routing, each member once", () => {
  assert.deepEqual([...deliveryTargets({ mentions: ["a", "b"], routed_to: ["b", "c", "a"] })], ["a", "b", "c"]);
  assert.deepEqual([...deliveryTargets({ mentions: [], routed_to: ["c", "c"] })], ["c"]);
  assert.deepEqual([...deliveryTargets({ mentions: ["a"] })], ["a"]);
});

test("delivery line covers duty members routed without a mention", () => {
  assert.equal(deliveryLine(message({ routed_to: ["c", "a"] }), seats), "Unconfirmed · Cy  /  Read · Ada");
  assert.equal(
    deliveryLine(message({ mentions: ["b"], routed_to: ["b", "d"] }), seats),
    "Offline, delivery unconfirmed · Dee  /  Delivered, unread · Bob",
  );
  assert.equal(deliveryLine(message(), seats), undefined);
});

test("humans, the author, removed seats and other channels stay out of the line", () => {
  assert.equal(deliveryLine(message({ member_id: "a", routed_to: ["a", "h", "x", "o"] }), seats), undefined);
  assert.equal(deliveryLine(message({ mentions: ["h"], routed_to: ["x", "c"] }), seats), "Unconfirmed · Cy");
});

test("system messages, passes and recalled messages show no delivery line", () => {
  for (const extra of [{ kind: "system" }, { kind: "pass" }, { recalled_at: "2026-12-19T00:00:00Z" }] as Partial<Message>[]) {
    assert.equal(deliveryLine(message({ routed_to: ["c"], mentions: ["a"], ...extra }), seats), undefined);
  }
});

test("the fallback note appears only on messages marked as a duty fallback", () => {
  assert.equal(
    dutyFallbackNote({ duty_fallback: true }),
    "Nobody on duty was available · woke every AI except mentions-only groups",
  );
  assert.equal(dutyFallbackNote({}), undefined);
  assert.equal(dutyFallbackNote({ duty_fallback: false }), undefined);
  assert.equal(dutyFallbackNote({ duty_fallback: true, recalled_at: "2026-12-19T00:00:00Z" }), undefined);
});

test("a fallback that found only mentions-only AIs says nobody was woken", () => {
  assert.equal(
    dutyFallbackNote({ duty_fallback: true, mentions_only: true }),
    "Nobody on duty was available · every other AI is mentions-only, so nobody was woken",
  );
  assert.equal(dutyFallbackNote({ mentions_only: true }), undefined);
  assert.equal(
    dutyFallbackNote({ duty_fallback: true, mentions_only: true, recalled_at: "2026-12-19T00:00:00Z" }),
    undefined,
  );
});
