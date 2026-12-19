import assert from "node:assert/strict";
import test from "node:test";
import { composerHint, dutyGroupName, replyMode, replyModeText, replyModes } from "../src/replyMode.ts";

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
