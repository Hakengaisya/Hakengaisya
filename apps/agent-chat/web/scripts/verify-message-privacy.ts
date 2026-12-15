import assert from "node:assert/strict";
import test from "node:test";
import { sensitiveText } from "../src/messagePrivacy.ts";

test("warn locally on secret-shaped text without returning any sensitive content", () => {
  const sample = "example".repeat(8);
  for (const text of [
    "https://example.org/callback?state=ok&code=" + sample,
    "http://127.0.0.1:47292/#access=" + sample,
    "#access_token=" + sample,
    "Authorization: Bearer " + sample,
    "bearer " + sample + ".more",
    "github_" + "pat_" + sample,
    "ghp_" + sample,
    "hkw_" + sample,
    "API_KEY=" + sample,
    "access_token: " + sample,
    JSON.stringify({ client_secret: sample }),
    "-----BEGIN " + "OPENSSH PRIVATE KEY-----",
  ]) {
    const result = sensitiveText(text);
    assert.ok(result);
    assert.equal(result.includes(sample), false);
  }
});

test("ordinary code, documentation, URLs and short placeholders can be sent directly", () => {
  for (const text of [
    "Can we review the code?",
    "Use the Bearer header.",
    "https://example.org/?postcode=12345",
    "https://example.org/?code=",
    "The CLI has a --token flag",
    "password: ***",
    "git checkout -b release/next",
  ])
    assert.equal(sensitiveText(text), undefined);
});
