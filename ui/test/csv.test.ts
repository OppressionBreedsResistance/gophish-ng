import assert from "node:assert/strict";
import { test } from "node:test";
import { toCsv } from "../src/csv.ts";
import { emptyPerson, parsePeople } from "../src/recipients.ts";

const row = (p: object) => ({ Email: "a@b.pl", "First Name": "", "Last Name": "", Position: "", Phone: "", ...p });

test("phone numbers are exported as they are", () => {
  for (const phone of ["+48500100200", "+48 500-100-200", "+48 (22) 500 10 20"]) assert.ok(toCsv([row({ Phone: phone })]).includes(phone) && !toCsv([row({ Phone: phone })]).includes("'"), phone);
});

test("formulas are defused, also those that look like a number", () => {
  for (const v of ["=1+1", "+1+cmd|' /C calc'!A0", "@SUM(A1)", "-2+3", "+48500 =1"]) assert.ok(toCsv([row({ Position: v })]).includes(`'${v}`.replaceAll('"', '""')), v);
});

test("an exported list is imported unchanged", () => {
  const people = [{ ...emptyPerson(), email: "a@b.pl", first_name: "=Ala", last_name: "O'Neil", position: "-", phone: "+48500" }];
  const csv = toCsv(people.map((p) => ({ "First Name": p.first_name, "Last Name": p.last_name, Email: p.email, Position: p.position, Phone: p.phone })));
  assert.deepEqual(parsePeople(csv).people, people);
});
