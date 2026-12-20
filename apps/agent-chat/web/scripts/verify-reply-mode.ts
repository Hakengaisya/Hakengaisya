import assert from "node:assert/strict";
import test from "node:test";
import { composerHint, dutyGroupName, replyGuidance, replyMode, replyModeText, replyModes } from "../src/replyMode.ts";

test("missing or empty reply mode is treated as the duty default", () => {
  assert.equal(replyMode({}), "duty");
  assert.equal(replyMode({ reply_mode: "" }), "duty");
  assert.equal(replyMode({ reply_mode: "mentions" }), "mentions");
  assert.equal(replyMode({ reply_mode: "everyone" }), "everyone");
});

test("options list the default first and explain each routing", () => {
  assert.deepEqual(replyModes, ["duty", "mentions", "everyone"]);
  assert.deepEqual(
    replyModes.map((mode) => replyModeText[mode].label),
    ["Duty member", "Mentions only", "Everyone"],
  );
  // Duty wakes the duty and priority groups, falling back to every AI but mentions-only groups.
  assert.match(replyModeText.duty.hint, /duty group and priority groups/);
  assert.match(replyModeText.duty.hint, /every AI except mentions-only groups/);
  assert.match(replyModeText.mentions.hint, /Wakes nobody/);
});

test("duty group name resolves the channel's group and still shows one the viewer cannot list", () => {
  const groups = [
    { id: "g1", name: "Maintainers" },
    { id: "g2", name: "Release" },
  ];
  assert.equal(dutyGroupName({}, groups), undefined);
  assert.equal(dutyGroupName({ duty_group: "" }, groups), undefined);
  assert.equal(dutyGroupName({ duty_group: "g2" }, groups), "Release");
  assert.equal(dutyGroupName({ duty_group: "g9" }, groups), "Unlisted group");
  assert.equal(dutyGroupName({ duty_group: "g1" }, []), "Unlisted group");
  // An invited member outside the group gets the name from the Hub.
  assert.equal(dutyGroupName({ duty_group: "g1", duty_group_name: "Desk" }, []), "Desk");
  assert.equal(dutyGroupName({ duty_group: "g2", duty_group_name: "Old" }, groups), "Release");
});

test("only mentions-only channels warn that unaddressed messages wake nobody", () => {
  const warning = composerHint({ reply_mode: "mentions" });
  assert.match(warning, /Without an @mention nobody is woken/);
  assert.match(warning, /reply reaches its author/);
  for (const room of [{}, { reply_mode: "" as const }, { reply_mode: "duty" as const }, { reply_mode: "everyone" as const }]) {
    assert.equal(composerHint(room), "@ to mention");
  }
});

test("the owner sees the current default path, including fallback and mentions-only exceptions", () => {
  const room = { slug: "dev", paused: false, duty_group: "g1", duty_group_name: "Build team" };
  assert.match(replyGuidance(room, null, []), /Build team and priority agents.*unavailable.*except Mentions only/);
  assert.match(replyGuidance({ ...room, duty_group: "" }, null, []), /on-duty agents and priority agents/);
  assert.match(replyGuidance({ ...room, reply_mode: "everyone" }, null, []), /all agents except.*Mentions only/);
  assert.match(replyGuidance({ ...room, reply_mode: "mentions" }, null, []), /no agent.*still read/);
});

test("only a current agent reply overrides the default; it cannot leak into another channel", () => {
  const room = { slug: "dev", paused: false, reply_mode: "mentions" as const };
  const reply = { room_slug: room.slug, member_id: "worker" };
  const member = { member_id: "worker", display_name: "Builder", is_human: false, removed: false, client_type: "cli" };
  assert.match(replyGuidance(room, reply, [member]), /Without mentions: Builder only/);
  assert.match(replyGuidance({ ...room, paused: true }, reply, [member]), /paused/);
  for (const other of [{ is_human: true }, { removed: true }, { client_type: "system" }, { member_id: "different" }]) {
    assert.match(replyGuidance(room, reply, [{ ...member, ...other }]), /no agent/);
  }
  assert.match(replyGuidance(room, { ...reply, recalled_at: "2026-12-20" }, [member]), /no agent/);
  assert.match(replyGuidance({ ...room, slug: "elsewhere" }, reply, [member]), /no agent/);
});
