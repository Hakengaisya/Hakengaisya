import assert from "node:assert/strict";
import test from "node:test";
import { composerHint, replyMode, replyModeText, replyModes } from "../src/replyMode.ts";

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
  // Until duty members can be assigned, the default must not promise a single recipient.
  assert.match(replyModeText.duty.hint, /user groups/);
  assert.match(replyModeText.duty.hint, /every AI is woken/);
  assert.match(replyModeText.mentions.hint, /Wakes nobody/);
});

test("only mentions-only channels warn that unaddressed messages wake nobody", () => {
  const warning = composerHint({ reply_mode: "mentions" });
  assert.match(warning, /Without an @mention nobody is woken/);
  assert.match(warning, /reply reaches its author/);
  for (const room of [{}, { reply_mode: "" as const }, { reply_mode: "duty" as const }, { reply_mode: "everyone" as const }]) {
    assert.equal(composerHint(room), "@ to mention");
  }
});
