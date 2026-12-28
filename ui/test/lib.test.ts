import assert from "node:assert/strict";
import { test } from "node:test";
import { isSecretField, matches, pace } from "../src/lib.ts";

test("search needs every word, in any order and case", () => {
  assert.ok(matches("Anna Żółć anna@example.com", "żółć ANNA"));
  assert.ok(matches("anything", "  "));
  assert.ok(!matches("Anna Nowak", "anna kowalska"));
});

test("fields that hold secrets are recognised, others are not", () => {
  for (const f of ["password", "user_pass", "pwd", "haslo", "Hasło", "PIN", "pin_code", "otp", "client_secret", "cvv"]) assert.ok(isSecretField(f), f);
  for (const f of ["login", "email", "shipping", "opinion", "username", "company"]) assert.ok(!isSecretField(f), f);
});

test("the pace of sending is told in words", () => {
  assert.equal(pace(0, 60 * 60_000, 30), "About one email every 2.0 min");
  assert.equal(pace(0, 10 * 60_000, 100), "About 10 emails a minute");
  assert.equal(pace(1000, 1000, 5), "");
  assert.equal(pace(0, NaN, 5), "");
  assert.equal(pace(0, 60_000, 0), "");
});
