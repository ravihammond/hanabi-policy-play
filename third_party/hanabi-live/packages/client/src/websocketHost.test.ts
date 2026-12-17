import assert from "node:assert/strict";
import { test } from "node:test";
import { websocketHostIsAllowed } from "./websocketHost.ts";

test("private invitations work on the local host only", () => {
  // Even a tunnel that previously forwarded this site must fail the host check.
  assert.equal(websocketHostIsAllowed("localhost", "localhost"), true);
  assert.equal(websocketHostIsAllowed("example.trycloudflare.com", "localhost"), false);
  assert.equal(websocketHostIsAllowed("example.com", "localhost"), false);
});
