import assert from "node:assert/strict";
import { test } from "node:test";
import Papa from "papaparse";
import { toCsv } from "../src/csv.ts";
import { detailsOf, exportEvents, isPasswordOf, sealedIds, withPasswords } from "../src/passwords.ts";
import type { Event } from "../src/types.ts";

const event = (details: object | string): Event => ({ email: "jan@example.com", time: "2026-12-30T10:00:00Z", message: "Submitted Data", details: typeof details === "string" ? details : JSON.stringify(details) });
const browser = { address: "192.0.2.1" };
const secret = 'Zażółć, "gęślą"\n=1+1';
const sealed = event({ payload: { login: ["jan"] }, browser, sealed: { id: "A", fields: ["password"], others: 1, key: "k1", data: "AAECAw==" } });
const lost = event({ payload: { login: ["ola"] }, browser, sealed: { id: "B", fields: ["password"] } });
const old = event({ payload: { login: ["ewa"], password: ["dawne"] }, browser });
const plain = event({ payload: { login: ["iza"] }, browser });
const created = event("");
const opened = { A: { password: [secret], x: ["y"] } };
const payloads = (events: Event[]) => events.map((e) => detailsOf(e).payload);

test("the export leaves passwords out unless they are wanted", () => {
  const rows = exportEvents([created, sealed, lost, old, plain], {}, false);
  assert.deepEqual(payloads(rows), [undefined, { login: ["jan"], password: ["(hidden)"], "(other field)": ["(hidden)"] }, { login: ["ola"], password: ["(not saved)"] }, { login: ["ewa"], password: ["(hidden)"] }, { login: ["iza"] }]);
  // Also when they were read before
  assert.deepEqual(payloads(exportEvents([sealed], opened, false)), [{ login: ["jan"], password: ["(hidden)"], "(other field)": ["(hidden)"] }]);
  const text = JSON.stringify(rows);
  for (const s of ["sealed", "AAECAw", "dawne"]) assert.ok(!text.includes(s), s);
  // Whatever has nothing to hide stays as the server sent it
  assert.equal(rows[4], plain);
  assert.equal(rows[0], created);
});

test("the export with passwords contains them unchanged", () => {
  const csv = toCsv(exportEvents([sealed, lost, old], opened, true));
  const rows = Papa.parse<Event>(csv, { header: true }).data;
  assert.deepEqual(payloads(rows), [{ login: ["jan"], password: [secret], x: ["y"] }, { login: ["ola"], password: ["(not saved)"] }, { login: ["ewa"], password: ["dawne"] }]);
  assert.deepEqual(detailsOf(rows[0]!).browser, browser);
  // Of another read code
  assert.deepEqual(payloads(exportEvents([sealed], {}, true)), [{ login: ["jan"], password: ["(hidden)"], "(other field)": ["(hidden)"] }]);
});

test("submissions that need a read code", () => {
  assert.deepEqual(sealedIds([created, sealed, lost, old, plain]), ["A"]);
  assert.deepEqual(sealedIds([sealed], opened), []);
});

test("which fields are hidden on the page", () => {
  const d = detailsOf(sealed);
  assert.equal(isPasswordOf(d, "x"), true);
  assert.equal(isPasswordOf(d, "login"), false);
  assert.equal(isPasswordOf(detailsOf(old), "password"), true);
  assert.deepEqual(withPasswords(d, opened).payload, { login: ["jan"], password: [secret], x: ["y"] });
  assert.deepEqual(withPasswords({ sealed: { id: "C", fields: [], others: 2 } }, {}).payload, { "(2 other fields)": ["(not saved)"] });
  assert.deepEqual(detailsOf(event("not json")), {});
});
